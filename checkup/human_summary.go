package checkup

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/textgrid"
)

// VerdictItem represents one plain-language line in the top checkup summary card.
type VerdictItem struct {
	Label string `json:"label"`
	Tone  string `json:"tone"` // good | warn | bad | neutral
	Text  string `json:"text"`
}

// BuildVerdictItems synthesizes up to 5 plain-language buyer/ops takeaways from
// a CheckupReport so users immediately understand the machine without decoding
// raw engineering tables.
func BuildVerdictItems(report CheckupReport) []VerdictItem {
	return BuildVerdictItemsForLanguage(report, i18n.Lang())
}

// BuildVerdictItemsForLanguage renders the summary without changing the process locale.
func BuildVerdictItemsForLanguage(report CheckupReport, lang string) []VerdictItem {
	return buildVerdictItems(report, lang, false, true)
}

func buildVerdictItems(report CheckupReport, lang string, includeMissing bool, mediaBadges bool) []VerdictItem {
	zh := lang == "zh-CN"
	pick := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}

	var items []VerdictItem
	add := func(label, text, tone string) {
		if text == "" {
			if !includeMissing {
				return
			}
			text = pick("本次无可用数据", "No data in this run")
			tone = "neutral"
		}
		items = append(items, VerdictItem{Label: label, Tone: tone, Text: text})
	}

	add(pick("机型配置", "Host Specs"), buildHostSpecVerdict(report, zh), "neutral")
	if report.Hardware.Enabled {
		hwText, hwTone := buildHardwareVerdict(report, zh)
		add(pick("硬件跑分", "Benchmarks"), hwText, hwTone)
	}
	oversell, tone := buildOversellVerdict(report, zh)
	add(pick("超售测评", "Host Health"), oversell, tone)
	network, tone := buildNetworkProfileVerdict(report, zh)
	add(pick("网络底细", "IP Profile"), network, tone)
	route, tone := buildReturnRouteVerdict(report, zh)
	add(pick("回程线路", "CN Return"), route, tone)
	highlights, tone := buildHighlightsVerdict(report, zh)
	add(pick("综合表现", "Highlights"), highlights, tone)
	if report.Media.Enabled {
		mediaText, mediaTone := buildMediaVerdict(report, zh, mediaBadges)
		add(pick("解锁表现", "Media & AI"), mediaText, mediaTone)
	}

	return items
}

func buildHostSpecVerdict(report CheckupReport, zh bool) string {
	sys := report.System
	var parts []string
	if virt := strings.TrimSpace(sys.Virtualization.System); virt != "" {
		parts = append(parts, strings.ToUpper(virt))
	}
	cores := sys.CPU.LogicalCores
	if cores <= 0 {
		cores = sys.CPU.PhysicalCores
	}
	cpuModel := strings.TrimSpace(sys.CPU.Model)
	if cores > 0 && cpuModel != "" {
		if zh {
			parts = append(parts, fmt.Sprintf("%d 核 %s", cores, cpuModel))
		} else {
			parts = append(parts, fmt.Sprintf("%dC %s", cores, cpuModel))
		}
	} else if cores > 0 {
		if zh {
			parts = append(parts, fmt.Sprintf("%d 核", cores))
		} else {
			parts = append(parts, fmt.Sprintf("%d vCPU", cores))
		}
	} else if cpuModel != "" {
		parts = append(parts, cpuModel)
	}
	if sys.Memory.TotalBytes > 0 {
		memGiB := float64(sys.Memory.TotalBytes) / (1024 * 1024 * 1024)
		memStr := fmt.Sprintf("%.1f GB", memGiB)
		if t := strings.TrimSpace(sys.Memory.Type); t != "" && !strings.EqualFold(t, "unknown") {
			memStr += " " + t
		}
		parts = append(parts, memStr)
	}
	if osName := strings.TrimSpace(sys.OS.Name); osName != "" {
		parts = append(parts, osName)
	}
	return strings.Join(parts, " · ")
}

func extractStealPct(report CheckupReport) (float64, bool) {
	if report.Hardware.Report == nil {
		return 0, false
	}
	for _, w := range report.Hardware.Report.Results.Workloads {
		if strings.Contains(strings.ToLower(w.Name), "steal") && w.Result != nil && w.Result.Error == "" {
			if strings.Contains(w.Result.ThroughputUnit, "%") {
				return w.Result.ThroughputPerSec, true
			}
			// Fallback parse from detail e.g. "0.12% steal"
			fields := strings.Fields(w.Result.Detail)
			for _, f := range fields {
				clean := strings.TrimSuffix(f, "%")
				if v, err := strconv.ParseFloat(clean, 64); err == nil {
					return v, true
				}
			}
		}
	}
	return 0, false
}

func buildOversellVerdict(report CheckupReport, zh bool) (string, string) {
	plat := report.System.Platform
	steal, hasSteal := extractStealPct(report)
	signals := plat.OversellSignals()
	if !hasSteal && len(signals) == 0 {
		return "", ""
	}

	tone := "good"
	var notes []string
	if hasSteal {
		switch {
		case steal >= 5.0:
			tone = "bad"
			if zh {
				notes = append(notes, fmt.Sprintf("CPU 邻居抢占偏高 (%.1f%%)", steal))
			} else {
				notes = append(notes, fmt.Sprintf("High CPU steal (%.1f%%)", steal))
			}
		case steal >= 1.5:
			tone = "warn"
			if zh {
				notes = append(notes, fmt.Sprintf("轻微 CPU 抢占 (%.1f%%)", steal))
			} else {
				notes = append(notes, fmt.Sprintf("Moderate CPU steal (%.1f%%)", steal))
			}
		default:
			if zh {
				notes = append(notes, fmt.Sprintf("未见 CPU 抢占 (%.1f%%)", steal))
			} else {
				notes = append(notes, fmt.Sprintf("Low CPU steal (%.1f%%)", steal))
			}
		}
	}

	for _, sig := range signals {
		switch sig.Key {
		case "balloon":
			if sig.On {
				if tone == "good" {
					tone = "warn"
				}
				if zh {
					notes = append(notes, "存在气球内存驱动 (Balloon)")
				} else {
					notes = append(notes, "Virtio Balloon active")
				}
			} else {
				if zh {
					notes = append(notes, "无气球内存驱动")
				} else {
					notes = append(notes, "No Virtio Balloon")
				}
			}
		case "ksm":
			if sig.On {
				if tone == "good" {
					tone = "warn"
				}
				if zh {
					notes = append(notes, "宿主机开启 KSM 内存合并")
				} else {
					notes = append(notes, "KSM page sharing enabled")
				}
			} else {
				if zh {
					notes = append(notes, "未开 KSM 内存合并")
				} else {
					notes = append(notes, "KSM disabled")
				}
			}
		}
	}

	prefix := ""
	if zh {
		switch tone {
		case "good":
			prefix = "干净  "
		case "warn":
			prefix = "留意  "
		case "bad":
			prefix = "预警  "
		}
	}
	return prefix + strings.Join(notes, " · "), tone
}

func humanUsagePairSummary(u *netio.IPUsageClassification, zh bool) (string, bool) {
	if u == nil || (u.ASNType == netio.IPUsageUnknown && u.CompanyType == netio.IPUsageUnknown) {
		return "", false
	}
	short := func(k string) string {
		if zh {
			switch k {
			case netio.IPUsageISP:
				return "家宽/运营商"
			case netio.IPUsageHosting:
				return "机房托管"
			case netio.IPUsageBusiness:
				return "企业商宽"
			case netio.IPUsageEducation:
				return "教育科研"
			case netio.IPUsageGovernment:
				return "政务网络"
			case netio.IPUsageMobile:
				return "蜂窝移动"
			default:
				return "未知"
			}
		}
		switch k {
		case netio.IPUsageISP:
			return "ISP"
		case netio.IPUsageHosting:
			return "Hosting"
		case netio.IPUsageBusiness:
			return "Business"
		case netio.IPUsageEducation:
			return "Education"
		case netio.IPUsageMobile:
			return "Mobile"
		default:
			return "Unknown"
		}
	}
	a := short(u.ASNType)
	c := short(u.CompanyType)
	if u.Consistent && u.ASNType != netio.IPUsageUnknown {
		if zh {
			return a + "段 (属性一致)", false
		}
		return a + " (consistent)", false
	}
	if u.MatchStatus == "mismatch" {
		if zh {
			return fmt.Sprintf("ASN 为%s，实际为%s (属性不一致)", a, c), true
		}
		return fmt.Sprintf("ASN=%s vs Org=%s (mismatch)", a, c), true
	}
	return a + " / " + c, false
}

func buildNetworkProfileVerdict(report CheckupReport, zh bool) (string, string) {
	var parts []string
	tone := "good"

	origin := resolveReportOriginVerdict(report)
	if origin != nil && origin.Kind != "" && origin.Kind != netio.IPOriginUnknown {
		label := ""
		switch origin.Kind {
		case netio.IPOriginNative:
			label = "Native IP"
			if zh {
				label = "原生 IP"
			}
		case netio.IPOriginBroadcast:
			label = "Broadcast IP"
			if zh {
				label = "广播 IP"
			}
		case netio.IPOriginAnycast:
			label = "Anycast IP"
			if zh {
				label = "任播 IP"
			}
		}
		if origin.GeoCountry != "" && origin.RegistryCountry != "" {
			if origin.Kind == netio.IPOriginNative {
				label += fmt.Sprintf(" (%s)", origin.GeoCountry)
			} else if origin.Kind == netio.IPOriginBroadcast {
				tone = "warn"
				if zh {
					label += fmt.Sprintf(" (注册 %s → 落地 %s)", origin.RegistryCountry, origin.GeoCountry)
				} else {
					label += fmt.Sprintf(" (Reg %s → Geo %s)", origin.RegistryCountry, origin.GeoCountry)
				}
			}
		}
		if label != "" {
			parts = append(parts, label)
		}
	}

	if report.IPQuality.Result != nil && report.IPQuality.Result.Usage != nil {
		if usageText, mismatch := humanUsagePairSummary(report.IPQuality.Result.Usage, zh); usageText != "" {
			parts = append(parts, usageText)
			if mismatch && tone == "good" {
				tone = "warn"
			}
		}
	}

	if report.NetworkInfo.Result != nil {
		for _, nat := range report.NetworkInfo.Result.NAT {
			if nat.IPVersion == "v4" {
				if nat.Status == "direct" {
					if zh {
						parts = append(parts, "公网直连")
					} else {
						parts = append(parts, "Direct Public IP")
					}
				} else if nat.Status == "translated" {
					if zh {
						parts = append(parts, "NAT 映射机")
					} else {
						parts = append(parts, "NAT Translated")
					}
				}
				break
			}
		}
	}

	return strings.Join(parts, " · "), tone
}

func buildReturnRouteVerdict(report CheckupReport, zh bool) (string, string) {
	var parts []string
	tone := "neutral"

	if report.Route.Enabled && len(report.Route.Results) > 0 {
		if brief := digestRoutes(report.Route.Results); brief != "" {
			parts = append(parts, strings.ReplaceAll(brief, "/", " · "))
			switch {
			case strings.Contains(brief, "绕"):
				tone = "warn"
			case strings.Contains(brief, "CN2") || strings.Contains(brief, "CTG") ||
				strings.Contains(brief, "9929") || strings.Contains(brief, "CMIN2") ||
				strings.Contains(brief, "CUG") || strings.Contains(brief, "借道") ||
				strings.Contains(brief, "软银") || strings.Contains(brief, "IIJ"):
				tone = "good"
			}
		}
	}

	if report.Ping.ProvinceMatrix != nil && len(report.Ping.ProvinceMatrix.CarrierAvgMs) > 0 {
		avgs := report.Ping.ProvinceMatrix.CarrierAvgMs
		var avgParts []string
		if v := avgs["ct"]; v > 0 {
			if zh {
				avgParts = append(avgParts, fmt.Sprintf("电信 %.0fms", v))
			} else {
				avgParts = append(avgParts, fmt.Sprintf("CT %.0fms", v))
			}
		}
		if v := avgs["cu"]; v > 0 {
			if zh {
				avgParts = append(avgParts, fmt.Sprintf("联通 %.0fms", v))
			} else {
				avgParts = append(avgParts, fmt.Sprintf("CU %.0fms", v))
			}
		}
		if v := avgs["cm"]; v > 0 {
			if zh {
				avgParts = append(avgParts, fmt.Sprintf("移动 %.0fms", v))
			} else {
				avgParts = append(avgParts, fmt.Sprintf("CM %.0fms", v))
			}
		}
		if len(avgParts) > 0 {
			if zh {
				parts = append(parts, "全国均值 "+strings.Join(avgParts, "/"))
			} else {
				parts = append(parts, "China Avg "+strings.Join(avgParts, "/"))
			}
			if tone == "neutral" {
				tone = "good"
			}
		}
	}

	return strings.Join(parts, " · "), tone
}

func buildHighlightsVerdict(report CheckupReport, zh bool) (string, string) {
	var parts []string
	tone := "good"

	if report.Speed.Enabled && report.Speed.Result != nil && report.Speed.Result.Summary != nil {
		sum := report.Speed.Result.Summary
		if sum.DownloadMbps > 0 || sum.UploadMbps > 0 {
			dl := termui.FormatBandwidthMbps(sum.DownloadMbps)
			if sum.UploadMbps > 0 {
				ul := termui.FormatBandwidthMbps(sum.UploadMbps)
				if zh {
					parts = append(parts, fmt.Sprintf("峰值 %s↓ / %s↑", dl, ul))
				} else {
					parts = append(parts, fmt.Sprintf("Peak %s↓ / %s↑", dl, ul))
				}
			} else {
				if zh {
					parts = append(parts, fmt.Sprintf("峰值下载 %s", dl))
				} else {
					parts = append(parts, fmt.Sprintf("Peak DL %s", dl))
				}
			}
		}
	}

	if report.IPQuality.Enabled && report.IPQuality.Result != nil {
		res := report.IPQuality.Result
		addedScam := false
		for _, db := range res.Databases {
			if db.Database == "Scamalytics" && db.Status == "ok" && db.Score != "" {
				parts = append(parts, "Scamalytics "+humanizeScamScore(db.Score, zh))
				if db.RiskLevel == "high" || db.RiskLevel == "very_high" {
					tone = "bad"
				} else if db.RiskLevel == "medium" && tone == "good" {
					tone = "warn"
				}
				addedScam = true
				break
			}
		}
		if !addedScam && res.Score != nil {
			if zh {
				parts = append(parts, fmt.Sprintf("纯净度 %d/100", res.Score.Total))
			} else {
				parts = append(parts, fmt.Sprintf("IP %d/100", res.Score.Total))
			}
		}
		if res.Port25 != nil && res.Port25.Status != "" {
			if strings.EqualFold(res.Port25.Status, "open") {
				if zh {
					parts = append(parts, "25端口放行")
				} else {
					parts = append(parts, "Port 25 Open")
				}
			} else {
				if zh {
					parts = append(parts, "25端口封禁")
				} else {
					parts = append(parts, "Port 25 Blocked")
				}
			}
		}
	} else if report.Mail.Enabled && len(report.Mail.Results) > 0 {
		for _, p := range report.Mail.Results {
			if p.Port == 25 {
				if strings.EqualFold(p.Status, "open") {
					if zh {
						parts = append(parts, "25端口放行")
					} else {
						parts = append(parts, "Port 25 Open")
					}
				} else {
					if zh {
						parts = append(parts, "25端口封禁")
					} else {
						parts = append(parts, "Port 25 Blocked")
					}
				}
				break
			}
		}
	}

	return strings.Join(parts, " · "), tone
}

func buildHardwareVerdict(report CheckupReport, zh bool) (string, string) {
	if !report.Hardware.Enabled || report.Hardware.Report == nil {
		return "", ""
	}
	workloads := report.Hardware.Report.Results.Workloads
	if len(workloads) == 0 {
		return "", ""
	}
	tone := "good"
	var parts []string

	findMetric := func(match func(lower string) bool) (string, string, float64, string) {
		for _, w := range workloads {
			if w.Result == nil || w.Result.Error != "" || w.Result.ThroughputPerSec <= 0 {
				continue
			}
			if match(strings.ToLower(w.Name)) {
				thr := termui.FormatThroughputHuman(w.Result.ThroughputPerSec, w.Result.ThroughputUnit)
				if thr != "" && thr != "-" {
					return w.Name, thr, w.Result.ThroughputPerSec, w.Result.ThroughputUnit
				}
			}
		}
		return "", "", 0, ""
	}

	if wName, thr, val, unit := findMetric(func(l string) bool { return strings.Contains(l, "single-core") }); thr != "" {
		label := "1C " + thr
		if zh {
			label = "单核 " + thr
		}
		if tier, ok := termui.AssessWorkload(wName, val, unit, zh); ok && tier.Label != "" {
			label += " (" + tier.Label + ")"
			if tier.Tone == "bad" {
				tone = "warn"
			}
		}
		parts = append(parts, label)
	}
	if report.System.CPU.LogicalCores > 1 {
		if _, thr, _, _ := findMetric(func(l string) bool { return strings.Contains(l, "multi-core") }); thr != "" {
			if zh {
				parts = append(parts, "多核 "+thr)
			} else {
				parts = append(parts, "MC "+thr)
			}
		}
	}
	if _, thr, _, _ := findMetric(func(l string) bool {
		return strings.Contains(l, "memory") && strings.Contains(l, "read") && !strings.Contains(l, "random")
	}); thr != "" {
		if zh {
			parts = append(parts, "内存 "+thr)
		} else {
			parts = append(parts, "Mem "+thr)
		}
	}
	_, diskThr, _, _ := findMetric(func(l string) bool { return strings.Contains(l, "disk 4k random read q1") })
	if diskThr == "" {
		_, diskThr, _, _ = findMetric(func(l string) bool { return strings.Contains(l, "disk 4k random read") })
	}
	if diskThr != "" {
		if zh {
			parts = append(parts, "4K读 "+diskThr)
		} else {
			parts = append(parts, "4K "+diskThr)
		}
	} else if _, seqThr, _, _ := findMetric(func(l string) bool {
		return strings.Contains(l, "disk 1m sequential write") || strings.Contains(l, "disk write")
	}); seqThr != "" {
		if zh {
			parts = append(parts, "顺序写 "+seqThr)
		} else {
			parts = append(parts, "SeqW "+seqThr)
		}
	}

	return strings.Join(parts, " · "), tone
}

func buildMediaVerdict(report CheckupReport, zh bool, withBadges bool) (string, string) {
	if !report.Media.Enabled || report.Media.Result == nil || len(report.Media.Result.Items) == 0 {
		return "", ""
	}
	items := report.Media.Result.Items
	avail := report.Media.Result.Summary.Available
	total := len(items)

	tone := "good"
	if avail == 0 {
		tone = "bad"
	} else if avail*2 < total {
		tone = "warn"
	}

	priority := []string{"netflix", "youtube", "disney", "chatgpt", "claude", "gemini", "tiktok", "spotify"}
	var picked []MediaServiceResult
	used := make(map[int]bool, 4)
	for _, kw := range priority {
		if len(picked) >= 4 {
			break
		}
		for idx, it := range items {
			if used[idx] {
				continue
			}
			key := strings.ToLower(it.ID + " " + it.Title)
			if strings.Contains(key, kw) {
				picked = append(picked, it)
				used[idx] = true
				break
			}
		}
	}
	for idx, it := range items {
		if len(picked) >= 4 {
			break
		}
		if !used[idx] {
			picked = append(picked, it)
			used[idx] = true
		}
	}

	var badges []string
	for _, it := range picked {
		name := strings.TrimSpace(it.Title)
		if name == "" {
			name = it.ID
		}
		name = strings.NewReplacer(" YouTube Premium", "YouTube", "YouTube Premium", "YouTube", "OpenAI ChatGPT", "ChatGPT").Replace(name)
		reg := strings.ToUpper(strings.TrimSpace(it.Region))
		switch {
		case it.RawStatus == "Restricted":
			if reg != "" {
				badges = append(badges, fmt.Sprintf("~%s[%s]", name, reg))
			} else {
				badges = append(badges, "~"+name)
			}
		case strings.EqualFold(it.Status, "available"):
			if reg != "" {
				badges = append(badges, fmt.Sprintf("✓%s[%s]", name, reg))
			} else {
				badges = append(badges, "✓"+name)
			}
		case strings.EqualFold(it.Status, "blocked"):
			badges = append(badges, "✗"+name)
		default:
			badges = append(badges, "?"+name)
		}
	}

	head := fmt.Sprintf("Unlocked %d/%d", avail, total)
	if zh {
		head = fmt.Sprintf("解锁 %d/%d", avail, total)
	}
	if withBadges && len(badges) > 0 {
		return head + " · " + strings.Join(badges, " "), tone
	}
	return head, tone
}

func humanizeScamScore(raw string, zh bool) string {
	if !zh {
		return raw
	}
	r := strings.NewReplacer(
		"(low)", "(低风险)",
		"(medium)", "(中风险)",
		"(high)", "(高风险)",
		"(very high)", "(极高危)",
		"(very_high)", "(极高危)",
	)
	return r.Replace(raw)
}

// writeHumanSummaryCard renders an 84-column screenshot-proportioned rounded
// Bento summary card separating host/hardware health from network/routing verdicts.
func writeHumanSummaryCard(w io.Writer, report CheckupReport) error {
	items := BuildVerdictItems(report)
	if len(items) == 0 {
		return nil
	}
	st := termui.ForWriter(w)
	zh := i18n.Lang() == "zh-CN"
	title := "vmbench Benchmark Summary"
	if zh {
		title = "vmbench 测评摘要"
	}

	var metaParts []string
	if v := strings.TrimSpace(report.App.Version); v != "" && !strings.EqualFold(v, "unknown") {
		metaParts = append(metaParts, v)
	}
	if report.DurationMS > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%.1fs", float64(report.DurationMS)/1000.0))
	}
	rightMeta := strings.Join(metaParts, " · ")

	// Golden screenshot inner width: 76..86 cells on standard terminals, adaptive on narrow TTYs.
	innerW := 76
	for _, it := range items {
		lineW := 13 + i18n.StringWidth(it.Text)
		if lineW > innerW {
			innerW = lineW
		}
	}
	if innerW > 86 {
		innerW = 86
	}
	if width := textgrid.StdoutWidth(w); width >= 36 && width < innerW+4 {
		innerW = width - 4
	}

	isHostLabel := func(lbl string) bool {
		return lbl == "机型配置" || lbl == "硬件跑分" || lbl == "超售测评" ||
			lbl == "Host Specs" || lbl == "Benchmarks" || lbl == "Host Health"
	}

	var rows []string
	textBudget := innerW - 13
	if textBudget < 16 {
		textBudget = 16
	}
	insertedDivider := false
	seenHost := false
	for _, it := range items {
		if isHostLabel(it.Label) {
			seenHost = true
		} else if seenHost && !insertedDivider {
			rows = append(rows, termui.DividerSentinel)
			insertedDivider = true
		}

		dot := "  "
		if it.Tone != "neutral" && it.Tone != "" {
			dot = st.ToneDot(it.Tone) + " "
		}
		labelCell := i18n.PadCells(it.Label, 11)
		textRaw := it.Text
		if i18n.StringWidth(textRaw) > textBudget {
			textRaw = i18n.TruncateCells(textRaw, textBudget)
		}
		coloredText := textRaw
		if it.Tone == "bad" || it.Tone == "warn" {
			coloredText = st.ToneText(it.Tone, textRaw)
		}
		rows = append(rows, st.Bold(labelCell)+dot+coloredText)
	}

	_, err := fmt.Fprintln(w, st.RoundedCard(title, rightMeta, rows, innerW))
	return err
}
