package netio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudapp3/vmbench/bench"
)

const (
	multiThreads        = 4
	cfDownloadWindow    = 4 * time.Second
	cfMinEarlyStopBytes = 256 * 1024
	cfPlateauWarmup     = 1400 * time.Millisecond
	cfPlateauMinBytes   = 2 * 1024 * 1024
)

var cfDownloadURL = "https://speed.cloudflare.com/__down?bytes=25000000"

// MultiDownloadProbeResult stores the aggregate Cloudflare concurrent download outcome.
type MultiDownloadProbeResult struct {
	Threads    int           `json:"threads"`
	TotalBytes int64         `json:"total_bytes,omitempty"`
	Elapsed    time.Duration `json:"elapsed,omitempty"`
}

func (r MultiDownloadProbeResult) ThroughputMiBPerSec() float64 {
	if r.Elapsed <= 0 {
		return 0
	}
	return float64(r.TotalBytes) / r.Elapsed.Seconds() / (1024 * 1024)
}

// ProbeMultiDownload measures aggregate download throughput using concurrent
// goroutines with a bounded 4s window and steady-rate plateau early-stop so
// low-bandwidth links never stall on fixed 200MB transfers.
func ProbeMultiDownload(ctx context.Context) (*MultiDownloadProbeResult, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	start := time.Now()
	var totalBytes atomic.Int64
	var stoppedByWindow atomic.Bool
	var errsMu sync.Mutex
	var errs []string

	timer := time.AfterFunc(cfDownloadWindow, func() {
		if totalBytes.Load() >= cfMinEarlyStopBytes {
			stoppedByWindow.Store(true)
			cancel()
		}
	})
	defer timer.Stop()

	monitorDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(globalPlateauTick)
		defer ticker.Stop()
		var rates [3]float64
		count := 0
		prevBytes := int64(0)
		prevTime := start
		for {
			select {
			case <-monitorDone:
				return
			case now := <-ticker.C:
				cur := totalBytes.Load()
				dt := now.Sub(prevTime).Seconds()
				if dt <= 0 {
					continue
				}
				instRate := float64(cur-prevBytes) / dt
				prevBytes = cur
				prevTime = now
				if cur >= cfMinEarlyStopBytes && now.Sub(start) >= cfDownloadWindow {
					stoppedByWindow.Store(true)
					cancel()
					return
				}
				if now.Sub(start) < cfPlateauWarmup || cur < cfPlateauMinBytes || instRate <= 0 {
					continue
				}
				rates[0], rates[1], rates[2] = rates[1], rates[2], instRate
				count++
				if count >= 3 && ratesSteady(rates[0], rates[1], rates[2], globalPlateauMaxVariance) {
					stoppedByWindow.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	var wg sync.WaitGroup
	for i := 0; i < multiThreads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfDownloadURL, nil)
			if err != nil {
				errsMu.Lock()
				errs = append(errs, err.Error())
				errsMu.Unlock()
				return
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				if stoppedByWindow.Load() && ctx.Err() == nil {
					return
				}
				errsMu.Lock()
				errs = append(errs, err.Error())
				errsMu.Unlock()
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				_, _ = io.Copy(io.Discard, resp.Body)
				errsMu.Lock()
				errs = append(errs, fmt.Sprintf("HTTP %d", resp.StatusCode))
				errsMu.Unlock()
				return
			}
			buf := make([]byte, 32*1024)
			for {
				nr, er := resp.Body.Read(buf)
				if nr > 0 {
					totalBytes.Add(int64(nr))
				}
				if er != nil {
					if er != io.EOF && !(stoppedByWindow.Load() && ctx.Err() == nil) {
						errsMu.Lock()
						errs = append(errs, er.Error())
						errsMu.Unlock()
					}
					break
				}
			}
		}()
	}
	wg.Wait()
	close(monitorDone)
	elapsed := time.Since(start)

	gotBytes := totalBytes.Load()
	if stoppedByWindow.Load() && ctx.Err() == nil && gotBytes >= cfMinEarlyStopBytes {
		return &MultiDownloadProbeResult{
			Threads:    multiThreads,
			TotalBytes: gotBytes,
			Elapsed:    elapsed,
		}, nil
	}
	if len(errs) > 0 && gotBytes == 0 {
		return nil, fmt.Errorf("multi-download: %s", strings.Join(errs, "; "))
	}
	if len(errs) == multiThreads {
		return nil, fmt.Errorf("multi-download: %s", strings.Join(errs, "; "))
	}
	// Preserve copy error reporting when any worker saw a premature unexpected EOF
	// without an intentional window/plateau stop.
	if len(errs) > 0 && !stoppedByWindow.Load() {
		return nil, fmt.Errorf("multi-download: %s", strings.Join(errs, "; "))
	}

	return &MultiDownloadProbeResult{
		Threads:    multiThreads,
		TotalBytes: gotBytes,
		Elapsed:    elapsed,
	}, nil
}

// multiDownloadWorkload measures aggregate download throughput using concurrent goroutines.
type multiDownloadWorkload struct {
	bps        float64
	totalBytes int64
	elapsed    time.Duration
	detail     string
}

// NewMultiDownloadWorkload creates a multi-thread HTTP download benchmark.
func NewMultiDownloadWorkload() bench.Workload {
	return &multiDownloadWorkload{}
}

func (w *multiDownloadWorkload) Name() string     { return "Net Multi-Download" }
func (w *multiDownloadWorkload) Category() string { return bench.CategoryNetwork }
func (w *multiDownloadWorkload) Description() string {
	return fmt.Sprintf("Cloudflare %d-thread HTTP download throughput", multiThreads)
}
func (w *multiDownloadWorkload) Validate() error    { return nil }
func (w *multiDownloadWorkload) SkipWarmup() bool   { return true }
func (w *multiDownloadWorkload) MaxIterations() int { return 1 }
func (w *multiDownloadWorkload) ProcessedKind() bench.ProcessedKind {
	return bench.ProcessedBytes
}

func (w *multiDownloadWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.bps / (1024 * 1024), "MiB/s"
}

func (w *multiDownloadWorkload) Detail() string { return w.detail }

func (w *multiDownloadWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	if w.detail != "" {
		return w.elapsed, w.totalBytes, nil
	}
	result, err := ProbeMultiDownload(ctx)
	if err != nil {
		return 0, 0, err
	}
	w.totalBytes = result.TotalBytes
	w.elapsed = result.Elapsed
	if w.elapsed > 0 {
		w.bps = float64(w.totalBytes) / w.elapsed.Seconds()
	}
	mbps := w.bps * 8 / 1e6
	w.detail = fmt.Sprintf("%d threads  %.1f MiB in %.2fs  (%.0f Mbps)", result.Threads, float64(w.totalBytes)/(1024*1024), w.elapsed.Seconds(), mbps)
	return w.elapsed, w.totalBytes, nil
}
