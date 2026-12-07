package netx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestResolverPreservesHealthySystemDNS(t *testing.T) {
	dohCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dohCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := &Resolver{
		Mode: "auto",
		SystemLookup: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		},
		Endpoints:    []DoHEndpoint{{Name: "mock", URL: srv.URL}},
		CustomClient: srv.Client(),
	}
	addrs, err := r.LookupIPAddr(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("LookupIPAddr error: %v", err)
	}
	if len(addrs) != 1 || addrs[0].IP.String() != "93.184.216.34" {
		t.Fatalf("unexpected addrs: %+v", addrs)
	}
	if dohCalled {
		t.Fatal("DoH should not be queried when system DNS succeeds")
	}
}

func TestResolverDoesNotFallbackOnNXDOMAIN(t *testing.T) {
	dohCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dohCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := &Resolver{
		Mode: "auto",
		SystemLookup: func(_ context.Context, host string) ([]net.IPAddr, error) {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
		Endpoints:    []DoHEndpoint{{Name: "mock", URL: srv.URL}},
		CustomClient: srv.Client(),
	}
	if _, err := r.LookupIPAddr(context.Background(), "nonexistent.invalid"); err == nil {
		t.Fatal("expected NXDOMAIN error")
	}
	if dohCalled {
		t.Fatal("NXDOMAIN must not trigger DoH fallback")
	}
}

func TestResolverFallsBackToDoHWhenSystemResolverUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/dns-json")
		switch r.URL.Query().Get("type") {
		case "A":
			_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"type":1,"data":"203.0.113.42"}]}`))
		case "AAAA":
			_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"type":28,"data":"2001:db8::42"}]}`))
		}
	}))
	defer srv.Close()

	r := &Resolver{
		Mode: "auto",
		SystemLookup: func(context.Context, string) ([]net.IPAddr, error) {
			return nil, errors.New("read udp 127.0.0.53:53: connection refused")
		},
		Endpoints:    []DoHEndpoint{{Name: "mock", URL: srv.URL}},
		CustomClient: srv.Client(),
		DoHTimeout:   2 * time.Second,
	}
	addrs, err := r.LookupIPAddr(context.Background(), "api.github.com")
	if err != nil {
		t.Fatalf("DoH fallback failed: %v", err)
	}
	if len(addrs) != 2 {
		t.Fatalf("expected IPv4+IPv6 answers, got %+v", addrs)
	}
}

func TestResolverSystemModeDisablesFallback(t *testing.T) {
	t.Setenv(EnvDNSMode, "system")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"type":1,"data":"203.0.113.42"}]}`))
	}))
	defer srv.Close()

	r := &Resolver{
		SystemLookup: func(context.Context, string) ([]net.IPAddr, error) {
			return nil, errors.New("resolver unreachable")
		},
		Endpoints:    []DoHEndpoint{{Name: "mock", URL: srv.URL}},
		CustomClient: srv.Client(),
	}
	if _, err := r.LookupIPAddr(context.Background(), "api.github.com"); err == nil {
		t.Fatal("expected failure when VMBENCH_DNS_MODE=system")
	}
}
