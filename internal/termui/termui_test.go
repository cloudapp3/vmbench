package termui

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormatLatencyNSScalesCleanly(t *testing.T) {
	if got := FormatLatencyNS(72.4); got != "72.4 ns" {
		t.Fatalf("FormatLatencyNS(72.4) = %q", got)
	}
	if got := FormatLatencyNS(118764.8); got != "118.8 µs" {
		t.Fatalf("FormatLatencyNS(118764.8) = %q", got)
	}
	if got := FormatLatencyNS(1420000); got != "1.42 ms" {
		t.Fatalf("FormatLatencyNS(1420000) = %q", got)
	}
}

func TestStyleForBufferEmitsZeroANSIEscapes(t *testing.T) {
	var buf bytes.Buffer
	st := ForWriter(&buf)
	rendered := st.Good("ok") + " " + st.ToneDot("warn")
	if strings.Contains(rendered, "\x1b[") {
		t.Fatalf("buffer style must not emit ANSI escapes: %q", rendered)
	}
}

func TestAssessWorkloadClassifiesSysbenchAndFio(t *testing.T) {
	tier, ok := AssessWorkload("CPU Single-Core (sysbench)", 2410, "events/sec", true)
	if !ok || tier.Tone != "good" || tier.Label != "主流偏上" {
		t.Fatalf("unexpected tier for 2410 sysbench 1T: %+v (ok=%v)", tier, ok)
	}
	bar := Bar(10, tier.Ratio)
	if len([]rune(bar)) != 10 {
		t.Fatalf("Bar rune len = %d, want 10 (%q)", len([]rune(bar)), bar)
	}
}
