package checkup

import (
	"fmt"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
)

// OneLineDigest builds a compact, strictly factual single-line overview of a
// CheckupReport (virtualization/specs, CPU/Disk anchor metrics, 3-carrier
// return route labels, peak speed, IP origin/risk verdict, and media unlock
// counts) without inventing composite scores or leaking redacted hostnames/IPs.
func OneLineDigest(report CheckupReport) string {
	var parts []string

	// 1. Virtualization + vCPU / RAM
	var hostParts []string
	virt := strings.TrimSpace(report.System.Virtualization.System)
	if virt != "" {
		hostParts = append(hostParts, strings.ToUpper(virt))
	}
	cores := report.System.CPU.LogicalCores
	if cores <= 0 {
		cores = report.System.CPU.PhysicalCores
	}
	memGiB := float64(report.System.Memory.TotalBytes) / (1024 * 1024 * 1024)
	if cores > 0 && memGiB > 0.05 {
		hostParts = append(hostParts, fmt.Sprintf("%dC/%.1fG", cores, memGiB))
	} else if cores > 0 {
		hostParts = append(hostParts, fmt.Sprintf("%dC", cores))
	}
	if len(hostParts) > 0 {
		parts = append(parts, strings.Join(hostParts, " "))
	}

	// 2. Key Hardware raw readings (1T CPU + 4K Disk Read)
	if report.Hardware.Enabled && report.Hardware.Report != nil {
		var cpu1T, disk4K string
		for _, w := range report.Hardware.Report.Results.Workloads {
			if w.Result == nil || w.Result.Error != "" || w.Result.ThroughputPerSec <= 0 {
				continue
			}
			switch {
			case cpu1T == "" && strings.HasPrefix(w.Name, "CPU Single-Core"):
				cpu1T = fmt.Sprintf("1T %.0f %s", w.Result.ThroughputPerSec, shortUnit(w.Result.ThroughputUnit))
			case disk4K == "" && (strings.HasPrefix(w.Name, "Disk 4K Random Read Q32") || strings.HasPrefix(w.Name, "Disk 4K Random Read")):
				disk4K = fmt.Sprintf("4K %s IOPS", compactCount(w.Result.ThroughputPerSec))
			}
		}
		if cpu1T != "" {
			parts = append(parts, cpu1T)
		}
		if disk4K != "" {
			parts = append(parts, disk4K)
		}
	}

	// 3. Return Route summary across China Telecom / Unicom / Mobile
	if report.Route.Enabled && len(report.Route.Results) > 0 {
		if routeBrief := digestRoutes(report.Route.Results); routeBrief != "" {
			parts = append(parts, routeBrief)
		}
	}

	// 4. Peak Speed
	if report.Speed.Enabled && report.Speed.Result != nil && report.Speed.Result.Summary != nil {
		sum := report.Speed.Result.Summary
		if sum.DownloadMbps > 0 || sum.UploadMbps > 0 {
			parts = append(parts, fmt.Sprintf("%.0f↓/%.0f↑ Mbps", sum.DownloadMbps, sum.UploadMbps))
		}
	}

	// 5. IP Origin (Native / Broadcast / Anycast) + Risk Score
	origin := resolveReportOriginVerdict(report)
	var ipParts []string
	if origin != nil && origin.Kind != "" && origin.Kind != netio.IPOriginUnknown {
		ipParts = append(ipParts, origin.DisplayLabel())
	}
	if report.IPQuality.Enabled && report.IPQuality.Result != nil {
		if u := report.IPQuality.Result.Usage; u != nil && (u.ASNType != netio.IPUsageUnknown || u.CompanyType != netio.IPUsageUnknown) {
			aTag := usageShortTag(u.ASNType)
			cTag := usageShortTag(u.CompanyType)
			if aTag != "-" && cTag != "-" {
				if u.Consistent {
					ipParts = append(ipParts, aTag)
				} else {
					ipParts = append(ipParts, aTag+"≠"+cTag)
				}
			}
		}
		for _, db := range report.IPQuality.Result.Databases {
			if db.Database == "Scamalytics" && db.Status == "ok" && db.Score != "" {
				ipParts = append(ipParts, "Scamalytics "+db.Score)
				break
			}
		}
		if sc := report.IPQuality.Result.Score; sc != nil {
			ipParts = append(ipParts, fmt.Sprintf("IP %d/%d (%s)", sc.Total, sc.MaxTotal, sc.Level))
		}
	}
	if len(ipParts) > 0 {
		parts = append(parts, strings.Join(ipParts, " "))
	}

	// 6. Media Unlock count
	if report.Media.Enabled && report.Media.Result != nil {
		avail := report.Media.Result.Summary.Available
		total := len(report.Media.Result.Items)
		if total > 0 {
			parts = append(parts, i18n.Tf("report.digest.media", map[string]any{
				"Available": avail,
				"Total":     total,
			}))
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return i18n.T("report.digest.prefix") + ": " + strings.Join(parts, " · ")
}

func resolveReportOriginVerdict(report CheckupReport) *netio.IPOriginVerdict {
	if report.NetworkInfo.Result != nil && report.NetworkInfo.Result.OriginVerdict != nil &&
		report.NetworkInfo.Result.OriginVerdict.Kind != netio.IPOriginUnknown {
		return report.NetworkInfo.Result.OriginVerdict
	}
	if report.IPQuality.Result != nil && report.IPQuality.Result.OriginVerdict != nil {
		return report.IPQuality.Result.OriginVerdict
	}
	if report.NetworkInfo.Result != nil {
		return report.NetworkInfo.Result.OriginVerdict
	}
	return nil
}

func digestRoutes(results []RouteRun) string {
	seenCarrier := map[string]string{}
	order := []string{"telecom", "unicom", "mobile"}
	for _, r := range results {
		c := normalizeCarrierBucket(r.Target.Carrier)
		if c == "" {
			continue
		}
		if _, exists := seenCarrier[c]; exists {
			continue
		}
		line := strings.TrimSpace(RouteLineText(r))
		if line == "" || line == i18n.T("report.checkup.route.unknownLine") {
			continue
		}
		seenCarrier[c] = shortCarrierTag(c) + ":" + compactRouteLabel(line)
	}
	var out []string
	for _, c := range order {
		if val, ok := seenCarrier[c]; ok {
			out = append(out, val)
		}
	}
	return strings.Join(out, "/")
}

func normalizeCarrierBucket(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "telecom") || strings.Contains(s, "ct") || strings.Contains(s, "电信"):
		return "telecom"
	case strings.Contains(s, "unicom") || strings.Contains(s, "cu") || strings.Contains(s, "联通"):
		return "unicom"
	case strings.Contains(s, "mobile") || strings.Contains(s, "cm") || strings.Contains(s, "移动"):
		return "mobile"
	default:
		return ""
	}
}

func shortCarrierTag(bucket string) string {
	if i18n.Lang() == "zh-CN" {
		switch bucket {
		case "telecom":
			return "电信"
		case "unicom":
			return "联通"
		case "mobile":
			return "移动"
		}
	}
	switch bucket {
	case "telecom":
		return "CT"
	case "unicom":
		return "CU"
	case "mobile":
		return "CM"
	default:
		return bucket
	}
}

func compactRouteLabel(label string) string {
	replacer := strings.NewReplacer(
		"电信", "", "联通", "", "移动", "",
		"[精品线路]", "", "[优质线路]", "", "[普通线路]", "",
		"普通线路", "直连", "精品线路", "", "优质线路", "",
		"[]", "", "  ", " ",
	)
	res := strings.TrimSpace(replacer.Replace(label))
	if res == "" {
		return label
	}
	return res
}

func shortUnit(u string) string {
	if u == "events/sec" {
		return "ev/s"
	}
	return u
}

func compactCount(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.1fk", v/1000)
	}
	return fmt.Sprintf("%.0f", v)
}
