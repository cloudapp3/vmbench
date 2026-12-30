package netio

import (
	"embed"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// asnPrefixFS embeds the China carrier IPv6 prefix snapshots copied from
// oneclickvirt/backtrace v0.0.21 (Apache-2.0); see asnprefixes/README.md.
//
//go:embed asnprefixes/as*.txt
var asnPrefixFS embed.FS

type prefixASNRule struct {
	prefix netip.Prefix
	asn    string
}

type prefixGeoRule struct {
	prefix netip.Prefix
	region string // "US" | "EU" | "JP"
}

// rawHopASNv4Rules lists verified China carrier backbones (CT/CU/CM/CERNET/CSTNET),
// China carrier overseas POP ASNs (AS19174), and major regional/Tier-1 transit
// backbones (SoftBank/IIJ/KDDI/NTT/PCCW/Cogent/Arelion/Lumen/HE). Rules are
// automatically sorted by descending prefix length before lookup so specific
// allocations (such as AS58807 CMIN2 inside 223.118-120/16) always win.
var rawHopASNv4Rules = []prefixASNRule{
	// 电信 CN2 (AS4809) & CTGNet (AS23764) & 163 (AS4134)
	{mustPrefix("59.43.0.0/16"), "AS4809"},
	{mustPrefix("69.194.0.0/16"), "AS23764"},
	{mustPrefix("203.22.176.0/20"), "AS23764"},
	{mustPrefix("203.22.0.0/16"), "AS23764"},
	{mustPrefix("202.97.0.0/16"), "AS4134"},

	// 联通 9929 (CUII A网) & CUG (AS10099) & 美洲联通 (AS19174) & 169 (AS4837)
	{mustPrefix("218.105.0.0/16"), "AS9929"},
	{mustPrefix("210.51.0.0/16"), "AS9929"},
	{mustPrefix("210.14.160.0/19"), "AS9929"},
	{mustPrefix("202.77.0.0/16"), "AS10099"},
	{mustPrefix("43.252.0.0/16"), "AS10099"},
	{mustPrefix("61.14.0.0/16"), "AS10099"},
	{mustPrefix("162.219.32.0/21"), "AS10099"},
	{mustPrefix("162.219.80.0/21"), "AS10099"},
	{mustPrefix("203.160.64.0/19"), "AS10099"},
	{mustPrefix("118.26.144.0/20"), "AS10099"},
	{mustPrefix("119.252.136.0/21"), "AS10099"},
	{mustPrefix("103.107.88.0/22"), "AS10099"},
	{mustPrefix("46.19.160.0/21"), "AS10099"},
	{mustPrefix("38.69.152.0/24"), "AS10099"},
	{mustPrefix("207.254.176.0/20"), "AS19174"},
	{mustPrefix("199.102.92.0/22"), "AS19174"},
	{mustPrefix("219.158.0.0/16"), "AS4837"},

	// 移动 CMIN2 (AS58807, BGP 独立宣告子网) — 置于 AS58453 /16 之上最长前缀匹配
	{mustPrefix("223.118.32.0/21"), "AS58807"},
	{mustPrefix("223.119.8.0/21"), "AS58807"},
	{mustPrefix("223.119.26.0/23"), "AS58807"},
	{mustPrefix("223.119.28.0/23"), "AS58807"},
	{mustPrefix("223.119.32.0/22"), "AS58807"},
	{mustPrefix("223.119.36.0/23"), "AS58807"},
	{mustPrefix("223.119.74.0/23"), "AS58807"},
	{mustPrefix("223.119.88.0/23"), "AS58807"},
	{mustPrefix("223.119.100.0/24"), "AS58807"},
	{mustPrefix("223.119.252.0/23"), "AS58807"},
	{mustPrefix("223.120.128.0/17"), "AS58807"},

	// 移动 CMI 普通国际网 (AS58453) & CMNET 国内骨干网 (AS9808)
	{mustPrefix("223.118.0.0/16"), "AS58453"},
	{mustPrefix("223.119.0.0/16"), "AS58453"},
	{mustPrefix("223.120.0.0/16"), "AS58453"},
	{mustPrefix("223.121.0.0/16"), "AS58453"},
	{mustPrefix("221.176.0.0/13"), "AS9808"},
	{mustPrefix("221.183.0.0/16"), "AS9808"},
	{mustPrefix("111.24.0.0/16"), "AS9808"},

	// 教育网 CERNET (AS4538)
	{mustPrefix("202.112.0.0/13"), "AS4538"},
	{mustPrefix("202.120.0.0/15"), "AS4538"},
	{mustPrefix("202.38.64.0/18"), "AS4538"},
	{mustPrefix("202.38.128.0/17"), "AS4538"},
	{mustPrefix("210.25.0.0/16"), "AS4538"},
	{mustPrefix("210.26.0.0/15"), "AS4538"},
	{mustPrefix("210.28.0.0/14"), "AS4538"},
	{mustPrefix("210.32.0.0/12"), "AS4538"},
	{mustPrefix("101.4.0.0/14"), "AS4538"},
	{mustPrefix("118.228.0.0/14"), "AS4538"},
	{mustPrefix("166.111.0.0/16"), "AS4538"},
	{mustPrefix("162.105.0.0/16"), "AS4538"},
	{mustPrefix("59.66.0.0/16"), "AS4538"},

	// 科技网 CSTNET (AS7497)
	{mustPrefix("159.226.0.0/16"), "AS7497"},
	{mustPrefix("210.72.0.0/14"), "AS7497"},
	{mustPrefix("210.77.0.0/16"), "AS7497"},
	{mustPrefix("202.127.0.0/16"), "AS7497"},
	{mustPrefix("203.175.128.0/18"), "AS7497"},

	// 日本优质商业直连上游: SoftBank BBTEC (AS17676) & IIJ (AS2497) & KDDI (AS2516)
	{mustPrefix("221.96.0.0/12"), "AS17676"},
	{mustPrefix("221.64.0.0/11"), "AS17676"},
	{mustPrefix("221.48.0.0/12"), "AS17676"},
	{mustPrefix("221.16.0.0/12"), "AS17676"},
	{mustPrefix("126.114.0.0/16"), "AS17676"},
	{mustPrefix("126.144.0.0/15"), "AS17676"},
	{mustPrefix("126.208.0.0/16"), "AS17676"},
	{mustPrefix("126.241.0.0/16"), "AS17676"},
	{mustPrefix("126.248.0.0/14"), "AS17676"},
	{mustPrefix("58.138.0.0/17"), "AS2497"},
	{mustPrefix("58.138.128.0/18"), "AS2497"},
	{mustPrefix("202.232.0.0/16"), "AS2497"},
	{mustPrefix("210.128.0.0/16"), "AS2497"},
	{mustPrefix("210.130.0.0/16"), "AS2497"},
	{mustPrefix("210.138.0.0/16"), "AS2497"},
	{mustPrefix("133.236.0.0/16"), "AS2497"},
	{mustPrefix("202.32.0.0/16"), "AS2497"},
	{mustPrefix("106.187.0.0/16"), "AS2516"},

	// 常见国际 Tier-1 / Transit 骨干: NTT (AS2914), Cogent (AS174), Arelion (AS1299),
	// Lumen (AS3356), Hurricane Electric (AS6939), PCCW (AS3491)
	{mustPrefix("129.250.0.0/16"), "AS2914"},
	{mustPrefix("154.54.0.0/16"), "AS174"},
	{mustPrefix("38.104.0.0/14"), "AS174"},
	{mustPrefix("38.140.0.0/14"), "AS174"},
	{mustPrefix("62.115.0.0/16"), "AS1299"},
	{mustPrefix("4.68.0.0/15"), "AS3356"},
	{mustPrefix("184.104.0.0/15"), "AS6939"},
	{mustPrefix("72.52.64.0/18"), "AS6939"},
	{mustPrefix("63.218.0.0/16"), "AS3491"},
	{mustPrefix("63.223.0.0/16"), "AS3491"},
}

// extraHopASNv6Rules supplements embedded China carrier snapshots with major
// international transit IPv6 backbones for intermediate hop visibility.
var extraHopASNv6Rules = []prefixASNRule{
	{mustPrefix("2400:2410::/32"), "AS17676"}, // SoftBank BBTEC
	{mustPrefix("2001:240::/32"), "AS2497"},   // IIJ
	{mustPrefix("2001:268::/32"), "AS2516"},   // KDDI
	{mustPrefix("2001:218::/32"), "AS2914"},   // NTT Global
	{mustPrefix("2001:418::/32"), "AS2914"},   // NTT America
	{mustPrefix("2001:550::/32"), "AS174"},    // Cogent
	{mustPrefix("2001:2000::/19"), "AS1299"},  // Arelion / Telia
	{mustPrefix("2001:1900::/32"), "AS3356"},  // Lumen
	{mustPrefix("2001:470::/32"), "AS6939"},   // Hurricane Electric
}

// hopGeoHintRules maps verified overseas China-carrier POPs to their physical
// continent/region so Asia-Pacific or European routes detouring via US/EU/JP
// POPs can be pinpointed offline without guessing. Note that 218.30.48.0/21
// (CHINANET-US LAX/SJC peering handoff) is intentionally kept out of HopASN's
// domestic AS4134 rules so legitimate US-West CN2 GIA paths (218.30.48.x ->
// 59.43.x.x) are never misclassified as CN2 GT.
var hopGeoHintRules = []prefixGeoRule{
	{mustPrefix("218.30.48.0/21"), "US"},   // CHINANET-US (San Jose / Los Angeles / NY)
	{mustPrefix("2605:9d80::/32"), "US"},   // China Telecom Americas IPv6 POP
	{mustPrefix("207.254.176.0/20"), "US"}, // AS19174 China Unicom Americas
	{mustPrefix("199.102.92.0/22"), "US"},  // AS19174 China Unicom Americas
	{mustPrefix("118.26.149.0/24"), "US"},  // AS10099 CUG US POP
	{mustPrefix("38.69.152.0/24"), "US"},   // AS10099 CUG US POP
	{mustPrefix("223.119.74.0/23"), "US"},  // AS58807 CMIN2 US POP
	{mustPrefix("223.119.88.0/23"), "EU"},  // AS58807 CMIN2 Germany POP
	{mustPrefix("46.19.162.0/23"), "EU"},   // AS10099 CUG UK POP
	{mustPrefix("46.19.164.0/23"), "EU"},   // AS10099 CUG UK POP
	{mustPrefix("223.119.28.0/23"), "JP"},  // AS58807 CMIN2 Japan POP
	{mustPrefix("203.160.66.0/24"), "JP"},  // AS10099 CUG Japan POP
	{mustPrefix("206.52.7.0/24"), "JP"},    // AS10099 CUG Japan POP
	{mustPrefix("43.251.13.0/24"), "JP"},   // AS10099 CUG Japan POP
}

var (
	hopASNv4Once  sync.Once
	hopASNv4Rules []prefixASNRule
)

func sortedHopASNv4Rules() []prefixASNRule {
	hopASNv4Once.Do(func() {
		hopASNv4Rules = append([]prefixASNRule(nil), rawHopASNv4Rules...)
		sort.SliceStable(hopASNv4Rules, func(i, j int) bool {
			return hopASNv4Rules[i].prefix.Bits() > hopASNv4Rules[j].prefix.Bits()
		})
	})
	return hopASNv4Rules
}

type asnPrefixIndex struct {
	once  sync.Once
	rules []prefixASNRule
}

var hopASNv6Index asnPrefixIndex

// load builds the IPv6 longest-prefix index once. Unparseable lines are skipped
// so a refreshed snapshot can never break annotation at runtime.
func (idx *asnPrefixIndex) load() {
	idx.once.Do(func() {
		rules := append([]prefixASNRule(nil), extraHopASNv6Rules...)
		entries, err := asnPrefixFS.ReadDir("asnprefixes")
		if err == nil {
			for _, entry := range entries {
				name := entry.Name()
				if !strings.HasPrefix(name, "as") || !strings.HasSuffix(name, ".txt") {
					continue
				}
				asn := strings.ToUpper(strings.TrimSuffix(name, ".txt"))
				data, err := asnPrefixFS.ReadFile("asnprefixes/" + name)
				if err != nil {
					continue
				}
				for _, line := range strings.Split(string(data), "\n") {
					line = strings.TrimSpace(line)
					if line == "" || strings.HasPrefix(line, "#") {
						continue
					}
					prefix, ok := parseIPv6PrefixLine(line)
					if !ok {
						continue
					}
					rules = append(rules, prefixASNRule{prefix: prefix, asn: asn})
				}
			}
		}
		sort.SliceStable(rules, func(i, j int) bool {
			if rules[i].prefix.Bits() != rules[j].prefix.Bits() {
				return rules[i].prefix.Bits() > rules[j].prefix.Bits()
			}
			return rules[i].asn < rules[j].asn
		})
		idx.rules = rules
	})
}

func parseIPv6PrefixLine(line string) (netip.Prefix, bool) {
	if strings.Contains(line, "/") {
		p, err := netip.ParsePrefix(line)
		if err != nil || p.Addr().Is4() || p.Addr().Is4In6() {
			return netip.Prefix{}, false
		}
		return p.Masked(), true
	}
	trimmed := strings.TrimSuffix(line, ":")
	if trimmed == "" || strings.Contains(trimmed, "::") {
		return netip.Prefix{}, false
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) == 0 || len(parts) > 7 {
		return netip.Prefix{}, false
	}
	p, err := netip.ParsePrefix(trimmed + "::/" + strconvItoa(len(parts)*16))
	if err != nil || p.Addr().Is4() || p.Addr().Is4In6() {
		return netip.Prefix{}, false
	}
	return p.Masked(), true
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// HopASN annotates one traceroute hop IP with a verified China carrier or
// major international transit backbone ASN using longest-prefix match.
func HopASN(ipStr string) string {
	address, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() {
		return ""
	}
	address = address.Unmap()
	if address.Is4() {
		for _, rule := range sortedHopASNv4Rules() {
			if rule.prefix.Contains(address) {
				return rule.asn
			}
		}
		return ""
	}
	hopASNv6Index.load()
	for _, rule := range hopASNv6Index.rules {
		if rule.prefix.Contains(address) {
			return rule.asn
		}
	}
	return ""
}

// HopGeoHint returns a verified overseas region code ("US", "EU", "JP") when a
// hop IP falls inside a known overseas China-carrier POP or Japan-domestic
// carrier block, or "" when unknown.
func HopGeoHint(ipStr string) string {
	address, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() {
		return ""
	}
	address = address.Unmap()
	for _, rule := range hopGeoHintRules {
		if rule.prefix.Contains(address) {
			return rule.region
		}
	}
	switch HopASN(ipStr) {
	case "AS17676", "AS2497", "AS2516":
		return "JP"
	case "AS19174":
		return "US"
	default:
		return ""
	}
}

func mustPrefix(value string) netip.Prefix {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		panic("hopasn: invalid static prefix " + value)
	}
	return prefix
}
