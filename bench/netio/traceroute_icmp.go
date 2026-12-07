package netio

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

var traceEchoIDs atomic.Uint32

// inprocICMPTrace performs an in-process ICMP Echo TTL sweep when raw ICMP
// sockets (ip4:icmp / ip6:ipv6-icmp) are permitted (e.g., root or CAP_NET_RAW).
func inprocICMPTrace(ctx context.Context, targetIP string, maxHops int) ([]Hop, bool, error) {
	dst := net.ParseIP(targetIP)
	if dst == nil {
		return nil, false, errors.New("invalid target IP")
	}
	if maxHops <= 0 {
		maxHops = maxTTL
	}
	if dst.To4() != nil {
		return inprocICMPv4Trace(ctx, dst.To4(), maxHops)
	}
	return inprocICMPv6Trace(ctx, dst.To16(), maxHops)
}

func inprocICMPv4Trace(ctx context.Context, dst net.IP, maxHops int) ([]Hop, bool, error) {
	conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()

	pconn := conn.IPv4PacketConn()
	if pconn == nil {
		return nil, false, errors.New("ipv4 packet conn unavailable")
	}

	id := int(uint16(uint32(os.Getpid()) + traceEchoIDs.Add(1)))
	hops := make([]Hop, 0, maxHops)
	validCount := 0
	reached := false
	buf := make([]byte, 1500)

	for ttl := 1; ttl <= maxHops; ttl++ {
		if ctx.Err() != nil {
			break
		}
		if err := pconn.SetTTL(ttl); err != nil {
			return nil, false, err
		}
		msg := icmp.Message{
			Type: ipv4.ICMPTypeEcho,
			Code: 0,
			Body: &icmp.Echo{
				ID:   id,
				Seq:  ttl,
				Data: []byte("vmbench-trace"),
			},
		}
		wire, err := msg.Marshal(nil)
		if err != nil {
			continue
		}
		start := time.Now()
		_ = conn.SetWriteDeadline(start.Add(500 * time.Millisecond))
		if _, err := conn.WriteTo(wire, &net.IPAddr{IP: dst}); err != nil {
			hops = append(hops, Hop{TTL: ttl, Timeout: true})
			continue
		}

		deadline := start.Add(750 * time.Millisecond)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		_ = conn.SetReadDeadline(deadline)

		gotHop := false
		for time.Now().Before(deadline) {
			n, peer, readErr := conn.ReadFrom(buf)
			if readErr != nil {
				break
			}
			rtt := float64(time.Since(start).Microseconds()) / 1000.0
			parsed, parseErr := icmp.ParseMessage(1, buf[:n])
			if parseErr != nil || peer == nil {
				continue
			}
			peerIP := normalizedTraceIP(peer.String())
			if !matchesTraceICMP(parsed, dst, peerIP, id, ttl) {
				continue
			}
			hops = append(hops, Hop{TTL: ttl, IP: peerIP, RTTMs: rtt})
			validCount++
			gotHop = true
			reached = peerIP == dst.String()
			break
		}
		if !gotHop {
			hops = append(hops, Hop{TTL: ttl, Timeout: true})
		}
		if reached {
			break
		}
	}

	for len(hops) > 0 && (hops[len(hops)-1].Timeout || hops[len(hops)-1].IP == "") && !reached {
		hops = hops[:len(hops)-1]
	}
	if validCount == 0 {
		return nil, false, errors.New("in-process ICMPv4 trace produced no hops")
	}
	return hops, reached, nil
}

func inprocICMPv6Trace(ctx context.Context, dst net.IP, maxHops int) ([]Hop, bool, error) {
	conn, err := icmp.ListenPacket("ip6:ipv6-icmp", "::")
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()

	pconn := conn.IPv6PacketConn()
	if pconn == nil {
		return nil, false, errors.New("ipv6 packet conn unavailable")
	}

	id := int(uint16(uint32(os.Getpid()) + traceEchoIDs.Add(1)))
	hops := make([]Hop, 0, maxHops)
	validCount := 0
	reached := false
	buf := make([]byte, 1500)

	for ttl := 1; ttl <= maxHops; ttl++ {
		if ctx.Err() != nil {
			break
		}
		if err := pconn.SetHopLimit(ttl); err != nil {
			return nil, false, err
		}
		msg := icmp.Message{
			Type: ipv6.ICMPTypeEchoRequest,
			Code: 0,
			Body: &icmp.Echo{
				ID:   id,
				Seq:  ttl,
				Data: []byte("vmbench-trace6"),
			},
		}
		wire, err := msg.Marshal(nil)
		if err != nil {
			continue
		}
		start := time.Now()
		_ = conn.SetWriteDeadline(start.Add(500 * time.Millisecond))
		if _, err := conn.WriteTo(wire, &net.IPAddr{IP: dst}); err != nil {
			hops = append(hops, Hop{TTL: ttl, Timeout: true})
			continue
		}
		deadline := start.Add(750 * time.Millisecond)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		_ = conn.SetReadDeadline(deadline)

		gotHop := false
		for time.Now().Before(deadline) {
			n, peer, readErr := conn.ReadFrom(buf)
			if readErr != nil {
				break
			}
			rtt := float64(time.Since(start).Microseconds()) / 1000.0
			parsed, parseErr := icmp.ParseMessage(58, buf[:n])
			if parseErr != nil || peer == nil {
				continue
			}
			peerIP := normalizedTraceIP(peer.String())
			if !matchesTraceICMP(parsed, dst, peerIP, id, ttl) {
				continue
			}
			hops = append(hops, Hop{TTL: ttl, IP: peerIP, RTTMs: rtt})
			validCount++
			gotHop = true
			reached = peerIP == dst.String()
			break
		}
		if !gotHop {
			hops = append(hops, Hop{TTL: ttl, Timeout: true})
		}
		if reached {
			break
		}
	}

	for len(hops) > 0 && (hops[len(hops)-1].Timeout || hops[len(hops)-1].IP == "") && !reached {
		hops = hops[:len(hops)-1]
	}
	if validCount == 0 {
		return nil, false, errors.New("in-process ICMPv6 trace produced no hops")
	}
	return hops, reached, nil
}

// Raw sockets also receive ICMP from other traces and ordinary ping. Match
// replies against this trace's target, echo identifier and hop sequence.
func matchesTraceICMP(msg *icmp.Message, dst net.IP, peerIP string, id, seq int) bool {
	switch body := msg.Body.(type) {
	case *icmp.Echo:
		isReply := msg.Type == ipv4.ICMPTypeEchoReply || msg.Type == ipv6.ICMPTypeEchoReply
		return isReply && peerIP == dst.String() && body.ID == id && body.Seq == seq
	case *icmp.TimeExceeded:
		if msg.Code != 0 {
			return false
		}
		return matchesQuotedTraceEcho(body.Data, dst, id, seq)
	case *icmp.DstUnreach:
		return matchesQuotedTraceEcho(body.Data, dst, id, seq)
	default:
		return false
	}
}

func matchesQuotedTraceEcho(packet []byte, dst net.IP, id, seq int) bool {
	var echo []byte
	if v4 := dst.To4(); v4 != nil {
		if len(packet) < 20 || packet[0]>>4 != 4 || packet[9] != 1 || !net.IP(packet[16:20]).Equal(v4) {
			return false
		}
		headerLen := int(packet[0]&0xf) * 4
		if headerLen < 20 || len(packet) < headerLen+8 {
			return false
		}
		echo = packet[headerLen:]
		if echo[0] != byte(ipv4.ICMPTypeEcho) {
			return false
		}
	} else {
		// We send the Echo request directly after the IPv6 header, without extensions.
		if len(packet) < 48 || packet[0]>>4 != 6 || packet[6] != 58 ||
			!net.IP(packet[24:40]).Equal(dst) || packet[40] != byte(ipv6.ICMPTypeEchoRequest) {
			return false
		}
		echo = packet[40:]
	}
	return echo[1] == 0 && int(binary.BigEndian.Uint16(echo[4:6])) == id &&
		int(binary.BigEndian.Uint16(echo[6:8])) == seq
}
