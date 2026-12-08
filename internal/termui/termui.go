package termui

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/cloudapp3/vmbench/i18n"
	"golang.org/x/term"
)

// Style provides adaptive ANSI styling that activates only on interactive TTY
// writers (and never inside Markdown files, buffers, or when NO_COLOR is set).
type Style struct {
	color bool
}

// IsTerminal reports whether w is an interactive terminal supporting ANSI redraws.
func IsTerminal(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

// ForWriter returns an adaptive Style for w.
func ForWriter(w io.Writer) Style {
	return Style{color: IsTerminal(w)}
}

// Enabled reports whether ANSI color output is active on this writer.
func (s Style) Enabled() bool { return s.color }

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

// ColorLatencyMs applies semantic latency color-grading on interactive TTYs:
// <80ms green, 80..159ms amber, >=160ms or packet loss >0.5% red.
func (s Style) ColorLatencyMs(ms, lossPct float64, text string) string {
	if !s.color || text == "" || text == "-" {
		return text
	}
	if lossPct > 0.5 || ms >= 160 {
		return s.Bad(text)
	}
	if ms >= 80 {
		return s.Warn(text)
	}
	return s.Good(text)
}

// SectionBar renders a unified accented section divider across all CLI reports:
// "\n▸ Section Title ─────────────────────────────────────── rightMeta\n"
func (s Style) SectionBar(title, rightMeta string, targetWidth int) string {
	if targetWidth < 44 {
		targetWidth = 76
	}
	if targetWidth > 88 {
		targetWidth = 88
	}
	headPlain := "▸ " + strings.TrimSpace(title) + " "
	metaPlain := ""
	if m := strings.TrimSpace(rightMeta); m != "" {
		metaPlain = " " + m
	}
	dashes := targetWidth - i18n.StringWidth(headPlain) - i18n.StringWidth(metaPlain)
	if dashes < 4 {
		dashes = 4
	}
	line := s.Section("▸ "+strings.TrimSpace(title)) + " " + s.Muted(strings.Repeat("─", dashes))
	if metaPlain != "" {
		line += s.Muted(metaPlain)
	}
	return "\n" + line + "\n"
}

// DividerSentinel marks a horizontal rule row ("├─...─┤") inside RoundedCard.
const DividerSentinel = "---DIVIDER---"

// RoundedCard renders a unified rounded Unicode frame ("╭─ Title ─── Meta ─╮"
// ... "╰───...─╯") shared by the summary header, sysinfo, hardware run header,
// and forum share box.
func (s Style) RoundedCard(title, rightMeta string, rows []string, innerWidth int) string {
	if innerWidth < 36 {
		innerWidth = 36
	}
	for _, r := range rows {
		if r == DividerSentinel {
			continue
		}
		if w := i18n.CellWidth(r); w > innerWidth && innerWidth < 88 {
			if w > 88 {
				innerWidth = 88
			} else {
				innerWidth = w
			}
		}
	}

	titlePart := ""
	if strings.TrimSpace(title) != "" {
		titlePart = "─ " + strings.TrimSpace(title) + " "
	}
	metaPart := ""
	if strings.TrimSpace(rightMeta) != "" {
		metaPart = " " + strings.TrimSpace(rightMeta) + " ─"
	}
	dashCount := innerWidth + 2 - i18n.StringWidth(titlePart) - i18n.StringWidth(metaPart)
	if dashCount < 2 {
		dashCount = 2
		metaPart = ""
		dashCount = innerWidth + 2 - i18n.StringWidth(titlePart)
		if dashCount < 2 {
			dashCount = 2
		}
	}

	var b strings.Builder
	topBorder := s.Accent("╭" + titlePart + strings.Repeat("─", dashCount) + metaPart + "╮")
	b.WriteString(topBorder)
	b.WriteByte('\n')

	vBar := s.Accent("│")
	for _, r := range rows {
		if r == DividerSentinel {
			b.WriteString(s.Accent("├") + s.Muted(strings.Repeat("─", innerWidth+2)) + s.Accent("┤"))
			b.WriteByte('\n')
			continue
		}
		padded := i18n.PadStyledCells(r, innerWidth)
		b.WriteString(vBar + " " + padded + " " + vBar)
		b.WriteByte('\n')
	}

	botBorder := s.Accent("╰" + strings.Repeat("─", innerWidth+2) + "╯")
	b.WriteString(botBorder)
	return b.String()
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
