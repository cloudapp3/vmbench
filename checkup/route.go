package checkup

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/nodecatalog"
)

// routeConfidenceInconclusive mirrors the stable machine-readable confidence
// token of the return-route classifier. Inconclusive evidence earns no display
// label, so callers fall back to observed carrier ASN evidence instead of
// showing a dead end.
const routeConfidenceInconclusive = "inconclusive"

// routeASNGrades grades the carrier backbone keys behind fallback line labels
// for display tone: >=3 marks premium/optimized backbones, 2 marks standard
// direct backbones (163, 4837, CMI/CMNET, CERNET, CSTNET).
var routeASNGrades = map[string]int{
	"AS4809a": 5, "AS58807": 5, "AS9929": 5,
	"AS4809b": 4, "AS23764": 3, "AS10099": 3,
	"AS4134": 2, "AS4837": 2, "AS9808": 2, "AS58453": 2,
	"AS4538": 2, "AS7497": 2,
}

// observedASNLineLabels maps carrier backbone keys to unified 4-tier display
// labels when falling back to raw ObservedASNs on legacy/inconclusive traces.
var observedASNLineLabels = map[string]string{
	"AS4809a": "电信CN2GIA [精品线路]",
	"AS4809b": "电信CN2GT [优化线路]",
	"AS23764": "电信CTGNET [优化线路]",
	"AS4134":  "电信163 [普通直连]",
	"AS9929":  "联通9929 [精品线路]",
	"AS10099": "联通CUG [优化线路]",
	"AS4837":  "联通4837 [普通直连]",
	"AS58807": "移动CMIN2 [精品线路]",
	"AS58453": "移动CMI [普通直连]",
	"AS9808":  "移动CMNET [普通直连]",
	"AS4538":  "教育网CERNET [普通直连]",
	"AS7497":  "科技网CSTNET [普通直连]",
}

func runRouteSection(ctx context.Context, opts Options, report *CheckupReport) {
	section := &report.Route
	section.Status = "running"
	section.StartedTime = time.Now().Unix()
	section.IPVersion = opts.IPVersion
	manifest, ok := catalogManifestForOptions(opts)
	if !ok {
		section.FinishTime = time.Now().Unix()
		section.Status = "error"
		section.Message = "resolved node catalog is required"
		return
	}
	targets := routeTargetsForManifest(manifest, section.RoutePresets, opts.IPVersion)
	results, err := netio.ProbeTracerouteTargets(ctx, targets)
	section.FinishTime = time.Now().Unix()
	if err != nil {
		section.Status = "error"
		section.Message = err.Error()
		return
	}
	// Initial hop-level classification; reconcileRouteSection re-evaluates with
	// host origin country and ChinaPing averages once Stage 2 finishes.
	netio.ClassifyTraceResults(ctx, results)
	section.Results = results
	section.Summary = DigestRoutesCanonical(results)
	section.Status, section.Message = summarizeRouteResults(results)
}

// reconcileRouteSection re-evaluates return-route classifications after
// concurrent Stage-2 sections finish so the VPS's resolved CountryCode and
// nationwide ChinaPing carrier averages can distinguish standard direct lines
// from geographic detours without race conditions or extra network requests.
func reconcileRouteSection(ctx context.Context, report *CheckupReport) {
	if report == nil || !report.Route.Enabled || len(report.Route.Results) == 0 {
		return
	}
	meta := buildRouteClassifyContext(*report)
	if meta.OriginCountry == "" && len(meta.CarrierPingAvgMs) == 0 {
		return
	}
	netio.ClassifyTraceResultsWithContext(ctx, report.Route.Results, meta)
	report.Route.Summary = DigestRoutesCanonical(report.Route.Results)
	report.Route.Status, report.Route.Message = summarizeRouteResults(report.Route.Results)
}

func buildRouteClassifyContext(report CheckupReport) netio.RouteClassifyContext {
	var meta netio.RouteClassifyContext
	if ni := report.NetworkInfo.Result; ni != nil {
		if ni.OriginVerdict != nil && strings.TrimSpace(ni.OriginVerdict.GeoCountry) != "" {
			meta.OriginCountry = strings.TrimSpace(ni.OriginVerdict.GeoCountry)
		} else if ni.PublicIPv4 != nil && strings.TrimSpace(ni.PublicIPv4.CountryCode) != "" {
			meta.OriginCountry = strings.TrimSpace(ni.PublicIPv4.CountryCode)
		} else if ni.PublicIPv6 != nil && strings.TrimSpace(ni.PublicIPv6.CountryCode) != "" {
			meta.OriginCountry = strings.TrimSpace(ni.PublicIPv6.CountryCode)
		}
	}
	if meta.OriginCountry == "" && report.IPQuality.Result != nil {
		iq := report.IPQuality.Result
		if iq.OriginVerdict != nil && strings.TrimSpace(iq.OriginVerdict.GeoCountry) != "" {
			meta.OriginCountry = strings.TrimSpace(iq.OriginVerdict.GeoCountry)
		} else if iq.BasicInfo != nil && strings.TrimSpace(iq.BasicInfo.CountryCode) != "" {
			meta.OriginCountry = strings.TrimSpace(iq.BasicInfo.CountryCode)
		}
	}
	if report.Ping.ProvinceMatrix != nil && len(report.Ping.ProvinceMatrix.CarrierAvgMs) > 0 {
		meta.CarrierPingAvgMs = report.Ping.ProvinceMatrix.CarrierAvgMs
	}
	return meta
}

func isBackboneConfirmedPartial(item netio.TraceProbeResult) bool {
	if item.EffectiveStatus() != netio.TraceStatusPartial {
		return false
	}
	if item.Classification == nil || item.Classification.Confidence != "confirmed" || item.Classification.Rank < 1 {
		return false
	}
	validHops := 0
	for _, h := range item.Hops {
		if h.IP != "" && !h.Timeout {
			validHops++
		}
	}
	return validHops >= 3
}

func summarizeRouteResults(results []netio.TraceProbeResult) (string, string) {
	if len(results) == 0 {
		return "error", "no traceroute targets selected"
	}
	reachedCount := 0
	backboneConfirmed := 0
	partialCount := 0
	errorCount := 0
	for _, item := range results {
		switch item.EffectiveStatus() {
		case netio.TraceStatusOK:
			reachedCount++
		case netio.TraceStatusPartial:
			if isBackboneConfirmedPartial(item) {
				backboneConfirmed++
			} else {
				partialCount++
			}
		default:
			errorCount++
		}
	}
	status := "partial"
	switch {
	case reachedCount+backboneConfirmed == len(results):
		status = "ok"
	case errorCount == len(results):
		status = "error"
	}
	message := fmt.Sprintf("%d/%d destinations reached", reachedCount, len(results))
	if backboneConfirmed > 0 {
		message += fmt.Sprintf("; %d backbone-confirmed", backboneConfirmed)
	}
	if partialCount > 0 {
		message += fmt.Sprintf("; %d partial", partialCount)
	}
	if errorCount > 0 {
		message += fmt.Sprintf("; %d errors", errorCount)
	}
	return status, message
}

func traceDestinationReachedText(value *bool) string {
	if value == nil {
		return "unknown"
	}
	if *value {
		return "yes"
	}
	return "no"
}

// RouteLineText renders the 4-tier return-route line label for one trace
// result. Confirmed/mixed classification labels win (legacy alignment
// whitespace collapsed); reports that predate classification or resolved
// inconclusively fall back to translating observed China-carrier ASNs; when
// neither exists a localized unknown-line label is returned.
func RouteLineText(result netio.TraceProbeResult) string {
	if label := classificationLineLabel(result.Classification); label != "" {
		return label
	}
	if labels := observedLineLabels(result.ObservedASNs); len(labels) > 0 {
		return strings.Join(labels, " ")
	}
	return i18n.T("report.checkup.route.unknownLine")
}

// RouteLineTone grades the return-route evidence for display color across
// console, HTML, webviewer, and TUI:
//   - "ok"    : premium ([精品线路], rank 5) or optimized ([优化线路], rank 3..4)
//   - "muted" : confirmed standard direct ([普通直连], rank 2)
//   - "err"   : confirmed detour ([绕路线路], rank 1 / detour=true)
//   - "warn"  : inconclusive or missing evidence
func RouteLineTone(result netio.TraceProbeResult) string {
	if label := classificationLineLabel(result.Classification); label != "" {
		switch {
		case result.Classification.Detour || result.Classification.Rank == 1:
			return "err"
		case result.Classification.Rank >= 3:
			return "ok"
		case result.Classification.Rank == 2:
			return "muted"
		default:
			return "warn"
		}
	}
	best := 0
	for _, key := range observedLineKeys(result.ObservedASNs) {
		if grade := routeASNGrades[key]; grade > best {
			best = grade
		}
	}
	switch {
	case best >= 3:
		return "ok"
	case best == 2:
		return "muted"
	default:
		return "warn"
	}
}

func classificationLineLabel(classification *netio.RouteClassification) string {
	if classification == nil || classification.Confidence == routeConfidenceInconclusive {
		return ""
	}
	if label := strings.Join(strings.Fields(classification.Label), " "); label != "" {
		return label
	}
	return strings.TrimSpace(classification.Code)
}

func observedLineLabels(asns []string) []string {
	keys := observedLineKeys(asns)
	labels := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		rawLabel := observedASNLineLabels[key]
		label := strings.Join(strings.Fields(rawLabel), " ")
		if label == "" {
			continue
		}
		if _, exists := seen[label]; exists {
			continue
		}
		seen[label] = struct{}{}
		labels = append(labels, label)
	}
	return labels
}

// observedLineKeys normalizes and orders observed China-carrier backbone ASNs,
// disambiguating AS4809+AS4134 (CN2 GT) vs AS4809 alone (CN2 GIA).
func observedLineKeys(asns []string) []string {
	seen := make(map[string]struct{}, len(asns))
	normalized := make([]string, 0, len(asns))
	for _, asn := range asns {
		asn = strings.ToUpper(strings.TrimSpace(asn))
		if asn == "" {
			continue
		}
		if _, exists := seen[asn]; exists {
			continue
		}
		seen[asn] = struct{}{}
		normalized = append(normalized, asn)
	}
	if len(normalized) == 0 {
		return nil
	}
	ordered := make([]string, 0, len(normalized)+1)
	if _, has4809 := seen["AS4809"]; has4809 {
		if _, has4134 := seen["AS4134"]; has4134 {
			ordered = append(ordered, "AS4809b")
		} else {
			ordered = append(ordered, "AS4809a")
		}
	}
	for _, asn := range normalized {
		if asn == "AS4809" {
			continue
		}
		ordered = append(ordered, asn)
	}
	return ordered
}

func routeConfidenceText(classification *netio.RouteClassification) string {
	if classification == nil || classification.Confidence == routeConfidenceInconclusive {
		return "-"
	}
	return classification.Confidence
}

func routeStatusText(item RouteRun) string {
	status := item.EffectiveStatus()
	if item.DestinationReached != nil && !*item.DestinationReached && status != netio.TraceStatusError {
		status += " (unreached)"
	}
	if message := strings.TrimSpace(item.Error); message != "" {
		status += ": " + message
	}
	return status
}

// isPremiumHostedRouteTarget identifies catalog nodes hosted inside premium
// carrier networks (AS4809 CN2, AS9929 CUII A-Net, AS58807 CMIN2). Tracing
// toward an endpoint hosted inside AS9929/AS4809/AS58807 forces trailing hops
// onto that premium network regardless of how real residential 163/4837/CMNET
// users are routed, so default return-route sweeps exclude them unless
// explicitly requested.
func isPremiumHostedRouteTarget(target netio.TraceTarget) bool {
	switch target.AS {
	case 4809, 9929, 58807:
		return true
	default:
		return false
	}
}

func routeTargetsForPresets(presets []string) []netio.TraceTarget {
	manifest, err := nodecatalog.Embedded()
	if err != nil {
		return nil
	}
	return routeTargetsForManifest(manifest, presets, "v4")
}

func routeTargetsForManifest(manifest nodecatalog.Manifest, presets []string, ipVersion string) []netio.TraceTarget {
	targets := netio.TraceTargetsFromManifest(manifest, ipVersion)
	includePremiumTargets := false
	cities := make(map[string]struct{}, len(presets))
	carriers := make(map[string]struct{}, len(presets))
	for _, preset := range presets {
		switch strings.ToLower(strings.TrimSpace(preset)) {
		case "gz":
			cities["guangzhou"] = struct{}{}
		case "bj":
			cities["beijing"] = struct{}{}
		case "sh":
			cities["shanghai"] = struct{}{}
		case "cd":
			cities["chengdu"] = struct{}{}
		case "cernet":
			carriers["cernet"] = struct{}{}
		case "cstnet":
			carriers["cstnet"] = struct{}{}
		case "premium", "all":
			includePremiumTargets = true
		}
	}
	filterByPreset := len(cities) > 0 || len(carriers) > 0
	out := make([]netio.TraceTarget, 0, len(targets))
	for _, target := range targets {
		if !includePremiumTargets && isPremiumHostedRouteTarget(target) {
			continue
		}
		if !filterByPreset {
			out = append(out, target)
			continue
		}
		_, cityMatch := cities[strings.ToLower(strings.TrimSpace(target.City))]
		_, carrierMatch := carriers[strings.ToLower(strings.TrimSpace(target.Carrier))]
		if cityMatch || carrierMatch {
			out = append(out, target)
		}
	}
	return out
}
