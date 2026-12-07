//go:build !linux

package netio

import (
	"net"
	"time"
)

func kernelTCPInfo(_ net.Conn) (time.Duration, uint64, bool) {
	return 0, 0, false
}
