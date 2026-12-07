package netio

import (
	"strings"

	"github.com/cloudapp3/vmbench/i18n"
)

// Canonical IP origin classifications for VPS evaluation.
const (
	IPOriginNative    = "native"
	IPOriginBroadcast = "broadcast"
	IPOriginAnycast   = "anycast"
	IPOriginUnknown   = "unknown"
)

// IPOriginVerdict synthesizes an explicit Native vs. Broadcast vs. Anycast
// verdict by comparing observed geolocation country against RIR/RDAP/WHOIS
// registered allocation country and BGP anycast indicators.
type IPOriginVerdict struct {
	Kind            string `json:"kind"`                       // native | broadcast | anycast | unknown
	Confidence      string `json:"confidence,omitempty"`       // confirmed | likely | inconclusive
	GeoCountry      string `json:"geo_country,omitempty"`      // ISO-3166-1 alpha-2 geolocation country
	RegistryCountry string `json:"registry_country,omitempty"` // ISO-3166-1 alpha-2 RDAP/RIR country
	RIR             string `json:"rir,omitempty"`
	Anycast         bool   `json:"anycast,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// DisplayLabel returns the localized short label ("原生 IP" / "Native IP", etc.).
func (v *IPOriginVerdict) DisplayLabel() string {
	if v == nil {
		return i18n.T("report.ipOrigin.unknown")
	}
	switch v.Kind {
	case IPOriginNative:
		return i18n.T("report.ipOrigin.native")
	case IPOriginBroadcast:
		return i18n.T("report.ipOrigin.broadcast")
	case IPOriginAnycast:
		return i18n.T("report.ipOrigin.anycast")
	default:
		return i18n.T("report.ipOrigin.unknown")
	}
}

var knownAnycastASNs = map[int64]struct{}{
	13335: {}, // Cloudflare
	20940: {}, // Akamai
	54113: {}, // Fastly
	16509: {}, // AWS Global Accelerator / CloudFront edges when flagged
}

func normalizeCountryISO(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	if len(c) != 2 {
		return ""
	}
	for i := 0; i < 2; i++ {
		if c[i] < 'A' || c[i] > 'Z' {
			return ""
		}
	}
	// Regional RIR placeholders (EU for RIPE, AP for APNIC, ZZ for unknown)
	// are registry-wide umbrella codes rather than sovereign countries.
	switch c {
	case "EU", "AP", "ZZ", "XX":
		return ""
	}
	return c
}

// EvaluateIPOrigin derives an IPOriginVerdict from geolocation country,
// RDAP/RIR registration country, RIR name, ASN, and network name hints.
func EvaluateIPOrigin(geoCountry, registryCountry, rir string, asn int64, orgHint string, explicitAnycast bool) *IPOriginVerdict {
	geo := normalizeCountryISO(geoCountry)
	reg := normalizeCountryISO(registryCountry)
	rirClean := strings.TrimSpace(rir)
	lowerOrg := strings.ToLower(orgHint)

	isAnycast := explicitAnycast || strings.Contains(lowerOrg, "anycast")
	if !isAnycast && asn > 0 {
		if _, ok := knownAnycastASNs[asn]; ok && (geo != reg && reg != "") {
			isAnycast = true
		}
	}

	if isAnycast {
		reason := "BGP anycast prefix"
		if asn > 0 {
			reason = "AS" + formatInt64(asn) + " anycast prefix"
		}
		if reg != "" && geo != "" {
			reason += " (RDAP " + reg + ", Geo " + geo + ")"
		}
		return &IPOriginVerdict{
			Kind:            IPOriginAnycast,
			Confidence:      "confirmed",
			GeoCountry:      geo,
			RegistryCountry: reg,
			RIR:             rirClean,
			Anycast:         true,
			Reason:          reason,
		}
	}

	if geo == "" || reg == "" {
		reason := "insufficient RDAP/Geo country evidence"
		if geo != "" && reg == "" {
			reason = "Geo " + geo + ", RDAP country unavailable"
		} else if reg != "" && geo == "" {
			reason = "RDAP " + reg + ", Geo country unavailable"
		}
		return &IPOriginVerdict{
			Kind:            IPOriginUnknown,
			Confidence:      "inconclusive",
			GeoCountry:      geo,
			RegistryCountry: reg,
			RIR:             rirClean,
			Reason:          reason,
		}
	}

	prefix := "RDAP"
	if rirClean != "" {
		prefix = rirClean + " RDAP"
	}
	if geo == reg {
		return &IPOriginVerdict{
			Kind:            IPOriginNative,
			Confidence:      "confirmed",
			GeoCountry:      geo,
			RegistryCountry: reg,
			RIR:             rirClean,
			Reason:          prefix + " " + reg + " == Geo " + geo,
		}
	}
	return &IPOriginVerdict{
		Kind:            IPOriginBroadcast,
		Confidence:      "confirmed",
		GeoCountry:      geo,
		RegistryCountry: reg,
		RIR:             rirClean,
		Reason:          prefix + " " + reg + " != Geo " + geo,
	}
}

func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
