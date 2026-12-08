package report

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/sysinfo"
	"github.com/cloudapp3/vmbench/textgrid"
)

// ConsoleOptions controls detail level for console rendering.
type ConsoleOptions struct {
	// Compact omits the standalone top banner when embedded inside a composite
	// checkup report that already rendered the summary card.
	Compact bool
	// Verbose keeps raw category, duration, and full CLI invocation columns.
	Verbose bool
}

// WriteConsole writes a human-readable summary to w.
func WriteConsole(w io.Writer, doc Document) error {
	return WriteConsoleWithOptions(w, doc, ConsoleOptions{})
}

// WriteConsoleWithOptions writes a human-readable summary with layout options.
func WriteConsoleWithOptions(w io.Writer, doc Document, opts ConsoleOptions) error {
	if w == nil {
		w = os.Stdout
	}
	st := termui.ForWriter(w)
	if !opts.Compact {
		var sysBuf strings.Builder
		if err := writeSystemLines(&sysBuf, doc); err != nil {
			return err
		}
		rawLines := strings.Split(strings.TrimRight(sysBuf.String(), "\n"), "\n")
		cardRows := make([]string, 0, len(rawLines))
		for _, rl := range rawLines {
			if trimmed := strings.TrimSpace(rl); trimmed != "" {
				cardRows = append(cardRows, trimmed)
			}
		}
		title := i18n.Tf("report.console.title", map[string]any{"Version": doc.Version})
		if len(cardRows) == 0 {
			cardRows = []string{title}
		}
		if _, err := fmt.Fprintf(w, "%s\n\n", st.RoundedCard(title, "", cardRows, 68)); err != nil {
			return err
		}
	}

	writeWorkloadTableWithOptions(w, i18n.T("report.console.measured"), doc.Results.Workloads, opts)
	if len(doc.Extensions.Workloads) > 0 {
		writeWorkloadTableWithOptions(w, i18n.T("report.console.extensions"), doc.Extensions.Workloads, opts)
	}

	if len(doc.Warnings) > 0 {
		_, _ = fmt.Fprintf(w, "\n%s:\n", st.Warn(i18n.T("report.console.warnings")))
		for _, warning := range doc.Warnings {
			_, _ = fmt.Fprintf(w, "  - %s\n", warning)
		}
	}
	return nil
}

// writeSystemLines prints the indented key:value system summary shared by the
// console header and the markdown system card.
func writeSystemLines(w io.Writer, doc Document) error {
	if doc.System.CPU.Model != "" || doc.System.CPU.LogicalCores > 0 {
		if _, err := fmt.Fprintf(w, "  %s: %s (%dC/%dT)\n", i18n.PadCells(i18n.T("report.label.cpu"), 9), doc.System.CPU.Model, doc.System.CPU.PhysicalCores, doc.System.CPU.LogicalCores); err != nil {
			return err
		}
	}
	if doc.System.Memory.TotalBytes > 0 || doc.System.Memory.Type != "" {
		if _, err := fmt.Fprintf(w, "  %s: %.1f GB %s\n", i18n.PadCells(i18n.T("report.label.memory"), 9), float64(doc.System.Memory.TotalBytes)/(1024*1024*1024), doc.System.Memory.Type); err != nil {
			return err
		}
	}
	if doc.System.OS.Name != "" || doc.System.OS.Kernel != "" {
		if _, err := fmt.Fprintf(w, "  %s: %s (%s)\n", i18n.PadCells(i18n.T("report.label.os"), 9), doc.System.OS.Name, doc.System.OS.Kernel); err != nil {
			return err
		}
	}
	if cache := sysinfo.FormatCacheLine(doc.System.CPU.CacheSizes); cache != "" {
		if _, err := fmt.Fprintf(w, "  %s: %s\n", i18n.PadCells(i18n.T("report.label.cache"), 9), cache); err != nil {
			return err
		}
	}
	if nic := doc.System.Network.PrimaryNIC(); nic != "" {
		if _, err := fmt.Fprintf(w, "  %s: %s\n", i18n.PadCells(i18n.T("report.label.nic"), 9), nic); err != nil {
			return err
		}
	}
	if oversell := doc.System.Platform.OversellSignalsText(); oversell != "" {
		if _, err := fmt.Fprintf(w, "  %s: %s\n", i18n.PadCells(i18n.T("report.label.oversell"), 9), oversell); err != nil {
			return err
		}
	}
	return nil
}

func writeWorkloadTableWithOptions(w io.Writer, title string, entries []WorkloadEntry, opts ConsoleOptions) {
	if len(entries) == 0 {
		return
	}
	st := termui.ForWriter(w)
	if !opts.Compact {
		_, _ = fmt.Fprintf(w, "  %s\n", st.Bold(title))
	}
	_, _ = fmt.Fprint(w, renderWorkloadGridWithStyle(entries, textgrid.StdoutWidth(w), opts.Verbose, st))
	failed := 0
	for _, item := range entries {
		if item.Result == nil || strings.TrimSpace(item.Result.Error) != "" {
			failed++
		}
	}
	if failed > 0 {
		_, _ = fmt.Fprintf(w, "\n  %s\n", st.Bad(i18n.Tf("report.console.failures", map[string]any{
			"Failed": failed,
			"Total":  len(entries),
		})))
	}
}

// renderWorkloadGrid renders the workload results table without any banner,
// for embedding in console sections and markdown fenced blocks.
func renderWorkloadGrid(entries []WorkloadEntry) string {
	return renderWorkloadGridWithOptions(entries, 0, false)
}

func renderWorkloadGridFor(entries []WorkloadEntry, width int) string {
	return renderWorkloadGridWithOptions(entries, width, false)
}

func renderWorkloadGridWithOptions(entries []WorkloadEntry, width int, verbose bool) string {
	return renderWorkloadGridWithStyle(entries, width, verbose, termui.Style{})
}

func renderWorkloadGridWithStyle(entries []WorkloadEntry, width int, verbose bool, st termui.Style) string {
	if verbose {
		var omitted []int
		if width > 0 && width < 110 {
			omitted = append(omitted, 1)
		}
		if width > 0 && width < 80 {
			omitted = append(omitted, 2, 4)
		}
		headers := dropGridColumns([]string{
			i18n.T("report.col.workload"),
			i18n.T("report.col.category"),
			i18n.T("report.col.time"),
			i18n.T("report.col.throughput"),
			i18n.T("report.col.latency"),
			i18n.T("report.col.result"),
		}, omitted)
		rows := make([][]string, 0, len(entries))
		for _, item := range entries {
			rows = append(rows, dropGridColumns([]string{
				item.Name,
				item.Category,
				formatTime(item.Result),
				formatThroughput(item.Result),
				formatLatency(item.Result),
				formatDetailVerbose(item.Result),
			}, omitted))
		}
		return textgrid.Render(headers, rows, 2)
	}

	// Default Human-First 4-column layout:
	// [测试项 | 实测表现 | 访问延迟 | 水准参考]
	// Drops meaningless fixed 5000ms run time, internal Category tag, and raw shell CLI flags.
	var omitted []int
	if width > 0 && width < 76 {
		omitted = append(omitted, 2)
	}
	headers := dropGridColumns([]string{
		i18n.T("report.col.workload"),
		i18n.T("report.col.throughput"),
		i18n.T("report.col.latency"),
		i18n.T("report.col.result"),
	}, omitted)
	zh := i18n.Lang() == "zh-CN"
	rows := make([][]string, 0, len(entries))
	for _, item := range entries {
		rows = append(rows, dropGridColumns([]string{
			humanWorkloadName(item.Name, zh),
			formatThroughputHumanRow(item.Result),
			formatLatency(item.Result),
			formatHumanAssessmentStyled(st, item.Name, item.Result, zh),
		}, omitted))
	}
	return textgrid.Render(headers, rows, 2)
}

func humanWorkloadName(raw string, zh bool) string {
	if !zh {
		return raw
	}
	replacer := strings.NewReplacer(
		"CPU Single-Core (sysbench)", "CPU 单核算力",
		"CPU Multi-Core (sysbench)", "CPU 多核算力",
		"CPU Single-Core (builtin-go)", "CPU 单核 (内置Go)",
		"CPU Multi-Core (builtin-go)", "CPU 多核 (内置Go)",
		"CPU Steal", "CPU 邻居抢占 (Steal)",
		"OpenSSL AES-256-CBC", "AES-256 加密吞吐",
		"OpenSSL SHA256", "SHA-256 哈希吞吐",
		"Memory Sequential Read (sysbench)", "内存顺序读取",
		"Memory Sequential Write (sysbench)", "内存顺序写入",
		"Memory Random Read Latency (sysbench)", "内存 64B 随机访存",
		"Disk 4K Random Read Q1 (fio)", "磁盘 4K 随机读 (单队列 Q1)",
		"Disk 4K Random Write Q1 (fio)", "磁盘 4K 随机写 (单队列 Q1)",
		"Disk 4K Random Read Q32 (fio)", "磁盘 4K 随机读 (高并发 Q32)",
		"Disk 4K Random Write Q32 (fio)", "磁盘 4K 随机写 (高并发 Q32)",
		"Disk 1M Sequential Read Q1 (fio)", "磁盘 1M 顺序读 (Q1)",
		"Disk 1M Sequential Write Q1 (fio)", "磁盘 1M 顺序写 (Q1)",
		"Disk 1M Sequential Read Q8 (fio)", "磁盘 1M 顺序读 (Q8)",
		"Disk 1M Sequential Write Q8 (fio)", "磁盘 1M 顺序写 (Q8)",
	)
	return replacer.Replace(raw)
}

// dropGridColumns removes the given column indexes from one row.
func dropGridColumns(row []string, omitted []int) []string {
	if len(omitted) == 0 {
		return row
	}
	out := make([]string, 0, len(row)-len(omitted))
	for i, cell := range row {
		dropped := false
		for _, o := range omitted {
			if i == o {
				dropped = true
				break
			}
		}
		if !dropped {
			out = append(out, cell)
		}
	}
	return out
}

func formatTime(result *ResultEntry) string {
	if result == nil {
		return "-"
	}
	if result.Error != "" && result.MedianMS == 0 {
		return "ERR"
	}
	if result.MedianMS >= 10000 {
		return fmt.Sprintf("%.2f s", result.MedianMS/1000)
	}
	return fmt.Sprintf("%.1fms", result.MedianMS)
}

func formatThroughput(result *ResultEntry) string {
	if result == nil || result.ThroughputPerSec <= 0 {
		return "-"
	}
	unit := strings.TrimSpace(result.ThroughputUnit)
	if unit == "" {
		unit = "ops/s"
	}
	if result.ThroughputPerSec >= 100 {
		return fmt.Sprintf("%.0f %s", result.ThroughputPerSec, unit)
	}
	return fmt.Sprintf("%.2f %s", result.ThroughputPerSec, unit)
}

func formatThroughputHumanRow(result *ResultEntry) string {
	if result == nil {
		return "-"
	}
	if result.Error != "" && result.ThroughputPerSec <= 0 {
		return "ERR"
	}
	if result.ThroughputPerSec <= 0 {
		return formatTime(result)
	}
	return termui.FormatThroughputHuman(result.ThroughputPerSec, result.ThroughputUnit)
}

func formatLatency(result *ResultEntry) string {
	if result == nil || result.AvgNSPerAccess <= 0 {
		return "-"
	}
	metric := termui.FormatLatencyNS(result.AvgNSPerAccess)
	if result.LatencyP99NS > 0 {
		metric += " (p99 " + termui.FormatLatencyNS(result.LatencyP99NS) + ")"
	}
	return metric
}

func formatHumanAssessment(name string, result *ResultEntry, zh bool) string {
	return formatHumanAssessmentStyled(termui.Style{}, name, result, zh)
}

func formatHumanAssessmentStyled(st termui.Style, name string, result *ResultEntry, zh bool) string {
	if result == nil {
		return st.Muted("-")
	}
	if strings.TrimSpace(result.Error) != "" {
		return st.Bad("ERR: " + strings.TrimSpace(result.Error))
	}
	if tier, ok := termui.AssessWorkload(name, result.ThroughputPerSec, result.ThroughputUnit, zh); ok {
		bar := st.ToneText(tier.Tone, termui.Bar(10, tier.Ratio))
		dot := st.ToneDot(tier.Tone)
		lbl := tier.Label
		if tier.Tone == "warn" || tier.Tone == "bad" {
			lbl = st.ToneText(tier.Tone, lbl)
		}
		return fmt.Sprintf("%s  %s %s", bar, dot, lbl)
	}
	detail := strings.TrimSpace(result.Detail)
	if detail != "" && !termui.IsRawCommandDetail(detail) {
		return detail
	}
	return st.ToneDot("good") + " " + i18n.T("report.console.ok")
}

func formatDetailVerbose(result *ResultEntry) string {
	if result == nil {
		return "-"
	}
	if strings.TrimSpace(result.Error) != "" {
		return "ERR: " + strings.TrimSpace(result.Error)
	}
	if strings.TrimSpace(result.Detail) != "" {
		return strings.TrimSpace(result.Detail)
	}
	return i18n.T("report.console.ok")
}

func formatLatencyP99NS(ns float64) string {
	return termui.FormatLatencyNS(ns)
}
