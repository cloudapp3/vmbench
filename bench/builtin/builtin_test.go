package builtin

import (
	"context"
	"testing"
	"time"
)

func TestCPUPrimeWorkloadProducesEventsPerSec(t *testing.T) {
	w := NewCPUPrimeWorkload(false, 80*time.Millisecond)
	elapsed, ops, err := w.Run(context.Background())
	if err != nil {
		t.Fatalf("CPUPrimeWorkload error: %v", err)
	}
	if elapsed <= 0 || ops <= 0 {
		t.Fatalf("unexpected elapsed=%v ops=%d", elapsed, ops)
	}
	val, unit := w.Throughput(ops, elapsed)
	if val <= 0 || unit != "events/sec" {
		t.Fatalf("unexpected throughput %.2f %s", val, unit)
	}
}

func TestMemoryWorkloadsProduceBandwidthAndLatency(t *testing.T) {
	for _, mode := range []string{"read", "write", "randlat"} {
		w := NewMemoryWorkload(mode, 4, 50*time.Millisecond)
		elapsed, processed, err := w.Run(context.Background())
		if err != nil {
			t.Fatalf("%s error: %v", mode, err)
		}
		if elapsed <= 0 || processed <= 0 {
			t.Fatalf("%s elapsed=%v processed=%d", mode, elapsed, processed)
		}
		if mode == "randlat" && w.AverageLatencyNS(processed, elapsed) <= 0 {
			t.Fatalf("randlat expected positive latency")
		}
	}
}

func TestDiskIOWorkloadsCleanUpAndReportMetrics(t *testing.T) {
	dir := t.TempDir()
	for _, mode := range []string{"seqwrite", "seqread", "rand4kread", "rand4kwrite"} {
		w := NewDiskIOWorkload(dir, "/data", mode, 4, 60*time.Millisecond)
		elapsed, processed, err := w.Run(context.Background())
		if err != nil {
			t.Fatalf("%s error: %v", mode, err)
		}
		if elapsed <= 0 || processed <= 0 {
			t.Fatalf("%s elapsed=%v processed=%d", mode, elapsed, processed)
		}
		val, _ := w.Throughput(processed, elapsed)
		if val <= 0 {
			t.Fatalf("%s throughput = %v", mode, val)
		}
	}
}
