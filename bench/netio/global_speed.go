package netio

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

const (
	GlobalHubDownloadWindow  = 3500 * time.Millisecond
	GlobalHubTrafficBytes    = 32 * 1024 * 1024
	globalHandshakeTimeout   = 1200 * time.Millisecond
	globalMinPartialBytes    = 64 * 1024
	globalLatencySamples     = 3
	globalPlateauWarmup      = 1400 * time.Millisecond
	globalPlateauTick        = 350 * time.Millisecond
	globalPlateauMinBytes    = 1024 * 1024
	globalPlateauMaxVariance = 0.07
)

// GlobalHubSpec defines one canonical overseas interconnect hub.
type GlobalHubSpec struct {
	ID      string
	Region  string
	LabelEN string
	LabelZH string
}

var canonicalGlobalHubs = []GlobalHubSpec{
	{ID: "hk", Region: "HK", LabelEN: "Hong Kong", LabelZH: "中国香港"},
	{ID: "jp", Region: "JP", LabelEN: "Japan (Tokyo)", LabelZH: "日本东京"},
	{ID: "sg", Region: "SG", LabelEN: "Singapore", LabelZH: "新加坡"},
	{ID: "us-west", Region: "US-West", LabelEN: "US West (LAX/SFO)", LabelZH: "美国西岸"},
	{ID: "us-east", Region: "US-East", LabelEN: "US East (NYC/IAD)", LabelZH: "美国东岸"},
	{ID: "eu", Region: "EU", LabelEN: "Europe (FRA/LON)", LabelZH: "欧洲核心"},
}

// GlobalHubs returns the canonical 6 overseas interconnect regions.
func GlobalHubs() []GlobalHubSpec {
	return append([]GlobalHubSpec(nil), canonicalGlobalHubs...)
}

// GlobalProbeResult captures latency + bounded HTTP download bandwidth to one overseas hub.
type GlobalProbeResult struct {
	Node      SpeedNode     `json:"node"`
	Bytes     int64         `json:"bytes"`
	Elapsed   time.Duration `json:"elapsed"`
	LatencyMs float64       `json:"latency_ms"`
}

// ThroughputMiBPerSec computes sustained download throughput after HTTP headers arrive.
func (r GlobalProbeResult) ThroughputMiBPerSec() float64 {
	if r.Elapsed <= 0 || r.Bytes <= 0 {
		return 0
	}
	return float64(r.Bytes) / r.Elapsed.Seconds() / (1024 * 1024)
}

// GlobalMirrorCandidate pairs a speed mirror with its pre-flight TCP handshake result.
type GlobalMirrorCandidate struct {
	Node      SpeedNode
	Reachable bool
	LatencyMs float64
	Order     int
}

// PreflightGlobalHubMirrors probes TCP handshake RTT across all overseas
// mirrors concurrently, returning per-hub
// candidates sorted with reachable lowest-latency mirrors first.
func PreflightGlobalHubMirrors(ctx context.Context, byHub map[string][]SpeedNode) map[string][]GlobalMirrorCandidate {
	return preflightGlobalHubMirrorsWithDial(ctx, byHub, defaultGlobalTCPDial)
}

func preflightGlobalHubMirrorsWithDial(ctx context.Context, byHub map[string][]SpeedNode, dial pingDialFunc) map[string][]GlobalMirrorCandidate {
	type job struct {
		hubID string
		order int
		node  SpeedNode
	}
	var jobs []job
	for hubID, nodes := range byHub {
		for idx, node := range nodes {
			jobs = append(jobs, job{hubID: hubID, order: idx, node: node})
		}
	}
	results := make([]GlobalMirrorCandidate, len(jobs))
	var wg sync.WaitGroup
	for i, jb := range jobs {
		wg.Add(1)
		go func(idx int, j job) {
			defer wg.Done()
			lat := measureEndpointTCPLatencyMs(ctx, j.node.TestURL, dial)
			results[idx] = GlobalMirrorCandidate{
				Node:      j.node,
				Reachable: lat > 0,
				LatencyMs: lat,
				Order:     j.order,
			}
		}(i, jb)
	}
	wg.Wait()

	ranked := make(map[string][]GlobalMirrorCandidate, len(byHub))
	for i, jb := range jobs {
		ranked[jb.hubID] = append(ranked[jb.hubID], results[i])
	}
	for hubID := range ranked {
		list := ranked[hubID]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Reachable != list[j].Reachable {
				return list[i].Reachable
			}
			if list[i].Reachable && list[i].LatencyMs != list[j].LatencyMs {
				return list[i].LatencyMs < list[j].LatencyMs
			}
			return list[i].Order < list[j].Order
		})
		ranked[hubID] = list
	}
	return ranked
}

// MatchGlobalHub maps a catalog download node onto one of the 6 canonical overseas hubs.
func MatchGlobalHub(node SpeedNode) (string, bool) {
	reg := strings.ToLower(strings.TrimSpace(node.Region))
	city := strings.ToLower(strings.TrimSpace(node.City))
	switch reg {
	case "hk", "hong kong":
		return "hk", true
	case "jp", "japan":
		return "jp", true
	case "sg", "singapore":
		return "sg", true
	case "us-west", "na-west":
		return "us-west", true
	case "us-east", "na-east":
		return "us-east", true
	case "eu", "europe":
		return "eu", true
	case "asia":
		switch {
		case strings.Contains(city, "hong kong"):
			return "hk", true
		case strings.Contains(city, "tokyo") || strings.Contains(city, "osaka") || strings.Contains(city, "tsukuba"):
			return "jp", true
		case strings.Contains(city, "singapore"):
			return "sg", true
		}
	case "na", "north america":
		switch {
		case strings.Contains(city, "los angeles") || strings.Contains(city, "san francisco") || strings.Contains(city, "san jose") || strings.Contains(city, "seattle"):
			return "us-west", true
		case strings.Contains(city, "new york") || strings.Contains(city, "newark") || strings.Contains(city, "washington") || strings.Contains(city, "ashburn"):
			return "us-east", true
		}
	}
	return "", false
}

// ProbeGlobalNode measures TCP connect RTT and bounded HTTP download throughput.
func ProbeGlobalNode(ctx context.Context, node SpeedNode, window time.Duration) (*GlobalProbeResult, error) {
	return ProbeGlobalNodeWithPreLatency(ctx, node, window, 0)
}

// ProbeGlobalNodeWithPreLatency reuses TCP handshake latency from mirror preflight.
// The transfer still uses the hub's remaining time and traffic budgets.
func ProbeGlobalNodeWithPreLatency(ctx context.Context, node SpeedNode, window time.Duration, preLatencyMs float64) (*GlobalProbeResult, error) {
	return probeGlobalNodeWithClientAndPreLatency(ctx, node, netx.NewHTTPClient(15*time.Second), defaultGlobalTCPDial, window, preLatencyMs)
}

func defaultGlobalTCPDial(ctx context.Context, network, addr string) (net.Conn, error) {
	return netx.DialContext(ctx, netx.DefaultResolver(), network, addr)
}

func probeGlobalNodeWithClient(
	ctx context.Context,
	node SpeedNode,
	client *http.Client,
	dial pingDialFunc,
	window time.Duration,
) (*GlobalProbeResult, error) {
	return probeGlobalNodeWithClientAndPreLatency(ctx, node, client, dial, window, 0)
}

func probeGlobalNodeWithClientAndPreLatency(
	ctx context.Context,
	node SpeedNode,
	client *http.Client,
	dial pingDialFunc,
	window time.Duration,
	preLatencyMs float64,
) (*GlobalProbeResult, error) {
	if strings.TrimSpace(node.TestURL) == "" {
		return nil, fmt.Errorf("global download %s: empty URL", node.Name)
	}
	if window <= 0 || window > GlobalHubDownloadWindow {
		window = GlobalHubDownloadWindow
	}

	latencyMs := preLatencyMs
	if latencyMs <= 0 {
		latencyMs = measureEndpointTCPLatencyMs(ctx, node.TestURL, dial)
	}

	// Bound total HTTP transaction (connect + transfer window).
	reqCtx, cancel := context.WithTimeout(ctx, window+4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, node.TestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("global download %s: %w", node.Name, err)
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", ua)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("global download %s: %w", node.Name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("global download %s: HTTP %d", node.Name, resp.StatusCode)
	}
	bodyType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if bodyType == "text/html" || bodyType == "application/xhtml+xml" {
		return nil, fmt.Errorf("global download %s: endpoint returned an HTML page", node.Name)
	}

	budget := node.TrafficBytes
	if budget <= 0 || budget > GlobalHubTrafficBytes {
		budget = GlobalHubTrafficBytes
	}

	var stoppedByWindow atomic.Bool
	timer := time.AfterFunc(window, func() {
		stoppedByWindow.Store(true)
		cancel()
	})
	defer timer.Stop()

	transferStart := time.Now()
	n, copyErr := copyDiscardWithPlateauStop(io.LimitReader(resp.Body, budget), transferStart, func() {
		stoppedByWindow.Store(true)
		cancel()
	})
	transferElapsed := time.Since(transferStart)

	result := &GlobalProbeResult{Node: node, Bytes: n, Elapsed: transferElapsed, LatencyMs: latencyMs}
	minimum := min(budget, globalMinPartialBytes)
	if n >= budget || (ctx.Err() == nil && n >= minimum && (stoppedByWindow.Load() || (copyErr != nil && reqCtx.Err() != nil))) {
		return result, nil
	}
	if copyErr != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, fmt.Errorf("global download %s: %w", node.Name, copyErr)
	}
	if n < minimum {
		return result, fmt.Errorf("global download %s: endpoint returned %d bytes, need at least %d", node.Name, n, minimum)
	}
	return result, nil
}

// copyDiscardWithPlateauStop streams r to discard while monitoring sliding-window
// throughput; once past TCP slow-start (globalPlateauWarmup & >= 1 MiB) and 3
// consecutive 350ms samples stabilize within 7%, it triggers stopFn early.
func copyDiscardWithPlateauStop(r io.Reader, start time.Time, stopFn func()) (int64, error) {
	var total atomic.Int64
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(globalPlateauTick)
		defer ticker.Stop()
		var rates [3]float64
		count := 0
		prevBytes := int64(0)
		prevTime := start
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				cur := total.Load()
				dt := now.Sub(prevTime).Seconds()
				if dt <= 0 {
					continue
				}
				instRate := float64(cur-prevBytes) / dt
				prevBytes = cur
				prevTime = now
				if now.Sub(start) < globalPlateauWarmup || cur < globalPlateauMinBytes || instRate <= 0 {
					continue
				}
				rates[0], rates[1], rates[2] = rates[1], rates[2], instRate
				count++
				if count >= 3 && ratesSteady(rates[0], rates[1], rates[2], globalPlateauMaxVariance) {
					stopFn()
					return
				}
			}
		}
	}()

	buf := make([]byte, 32*1024)
	var copyErr error
	for {
		nr, er := r.Read(buf)
		if nr > 0 {
			total.Add(int64(nr))
		}
		if er != nil {
			if er != io.EOF {
				copyErr = er
			}
			break
		}
	}
	close(done)
	return total.Load(), copyErr
}

func ratesSteady(a, b, c, maxRelSpread float64) bool {
	minV := min(a, min(b, c))
	maxV := max(a, max(b, c))
	if minV <= 0 {
		return false
	}
	return (maxV-minV)/minV <= maxRelSpread
}

func measureEndpointTCPLatencyMs(ctx context.Context, rawURL string, dial pingDialFunc) float64 {
	if dial == nil {
		return 0
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return 0
	}
	port := parsed.Port()
	if port == "" {
		if strings.EqualFold(parsed.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(parsed.Hostname(), port)
	samples := make([]float64, 0, globalLatencySamples)
	for i := 0; i < globalLatencySamples; i++ {
		if ctx.Err() != nil {
			break
		}
		dCtx, cancel := context.WithTimeout(ctx, globalHandshakeTimeout)
		start := time.Now()
		conn, err := dial(dCtx, "tcp", addr)
		elapsed := time.Since(start)
		cancel()
		if err != nil {
			if i == 0 {
				break
			}
			continue
		}
		if tcpRTT, _, ok := kernelTCPInfo(conn); ok {
			elapsed = tcpRTT
		}
		_ = conn.Close()
		samples = append(samples, elapsed.Seconds()*1000)
	}
	if len(samples) == 0 {
		return 0
	}
	sort.Float64s(samples)
	return samples[len(samples)/2]
}
