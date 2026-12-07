package netio

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDefaultNodesCoverAllSixGlobalHubs(t *testing.T) {
	nodes := DefaultNodes()
	if len(nodes) < 12 {
		t.Fatalf("len(DefaultNodes()) = %d, want >= 12 multi-mirror overseas nodes", len(nodes))
	}
	covered := map[string]int{}
	for _, n := range nodes {
		if hub, ok := MatchGlobalHub(n); ok {
			covered[hub]++
		}
	}
	for _, spec := range GlobalHubs() {
		if covered[spec.ID] < 2 {
			t.Fatalf("global hub %q has %d mirrors in embedded catalog, want >= 2", spec.ID, covered[spec.ID])
		}
	}
}

func TestProbeGlobalNodeMeasuresLatencyAndBoundedThroughput(t *testing.T) {
	payload := bytes.Repeat([]byte("X"), 512*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	node := SpeedNode{
		ID:           "download-test-hk",
		Name:         "Hong Kong Test",
		Region:       "HK",
		City:         "Hong Kong",
		TestURL:      srv.URL + "/test.bin",
		TrafficBytes: 256 * 1024,
	}
	dialer := &net.Dialer{Timeout: time.Second}
	res, err := probeGlobalNodeWithClient(context.Background(), node, srv.Client(), dialer.DialContext, 2*time.Second)
	if err != nil {
		t.Fatalf("probeGlobalNodeWithClient error: %v", err)
	}
	if res.Bytes != 256*1024 {
		t.Fatalf("res.Bytes = %d, want %d (TrafficBytes cap)", res.Bytes, 256*1024)
	}
	if res.LatencyMs <= 0 {
		t.Fatalf("res.LatencyMs = %f, want > 0", res.LatencyMs)
	}
	if res.ThroughputMiBPerSec() <= 0 {
		t.Fatalf("ThroughputMiBPerSec() = %f, want > 0", res.ThroughputMiBPerSec())
	}
}

func TestProbeGlobalNodeRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(bytes.Repeat([]byte("X"), 128*1024))
	}))
	defer srv.Close()

	node := SpeedNode{Name: "Error page", TestURL: srv.URL, TrafficBytes: 128 * 1024}
	if _, err := probeGlobalNodeWithClient(context.Background(), node, srv.Client(), nil, time.Second); err == nil {
		t.Fatal("error page was accepted as a successful download")
	}
}
