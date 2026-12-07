package termui

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"golang.org/x/term"
)

// Style provides adaptive ANSI styling that activates only on interactive TTY
// writers (and never inside Markdown files, buffers, or when NO_COLOR is set).
type Style struct {
	color bool
}

// ForWriter returns an adaptive Style for w.
func ForWriter(w io.Writer) Style {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return Style{color: false}
	}
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return Style{color: false}
	}
	return Style{color: term.IsTerminal(int(f.Fd()))}
}

func (s Style) wrap(code, text string) string {
	if !s.color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s Style) Bold(t string) string    { return s.wrap("1", t) }
func (s Style) Muted(t string) string   { return s.wrap("90", t) }
func (s Style) Accent(t string) string  { return s.wrap("1;36", t) }
func (s Style) Good(t string) string    { return s.wrap("32", t) }
func (s Style) Warn(t string) string    { return s.wrap("33", t) }
func (s Style) Bad(t string) string     { return s.wrap("31", t) }
func (s Style) Section(t string) string { return s.wrap("1;36", t) }

// ToneDot renders a semantic status dot ("good", "warn", "bad", "neutral")
// using Unicode symbols that remain clear even without ANSI colors.
func (s Style) ToneDot(tone string) string {
	switch tone {
	case "good":
		return s.Good("●")
	case "warn":
		return s.Warn("◐")
	case "bad":
		return s.Bad("○")
	default:
		return s.Muted("·")
	}
}

// ToneText colors text according to tone ("good", "warn", "bad", "muted").
func (s Style) ToneText(tone, text string) string {
	switch tone {
	case "good":
		return s.Good(text)
	case "warn":
		return s.Warn(text)
	case "bad":
		return s.Bad(text)
	case "muted":
		return s.Muted(text)
	default:
		return text
	}
}

// Bar renders a compact n-cell Unicode block bar (e.g. "████████░░").
func Bar(width int, ratio float64) string {
	if width <= 0 {
		width = 10
	}
	if math.IsNaN(ratio) || ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(math.Round(ratio * float64(width)))
	if filled == 0 && ratio > 0.02 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

// FormatLatencyNS scales raw nanoseconds into human-readable ns / µs / ms.
func FormatLatencyNS(ns float64) string {
	if ns <= 0 {
		return "-"
	}
	switch {
	case ns >= 1e6:
		ms := ns / 1e6
		if ms >= 100 {
			return fmt.Sprintf("%.0f ms", ms)
		}
		return fmt.Sprintf("%.2f ms", ms)
	case ns >= 1e3:
		us := ns / 1e3
		if us >= 100 {
			return fmt.Sprintf("%.1f µs", us)
		}
		return fmt.Sprintf("%.2f µs", us)
	default:
		return fmt.Sprintf("%.1f ns", ns)
	}
}

// FormatBandwidthMbps formats Mbps into Mbps or Gbps cleanly.
func FormatBandwidthMbps(mbps float64) string {
	if mbps <= 0 {
		return "-"
	}
	if mbps >= 1000 {
		return fmt.Sprintf("%.2f Gbps", mbps/1000)
	}
	if mbps >= 100 {
		return fmt.Sprintf("%.0f Mbps", mbps)
	}
	return fmt.Sprintf("%.1f Mbps", mbps)
}

// FormatThroughputHuman scales large MiB/s or MB/s values into GiB/s or GB/s
// while keeping ops/s and events/sec exact for downstream compatibility.
func FormatThroughputHuman(val float64, unit string) string {
	if val <= 0 {
		return "-"
	}
	u := strings.TrimSpace(unit)
	if u == "" {
		u = "ops/s"
	}
	switch u {
	case "MiB/s":
		if val >= 1024 {
			return fmt.Sprintf("%.2f GiB/s", val/1024)
		}
		if val >= 100 {
			return fmt.Sprintf("%.0f MiB/s", val)
		}
		return fmt.Sprintf("%.1f MiB/s", val)
	case "MB/s":
		if val >= 1000 {
			return fmt.Sprintf("%.2f GB/s", val/1000)
		}
		if val >= 100 {
			return fmt.Sprintf("%.0f MB/s", val)
		}
		return fmt.Sprintf("%.1f MB/s", val)
	case "IOPS":
		if val >= 10000 {
			return fmt.Sprintf("%.1fk IOPS", val/1000)
		}
		return fmt.Sprintf("%.0f IOPS", val)
	default:
		if val >= 100 {
			return fmt.Sprintf("%.0f %s", val, u)
		}
		return fmt.Sprintf("%.2f %s", val, u)
	}
}

// IsRawCommandDetail reports whether a workload Detail string is just a raw
// external command invocation (sysbench/fio/openssl/dd) rather than a human note.
func IsRawCommandDetail(detail string) bool {
	d := strings.ToLower(strings.TrimSpace(detail))
	for _, prefix := range []string{
		"sysbench ", "fio ", "openssl ", "dd ", "mbw ", "stream", "winsat ", "geekbench",
	} {
		if strings.HasPrefix(d, prefix) {
			return true
		}
	}
	return false
}

// TierAssessment holds a 0..1 visual bar ratio, human tier label, and tone.
type TierAssessment struct {
	Ratio float64
	Label string
	Tone  string // good | warn | bad | neutral
}

func logRatio(val, floor, ceiling float64) float64 {
	if val <= floor || ceiling <= floor || floor <= 0 {
		return 0.08
	}
	if val >= ceiling {
		return 1.0
	}
	r := math.Log(val/floor) / math.Log(ceiling/floor)
	if r < 0.1 {
		return 0.1
	}
	if r > 1 {
		return 1
	}
	return r
}

// AssessWorkload produces a human-friendly benchmark tier reference for common
// CPU, memory, crypto, and disk workloads.
func AssessWorkload(name string, val float64, unit string, zh bool) (TierAssessment, bool) {
	if val <= 0 {
		return TierAssessment{}, false
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	pick := func(zhLabel, enLabel string) string {
		if zh {
			return zhLabel
		}
		return enLabel
	}

	switch {
	case strings.Contains(lower, "single-core") && strings.Contains(lower, "sysbench"):
		r := logRatio(val, 400, 4200)
		switch {
		case val >= 3000:
			return TierAssessment{r, pick("旗舰单核", "Flagship 1T"), "good"}, true
		case val >= 1700:
			return TierAssessment{r, pick("主流偏上", "Strong 1T"), "good"}, true
		case val >= 950:
			return TierAssessment{r, pick("主流水准", "Mainstream"), "warn"}, true
		default:
			return TierAssessment{r, pick("入门偏弱", "Entry 1T"), "bad"}, true
		}

	case strings.Contains(lower, "multi-core") && strings.Contains(lower, "sysbench"):
		r := logRatio(val, 800, 24000)
		switch {
		case val >= 10000:
			return TierAssessment{r, pick("多核强劲", "High Multi-Core"), "good"}, true
		case val >= 3500:
			return TierAssessment{r, pick("主流多核", "Solid Multi-Core"), "good"}, true
		case val >= 1600:
			return TierAssessment{r, pick("基础双核", "Basic Multi-Core"), "warn"}, true
		default:
			return TierAssessment{r, pick("算力受限", "Limited CPU"), "bad"}, true
		}

	case strings.Contains(lower, "aes-256"):
		r := logRatio(val, 150, 4000)
		switch {
		case val >= 1500:
			return TierAssessment{r, pick("AES 硬件加速满血", "AES-NI Full Speed"), "good"}, true
		case val >= 500:
			return TierAssessment{r, pick("硬件加速正常", "AES Accelerated"), "good"}, true
		default:
			return TierAssessment{r, pick("加密吞吐偏低", "Slow AES"), "warn"}, true
		}

	case strings.Contains(lower, "sha256"):
		r := logRatio(val, 120, 2600)
		switch {
		case val >= 1000:
			return TierAssessment{r, pick("SHA 加速强劲", "SHA-NI Fast"), "good"}, true
		case val >= 380:
			return TierAssessment{r, pick("主流哈希速度", "Normal SHA256"), "good"}, true
		default:
			return TierAssessment{r, pick("基础速度", "Basic SHA256"), "warn"}, true
		}

	case strings.Contains(lower, "memory") && (strings.Contains(lower, "read") || strings.Contains(lower, "write")) && !strings.Contains(lower, "random"):
		r := logRatio(val, 3000, 45000)
		switch {
		case val >= 22000:
			return TierAssessment{r, pick("高速内存带宽", "Fast RAM BW"), "good"}, true
		case val >= 11000:
			return TierAssessment{r, pick("主流内存带宽", "Normal RAM BW"), "good"}, true
		default:
			return TierAssessment{r, pick("带宽偏低", "Lower RAM BW"), "warn"}, true
		}

	case strings.Contains(lower, "memory") && strings.Contains(lower, "random"):
		r := logRatio(val, 800000, 15000000)
		switch {
		case val >= 7500000:
			return TierAssessment{r, pick("访存延迟优秀", "Low RAM Latency"), "good"}, true
		case val >= 3000000:
			return TierAssessment{r, pick("主流访存延迟", "Normal Latency"), "good"}, true
		default:
			return TierAssessment{r, pick("访存延迟偏高", "Higher Latency"), "warn"}, true
		}

	case strings.Contains(lower, "4k") && strings.Contains(lower, "q32"):
		r := logRatio(val, 500, 120000)
		switch {
		case val >= 40000:
			return TierAssessment{r, pick("高性能 NVMe", "Fast NVMe"), "good"}, true
		case val >= 12000:
			return TierAssessment{r, pick("主流 NVMe", "Mainstream NVMe"), "good"}, true
		case val >= 3000:
			return TierAssessment{r, pick("普通 SSD / 限速盘", "SATA/Capped SSD"), "warn"}, true
		default:
			return TierAssessment{r, pick("IOPS 偏弱", "Low IOPS"), "bad"}, true
		}

	case strings.Contains(lower, "4k"):
		r := logRatio(val, 300, 25000)
		switch {
		case val >= 8000:
			return TierAssessment{r, pick("低延迟 NVMe", "Low-Lat NVMe"), "good"}, true
		case val >= 2500:
			return TierAssessment{r, pick("主流 SSD 水准", "Normal SSD"), "good"}, true
		default:
			return TierAssessment{r, pick("单队列偏慢", "Slow Q1 I/O"), "warn"}, true
		}

	case strings.Contains(lower, "1m") || strings.Contains(lower, "sequential"):
		r := logRatio(val, 60, 3500)
		switch {
		case val >= 1200:
			return TierAssessment{r, pick("高速 NVMe 吞吐", "Fast NVMe Seq"), "good"}, true
		case val >= 400:
			return TierAssessment{r, pick("主流 SSD 吞吐", "Normal SSD Seq"), "good"}, true
		default:
			return TierAssessment{r, pick("顺序吞吐受限", "Limited Seq I/O"), "warn"}, true
		}
	}
	return TierAssessment{}, false
}
