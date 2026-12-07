//go:build linux

package netio

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	inprocBatchSize     = 10
	inprocPerHopTimeout = 900 * time.Millisecond
)

// inprocTCPTrace performs an unprivileged in-process TCP SYN/connect TTL sweep
// on Linux using IP_TTL/IPV6_UNICAST_HOPS + IP_RECVERR/IPV6_RECVERR so no root
// capabilities or external traceroute binaries are required.
func inprocTCPTrace(ctx context.Context, targetIP string, port int, maxHops int) ([]Hop, bool, error) {
	parsed := net.ParseIP(targetIP)
	if parsed == nil {
		return nil, false, errors.New("invalid target IP")
	}
	if port <= 0 || port > 65535 {
		port = tracePort
	}
	if maxHops <= 0 {
		maxHops = maxTTL
	}
	isV4 := parsed.To4() != nil

	hopsByTTL := make([]Hop, maxHops+1)
	reachedTTL := maxHops + 1
	var mu sync.Mutex

	for batchStart := 1; batchStart <= maxHops; batchStart += inprocBatchSize {
		if ctx.Err() != nil {
			break
		}
		mu.Lock()
		alreadyReached := reachedTTL <= maxHops
		mu.Unlock()
		if alreadyReached {
			break
		}

		batchEnd := batchStart + inprocBatchSize - 1
		if batchEnd > maxHops {
			batchEnd = maxHops
		}

		var wg sync.WaitGroup
		for ttl := batchStart; ttl <= batchEnd; ttl++ {
			wg.Add(1)
			go func(ttl int) {
				defer wg.Done()
				hop, reached := probeSingleTCPTTL(ctx, parsed, isV4, port, ttl)
				mu.Lock()
				hopsByTTL[ttl] = hop
				if reached && ttl < reachedTTL {
					reachedTTL = ttl
				}
				mu.Unlock()
			}(ttl)
		}
		wg.Wait()
	}

	limit := maxHops
	if reachedTTL <= maxHops {
		limit = reachedTTL
	}
	// Trim trailing all-timeout tail when destination wasn't reached so output
	// matches standard traceroute compact hop evidence.
	if reachedTTL > maxHops {
		for limit > 0 && (hopsByTTL[limit].Timeout || hopsByTTL[limit].IP == "") {
			limit--
		}
	}
	if limit == 0 {
		return nil, false, errors.New("in-process TCP probe produced no responsive hops")
	}

	out := make([]Hop, 0, limit)
	validIPCount := 0
	for ttl := 1; ttl <= limit; ttl++ {
		h := hopsByTTL[ttl]
		if h.TTL == 0 {
			h = Hop{TTL: ttl, Timeout: true}
		}
		if h.IP != "" && !h.Timeout {
			validIPCount++
		}
		out = append(out, h)
	}
	if validIPCount == 0 {
		return nil, false, errors.New("in-process TCP probe observed only timeouts")
	}
	return out, reachedTTL <= maxHops, nil
}

func probeSingleTCPTTL(ctx context.Context, dst net.IP, isV4 bool, port int, ttl int) (Hop, bool) {
	domain := unix.AF_INET6
	if isV4 {
		domain = unix.AF_INET
	}
	fd, err := unix.Socket(domain, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.IPPROTO_TCP)
	if err != nil {
		return Hop{TTL: ttl, Timeout: true}, false
	}
	defer unix.Close(fd)

	if isV4 {
		_ = unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_TTL, ttl)
		_ = unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_RECVERR, 1)
	} else {
		_ = unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_UNICAST_HOPS, ttl)
		_ = unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_RECVERR, 1)
	}

	var sa unix.Sockaddr
	if isV4 {
		var addr4 [4]byte
		copy(addr4[:], dst.To4())
		sa = &unix.SockaddrInet4{Port: port, Addr: addr4}
	} else {
		var addr6 [16]byte
		copy(addr6[:], dst.To16())
		sa = &unix.SockaddrInet6{Port: port, Addr: addr6}
	}

	start := time.Now()
	connErr := unix.Connect(fd, sa)
	if connErr == nil || errors.Is(connErr, unix.ECONNREFUSED) {
		rtt := float64(time.Since(start).Microseconds()) / 1000.0
		return Hop{TTL: ttl, IP: dst.String(), RTTMs: rtt}, true
	}
	if !errors.Is(connErr, unix.EINPROGRESS) && !errors.Is(connErr, unix.EAGAIN) {
		if ip := readErrQueueRouterIP(fd, isV4); ip != "" {
			rtt := float64(time.Since(start).Microseconds()) / 1000.0
			reached := normalizedTraceIP(ip) == normalizedTraceIP(dst.String())
			return Hop{TTL: ttl, IP: ip, RTTMs: rtt}, reached
		}
		return Hop{TTL: ttl, Timeout: true}, false
	}

	deadline := time.Now().Add(inprocPerHopTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}

	for {
		rem := time.Until(deadline)
		if rem <= 0 || ctx.Err() != nil {
			return Hop{TTL: ttl, Timeout: true}, false
		}
		ms := int(rem.Milliseconds())
		if ms < 1 {
			ms = 1
		}
		pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT | unix.POLLERR}}
		n, pollErr := unix.Poll(pfd, ms)
		if pollErr != nil {
			if errors.Is(pollErr, unix.EINTR) {
				continue
			}
			return Hop{TTL: ttl, Timeout: true}, false
		}
		if n == 0 {
			return Hop{TTL: ttl, Timeout: true}, false
		}
		rtt := float64(time.Since(start).Microseconds()) / 1000.0

		if ip := readErrQueueRouterIP(fd, isV4); ip != "" {
			reached := normalizedTraceIP(ip) == normalizedTraceIP(dst.String())
			return Hop{TTL: ttl, IP: ip, RTTMs: rtt}, reached
		}

		soErr, getsockErr := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
		if getsockErr == nil && (soErr == 0 || soErr == int(unix.ECONNREFUSED) || soErr == int(unix.ECONNRESET)) {
			return Hop{TTL: ttl, IP: dst.String(), RTTMs: rtt}, true
		}
		return Hop{TTL: ttl, Timeout: true}, false
	}
}

// readErrQueueRouterIP extracts the intermediate router IP from Linux's
// MSG_ERRQUEUE sock_extended_err + trailing offender sockaddr.
func readErrQueueRouterIP(fd int, isV4 bool) string {
	var buf [64]byte
	var oob [512]byte
	_, oobn, _, _, err := unix.Recvmsg(fd, buf[:], oob[:], unix.MSG_ERRQUEUE)
	if err != nil || oobn <= 0 {
		return ""
	}
	cmsgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return ""
	}
	for _, cm := range cmsgs {
		if isV4 && cm.Header.Level == unix.SOL_IP && cm.Header.Type == unix.IP_RECVERR {
			if ip := parseOffenderAddr(cm.Data); ip != "" {
				return ip
			}
		}
		if !isV4 && cm.Header.Level == unix.SOL_IPV6 && cm.Header.Type == unix.IPV6_RECVERR {
			if ip := parseOffenderAddr(cm.Data); ip != "" {
				return ip
			}
		}
	}
	return ""
}

// sock_extended_err is 16 bytes on Linux:
//
//	uint32 ee_errno; uint8 ee_origin; uint8 ee_type; uint8 ee_code; uint8 ee_pad;
//	uint32 ee_info; uint32 ee_data;
//
// Immediately followed by struct sockaddr_in (16 bytes) or sockaddr_in6 (28 bytes).
func parseOffenderAddr(data []byte) string {
	const sizeofSockExtendedErr = 16
	if len(data) < sizeofSockExtendedErr+8 {
		return ""
	}
	origin := data[4]
	if origin != unix.SO_EE_ORIGIN_ICMP && origin != unix.SO_EE_ORIGIN_ICMP6 {
		return ""
	}
	sa := data[sizeofSockExtendedErr:]
	family := binary.NativeEndian.Uint16(sa[0:2])
	switch family {
	case unix.AF_INET:
		if len(sa) >= 8 {
			ip := net.IPv4(sa[4], sa[5], sa[6], sa[7])
			if !ip.IsUnspecified() {
				return ip.String()
			}
		}
	case unix.AF_INET6:
		if len(sa) >= 24 {
			ip := net.IP(make([]byte, 16))
			copy(ip, sa[8:24])
			if !ip.IsUnspecified() {
				return ip.String()
			}
		}
	}
	return ""
}
