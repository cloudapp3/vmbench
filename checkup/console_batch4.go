package checkup

import (
	"fmt"
	"io"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/textgrid"
)

func formatProvinceCell(cell *netio.ProvinceCellResult) string {
	if cell == nil || cell.Status != "ok" {
		return "-"
	}
	if cell.PacketLoss > 0.5 {
		return fmt.Sprintf("%.1fms(%.0f%%)", cell.AvgLatencyMs, cell.PacketLoss)
	}
	return fmt.Sprintf("%.1fms", cell.AvgLatencyMs)
}

func formatCompactProvinceCell(cell *netio.ProvinceCellResult) string {
	if cell == nil || cell.Status != "ok" {
		return "-"
	}
	if cell.PacketLoss > 0.5 {
		return fmt.Sprintf("%.0fms(%.0f%%)", cell.AvgLatencyMs, cell.PacketLoss)
	}
	return fmt.Sprintf("%.0fms", cell.AvgLatencyMs)
}

func formatProvinceTriplet(row netio.ProvinceMatrixRow) string {
	return fmt.Sprintf("%s / %s / %s",
		formatCompactProvinceCell(row.CT),
		formatCompactProvinceCell(row.CU),
		formatCompactProvinceCell(row.CM),
	)
}

func provinceDisplayName(row netio.ProvinceMatrixRow) string {
	if i18n.Lang() == "zh-CN" {
		return defaultText(row.NameZH, row.Code)
	}
	return defaultText(row.NameEN, row.Code)
}

// WriteProvinceMatrix renders the 31-province x 3-carrier large-packet
// delay matrix in a compact 2-column side-by-side layout (16 lines instead of
// 33 lines!) preceded by a clear nationwide 3-carrier average summary line.
func WriteProvinceMatrix(w io.Writer, matrix *netio.ProvincePingMatrix) error {
	return WriteProvinceMatrixWithWidth(w, matrix, textgrid.StdoutWidth(w))
}

// WriteProvinceMatrixWithWidth fits the matrix to a terminal or TUI card.
// A width of zero selects the full layout for document exports.
func WriteProvinceMatrixWithWidth(w io.Writer, matrix *netio.ProvincePingMatrix, width int) error {
	return writeProvinceMatrix(w, matrix, width, false)
}

func writeProvinceMatrix(w io.Writer, matrix *netio.ProvincePingMatrix, width int, verbose bool) error {
	if matrix == nil || len(matrix.Rows) == 0 {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"

	// 1. Top nationwide 3-carrier average line
	var avgParts []string
	if v, ok := matrix.CarrierAvgMs["ct"]; ok && v > 0 {
		if zh {
			avgParts = append(avgParts, fmt.Sprintf("电信均值 %.1f ms", v))
		} else {
			avgParts = append(avgParts, fmt.Sprintf("CT avg %.1f ms", v))
		}
	}
	if v, ok := matrix.CarrierAvgMs["cu"]; ok && v > 0 {
		if zh {
			avgParts = append(avgParts, fmt.Sprintf("联通均值 %.1f ms", v))
		} else {
			avgParts = append(avgParts, fmt.Sprintf("CU avg %.1f ms", v))
		}
	}
	if v, ok := matrix.CarrierAvgMs["cm"]; ok && v > 0 {
		if zh {
			avgParts = append(avgParts, fmt.Sprintf("移动均值 %.1f ms", v))
		} else {
			avgParts = append(avgParts, fmt.Sprintf("CM avg %.1f ms", v))
		}
	}
	summaryTail := strings.Join(avgParts, " · ")
	if summaryTail != "" {
		summaryTail = " — " + summaryTail
	}
	if _, err := fmt.Fprintf(w, "\n  [%s · %s · %dB · %d/%d]%s\n",
		i18n.T("report.ping.provinceTitle"),
		strings.ToUpper(defaultText(matrix.IPFamily, "v4")),
		matrix.PayloadBytes,
		matrix.OKCells,
		matrix.TotalCells,
		summaryTail,
	); err != nil {
		return err
	}

	// Narrow terminal (< 84 cols) or < 4 provinces: clean 4-column single list.
	if verbose || (width > 0 && width < 84) || len(matrix.Rows) < 4 {
		headers := []string{
			i18n.T("report.ping.col.province"),
			i18n.T("report.ping.col.ct"),
			i18n.T("report.ping.col.cu"),
			i18n.T("report.ping.col.cm"),
		}
		if verbose {
			headers = append(headers, i18n.T("report.ping.col.probeMode"))
		}
		rows := make([][]string, 0, len(matrix.Rows))
		for _, r := range matrix.Rows {
			if verbose {
				rows = append(rows, []string{provinceDisplayName(r), formatProvinceCell(r.CT),
					formatProvinceCell(r.CU), formatProvinceCell(r.CM), r.DominantProtocol()})
				continue
			}
			rows = append(rows, []string{
				provinceDisplayName(r),
				formatCompactProvinceCell(r.CT),
				formatCompactProvinceCell(r.CU),
				formatCompactProvinceCell(r.CM),
			})
		}
		return writeGrid(w, headers, rows)
	}

	// Standard/Wide terminal & Markdown: 2-Column Side-by-Side Matrix (<= 5 columns!)
	// Cuts vertical height in half (31 provinces -> 16 compact rows).
	var headers []string
	if zh {
		headers = []string{"省份", "电信 / 联通 / 移动", "│", "省份", "电信 / 联通 / 移动"}
	} else {
		headers = []string{"Province", "CT / CU / CM", "│", "Province", "CT / CU / CM"}
	}
	half := (len(matrix.Rows) + 1) / 2
	rows := make([][]string, 0, half)
	for i := 0; i < half; i++ {
		left := matrix.Rows[i]
		rightProv := ""
		rightVals := ""
		if j := i + half; j < len(matrix.Rows) {
			right := matrix.Rows[j]
			rightProv = provinceDisplayName(right)
			rightVals = formatProvinceTriplet(right)
		}
		rows = append(rows, []string{
			provinceDisplayName(left),
			formatProvinceTriplet(left),
			"│",
			rightProv,
			rightVals,
		})
	}
	return writeGrid(w, headers, rows)
}

func usageCategoryLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case netio.IPUsageISP:
		return i18n.T("report.ipUsage.isp")
	case netio.IPUsageHosting:
		return i18n.T("report.ipUsage.hosting")
	case netio.IPUsageBusiness:
		return i18n.T("report.ipUsage.business")
	case netio.IPUsageEducation:
		return i18n.T("report.ipUsage.education")
	case netio.IPUsageGovernment:
		return i18n.T("report.ipUsage.government")
	case netio.IPUsageMobile:
		return i18n.T("report.ipUsage.mobile")
	default:
		return i18n.T("report.ipOrigin.unknown")
	}
}

func usageShortTag(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case netio.IPUsageISP:
		return "ISP"
	case netio.IPUsageHosting:
		return "Hosting"
	case netio.IPUsageBusiness:
		return "Business"
	case netio.IPUsageEducation:
		return "Edu"
	case netio.IPUsageGovernment:
		return "Gov"
	case netio.IPUsageMobile:
		return "Mobile"
	default:
		return "-"
	}
}

func usageHumanTag(kind string, zh bool) string {
	if !zh {
		return usageShortTag(kind)
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case netio.IPUsageISP:
		return "家宽/运营商"
	case netio.IPUsageHosting:
		return "机房托管"
	case netio.IPUsageBusiness:
		return "企业商宽"
	case netio.IPUsageEducation:
		return "教育科研"
	case netio.IPUsageGovernment:
		return "政务机构"
	case netio.IPUsageMobile:
		return "蜂窝移动"
	default:
		return "-"
	}
}

func usageMatchLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "consistent":
		return i18n.T("report.ipUsage.matchConsistent")
	case "mismatch":
		return i18n.T("report.ipUsage.matchMismatch")
	default:
		return i18n.T("report.ipUsage.matchPartial")
	}
}

func formatDBFactors(db netio.IPDatabaseAssessment) string {
	zh := i18n.Lang() == "zh-CN"
	if db.Status == "not_listed" {
		if zh {
			return "未收录该自治域"
		}
		return "ASN not listed"
	}
	if db.Status != "ok" {
		return defaultText(db.Message, db.Status)
	}
	var flags []string
	pick := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	if db.Proxy != nil && *db.Proxy {
		flags = append(flags, pick("代理", "Proxy"))
	}
	if db.VPN != nil && *db.VPN {
		flags = append(flags, "VPN")
	}
	if db.Tor != nil && *db.Tor {
		flags = append(flags, "Tor")
	}
	if db.Relay != nil && *db.Relay {
		flags = append(flags, pick("中继", "Relay"))
	}
	if db.Hosting != nil && *db.Hosting {
		flags = append(flags, pick("机房托管", "Hosting"))
	}
	if db.Abuser != nil && *db.Abuser {
		flags = append(flags, pick("滥用记录", "Abuser"))
	}
	if len(flags) == 0 {
		return "-"
	}
	return strings.Join(flags, ", ")
}

func formatDBUsagePair(db netio.IPDatabaseAssessment) string {
	if db.Status != "ok" {
		return "-"
	}
	zh := i18n.Lang() == "zh-CN"
	a := usageHumanTag(db.ASNType, zh)
	c := usageHumanTag(db.CompanyType, zh)
	if a == "-" && c == "-" {
		return "-"
	}
	if c == "-" {
		return "ASN: " + a
	}
	if a == "-" {
		if zh {
			return "主体: " + c
		}
		return "Org: " + c
	}
	return a + " / " + c
}

func humanizeDBScoreCell(db netio.IPDatabaseAssessment, zh bool) string {
	if db.Status == "not_listed" {
		if zh {
			return "· 未收录"
		}
		return "· Not listed"
	}
	if db.Status != "ok" {
		if zh && db.Status == "rate_limited" {
			return "· 接口限流"
		}
		return "· " + db.Status
	}
	raw := strings.TrimSpace(db.Score)
	if !zh {
		return defaultText(raw, "ok")
	}
	switch strings.ToLower(raw) {
	case "clean":
		return "● 正常"
	case "datacenter", "hosting":
		return "◐ 机房段"
	case "anonymous":
		return "◐ 匿名/代理标记"
	case "proxy":
		return "◐ 代理标记"
	case "0 attacks":
		return "● 0 次攻击举报"
	}
	if strings.HasSuffix(raw, " attacks") {
		n := strings.TrimSuffix(raw, " attacks")
		return "◐ " + n + " 次攻击记录"
	}
	if strings.Contains(raw, "/100") {
		dot := "● "
		if db.RiskLevel == "medium" {
			dot = "◐ "
		} else if db.RiskLevel == "high" || db.RiskLevel == "very_high" {
			dot = "○ "
		}
		return dot + humanizeScamScore(raw, true)
	}
	return defaultText(raw, "● 正常")
}

// WriteIPQualityMultiDB renders usage classifications and provider evidence.
func WriteIPQualityMultiDB(w io.Writer, result *netio.IPQualityResult) error {
	if result == nil {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	if u := result.Usage; u != nil && (u.ASNType != netio.IPUsageUnknown || u.CompanyType != netio.IPUsageUnknown) {
		dot := "●"
		if !u.Consistent {
			dot = "◐"
		}
		if _, err := fmt.Fprintf(w, "  %s   %s %s = %s · %s = %s [%s]\n",
			i18n.T("report.ipUsage.label"),
			dot,
			i18n.T("report.ipUsage.asnType"),
			usageCategoryLabel(u.ASNType),
			i18n.T("report.ipUsage.companyType"),
			usageCategoryLabel(u.CompanyType),
			usageMatchLabel(u.MatchStatus),
		); err != nil {
			return err
		}
	}

	// Hide PeeringDB row when not_listed so users don't see meaningless "not listed" rows.
	visibleDBs := make([]netio.IPDatabaseAssessment, 0, len(result.Databases))
	for _, db := range result.Databases {
		if db.Database == "PeeringDB" && db.Status == "not_listed" {
			continue
		}
		visibleDBs = append(visibleDBs, db)
	}

	if len(visibleDBs) > 0 {
		headers := []string{
			i18n.T("report.ipMultiDB.col.db"),
			i18n.T("report.ipMultiDB.col.score"),
			i18n.T("report.ipMultiDB.col.usage"),
			i18n.T("report.ipMultiDB.col.factors"),
			i18n.T("report.checkup.col.country"),
		}
		rows := make([][]string, 0, len(visibleDBs))
		for _, db := range visibleDBs {
			rows = append(rows, []string{
				db.Database,
				humanizeDBScoreCell(db, zh),
				formatDBUsagePair(db),
				formatDBFactors(db),
				defaultText(db.CountryCode, "-"),
			})
		}
		if err := writeGrid(w, headers, rows); err != nil {
			return err
		}
	}

	if rf := result.RiskFactors; rf != nil && len(rf.ExternalBlacklists) > 0 {
		lbl := "  命中黑名单 "
		if !zh {
			lbl = "  Blacklists "
		}
		if _, err := fmt.Fprintf(w, "%s ○ %s\n", lbl, strings.Join(rf.ExternalBlacklists, ", ")); err != nil {
			return err
		}
	} else if result.RiskSummary != nil && result.RiskSummary.DNSBLSupported && result.RiskSummary.DNSBLListedCount == 0 {
		if zh {
			_, _ = fmt.Fprintln(w, "  邮件黑名单 ● Spamhaus / SpamCop / SORBS 三大核心库均未命中")
		} else {
			_, _ = fmt.Fprintln(w, "  DNSBL      ● Clean across Spamhaus / SpamCop / SORBS")
		}
	}
	return nil
}
