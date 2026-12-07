//go:build linux

package netio

import (
	"net"
	"time"

	"golang.org/x/sys/unix"
)

// kernelTCPInfo reads the smoothed RTT and acknowledged bytes of a TCP socket.
func kernelTCPInfo(conn net.Conn) (time.Duration, uint64, bool) {
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok || tcpConn == nil {
		return 0, 0, false
	}
	raw, err := tcpConn.SyscallConn()
	if err != nil {
		return 0, 0, false
	}
	var rtt time.Duration
	var acked uint64
	var valid bool
	_ = raw.Control(func(fd uintptr) {
		info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
		if err == nil && info != nil && info.Rtt > 0 {
			rtt = time.Duration(info.Rtt) * time.Microsecond
			acked = info.Bytes_acked
			valid = true
		}
	})
	return rtt, acked, valid
}
