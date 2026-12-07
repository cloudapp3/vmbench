package netio

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestEmbeddedProvinceCatalogCoversAll31Provinces(t *testing.T) {
	cat, err := EmbeddedProvinceCatalog()
	if err != nil {
		t.Fatalf("EmbeddedProvinceCatalog() error: %v", err)
	}
	if len(cat.Provinces) != 31 {
		t.Fatalf("len(cat.Provinces) = %d, want 31", len(cat.Provinces))
	}
	if cat.PayloadBytes != DefaultLargePacketPayloadBytes {
		t.Fatalf("PayloadBytes = %d, want %d", cat.PayloadBytes, DefaultLargePacketPayloadBytes)
	}
	for _, p := range cat.Provinces {
		if p.Code == "" || p.NameZH == "" || p.NameEN == "" {
			t.Fatalf("province entry missing metadata: %+v", p)
		}
		for _, carrier := range ProvinceCarrierOrder() {
			spec, ok := p.Carriers[carrier]
			if !ok {
				t.Fatalf("province %s missing carrier %s", p.Code, carrier)
			}
			if len(spec.IPsv4) == 0 {
				t.Fatalf("province %s carrier %s missing IPv4 targets", p.Code, carrier)
			}
			if len(spec.IPsv6) == 0 {
				t.Fatalf("province %s carrier %s missing IPv6 targets", p.Code, carrier)
			}
		}
	}
}

func TestProbeProvinceMatrixTCPLargeAndFallback(t *testing.T) {
	// Spin up a local TCP listener that reads the 1360-byte payload and replies with HTTP/1.1 200 OK.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if _, err := io.CopyN(io.Discard, c, DefaultLargePacketPayloadBytes); err != nil {
					return
				}
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
			}(conn)
		}
	}()

	cat := ProvinceCatalog{
		SchemaVersion: 1,
		Revision:      "test-rev",
		PayloadBytes:  1360,
		Provinces: []ProvinceEntry{
			{
				Code:   "BJ",
				NameZH: "北京",
				NameEN: "Beijing",
				Carriers: map[string]ProvinceCarrierSpec{
					// CT: open local listener -> tcp-large 1360B
					"ct": {TCPv4: []string{ln.Addr().String()}},
					// CU: connection refused -> tcp-rst
					"cu": {TCPv4: []string{"refused.example:80"}},
					// CM: gateway-only IP -> fast direct icmp-large 1360B without wasted TCP :80 timeout
					"cm": {IPsv4: []string{"198.51.100.10"}},
				},
			},
		},
	}

	realDialer := &net.Dialer{Timeout: time.Second}
	var gatewayTCPDialed atomic.Bool
	deps := provinceProbeDeps{
		samples:   2,
		workers:   3,
		dialLimit: 200 * time.Millisecond,
		readLimit: 500 * time.Millisecond,
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr == "198.51.100.10:80" {
				gatewayTCPDialed.Store(true)
			}
			if addr == ln.Addr().String() {
				return realDialer.DialContext(ctx, network, addr)
			}
			if addr == "refused.example:80" {
				return nil, syscall.ECONNREFUSED
			}
			return nil, context.DeadlineExceeded
		},
		icmpLarge: func(_ context.Context, ip, _ string, payloadBytes, samples int) icmpEchoEvidence {
			if ip == "198.51.100.10" && payloadBytes == 1360 {
				return icmpEchoEvidence{
					rtts: []time.Duration{42 * time.Millisecond, 44 * time.Millisecond},
					tool: "mock-ping",
				}
			}
			return icmpEchoEvidence{err: context.DeadlineExceeded}
		},
	}

	matrix := probeProvinceMatrixWithDeps(context.Background(), cat, "v4", deps)
	if matrix.TotalCells != 3 || matrix.OKCells != 3 {
		t.Fatalf("matrix cells = %d/%d ok, want 3/3 (%+v)", matrix.OKCells, matrix.TotalCells, matrix.Rows[0])
	}
	if gatewayTCPDialed.Load() {
		t.Fatal("gateway-only cell should probe ICMP directly without wasting a TCP :80 timeout first")
	}
	row := matrix.Rows[0]
	if row.CT == nil || row.CT.ProbeProtocol != "tcp-large" || row.CT.PayloadBytes != 1360 {
		t.Fatalf("CT cell = %+v, want tcp-large 1360B", row.CT)
	}
	if row.CU == nil || row.CU.ProbeProtocol != "tcp-rst" || row.CU.ConnectionState != PingConnectionStateRefused {
		t.Fatalf("CU cell = %+v, want tcp-rst refused", row.CU)
	}
	if row.CM == nil || row.CM.ProbeProtocol != "icmp-large" || row.CM.PayloadBytes != 1360 {
		t.Fatalf("CM cell = %+v, want icmp-large 1360B", row.CM)
	}
}

func TestProbeProvinceFallsBackToGatewayTCPAfterExplicitEndpointAndICMPFail(t *testing.T) {
	spec := ProvinceCarrierSpec{
		TCPv4: []string{"unresponsive.example:443"},
		IPsv4: []string{"198.51.100.10"},
	}
	result := probeOneProvinceCell(context.Background(), "ct", spec, "v4", DefaultLargePacketPayloadBytes, provinceProbeDeps{
		samples: 3,
		dial: func(_ context.Context, _, addr string) (net.Conn, error) {
			if addr == "198.51.100.10:80" {
				return nil, syscall.ECONNREFUSED
			}
			return nil, context.DeadlineExceeded
		},
		icmpLarge: func(context.Context, string, string, int, int) icmpEchoEvidence {
			return icmpEchoEvidence{err: context.DeadlineExceeded}
		},
	})
	if result.Status != "ok" || result.ProbeProtocol != "tcp-rst" || result.Received != 3 {
		t.Fatalf("gateway fallback = %+v, want three TCP refusals", result)
	}
}
