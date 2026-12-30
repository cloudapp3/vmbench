package checkup

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	gbreport "github.com/cloudapp3/vmbench/report"
	"github.com/cloudapp3/vmbench/textgrid"
)

// ConsoleOptions controls detail level for checkup console rendering.
type ConsoleOptions struct {
	Verbose bool
}

func WriteConsole(w io.Writer, report CheckupReport) error {
	return WriteConsoleWithOptions(w, report, ConsoleOptions{})
}

func WriteConsoleWithOptions(w io.Writer, report CheckupReport, opts ConsoleOptions) error {
	if w == nil {
		w = os.Stdout
	}
	st := termui.ForWriter(w)

	if opts.Verbose {
		if _, err := fmt.Fprintln(w, i18n.T("report.checkup.title")); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "%s: %s\n", i18n.T("report.checkup.status"), defaultText(report.Status, "unknown")); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "%s: %s\n", i18n.T("report.checkup.message"), defaultText(report.Message, "-")); err != nil {
			return err
		}
		if sections := report.Config.Sections.String(); sections != "" {
			if _, err := fmt.Fprintf(w, "%s: %s\n", i18n.T("report.checkup.sections"), sections); err != nil {
				return err
			}
		}
	} else {
		// Clean human summary card on top instead of raw status/section/preset debug lines.
		if err := writeHumanSummaryCard(w, report); err != nil {
			return err
		}
		// Only surface overall failure notice if the run actually had failures.
		if strings.EqualFold(report.Status, "failed") || strings.EqualFold(report.Status, "error") {
			if msg := strings.TrimSpace(report.Message); msg != "" {
				if _, err := fmt.Fprintf(w, "  %s %s\n", st.ToneDot("warn"), st.Warn(msg)); err != nil {
					return err
				}
			}
		}
	}

	if report.Hardware.Enabled {
		if _, err := writeSectionBanner(w, SectionHardware); err != nil {
			return err
		}
		if err := writeHardwareBodyWithOptions(w, report.Hardware, opts.Verbose); err != nil {
			return err
		}
	}

	if report.NetworkInfo.Enabled {
		if err := writeNetworkInfoConsoleWithOptions(w, report.NetworkInfo, opts.Verbose); err != nil {
			return err
		}
	}

	if report.Route.Enabled {
		if _, err := writeSectionBanner(w, SectionRoute); err != nil {
			return err
		}
		if err := writeRouteBody(w, report.Route); err != nil {
			return err
		}
	}

	if report.Ping.Enabled {
		if _, err := writeSectionBanner(w, SectionPing); err != nil {
			return err
		}
		if err := writePingBodyWithOptions(w, report.Ping, opts.Verbose); err != nil {
			return err
		}
	}

	if report.Speed.Enabled {
		if _, err := writeSectionBanner(w, SectionSpeed); err != nil {
			return err
		}
		if err := writeSpeedBody(w, report.Speed); err != nil {
			return err
		}
	}

	if report.IPQuality.Enabled {
		if _, err := writeSectionBanner(w, SectionIPQuality); err != nil {
			return err
		}
		if err := writeIPQualityBodyWithOptions(w, report.IPQuality, opts.Verbose); err != nil {
			return err
		}
	}

	if report.Reachability.Enabled {
		if err := writeReachabilityConsole(w, report.Reachability); err != nil {
			return err
		}
	}

	if report.Mail.Enabled {
		if _, err := writeSectionBanner(w, SectionMail); err != nil {
			return err
		}
		if err := writeMailBody(w, report.Mail); err != nil {
			return err
		}
	}

	if report.Media.Enabled {
		if _, err := writeSectionBanner(w, SectionMedia); err != nil {
			return err
		}
		if err := writeMediaBodyWithOptions(w, report.Media, opts.Verbose); err != nil {
			return err
		}
	}

	if len(report.Warnings) > 0 {
		if _, err := fmt.Fprintf(w, "\n%s:\n", st.Warn(i18n.T("report.checkup.warnings"))); err != nil {
			return err
		}
		for _, warning := range report.Warnings {
			if _, err := fmt.Fprintf(w, "  - %s\n", strings.TrimSpace(warning)); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeHardwareBody(w io.Writer, section HardwareSection) error {
	return writeHardwareBodyWithOptions(w, section, false)
}

func writeHardwareBodyWithOptions(w io.Writer, section HardwareSection, verbose bool) error {
	if section.Report != nil {
		return gbreport.WriteConsoleWithOptions(w, *section.Report, gbreport.ConsoleOptions{
			Compact: !verbose,
			Verbose: verbose,
		})
	}
	return writeSectionStateIfAbnormal(w, section.SectionState)
}

func writeRouteBody(w io.Writer, section RouteSection) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if len(section.Results) == 0 {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	headers := []string{
		i18n.T("report.checkup.col.target"),
		i18n.T("report.checkup.col.resolved"),
		i18n.T("report.checkup.col.line"),
		i18n.T("report.checkup.col.confidence"),
		i18n.T("report.checkup.col.status"),
	}
	rows := make([][]string, 0, len(section.Results))
	for _, item := range section.Results {
		rows = append(rows, []string{
			defaultText(item.Target.Name, strings.TrimSpace(item.Target.City+" "+item.Target.Carrier)),
			defaultText(item.ResolvedTarget, "unknown"),
			formatConsoleRouteLine(w, item),
			humanRouteConfidence(item.Classification, zh),
			humanRouteStatus(item, zh),
		})
	}
	return writeGrid(w, headers, rows)
}

func humanRouteConfidence(c *netio.RouteClassification, zh bool) string {
	if !zh {
		return routeConfidenceText(c)
	}
	if c == nil || strings.TrimSpace(c.Confidence) == "" {
		return "-"
	}
	switch c.Confidence {
	case "confirmed":
		return "● 骨干段确认"
	case "backbone-confirmed":
		return "● 骨干确认 (尾跳禁Ping)"
	case "mixed":
		return "◐ 省内落地混跳"
	case "inconclusive":
		return "○ 跳点不足"
	default:
		return c.Confidence
	}
}

func humanRouteStatus(item RouteRun, zh bool) string {
	if !zh {
		return routeStatusText(item)
	}
	switch item.EffectiveStatus() {
	case "ok":
		return "✓ 正常到达"
	case "partial":
		return "◐ 部分到达 (尾跳静默)"
	default:
		return "✗ 探测失败"
	}
}

func writePingBody(w io.Writer, section PingSection) error {
	return writePingBodyWithOptions(w, section, false)
}

func writePingBodyWithOptions(w io.Writer, section PingSection, verbose bool) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if len(section.Results) == 0 {
		return writeProvinceMatrix(w, section.ProvinceMatrix, textgrid.StdoutWidth(w), verbose)
	}
	zh := i18n.Lang() == "zh-CN"
	width := textgrid.StdoutWidth(w)
	var omitted []int
	if width > 0 && width < 85 {
		omitted = append(omitted, 2)
	}
	connHeader := i18n.T("report.checkup.col.connection")
	headers := dropGridColumns([]string{
		i18n.T("report.checkup.col.target"),
		i18n.T("report.checkup.col.avg"),
		i18n.T("report.checkup.col.jitter"),
		i18n.T("report.checkup.col.loss"),
		connHeader,
	}, omitted)

	rows := make([][]string, 0, len(section.Results))
	for _, item := range section.Results {
		connText := humanPingState(item, zh)
		rows = append(rows, dropGridColumns([]string{
			defaultText(item.Name, "-"),
			formatPingLatencyWithDotStyled(termui.ForWriter(w), item),
			formatMaybeFloat(item.JitterMs, "ms"),
			fmt.Sprintf("%.0f%%", item.PacketLoss),
			connText,
		}, omitted))
	}
	if err := writeGrid(w, headers, rows); err != nil {
		return err
	}
	return writeProvinceMatrix(w, section.ProvinceMatrix, width, verbose)
}

func formatPingLatencyWithDot(item PingResult) string {
	if item.Status != "ok" {
		return "-"
	}
	dot := "●"
	switch {
	case item.AvgLatencyMs >= 220 || item.PacketLoss >= 10:
		dot = "○"
	case item.AvgLatencyMs >= 120 || item.PacketLoss > 0:
		dot = "◐"
	}
	return fmt.Sprintf("%s %.1f ms", dot, item.AvgLatencyMs)
}

func humanPingState(item PingResult, zh bool) string {
	if item.Status != "ok" {
		if item.Message != "" {
			return item.Message
		}
		return defaultText(item.Status, "error")
	}
	if !zh {
		st := defaultText(item.ConnectionState, "open")
		if strings.Contains(strings.ToLower(item.ProbeProtocol), "icmp") {
			st += " (icmp)"
		}
		return st
	}
	if strings.Contains(strings.ToLower(item.ProbeProtocol), "icmp") {
		return "ICMP 响应"
	}
	switch strings.ToLower(strings.TrimSpace(item.ConnectionState)) {
	case netio.PingConnectionStateOpen:
		return "TCP 端口放行"
	case netio.PingConnectionStateRefused:
		return "TCP 可达 (RST响应)"
	case netio.PingConnectionStateMixed:
		return "TCP 混合响应"
	default:
		return "正常"
	}
}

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

func writeSpeedBody(w io.Writer, section SpeedSection) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if section.Result == nil {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	if len(section.Result.Groups) > 0 {
		for idx, group := range section.Result.Groups {
			if idx > 0 {
				_, _ = fmt.Fprintln(w)
			}
			label := humanSpeedGroupLabel(group, zh)
			if group.Status != "ok" && len(group.Providers) == 0 {
				if _, err := fmt.Fprintf(w, "  ○ %s: %s\n", label, defaultText(group.Message, group.Status)); err != nil {
					return err
				}
				continue
			}
			if len(group.Providers) > 0 {
				if _, err := fmt.Fprintf(w, "  [%s]\n", label); err != nil {
					return err
				}
				if err := writeHumanSpeedRows(w, group.Providers, zh); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if len(section.Result.Providers) > 0 {
		return writeHumanSpeedRows(w, section.Result.Providers, zh)
	}
	return nil
}

func humanSpeedGroupLabel(g SpeedProviderGroup, zh bool) string {
	if !zh {
		return defaultText(g.ProviderLabel, g.Provider)
	}
	switch g.Provider {
	case SpeedProviderCloudflare:
		return "Cloudflare 国际基准带宽"
	case SpeedProviderGlobal:
		return "海外六大枢纽国际互连"
	case SpeedProviderChinaISP:
		return "中国大陆三网直连测速"
	case SpeedProviderSpeedtestISP:
		return "中国大陆三网 (Speedtest.net)"
	default:
		return defaultText(g.ProviderLabel, g.Provider)
	}
}

func writeHumanSpeedRows(w io.Writer, providers []SpeedProviderResult, zh bool) error {
	var headers []string
	if zh {
		headers = []string{"地区 / 线路", "测速节点", "下载带宽", "上传带宽", "延迟 / 状态"}
	} else {
		headers = []string{"Region", "Node", "Download", "Upload", "Latency / Status"}
	}
	rows := make([][]string, 0, len(providers))
	for _, item := range providers {
		region := defaultText(item.Region, defaultText(item.ProviderLabel, item.Provider))
		node := defaultText(item.Node, defaultText(item.Endpoint, item.ID))
		dl := termui.FormatBandwidthMbps(item.DownloadMbps)
		if item.DownloadMbps > 0 {
			ratio := item.DownloadMbps / 1000.0
			if ratio > 1 {
				ratio = 1
			}
			dl = termui.ForWriter(w).Accent(termui.Bar(6, ratio)) + " " + dl
		}
		ul := termui.FormatBandwidthMbps(item.UploadMbps)
		latOrStatus := "✓"
		if item.Status != "ok" {
			latOrStatus = "✗ " + defaultText(item.Message, item.Status)
		} else if item.LatencyMs > 0 {
			latOrStatus = fmt.Sprintf("%.1f ms", item.LatencyMs)
		} else if zh {
			latOrStatus = "✓ 正常"
		}
		rows = append(rows, []string{region, node, dl, ul, latOrStatus})
	}
	return writeGrid(w, headers, rows)
}

func writeIPQualityBody(w io.Writer, section IPQualitySection) error {
	return writeIPQualityBodyWithOptions(w, section, false)
}

func writeIPQualityBodyWithOptions(w io.Writer, section IPQualitySection, verbose bool) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	result := section.Result
	if result == nil {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	if info := result.BasicInfo; info != nil {
		asnText := "-"
		if info.ASN > 0 {
			asnText = fmt.Sprintf("AS%d", info.ASN)
		}
		if zh {
			if _, err := fmt.Fprintf(w, "  当前出口   %s · %s · %s %s\n",
				defaultText(info.IP, "-"),
				defaultText(info.CountryCode, defaultText(info.Country, "-")),
				asnText,
				defaultText(info.Org, defaultText(info.ISP, "-")),
			); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "  Exit IP    %s · %s · %s %s\n",
				defaultText(info.IP, "-"),
				defaultText(info.CountryCode, defaultText(info.Country, "-")),
				asnText,
				defaultText(info.Org, defaultText(info.ISP, "-")),
			); err != nil {
				return err
			}
		}
	}
	if result.OriginVerdict != nil && result.OriginVerdict.Kind != "" {
		dot := "●"
		if result.OriginVerdict.Kind != netio.IPOriginNative {
			dot = "◐"
		}
		if _, err := fmt.Fprintf(w, "  %s   %s %s (%s)\n",
			i18n.T("report.ipOrigin.label"),
			dot,
			result.OriginVerdict.DisplayLabel(),
			humanizeOriginReason(result.OriginVerdict, zh),
		); err != nil {
			return err
		}
	}
	if err := WriteIPQualityMultiDB(w, result); err != nil {
		return err
	}
	if score := result.Score; score != nil {
		if zh {
			if _, err := fmt.Fprintf(w, "  综合纯净度 %s  %d / %d (%s)\n",
				termui.Bar(10, float64(score.Total)/float64(maxInt(score.MaxTotal, 100))),
				score.Total, score.MaxTotal, humanizeScoreLevel(score.Level, zh),
			); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "  Purity     %s  %d / %d (%s)\n",
				termui.Bar(10, float64(score.Total)/float64(maxInt(score.MaxTotal, 100))),
				score.Total, score.MaxTotal, score.Level,
			); err != nil {
				return err
			}
		}
	}
	if verbose && len(result.Sources) > 0 {
		parts := make([]string, 0, len(result.Sources))
		for _, source := range result.Sources {
			note := source.Source + "=" + source.Status
			if source.Message != "" {
				note += " (" + source.Message + ")"
			}
			parts = append(parts, note)
		}
		if _, err := fmt.Fprintf(w, "  %s\n", i18n.Tf("report.checkup.sources", map[string]any{"Sources": strings.Join(parts, ", ")})); err != nil {
			return err
		}
	}
	if sc := result.SecurityCheck; sc != nil && (sc.Status == "ok" || verbose) {
		if _, err := fmt.Fprintf(w, "  %s\n", i18n.Tf("report.checkup.securitycheck", map[string]any{"Status": sc.Status, "Suffix": scMessageSuffix(sc)})); err != nil {
			return err
		}
		if len(sc.Fields) > 0 {
			rows := make([][]string, 0, len(sc.Fields))
			for _, field := range sc.Fields {
				rows = append(rows, []string{field.Name, field.Value})
			}
			if err := writeGrid(w, []string{i18n.T("report.checkup.col.field"), i18n.T("report.checkup.col.value")}, rows); err != nil {
				return err
			}
		}
	}
	return nil
}

func humanizeOriginReason(v *netio.IPOriginVerdict, zh bool) string {
	if v == nil {
		return "-"
	}
	if !zh {
		return defaultText(v.Reason, "-")
	}
	switch v.Kind {
	case netio.IPOriginNative:
		if v.GeoCountry != "" {
			return fmt.Sprintf("RIR 注册地与实际落地一致: %s", v.GeoCountry)
		}
	case netio.IPOriginBroadcast:
		if v.RegistryCountry != "" && v.GeoCountry != "" {
			return fmt.Sprintf("RIR 注册于 %s，BGP 广播落地于 %s", v.RegistryCountry, v.GeoCountry)
		}
	case netio.IPOriginAnycast:
		return "全球任播网络段 (Anycast)"
	}
	return defaultText(v.Reason, "-")
}

func humanizeScoreLevel(level string, zh bool) string {
	if !zh {
		return defaultText(level, "unknown")
	}
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "excellent", "low":
		return "纯净 / 低风险"
	case "good":
		return "良好"
	case "moderate", "medium", "fair":
		return "一般 / 存在标记"
	case "high", "poor":
		return "高风险"
	default:
		return defaultText(level, "未知")
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func writeMailBody(w io.Writer, section MailSection) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if len(section.Results) == 0 {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	openCount := 0
	port25Open := false
	var chips []string
	for _, item := range section.Results {
		isOpen := strings.EqualFold(item.Status, "open")
		if isOpen {
			openCount++
			if item.Port == 25 {
				port25Open = true
			}
			chips = append(chips, fmt.Sprintf("%d ✓", item.Port))
		} else {
			chips = append(chips, fmt.Sprintf("%d ✗(%s)", item.Port, humanMailPortState(item.Status, zh)))
		}
	}

	if zh {
		if port25Open {
			_, _ = fmt.Fprintf(w, "  ● 发信正常：25 端口已放行（%d/%d 常用邮件端口可直连，支持自建邮局）\n", openCount, len(section.Results))
		} else {
			_, _ = fmt.Fprintf(w, "  ◐ 25 端口封禁：宿主机限制直接发信（防垃圾邮件常规策略，其余 %d/%d 加密收发端口可用）\n", openCount, len(section.Results))
		}
		_, err := fmt.Fprintf(w, "  端口明细   %s\n", strings.Join(chips, "  ·  "))
		return err
	}

	if port25Open {
		_, _ = fmt.Fprintf(w, "  ● Outbound SMTP Ready: Port 25 open (%d/%d mail ports reachable)\n", openCount, len(section.Results))
	} else {
		_, _ = fmt.Fprintf(w, "  ◐ Port 25 Blocked: Direct SMTP outbound restricted (%d/%d TLS/submission ports open)\n", openCount, len(section.Results))
	}
	_, err := fmt.Fprintf(w, "  Ports      %s\n", strings.Join(chips, "  ·  "))
	return err
}

func humanMailPortState(status string, zh bool) string {
	if !zh {
		return status
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "timeout":
		return "超时拦截"
	case "refused":
		return "拒绝"
	default:
		return status
	}
}

func formatConsoleRouteLine(w io.Writer, item RouteRun) string {
	st := termui.ForWriter(w)
	txt := RouteLineText(item)
	switch RouteLineTone(item) {
	case "ok":
		return st.Good(txt)
	case "err":
		return st.Bad(txt)
	case "warn":
		return st.Warn(txt)
	default:
		return txt
	}
}

func formatPingLatencyWithDotStyled(st termui.Style, item PingResult) string {
	if item.Status != "ok" {
		return st.Muted("-")
	}
	tone := "good"
	switch {
	case item.AvgLatencyMs >= 220 || item.PacketLoss >= 10:
		tone = "bad"
	case item.AvgLatencyMs >= 120 || item.PacketLoss > 0:
		tone = "warn"
	}
	val := fmt.Sprintf("%.1f ms", item.AvgLatencyMs)
	return st.ToneDot(tone) + " " + st.ColorLatencyMs(item.AvgLatencyMs, item.PacketLoss, val)
}

func writeMediaBody(w io.Writer, section MediaSection) error {
	return writeMediaBodyWithOptions(w, section, false)
}

func writeMediaBodyWithOptions(w io.Writer, section MediaSection, verbose bool) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if section.Result == nil {
		return nil
	}
	st := termui.ForWriter(w)
	zh := i18n.Lang() == "zh-CN"
	sum := section.Result.Summary
	if zh {
		if _, err := fmt.Fprintf(w, "  解锁概览   %s 解锁 %d 项  ·  %s 仅自制/受限 %d 项  ·  %s 未解锁 %d 项\n",
			st.ToneDot("good"), sum.Available,
			st.ToneDot("warn"), sum.Restricted,
			st.ToneDot("bad"), sum.Blocked); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "  Summary    %s Available %d  ·  %s Restricted %d  ·  %s Blocked %d\n",
			st.ToneDot("good"), sum.Available,
			st.ToneDot("warn"), sum.Restricted,
			st.ToneDot("bad"), sum.Blocked); err != nil {
			return err
		}
	}
	if len(section.Result.Items) == 0 {
		return nil
	}

	if verbose {
		headers := []string{
			i18n.T("report.checkup.col.service"),
			i18n.T("report.checkup.col.status"),
			i18n.T("report.checkup.col.region"),
			i18n.T("report.checkup.col.note"),
		}
		rows := make([][]string, 0, len(section.Result.Items))
		for _, item := range section.Result.Items {
			rows = append(rows, []string{
				defaultText(item.Title, item.ID),
				humanMediaItemStatus(item, zh),
				strings.ToUpper(defaultText(item.Region, "-")),
				defaultText(item.Message, "-"),
			})
		}
		return writeGrid(w, headers, rows)
	}

	// Compact multi-column badge grid (3 columns on >=82 width, 2 columns on 54..81, 1 column on <54)
	termW := textgrid.StdoutWidth(w)
	cols := 3
	if termW > 0 && termW < 54 {
		cols = 1
	} else if termW > 0 && termW < 82 {
		cols = 2
	}

	badges := make([]string, 0, len(section.Result.Items))
	for _, item := range section.Result.Items {
		badges = append(badges, formatMediaBadgeCell(st, item, zh))
	}

	colWidths := make([]int, cols)
	for idx, b := range badges {
		c := idx % cols
		if bw := i18n.CellWidth(b); bw > colWidths[c] {
			colWidths[c] = bw
		}
	}
	sep := "  " + st.Muted("│") + "  "
	var out strings.Builder
	for i := 0; i < len(badges); i += cols {
		out.WriteString("  ")
		for c := 0; c < cols && i+c < len(badges); c++ {
			if c > 0 {
				out.WriteString(sep)
			}
			if c+1 < cols && i+c+1 < len(badges) {
				out.WriteString(i18n.PadStyledCells(badges[i+c], colWidths[c]))
			} else {
				out.WriteString(badges[i+c])
			}
		}
		out.WriteByte('\n')
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func formatMediaBadgeCell(st termui.Style, item MediaServiceResult, zh bool) string {
	status := mediaItemStatus(item)
	name := i18n.TruncateCells(defaultText(item.Title, item.ID), 14)
	reg := strings.ToUpper(strings.TrimSpace(item.Region))
	switch status {
	case "available":
		tag := "✓"
		if reg != "" && reg != "-" {
			tag = "[" + reg + "]"
		}
		return fmt.Sprintf("%s %-s %s", st.ToneDot("good"), i18n.PadCells(name, 14), st.Good(tag))
	case "restricted":
		tag := "自制"
		if !zh {
			tag = "Orig"
		}
		if reg != "" && reg != "-" {
			tag += ":" + reg
		}
		return fmt.Sprintf("%s %-s %s", st.ToneDot("warn"), i18n.PadCells(name, 14), st.Warn("["+tag+"]"))
	case "blocked":
		tag := "未解锁"
		if !zh {
			tag = "No"
		}
		return fmt.Sprintf("%s %-s %s", st.ToneDot("bad"), i18n.PadCells(name, 14), st.Muted(tag))
	case "timeout":
		tag := "超时"
		if !zh {
			tag = "Timeout"
		}
		return fmt.Sprintf("%s %-s %s", st.Muted("·"), i18n.PadCells(name, 14), st.Muted(tag))
	default:
		tag := "未知"
		if !zh {
			tag = "N/A"
		}
		return fmt.Sprintf("%s %-s %s", st.Muted("·"), i18n.PadCells(name, 14), st.Muted(tag))
	}
}

func mediaItemStatus(item MediaServiceResult) string {
	status := defaultText(item.Status, "unknown")
	if strings.EqualFold(strings.TrimSpace(item.Message), "timeout") && status == "blocked" {
		return "timeout"
	}
	if item.RawStatus == "Restricted" && status == "available" {
		status = "restricted"
	}
	return status
}

func humanMediaItemStatus(item MediaServiceResult, zh bool) string {
	st := mediaItemStatus(item)
	if !zh {
		switch st {
		case "available":
			return "✓ Unlocked"
		case "restricted":
			return "◐ Originals/Restricted"
		case "blocked":
			return "✗ Blocked"
		case "timeout":
			return "· Timeout"
		default:
			return st
		}
	}
	switch st {
	case "available":
		return "● 原生解锁"
	case "restricted":
		return "◐ 仅自制剧 / 受限"
	case "blocked":
		return "○ 未解锁"
	case "timeout":
		return "· 检测超时"
	default:
		return "· 状态未知"
	}
}

func writeSectionBanner(w io.Writer, id SectionID) (int, error) {
	st := termui.ForWriter(w)
	targetW := 80
	if tw := textgrid.StdoutWidth(w); tw >= 44 && tw < 88 {
		targetW = tw - 2
	}
	return fmt.Fprint(w, st.SectionBar("["+i18n.SectionLabel(string(id))+"]", "", targetW))
}

func writeSectionState(w io.Writer, state SectionState) error {
	return writeSectionStateIfAbnormal(w, state)
}

func writeSectionStateIfAbnormal(w io.Writer, state SectionState) error {
	stLower := strings.ToLower(strings.TrimSpace(state.Status))
	if stLower == "" || stLower == "ok" {
		return nil
	}
	st := termui.ForWriter(w)
	msg := strings.TrimSpace(state.Message)
	if msg != "" {
		_, err := fmt.Fprintf(w, "  %s %s: %s\n", st.ToneDot("warn"), stLower, msg)
		return err
	}
	_, err := fmt.Fprintf(w, "  %s %s\n", st.ToneDot("warn"), stLower)
	return err
}

func writeGrid(w io.Writer, headers []string, rows [][]string) error {
	st := termui.ForWriter(w)
	styledHeaders := headers
	if st.Enabled() {
		styledHeaders = make([]string, len(headers))
		for i, h := range headers {
			if strings.Contains(h, "\x1b") {
				styledHeaders[i] = h
			} else {
				styledHeaders[i] = st.Muted(h)
			}
		}
	}
	_, err := fmt.Fprint(w, textgrid.Render(styledHeaders, rows, 2))
	return err
}

func defaultText(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func formatMaybeFloat(value float64, suffix string) string {
	if value <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}
