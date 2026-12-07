package netio

import (
	"context"
	"net"
	"runtime"
	"strconv"
	"testing"
)

func TestEvaluateIPOriginClassifiesNativeBroadcastAndAnycast(t *testing.T) {
	native := EvaluateIPOrigin("JP", "JP", "APNIC", 2516, "KDDI", false)
	if native.Kind != IPOriginNative || native.Confidence != "confirmed" {
		t.Fatalf("expected native confirmed, got %+v", native)
	}

	broadcast := EvaluateIPOrigin("HK", "US", "ARIN", 25820, "IT7 Networks", false)
	if broadcast.Kind != IPOriginBroadcast || broadcast.Confidence != "confirmed" {
		t.Fatalf("expected broadcast confirmed, got %+v", broadcast)
	}

	anycast := EvaluateIPOrigin("SG", "US", "ARIN", 13335, "Cloudflare", false)
	if anycast.Kind != IPOriginAnycast || !anycast.Anycast {
		t.Fatalf("expected anycast, got %+v", anycast)
	}

	euUmbrella := EvaluateIPOrigin("DE", "EU", "RIPE NCC", 24940, "Hetzner", false)
	if euUmbrella.Kind != IPOriginUnknown {
		t.Fatalf("EU regional code should stay inconclusive rather than false broadcast: %+v", euUmbrella)
	}
}

func TestInprocTCPTraceReachesLocalListenerOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux in-process TCP error-queue probe test")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)

	hops, reached, err := inprocTCPTrace(context.Background(), "127.0.0.1", port, 4)
	if err != nil {
		t.Fatalf("inprocTCPTrace error: %v", err)
	}
	if !reached || len(hops) == 0 || hops[0].IP != "127.0.0.1" {
		t.Fatalf("expected reached loopback hop, got reached=%t hops=%+v", reached, hops)
	}
}
