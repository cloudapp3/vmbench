// Package netx provides an in-process DNS-over-HTTPS (DoH) fallback resolver
// and HTTP transport so vmbench probes and binary/catalog fetchers survive
// broken, unreachable, or unconfigured local /etc/resolv.conf resolvers on
// fresh minimal VPS and IPv6-only hosts without modifying system files.
package netx

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EnvDNSMode controls resolver fallback behavior:
//   - "auto" (default): use system DNS first; fall back to built-in DoH only
//     when local DNS fails with a transport/unconfigured error (never on NXDOMAIN).
//   - "system": strictly use system DNS without DoH fallback.
//   - "doh": query built-in DoH endpoints directly.
const EnvDNSMode = "VMBENCH_DNS_MODE"

// DoHEndpoint describes a direct-IP DoH JSON resolver endpoint so bootstrapping
// requires zero prior DNS resolution.
type DoHEndpoint struct {
	Name       string
	URL        string
	ServerName string
	DialAddr   string
}

// DefaultDoHEndpoints covers both global (Cloudflare IPv4/IPv6) and Mainland
// China reachable (AliDNS IPv4/IPv6) DoH JSON endpoints via literal IPs.
var DefaultDoHEndpoints = []DoHEndpoint{
	{
		Name:       "cloudflare-v4",
		URL:        "https://cloudflare-dns.com/dns-query",
		ServerName: "cloudflare-dns.com",
		DialAddr:   "1.1.1.1:443",
	},
	{
		Name:       "alidns-v4",
		URL:        "https://dns.alidns.com/resolve",
		ServerName: "dns.alidns.com",
		DialAddr:   "223.5.5.5:443",
	},
	{
		Name:       "cloudflare-v6",
		URL:        "https://cloudflare-dns.com/dns-query",
		ServerName: "cloudflare-dns.com",
		DialAddr:   "[2606:4700:4700::1111]:443",
	},
	{
		Name:       "alidns-v6",
		URL:        "https://dns.alidns.com/resolve",
		ServerName: "dns.alidns.com",
		DialAddr:   "[2400:3200::1]:443",
	},
}

// Resolver resolves hostnames with optional in-process DoH fallback.
type Resolver struct {
	Mode         string
	SystemLookup func(ctx context.Context, host string) ([]net.IPAddr, error)
	Endpoints    []DoHEndpoint
	DoHTimeout   time.Duration
	// CustomClient overrides the per-endpoint literal-IP TLS client in unit tests.
	CustomClient *http.Client
}

var (
	defaultResolverOnce sync.Once
	sharedResolver      *Resolver
)

// DefaultResolver returns the process-wide auto-fallback resolver.
func DefaultResolver() *Resolver {
	defaultResolverOnce.Do(func() {
		sharedResolver = &Resolver{
			SystemLookup: net.DefaultResolver.LookupIPAddr,
			Endpoints:    DefaultDoHEndpoints,
			DoHTimeout:   4 * time.Second,
		}
	})
	return sharedResolver
}

func (r *Resolver) effectiveMode() string {
	mode := strings.ToLower(strings.TrimSpace(r.Mode))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(os.Getenv(EnvDNSMode)))
	}
	switch mode {
	case "system", "doh", "auto":
		return mode
	default:
		return "auto"
	}
}

// LookupIPAddr resolves host to IPv4/IPv6 addresses. Literal IP inputs return
// immediately without network traffic.
func (r *Resolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		return []net.IPAddr{{IP: ip}}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	mode := r.effectiveMode()
	sysLookup := r.SystemLookup
	if sysLookup == nil {
		sysLookup = net.DefaultResolver.LookupIPAddr
	}

	if mode == "doh" {
		return r.lookupDoH(ctx, host)
	}

	sysCtx := ctx
	var cancel context.CancelFunc
	if mode == "auto" {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 3*time.Second {
			sysCtx, cancel = context.WithTimeout(ctx, 2500*time.Millisecond)
		}
	}
	addrs, sysErr := sysLookup(sysCtx, host)
	if cancel != nil {
		cancel()
	}
	if sysErr == nil && len(addrs) > 0 {
		return addrs, nil
	}
	if mode == "system" || !shouldFallbackToDoH(sysErr) || ctx.Err() != nil {
		if sysErr != nil {
			return nil, sysErr
		}
		return nil, &net.DNSError{Err: "no addresses found", Name: host, IsNotFound: true}
	}

	dohAddrs, dohErr := r.lookupDoH(ctx, host)
	if dohErr == nil && len(dohAddrs) > 0 {
		return dohAddrs, nil
	}
	if sysErr != nil {
		return nil, sysErr
	}
	return nil, dohErr
}

// shouldFallbackToDoH returns false for authoritative NXDOMAIN responses so
// non-existent domains fail cleanly without wasting DoH queries.
func shouldFallbackToDoH(err error) bool {
	if err == nil {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsNotFound {
			return false
		}
	}
	return true
}

func (r *Resolver) lookupDoH(ctx context.Context, host string) ([]net.IPAddr, error) {
	endpoints := r.Endpoints
	if len(endpoints) == 0 {
		endpoints = DefaultDoHEndpoints
	}
	timeout := r.DoHTimeout
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	dohCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type endpointRes struct {
		addrs []net.IPAddr
		err   error
	}
	resCh := make(chan endpointRes, len(endpoints))
	for _, ep := range endpoints {
		go func(ep DoHEndpoint) {
			v4, err4 := r.queryDoHRecord(dohCtx, ep, host, "A")
			v6, err6 := r.queryDoHRecord(dohCtx, ep, host, "AAAA")
			combined := make([]net.IPAddr, 0, len(v4)+len(v6))
			combined = append(combined, v4...)
			combined = append(combined, v6...)
			if len(combined) > 0 {
				resCh <- endpointRes{addrs: combined}
				return
			}
			if err4 != nil {
				resCh <- endpointRes{err: err4}
				return
			}
			resCh <- endpointRes{err: err6}
		}(ep)
	}

	var lastErr error
	for range endpoints {
		select {
		case res := <-resCh:
			if len(res.addrs) > 0 {
				return deduplicateIPAddrs(res.addrs), nil
			}
			if res.err != nil {
				lastErr = res.err
			}
		case <-dohCtx.Done():
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, dohCtx.Err()
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("doh lookup %s returned no records", host)
}

type dohJSONResponse struct {
	Status int `json:"Status"`
	Answer []struct {
		Type int    `json:"type"`
		Data string `json:"data"`
	} `json:"Answer"`
}

func (r *Resolver) queryDoHRecord(ctx context.Context, ep DoHEndpoint, host, qtype string) ([]net.IPAddr, error) {
	u, err := url.Parse(ep.URL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("name", host)
	q.Set("type", qtype)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")

	client := r.CustomClient
	if client == nil {
		dialer := &net.Dialer{Timeout: 2500 * time.Millisecond}
		transport := &http.Transport{
			DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(dctx, network, ep.DialAddr)
			},
			TLSClientConfig: &tls.Config{
				ServerName: ep.ServerName,
				MinVersion: tls.VersionTLS12,
			},
			ResponseHeaderTimeout: 3 * time.Second,
			DisableKeepAlives:     true,
		}
		client = &http.Client{Transport: transport, Timeout: 3500 * time.Millisecond}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("doh %s HTTP %d", ep.Name, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var parsed dohJSONResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	var out []net.IPAddr
	for _, ans := range parsed.Answer {
		if ans.Type != 1 && ans.Type != 28 {
			continue
		}
		if ip := net.ParseIP(strings.TrimSpace(ans.Data)); ip != nil {
			out = append(out, net.IPAddr{IP: ip})
		}
	}
	return out, nil
}

func deduplicateIPAddrs(in []net.IPAddr) []net.IPAddr {
	seen := make(map[string]struct{}, len(in))
	out := make([]net.IPAddr, 0, len(in))
	for _, item := range in {
		if item.IP == nil {
			continue
		}
		key := item.IP.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

// DialContext connects to addr using Resolver r (or DefaultResolver when nil)
// so HTTP and TCP probes automatically benefit from DoH fallback.
func DialContext(ctx context.Context, r *Resolver, network, addr string) (net.Conn, error) {
	if r == nil {
		r = DefaultResolver()
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil && portStr != "" {
		// Named service port: fall back to net.Dialer directly.
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	_ = port
	if ip := net.ParseIP(host); ip != nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		return dialer.DialContext(ctx, network, addr)
	}
	addrs, err := r.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	var lastErr error
	for _, ia := range addrs {
		if network == "tcp4" && ia.IP.To4() == nil {
			continue
		}
		if network == "tcp6" && ia.IP.To4() != nil {
			continue
		}
		target := net.JoinHostPort(ia.IP.String(), portStr)
		conn, dialErr := dialer.DialContext(ctx, network, target)
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no matching IP family for %s (%s)", host, network)
}

// NewHTTPClient builds an *http.Client wired with DefaultResolver's DoH
// auto-fallback dialer and sensible TLS/proxy defaults.
func NewHTTPClient(timeout time.Duration) *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return DialContext(ctx, DefaultResolver(), network, addr)
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}
