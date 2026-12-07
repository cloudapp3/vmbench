package netio

import (
	"encoding/binary"
	"net"
	"testing"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

func TestTraceICMPMatchesOnlyCurrentProbe(t *testing.T) {
	const id, seq = 123, 4
	for _, family := range []string{"v4", "v6"} {
		t.Run(family, func(t *testing.T) {
			var dst net.IP
			var echo []byte
			var exceeded, reply icmp.Type
			var packet []byte
			if family == "v4" {
				dst = net.ParseIP("192.0.2.4")
				packet = make([]byte, 28)
				packet[0], packet[9] = 0x45, 1
				copy(packet[16:20], dst.To4())
				echo = packet[20:]
				echo[0] = byte(ipv4.ICMPTypeEcho)
				exceeded, reply = ipv4.ICMPTypeTimeExceeded, ipv4.ICMPTypeEchoReply
			} else {
				dst = net.ParseIP("2001:db8::4")
				packet = make([]byte, 48)
				packet[0], packet[6] = 0x60, 58
				copy(packet[24:40], dst.To16())
				echo = packet[40:]
				echo[0] = byte(ipv6.ICMPTypeEchoRequest)
				exceeded, reply = ipv6.ICMPTypeTimeExceeded, ipv6.ICMPTypeEchoReply
			}
			binary.BigEndian.PutUint16(echo[4:6], id)
			binary.BigEndian.PutUint16(echo[6:8], seq)
			hop := &icmp.Message{Type: exceeded, Body: &icmp.TimeExceeded{Data: packet}}
			if !matchesTraceICMP(hop, dst, "router", id, seq) {
				t.Fatal("lost the current probe's time-exceeded reply")
			}
			if matchesTraceICMP(hop, dst, "router", id+1, seq) ||
				matchesTraceICMP(hop, dst, "router", id, seq-1) ||
				matchesTraceICMP(hop, net.ParseIP("192.0.2.5"), "router", id, seq) {
				t.Fatal("accepted unrelated time-exceeded reply")
			}
			terminal := &icmp.Message{Type: reply, Body: &icmp.Echo{ID: id, Seq: seq}}
			if !matchesTraceICMP(terminal, dst, dst.String(), id, seq) ||
				matchesTraceICMP(terminal, dst, "router", id, seq) ||
				matchesTraceICMP(terminal, dst, dst.String(), id, seq+1) {
				t.Fatal("matched echo reply to the wrong probe")
			}
		})
	}
}
