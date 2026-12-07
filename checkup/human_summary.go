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
	zh := lang == "zh-CN"
	pick := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}

	var items []VerdictItem

	// 1. Host Specs (机型配置)
	if specLine := buildHostSpecVerdict(report, zh); specLine != "" {
		items = append(items, VerdictItem{
			Label: pick("机型配置", "Host Specs"),
			Tone:  "neutral",
			Text:  specLine,
		})
	}

	// 2. Oversell & Host Health (超售体检)
	if oversellLine, tone := buildOversellVerdict(report, zh); oversellLine != "" {
		items = append(items, VerdictItem{
			Label: pick("超售体检", "Host Health"),
			Tone:  tone,
			Text:  oversellLine,
		})
	}

	// 3. Network & IP Profile (网络底细)
	if netLine, tone := buildNetworkProfileVerdict(report, zh); netLine != "" {
		items = append(items, VerdictItem{
			Label: pick("网络底细", "IP Profile"),
			Tone:  tone,
			Text:  netLine,
		})
	}

	// 4. China Return Route & 31-Province Latency (回程线路)
	if routeLine, tone := buildReturnRouteVerdict(report, zh); routeLine != "" {
		items = append(items, VerdictItem{
			Label: pick("回程线路", "CN Return"),
			Tone:  tone,
			Text:  routeLine,
		})
	}

	// 5. Speed, Risk, Mail & Unlock Highlights (综合表现)
	if hiLine, tone := buildHighlightsVerdict(report, zh); hiLine != "" {
		items = append(items, VerdictItem{
			Label: pick("综合表现", "Highlights"),
			Tone:  tone,
			Text:  hiLine,
		})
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
			if strings.Contains(brief, "CN2GIA") || strings.Contains(brief, "9929") || strings.Contains(brief, "CMIN2") {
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
				parts = append(parts, "31-Prov Avg "+strings.Join(avgParts, "/"))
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

	if report.Media.Enabled && report.Media.Result != nil {
		avail := report.Media.Result.Summary.Available
		total := len(report.Media.Result.Items)
		if total > 0 {
			if zh {
				parts = append(parts, fmt.Sprintf("流媒体解锁 %d/%d", avail, total))
			} else {
				parts = append(parts, fmt.Sprintf("Unlock %d/%d", avail, total))
			}
		}
	}

	return strings.Join(parts, " · "), tone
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

// writeHumanSummaryCard renders a clean Unicode rounded box summarizing the
// checkup's key takeaways in plain human language.
func writeHumanSummaryCard(w io.Writer, report CheckupReport) error {
	items := BuildVerdictItems(report)
	if len(items) == 0 {
		return nil
	}
	st := termui.ForWriter(w)
	zh := i18n.Lang() == "zh-CN"
	title := "vmbench Checkup Summary"
	if zh {
		title = "vmbench 体检摘要"
	}

	// Calculate inner content width (min 66, max 86 cells)
	innerW := 68
	for _, it := range items {
		lineW := 11 + 2 + i18n.StringWidth(it.Text)
		if lineW > innerW {
			innerW = lineW
		}
	}
	if innerW > 88 {
		innerW = 88
	}
	if width := textgrid.StdoutWidth(w); width >= 36 && width < innerW+4 {
		innerW = width - 4
	}

	titlePart := "─ " + title + " "
	dashCount := innerW + 2 - i18n.StringWidth(titlePart)
	if dashCount < 2 {
		dashCount = 2
	}
	topBorder := "╭" + titlePart + strings.Repeat("─", dashCount) + "╮"
	botBorder := "╰" + strings.Repeat("─", innerW+2) + "╯"

	if _, err := fmt.Fprintln(w, st.Accent(topBorder)); err != nil {
		return err
	}
	for _, it := range items {
		dot := "  "
		if it.Tone != "neutral" && it.Tone != "" {
			dot = st.ToneDot(it.Tone) + " "
		}
		labelCell := i18n.PadCells(it.Label, 10)
		textBudget := innerW - 12
		textRaw := it.Text
		if i18n.StringWidth(textRaw) > textBudget {
			textRaw = i18n.TruncateStyled(textRaw, textBudget)
		}
		padRight := textBudget - i18n.StringWidth(textRaw)
		if padRight < 0 {
			padRight = 0
		}
		coloredText := textRaw
		if it.Tone == "bad" || it.Tone == "warn" {
			coloredText = st.ToneText(it.Tone, textRaw)
		}
		row := fmt.Sprintf("%s %s%s%s%s %s",
			st.Accent("│"),
			st.Bold(labelCell),
			dot,
			coloredText,
			strings.Repeat(" ", padRight),
			st.Accent("│"),
		)
		if _, err := fmt.Fprintln(w, row); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w, st.Accent(botBorder))
	return err
}
