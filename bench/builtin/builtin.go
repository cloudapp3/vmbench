// Package builtin implements pure-Go fallback hardware workloads (CPU prime,
// sequential/random memory bandwidth & latency, and sequential/4K disk I/O)
// for platforms, architectures (386/arm/riscv64/freebsd/darwin), or offline
// environments where external static binaries (sysbench/fio) are unavailable.
// Every workload explicitly carries "(builtin-go)" in its name so compare and
// score engines never conflate pure-Go readings with sysbench or fio metrics.
package builtin

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudapp3/vmbench/bench"
)

// CPUPrimeWorkload measures prime-sieve trial division up to maxPrime=20000
// (matching sysbench's mathematical loop) in pure Go.
type CPUPrimeWorkload struct {
	Threads  int
	Duration time.Duration
	Multi    bool
	MountTag string

	eventsPerSec float64
	totalEvents  int64
}

func NewCPUPrimeWorkload(multi bool, duration time.Duration) *CPUPrimeWorkload {
	threads := 1
	if multi {
		threads = runtime.NumCPU()
		if threads < 1 {
			threads = 1
		}
	}
	if duration <= 0 {
		duration = 1500 * time.Millisecond
	}
	return &CPUPrimeWorkload{
		Threads:  threads,
		Duration: duration,
		Multi:    multi,
	}
}

func (w *CPUPrimeWorkload) Name() string {
	if w.Multi {
		return "CPU Multi-Core (builtin-go)"
	}
	return "CPU Single-Core (builtin-go)"
}

func (w *CPUPrimeWorkload) Category() string { return "CPU" }
func (w *CPUPrimeWorkload) Description() string {
	return fmt.Sprintf("pure-Go prime trial division (max_prime=20000, threads=%d)", w.Threads)
}
func (w *CPUPrimeWorkload) Validate() error  { return nil }
func (w *CPUPrimeWorkload) SkipWarmup() bool { return false }
func (w *CPUPrimeWorkload) Clone() bench.Workload {
	cp := *w
	return &cp
}
func (w *CPUPrimeWorkload) ProcessedKind() bench.ProcessedKind {
	return bench.ProcessedOperations
}
func (w *CPUPrimeWorkload) Throughput(_ int64, _ time.Duration) (float64, string) {
	return w.eventsPerSec, "events/sec"
}
func (w *CPUPrimeWorkload) Detail() string {
	return fmt.Sprintf("builtin-go cpu max_prime=20000 threads=%d", w.Threads)
}

func countPrimesUpTo(limit int) int {
	count := 0
	for c := 3; c <= limit; c += 2 {
		bound := int(math.Sqrt(float64(c)))
		prime := true
		for d := 3; d <= bound; d += 2 {
			if c%d == 0 {
				prime = false
				break
			}
		}
		if prime {
			count++
		}
	}
	return count
}

func (w *CPUPrimeWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	threads := w.Threads
	if threads < 1 {
		threads = 1
	}
	dur := w.Duration
	if dur <= 0 {
		dur = 1500 * time.Millisecond
	}
	deadline := time.Now().Add(dur)
	start := time.Now()

	var events atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < threads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(deadline) {
				if ctx.Err() != nil {
					return
				}
				if countPrimesUpTo(20000) > 0 {
					events.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return elapsed, 0, ctx.Err()
	}
	total := events.Load()
	if total == 0 {
		// Guarantee at least one pass on ultra-slow single-core guests.
		_ = countPrimesUpTo(20000)
		total = 1
		elapsed = time.Since(start)
	}
	w.totalEvents = total
	if elapsed > 0 {
		w.eventsPerSec = float64(total) / elapsed.Seconds()
	}
	return elapsed, total, nil
}

// MemoryBandwidthWorkload measures sequential 64-bit read/write throughput or
// cache-busting random 64B access latency in pure Go.
type MemoryBandwidthWorkload struct {
	Mode     string // "read", "write", or "randlat"
	SizeMiB  int
	Duration time.Duration

	mibPerSec float64
	opsPerSec float64
	avgNS     float64
	sink      uint64
}

func NewMemoryWorkload(mode string, sizeMiB int, duration time.Duration) *MemoryBandwidthWorkload {
	if sizeMiB <= 0 {
		sizeMiB = 64
	}
	if duration <= 0 {
		duration = 1200 * time.Millisecond
	}
	return &MemoryBandwidthWorkload{Mode: mode, SizeMiB: sizeMiB, Duration: duration}
}

func (w *MemoryBandwidthWorkload) Name() string {
	switch w.Mode {
	case "write":
		return "Memory Write Bandwidth (builtin-go)"
	case "randlat":
		return "Memory Random Read Latency (builtin-go)"
	default:
		return "Memory Read Bandwidth (builtin-go)"
	}
}

func (w *MemoryBandwidthWorkload) Category() string { return bench.CategoryMemory }
func (w *MemoryBandwidthWorkload) Description() string {
	return fmt.Sprintf("pure-Go memory %s (%d MiB working set)", w.Mode, w.SizeMiB)
}
func (w *MemoryBandwidthWorkload) Validate() error  { return nil }
func (w *MemoryBandwidthWorkload) SkipWarmup() bool { return false }
func (w *MemoryBandwidthWorkload) Clone() bench.Workload {
	cp := *w
	return &cp
}
func (w *MemoryBandwidthWorkload) ProcessedKind() bench.ProcessedKind {
	if w.Mode == "randlat" {
		return bench.ProcessedOperations
	}
	return bench.ProcessedBytes
}
func (w *MemoryBandwidthWorkload) Throughput(_ int64, _ time.Duration) (float64, string) {
	if w.Mode == "randlat" {
		return w.opsPerSec, "ops/s"
	}
	return w.mibPerSec, "MiB/s"
}
func (w *MemoryBandwidthWorkload) AverageLatencyNS(_ int64, _ time.Duration) float64 {
	return w.avgNS
}
func (w *MemoryBandwidthWorkload) Detail() string {
	return fmt.Sprintf("builtin-go memory mode=%s size=%dMiB", w.Mode, w.SizeMiB)
}

func (w *MemoryBandwidthWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	words := (w.SizeMiB * 1024 * 1024) / 8
	if words < 1024 {
		words = 1024
	}
	buf := make([]uint64, words)
	for i := range buf {
		buf[i] = uint64(i)*2654435761 + 1
	}

	deadline := time.Now().Add(w.Duration)
	if w.Mode == "randlat" {
		// Pointer-chasing ring with 8-word (64B cache-line) stride + Knuth permutation
		lines := words / 8
		ring := make([]uint32, lines)
		perm := make([]uint32, lines)
		for i := 0; i < lines; i++ {
			perm[i] = uint32(i)
		}
		var rng uint64 = 0x9e3779b97f4a7c15
		for i := lines - 1; i > 0; i-- {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			j := int(rng % uint64(i+1))
			perm[i], perm[j] = perm[j], perm[i]
		}
		for i := 0; i < lines-1; i++ {
			ring[perm[i]] = perm[i+1]
		}
		ring[perm[lines-1]] = perm[0]

		idx := uint32(0)
		var ops int64
		start := time.Now()
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				return time.Since(start), 0, ctx.Err()
			}
			for step := 0; step < 65536; step++ {
				idx = ring[idx]
			}
			ops += 65536
		}
		elapsed := time.Since(start)
		w.sink = uint64(idx)
		if ops > 0 && elapsed > 0 {
			w.avgNS = float64(elapsed.Nanoseconds()) / float64(ops)
			w.opsPerSec = float64(ops) / elapsed.Seconds()
		}
		return elapsed, ops, nil
	}

	var totalBytes int64
	var acc uint64
	bytesPerPass := int64(words * 8)
	start := time.Now()
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return time.Since(start), 0, ctx.Err()
		}
		if w.Mode == "write" {
			val := uint64(totalBytes) ^ 0xa5a5a5a55a5a5a5a
			for i := 0; i < len(buf); i += 8 {
				buf[i] = val
				buf[i+1] = val + 1
				buf[i+2] = val + 2
				buf[i+3] = val + 3
				buf[i+4] = val + 4
				buf[i+5] = val + 5
				buf[i+6] = val + 6
				buf[i+7] = val + 7
			}
			acc ^= buf[len(buf)-1]
		} else {
			var s0, s1, s2, s3 uint64
			for i := 0; i < len(buf); i += 4 {
				s0 += buf[i]
				s1 += buf[i+1]
				s2 += buf[i+2]
				s3 += buf[i+3]
			}
			acc ^= s0 + s1 + s2 + s3
		}
		totalBytes += bytesPerPass
	}
	elapsed := time.Since(start)
	w.sink = acc
	if elapsed > 0 {
		w.mibPerSec = (float64(totalBytes) / (1024 * 1024)) / elapsed.Seconds()
	}
	return elapsed, totalBytes, nil
}

// DiskIOWorkload performs pure-Go sequential 1M or random 4K read/write probes
// with explicit fsync durability on writes.
type DiskIOWorkload struct {
	Dir        string
	MountLabel string
	Mode       string // "seqwrite", "seqread", "rand4kread", "rand4kwrite"
	SizeMiB    int
	Duration   time.Duration

	mibPerSec float64
	iops      float64
	avgNS     float64
}

func NewDiskIOWorkload(dir, mountLabel, mode string, sizeMiB int, duration time.Duration) *DiskIOWorkload {
	if sizeMiB <= 0 {
		sizeMiB = 64
	}
	if duration <= 0 {
		duration = 1500 * time.Millisecond
	}
	return &DiskIOWorkload{
		Dir:        dir,
		MountLabel: mountLabel,
		Mode:       mode,
		SizeMiB:    sizeMiB,
		Duration:   duration,
	}
}

func (w *DiskIOWorkload) Name() string {
	var base string
	switch w.Mode {
	case "seqwrite":
		base = "Disk 1M Sequential Write (builtin-go)"
	case "rand4kread":
		base = "Disk 4K Random Read (builtin-go)"
	case "rand4kwrite":
		base = "Disk 4K Random Write (builtin-go)"
	default:
		base = "Disk 1M Sequential Read (builtin-go)"
	}
	if w.MountLabel != "" {
		return base + " [" + w.MountLabel + "]"
	}
	return base
}

func (w *DiskIOWorkload) Category() string { return "Disk" }
func (w *DiskIOWorkload) Description() string {
	return fmt.Sprintf("pure-Go disk %s (%d MiB file)", w.Mode, w.SizeMiB)
}
func (w *DiskIOWorkload) Validate() error  { return nil }
func (w *DiskIOWorkload) SkipWarmup() bool { return true }
func (w *DiskIOWorkload) Clone() bench.Workload {
	cp := *w
	return &cp
}
func (w *DiskIOWorkload) ProcessedKind() bench.ProcessedKind {
	if w.isRandom() {
		return bench.ProcessedOperations
	}
	return bench.ProcessedBytes
}
func (w *DiskIOWorkload) Throughput(_ int64, _ time.Duration) (float64, string) {
	if w.isRandom() {
		return w.iops, "IOPS"
	}
	return w.mibPerSec, "MiB/s"
}
func (w *DiskIOWorkload) AverageLatencyNS(_ int64, _ time.Duration) float64 {
	return w.avgNS
}
func (w *DiskIOWorkload) Detail() string {
	dir := w.Dir
	if dir == "" {
		dir = os.TempDir()
	}
	return fmt.Sprintf("builtin-go disk mode=%s dir=%s size=%dMiB", w.Mode, dir, w.SizeMiB)
}

func (w *DiskIOWorkload) isRandom() bool {
	return w.Mode == "rand4kread" || w.Mode == "rand4kwrite"
}

func (w *DiskIOWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	dir := w.Dir
	if dir == "" {
		dir = os.TempDir()
	}
	tmpPath := filepath.Join(dir, fmt.Sprintf(".vmbench-builtin-%d-%d.dat", os.Getpid(), time.Now().UnixNano()))
	defer os.Remove(tmpPath)

	fileBytes := int64(w.SizeMiB) * 1024 * 1024
	if fileBytes < 4*1024*1024 {
		fileBytes = 4 * 1024 * 1024
	}
	block1M := make([]byte, 1024*1024)
	for i := 0; i < len(block1M); i += 8 {
		binary.LittleEndian.PutUint64(block1M[i:], uint64(i)*0x517cc1b727220a95+1)
	}

	if w.Mode == "seqwrite" {
		f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		start := time.Now()
		var written int64
		for written < fileBytes {
			if ctx.Err() != nil {
				return time.Since(start), 0, ctx.Err()
			}
			n, wErr := f.Write(block1M)
			written += int64(n)
			if wErr != nil {
				return time.Since(start), 0, wErr
			}
		}
		if err := f.Sync(); err != nil {
			return time.Since(start), 0, err
		}
		elapsed := time.Since(start)
		if elapsed > 0 {
			w.mibPerSec = (float64(written) / (1024 * 1024)) / elapsed.Seconds()
		}
		return elapsed, written, nil
	}

	// Pre-populate backing file for seqread / rand4kread / rand4kwrite.
	prep, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, 0, err
	}
	for off := int64(0); off < fileBytes; off += int64(len(block1M)) {
		if ctx.Err() != nil {
			_ = prep.Close()
			return 0, 0, ctx.Err()
		}
		if _, err := prep.Write(block1M); err != nil {
			_ = prep.Close()
			return 0, 0, err
		}
	}
	_ = prep.Sync()

	if w.Mode == "seqread" {
		if _, err := prep.Seek(0, 0); err != nil {
			_ = prep.Close()
			return 0, 0, err
		}
		readBuf := make([]byte, 1024*1024)
		start := time.Now()
		var totalRead int64
		for totalRead < fileBytes {
			if ctx.Err() != nil {
				_ = prep.Close()
				return time.Since(start), 0, ctx.Err()
			}
			n, rErr := prep.Read(readBuf)
			totalRead += int64(n)
			if rErr != nil {
				break
			}
		}
		elapsed := time.Since(start)
		_ = prep.Close()
		if elapsed > 0 {
			w.mibPerSec = (float64(totalRead) / (1024 * 1024)) / elapsed.Seconds()
		}
		return elapsed, totalRead, nil
	}

	// Random 4K Read or Write
	const block4K = 4096
	numBlocks := fileBytes / block4K
	buf4K := block1M[:block4K]
	deadline := time.Now().Add(w.Duration)
	var rng uint64 = uint64(time.Now().UnixNano()) | 1
	var ops int64
	start := time.Now()
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			_ = prep.Close()
			return time.Since(start), 0, ctx.Err()
		}
		rng ^= rng << 13
		rng ^= rng >> 7
		rng ^= rng << 17
		off := int64(rng%uint64(numBlocks)) * block4K
		if w.Mode == "rand4kwrite" {
			if _, err := prep.WriteAt(buf4K, off); err != nil {
				_ = prep.Close()
				return time.Since(start), 0, err
			}
		} else {
			if _, err := prep.ReadAt(buf4K, off); err != nil {
				_ = prep.Close()
				return time.Since(start), 0, err
			}
		}
		ops++
	}
	if w.Mode == "rand4kwrite" {
		_ = prep.Sync()
	}
	elapsed := time.Since(start)
	_ = prep.Close()
	if ops > 0 && elapsed > 0 {
		w.iops = float64(ops) / elapsed.Seconds()
		w.avgNS = float64(elapsed.Nanoseconds()) / float64(ops)
	}
	return elapsed, ops, nil
}
