package checkup

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
)

func writeNetworkInfoConsole(w io.Writer, section NetworkInfoSection) error {
	return writeNetworkInfoConsoleWithOptions(w, section, false)
}

func writeNetworkInfoConsoleWithOptions(w io.Writer, section NetworkInfoSection, verbose bool) error {
	if _, err := writeSectionBanner(w, SectionNetworkInfo); err != nil {
		return err
	}
	return writeNetworkInfoBodyWithOptions(w, section, verbose)
}

func writeNetworkInfoBody(w io.Writer, section NetworkInfoSection) error {
	return writeNetworkInfoBodyWithOptions(w, section, false)
}

// writeNetworkInfoBodyWithOptions prints clean human-focused network identity
// lines while hiding internal provider plumbing unless a provider failed or verbose is set.
func writeNetworkInfoBodyWithOptions(w io.Writer, section NetworkInfoSection, verbose bool) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if section.Result == nil {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"
	res := section.Result

	// 1. Public IPv4 / IPv6 clean summary lines
	for _, pub := range []*PublicIPIdentity{res.PublicIPv4, res.PublicIPv6} {
		if pub == nil {
			continue
		}
		asn := "-"
		if pub.ASN > 0 {
			asn = "AS" + strconv.FormatInt(pub.ASN, 10)
		}
		label := "  IPv4 出口  "
		if strings.Contains(pub.IPVersion, "6") {
			label = "  IPv6 出口  "
		}
		if !zh {
			label = fmt.Sprintf("  Public %-4s", strings.ToUpper(pub.IPVersion))
		}
		if _, err := fmt.Fprintf(w, "%s %s · %s %s · %s\n",
			label,
			defaultText(pub.IP, "-"),
			asn,
			defaultText(pub.Org, defaultText(pub.ISP, "-")),
			defaultText(pub.CountryCode, defaultText(pub.Country, "-")),
		); err != nil {
			return err
		}
	}

	// 2. Origin Verdict (Native / Broadcast / Anycast)
	if ov := res.OriginVerdict; ov != nil && ov.Kind != "" {
		dot := "●"
		if ov.Kind != netio.IPOriginNative {
			dot = "◐"
		}
		if _, err := fmt.Fprintf(w, "  %s    %s %s (%s)\n",
			i18n.T("report.ipOrigin.label"),
			dot,
			ov.DisplayLabel(),
			humanizeOriginReason(ov, zh),
		); err != nil {
			return err
		}
	}

	// 3. NAT & STUN concise human line
	if len(res.NAT) > 0 || res.STUNNAT != nil {
		var natParts []string
		for _, item := range res.NAT {
			if zh {
				switch item.Status {
				case "direct":
					natParts = append(natParts, fmt.Sprintf("%s 公网直连 (网卡直绑)", strings.ToUpper(item.IPVersion)))
				case "translated":
					natParts = append(natParts, fmt.Sprintf("%s NAT 转发 (内网 %s, translated)", strings.ToUpper(item.IPVersion), defaultText(item.LocalIP, "-")))
				default:
					natParts = append(natParts, fmt.Sprintf("%s %s", strings.ToUpper(item.IPVersion), item.Status))
				}
			} else {
				natParts = append(natParts, fmt.Sprintf("%s %s (%s)", strings.ToUpper(item.IPVersion), item.Status, defaultText(item.LocalIP, "direct")))
			}
		}
		if stun := res.STUNNAT; stun != nil && stun.NATType != "" {
			stunText := "STUN " + stun.NATType
			if stun.MappingBehavior != "" {
				stunText += " (" + stun.MappingBehavior + ")"
			}
			natParts = append(natParts, stunText)
		}
		if len(natParts) > 0 {
			lbl := "  NAT 架构   "
			if !zh {
				lbl = "  NAT Mode   "
			}
			if _, err := fmt.Fprintf(w, "%s %s\n", lbl, strings.Join(natParts, " · ")); err != nil {
				return err
			}
		}
	}

	// 4. BGP, RIR & Upstreams (concise human line + top upstreams)
	if bgp := res.IPBGP; bgp != nil && (bgp.ASN != "" || len(bgp.Relationships) > 0) {
		var bgpMeta []string
		if bgp.ASN != "" {
			bgpMeta = append(bgpMeta, strings.TrimSpace(bgp.ASN+" "+bgp.NetworkName))
		}
		if len(bgp.Prefixes) > 0 {
			bgpMeta = append(bgpMeta, bgp.Prefixes[0])
		}
		if bgp.RIR != "" {
			bgpMeta = append(bgpMeta, bgp.RIR)
		}
		if bgp.RegistrationDate != "" {
			if zh {
				bgpMeta = append(bgpMeta, "注册于 "+bgp.RegistrationDate)
			} else {
				bgpMeta = append(bgpMeta, "Reg "+bgp.RegistrationDate)
			}
		}
		if bgp.Tier1Upstreams > 0 {
			if zh {
				bgpMeta = append(bgpMeta, fmt.Sprintf("直连 %d 家 Tier-1 国际骨干", bgp.Tier1Upstreams))
			} else {
				bgpMeta = append(bgpMeta, fmt.Sprintf("%d Tier-1 upstreams", bgp.Tier1Upstreams))
			}
		}
		lbl := "  BGP 归属   "
		if !zh {
			lbl = "  BGP Route  "
		}
		if _, err := fmt.Fprintf(w, "%s %s\n", lbl, strings.Join(bgpMeta, " · ")); err != nil {
			return err
		}

		// Summarize upstreams/IXPs in 1-2 clean lines instead of a sprawling 20-row table!
		var upstreams, ixps []string
		for _, rel := range bgp.Relationships {
			tag := strings.TrimSpace(rel.ASN + " " + rel.Name)
			if rel.Tier1 {
				tag += "[T1]"
			}
			switch strings.ToLower(rel.Kind) {
			case "upstream", "transit":
				if len(upstreams) < 6 {
					upstreams = append(upstreams, tag)
				}
			case "ixp", "ix":
				if len(ixps) < 5 {
					ixps = append(ixps, defaultText(rel.Name, tag))
				}
			}
		}
		if len(upstreams) > 0 {
			uLbl := "  上游运营商 "
			if !zh {
				uLbl = "  Upstreams  "
			}
			if _, err := fmt.Fprintf(w, "%s %s\n", uLbl, strings.Join(upstreams, "  ·  ")); err != nil {
				return err
			}
		}
		if len(ixps) > 0 {
			xLbl := "  接入交换中心"
			if !zh {
				xLbl = "  IXP Peers  "
			}
			if _, err := fmt.Fprintf(w, "%s %s\n", xLbl, strings.Join(ixps, "  ·  ")); err != nil {
				return err
			}
		}
	}

	// 5. Active Neighbors & IPv6 Prefix
	if neighbors := res.CIDRNeighbors; neighbors != nil && (neighbors.SubnetActive > 0 || neighbors.PrefixActive > 0) {
		var parts []string
		if neighbors.SubnetActive > 0 {
			if zh {
				parts = append(parts, fmt.Sprintf("%s 同段活跃 %d/%d 台", neighbors.SubnetPrefix, neighbors.SubnetActive, neighbors.SubnetTotal))
			} else {
				parts = append(parts, fmt.Sprintf("%s active %d/%d", neighbors.SubnetPrefix, neighbors.SubnetActive, neighbors.SubnetTotal))
			}
		}
		if neighbors.PrefixActive > 0 && neighbors.AnnouncedPrefix != neighbors.SubnetPrefix {
			if zh {
				parts = append(parts, fmt.Sprintf("%s 宣告段活跃 %d/%d", neighbors.AnnouncedPrefix, neighbors.PrefixActive, neighbors.PrefixTotal))
			} else {
				parts = append(parts, fmt.Sprintf("%s announced %d/%d", neighbors.AnnouncedPrefix, neighbors.PrefixActive, neighbors.PrefixTotal))
			}
		}
		nLbl := "  同段邻居   "
		if !zh {
			nLbl = "  Neighbors  "
		}
		if _, err := fmt.Fprintf(w, "%s %s\n", nLbl, strings.Join(parts, " · ")); err != nil {
			return err
		}
	}
	if subnet := res.IPv6Subnet; subnet != nil && subnet.Status == "ok" && subnet.PrefixLength > 0 {
		sLbl := "  IPv6 分配  "
		if !zh {
			sLbl = "  IPv6 Block "
		}
		if _, err := fmt.Fprintf(w, "%s /%d (%s)\n", sLbl, subnet.PrefixLength, subnet.Address); err != nil {
			return err
		}
	}

	// 6. Only print failed providers (or all providers when verbose is true).
	var failedProviders []string
	for _, item := range res.Providers {
		if verbose || (item.Status != "ok" && item.Status != "skipped") {
			if item.Error != "" {
				failedProviders = append(failedProviders, fmt.Sprintf("%s (%s)", item.ID, item.Error))
			} else {
				failedProviders = append(failedProviders, fmt.Sprintf("%s=%s", item.ID, item.Status))
			}
		}
	}
	if len(failedProviders) > 0 {
		pLbl := "  异常探测源 "
		if !zh {
			pLbl = "  Providers  "
		}
		if _, err := fmt.Fprintf(w, "%s %s\n", pLbl, strings.Join(failedProviders, ", ")); err != nil {
			return err
		}
	}
	return nil
}

var telegramDCLocationsZH = map[string]string{
	"telegram_dc1": "DC1 美东(迈阿密)",
	"telegram_dc2": "DC2 欧洲(阿姆斯特丹)",
	"telegram_dc3": "DC3 美东(迈阿密)",
	"telegram_dc4": "DC4 欧洲(阿姆斯特丹)",
	"telegram_dc5": "DC5 亚太(新加坡)",
}

var telegramDCLocationsEN = map[string]string{
	"telegram_dc1": "DC1 Miami",
	"telegram_dc2": "DC2 Amsterdam",
	"telegram_dc3": "DC3 Miami",
	"telegram_dc4": "DC4 Amsterdam",
	"telegram_dc5": "DC5 Singapore",
}

func writeReachabilityConsole(w io.Writer, section ReachabilitySection) error {
	if _, err := writeSectionBanner(w, SectionReachability); err != nil {
		return err
	}
	return writeReachabilityBody(w, section)
}

// writeReachabilityBody renders websites and Telegram DCs as scannable human
// summaries (highlighting the lowest-latency Telegram DC) instead of an 8-column raw URL table.
func writeReachabilityBody(w io.Writer, section ReachabilitySection) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if len(section.Results) == 0 {
		return nil
	}
	zh := i18n.Lang() == "zh-CN"

	var webParts, tgParts []string
	bestTGName := ""
	bestTGMs := 0.0

	for _, item := range section.Results {
		ok := strings.EqualFold(item.Status, netio.ReachabilityStatusReachable)
		if item.Category == "telegram" {
			label := item.ID
			if zh {
				if v, found := telegramDCLocationsZH[item.ID]; found {
					label = v
				}
			} else if v, found := telegramDCLocationsEN[item.ID]; found {
				label = v
			}
			if ok {
				tgParts = append(tgParts, fmt.Sprintf("%s %.1f ms ✓", label, item.LatencyMs))
				if bestTGName == "" || (item.LatencyMs > 0 && item.LatencyMs < bestTGMs) {
					bestTGName = label
					bestTGMs = item.LatencyMs
				}
			} else {
				tgParts = append(tgParts, fmt.Sprintf("%s ✗(%s)", label, defaultText(item.Error, item.Status)))
			}
			continue
		}

		// Website targets: include endpoint in non-zh or compact title + endpoint domain
		title := strings.Title(item.ID)
		if !zh && item.Endpoint != "" {
			title = fmt.Sprintf("%s (%s)", item.ID, item.Endpoint)
		}
		if ok {
			webParts = append(webParts, fmt.Sprintf("%s %.1f ms ✓", title, item.LatencyMs))
		} else {
			webParts = append(webParts, fmt.Sprintf("%s ✗(%s)", title, defaultText(item.Error, item.Status)))
		}
	}

	if len(webParts) > 0 {
		lbl := "  国际站点   "
		if !zh {
			lbl = "  Websites   "
		}
		if _, err := fmt.Fprintf(w, "%s %s\n", lbl, strings.Join(webParts, "  ·  ")); err != nil {
			return err
		}
	}
	if len(tgParts) > 0 {
		lbl := "  Telegram   "
		bestSuffix := ""
		if bestTGName != "" {
			if zh {
				bestSuffix = fmt.Sprintf("  [最快: %s %.1f ms]", bestTGName, bestTGMs)
			} else {
				bestSuffix = fmt.Sprintf("  [Fastest: %s %.1f ms]", bestTGName, bestTGMs)
			}
		}
		if _, err := fmt.Fprintf(w, "%s %s%s\n", lbl, strings.Join(tgParts, "  ·  "), bestSuffix); err != nil {
			return err
		}
	}
	return nil
}
