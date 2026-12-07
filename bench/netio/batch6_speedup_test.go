package netio

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestPreflightGlobalHubMirrorsRanksHealthyLowLatencyFirst(t *testing.T) {
	byHub := map[string][]SpeedNode{
		"hk": {
			{ID: "hk-dead", Name: "HK Dead", TestURL: "https://dead.hk.example:443/100MB.bin"},
			{ID: "hk-slow", Name: "HK Slow", TestURL: "https://slow.hk.example:443/100MB.bin"},
			{ID: "hk-fast", Name: "HK Fast", TestURL: "https://fast.hk.example:443/100MB.bin"},
		},
	}

	dial := func(_ context.Context, _, addr string) (net.Conn, error) {
		switch addr {
		case "dead.hk.example:443":
			return nil, context.DeadlineExceeded
		case "slow.hk.example:443":
			time.Sleep(35 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		case "fast.hk.example:443":
			time.Sleep(2 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		default:
			return nil, context.DeadlineExceeded
		}
	}

	ranked := preflightGlobalHubMirrorsWithDial(context.Background(), byHub, dial)
	hk := ranked["hk"]
	if len(hk) != 3 {
		t.Fatalf("len(hk) = %d, want 3", len(hk))
	}
	if hk[0].Node.ID != "hk-fast" || !hk[0].Reachable {
		t.Fatalf("hk[0] = %+v, want hk-fast reachable first", hk[0])
	}
	if hk[1].Node.ID != "hk-slow" || !hk[1].Reachable {
		t.Fatalf("hk[1] = %+v, want hk-slow second", hk[1])
	}
	if hk[2].Node.ID != "hk-dead" || hk[2].Reachable {
		t.Fatalf("hk[2] = %+v, want hk-dead placed last", hk[2])
	}
}

func TestRatesSteadyDetectsThroughputPlateau(t *testing.T) {
	if !ratesSteady(100, 103, 99, 0.07) {
		t.Fatal("expected 99..103 MB/s to be recognized as steady within 7%")
	}
	if ratesSteady(60, 95, 120, 0.07) {
		t.Fatal("expected 60..120 MB/s ramp-up not to trigger early plateau stop")
	}
}
