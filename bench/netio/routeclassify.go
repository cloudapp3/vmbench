package netio

import (
	"fmt"
	"strings"
)

// RouteClassification is the deterministic China-carrier return-route
// classification derived from vmbench's HopASN, HopGeoHint, and RTT evidence.
// Code and Confidence remain backward-compatible; Tier, Detour, and TransitASN
// expose the 4-tier verdict (premium / optimized / direct / detour).
type RouteClassification struct {
	Code       string `json:"code"`
	Label      string `json:"label"`
	Confidence string `json:"confidence"`
	Rank       int    `json:"rank"`
	Tier       string `json:"tier,omitempty"`
	Detour     bool   `json:"detour,omitempty"`
	TransitASN string `json:"transit_asn,omitempty"`
	Evidence   string `json:"evidence"`
}

const (
	routeConfidenceConfirmed    = "confirmed"
	routeConfidenceMixed        = "mixed"
	routeConfidenceInconclusive = "inconclusive"
)

// Route classification tiers and display ranks:
//
//	5 = 精品线路 (premium: CN2 GIA, CTG GIA, CU 9929, CM CMIN2)
//	4 = 优化线路-高阶 (optimized: CN2 GT, cross-carrier borrow via 9929/CMIN2/CN2)
//	3 = 优化线路-直连 (optimized: CTG->163, CUG->4837, SoftBank/IIJ direct, or mixed)
//	2 = 普通直连 (direct: non-detour 163, 4837, CMI/CMNET, CERNET, CSTNET)
//	1 = 绕路线路 (detour: trans-oceanic / cross-regional detour into China)
//	0 = 证据不足 (inconclusive)
const (
	routeRankPremium      = 5
	routeRankOptimizedTop = 4
	routeRankQuality      = 3
	routeRankOrdinary     = 2
	routeRankDetour       = 1
	routeRankNone         = 0

	RouteTierPremium      = "premium"
	RouteTierOptimized    = "optimized"
	RouteTierDirect       = "direct"
	RouteTierDetour       = "detour"
	RouteTierInconclusive = "inconclusive"
)

func classifyReturnRoute(carrier string, hops []Hop) RouteClassification {
	return classifyReturnRouteWithContext(TraceTarget{Carrier: carrier}, "", hops, nil, RouteClassifyContext{})
}

func classifyReturnRouteWithContext(target TraceTarget, resolvedTarget string, hops []Hop, reached *bool, meta RouteClassifyContext) RouteClassification {
	carrier := normalizeRouteCarrier(target.Carrier)
	evidence := newRouteHopEvidence(hops, resolvedTarget)
	carrierPing := lookupCarrierPingAvg(meta.CarrierPingAvgMs, carrier)
	destReached := reached == nil || *reached
	detour := detectRouteDetour(meta.OriginCountry, evidence, carrierPing, destReached)

	switch carrier {
	case "CT":
		return classifyTelecomRoute(target, evidence, detour)
	case "CU":
		return classifyUnicomRoute(target, evidence, detour)
	case "CM":
		return classifyMobileRoute(target, evidence, detour)
	case "CERNET":
		return classifyCERNETRoute(evidence, detour)
	case "CSTNET":
		return classifyCSTNETRoute(evidence, detour)
	default:
		return inconclusiveRoute("unknown_carrier", "线路证据不足", "unknown carrier")
	}
}

func classifyCERNETRoute(evidence routeHopEvidence, detour routeDetourVerdict) RouteClassification {
	if evidence.hasBackboneCarriage("AS4538") {
		return finalizeOrdinaryOrDetour("cernet_4538", "教育网CERNET", "AS4538 backbone hops present", evidence, detour, false)
	}
	if evidence.count("AS4538") == 1 {
		return inconclusiveRoute("cernet_destination_only", "仅见教育网目的网", "only destination AS4538 hop observed")
	}
	return inconclusiveRoute("cernet_unknown", "未见教育网骨干", "AS4538 is absent")
}

func classifyCSTNETRoute(evidence routeHopEvidence, detour routeDetourVerdict) RouteClassification {
	if evidence.hasBackboneCarriage("AS7497") {
		return finalizeOrdinaryOrDetour("cstnet_7497", "科技网CSTNET", "AS7497 backbone hops present", evidence, detour, false)
	}
	if evidence.count("AS7497") == 1 {
		return inconclusiveRoute("cstnet_destination_only", "仅见科技网目的网", "only destination AS7497 hop observed")
	}
	return inconclusiveRoute("cstnet_unknown", "未见科技网骨干", "AS7497 is absent")
}

func classifyTelecomRoute(target TraceTarget, evidence routeHopEvidence, detour routeDetourVerdict) RouteClassification {
	destOnCN2 := target.AS == 4809 || evidence.destASN == "AS4809"
	cn2Total := evidence.count("AS4809")
	cn2Carriage := evidence.carriageCount("AS4809")
	ctgTotal := evidence.count("AS23764")
	ct163Total := evidence.count("AS4134")
	first4809 := evidence.first("AS4809")
	first4134 := evidence.first("AS4134")

	// 1. CN2 / CTGNet GIA family
	if cn2Total > 0 {
		// Domestic 163 appearing ahead of CN2 is CN2 GT.
		if first4134 >= 0 && first4134 < first4809 {
			if detour.detour {
				return detourClassification("ct_cn2_gt_detour", "电信CN2GT", detour, "AS4134 precedes AS4809 with detour evidence")
			}
			return RouteClassification{
				Code: "ct_cn2_gt", Label: "电信CN2GT  [优化线路]", Confidence: routeConfidenceMixed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized,
				Evidence: "AS4134 appears before the AS4809 segment",
			}
		}
		if !destOnCN2 && cn2Carriage >= 2 {
			if detour.detour {
				return detourClassification("ct_cn2_detour", "电信CN2", detour, "AS4809 backbone observed with cross-region detour evidence")
			}
			return RouteClassification{
				Code: "ct_cn2_gia", Label: "电信CN2GIA [精品线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankPremium, Tier: RouteTierPremium,
				Evidence: "at least two AS4809 hops are carried ahead of delivery hops",
			}
		}
		// CTGNet (AS23764) international entry handing off to AS4809 before delivery is CTGNet GIA.
		if !destOnCN2 && ctgTotal > 0 && cn2Carriage >= 1 && evidence.first("AS23764") < first4809 {
			if detour.detour {
				return detourClassification("ct_ctg_detour", "电信CTG", detour, "AS23764+AS4809 observed with cross-region detour evidence")
			}
			return RouteClassification{
				Code: "ct_ctg_gia", Label: "电信CTGGIA [精品线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankPremium, Tier: RouteTierPremium, TransitASN: "AS23764",
				Evidence: "AS23764 CTGNet hands off to AS4809 CN2 ahead of domestic delivery",
			}
		}
		// Single AS4809 hop followed by >=2 provincial 163 backbone hops is CN2 GT handoff.
		if !destOnCN2 && cn2Carriage == 1 && ct163Total >= 2 {
			if detour.detour {
				return detourClassification("ct_cn2_gt_detour", "电信CN2GT", detour, "single AS4809 hop into multi-hop AS4134 with detour evidence")
			}
			return RouteClassification{
				Code: "ct_cn2_gt", Label: "电信CN2GT  [优化线路]", Confidence: routeConfidenceMixed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized,
				Evidence: "single AS4809 entry hop transitions into multi-hop AS4134 domestic backbone",
			}
		}
		return RouteClassification{
			Code: "ct_cn2_mixed", Label: "电信CN2混合 [优化线路]", Confidence: routeConfidenceMixed,
			Rank: routeRankQuality, Tier: RouteTierOptimized,
			Evidence: "AS4809 appears only as trailing destination-network hops; CN2 carriage unconfirmed",
		}
	}

	// 2. Cross-carrier premium borrow for Telecom users (e.g. LAX/HK via CU 9929 or CM CMIN2)
	if !detour.detour {
		if evidence.count("AS9929") >= 1 && (evidence.carriageCount("AS9929") >= 1 || !strings.EqualFold(evidence.destASN, "AS9929")) {
			return RouteClassification{
				Code: "ct_via_9929", Label: "电信借道9929 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS9929",
				Evidence: "Telecom return traffic is carried across Unicom AS9929 premium backbone",
			}
		}
		if evidence.count("AS58807") >= 1 && (evidence.carriageCount("AS58807") >= 1 || !strings.EqualFold(evidence.destASN, "AS58807")) {
			return RouteClassification{
				Code: "ct_via_cmin2", Label: "电信借道CMIN2 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS58807",
				Evidence: "Telecom return traffic is carried across Mobile AS58807 CMIN2 premium backbone",
			}
		}
		if evidence.carriageCount("AS10099") >= 1 && ct163Total >= 1 {
			return RouteClassification{
				Code: "ct_via_cug", Label: "电信借道CUG [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankQuality, Tier: RouteTierOptimized, TransitASN: "AS10099",
				Evidence: "Telecom return traffic enters via Unicom AS10099 CUG before domestic delivery",
			}
		}
	}

	// 3. CTGNet (AS23764) international handoff
	if ctgTotal > 0 {
		// CTGNet carrying directly into domestic AS4134 (high-priority 163 / 163PP architecture)
		if evidence.carriageCount("AS23764") >= 1 && ct163Total >= 1 && !detour.detour {
			return RouteClassification{
				Code: "ct_ctg_163", Label: "电信CTG直连 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankQuality, Tier: RouteTierOptimized, TransitASN: "AS23764",
				Evidence: "AS23764 CTGNet carries traffic directly into domestic AS4134 backbone",
			}
		}
		return finalizeOrdinaryOrDetour("ct_ctgnet", "电信CTGNET", "AS23764 international handoff without domestic CN2 evidence", evidence, detour, false)
	}

	// 4. Standard ChinaNet 163 (AS4134) — check regional commercial upstream or detour
	if evidence.hasBackboneCarriage("AS4134") {
		return finalizeOrdinaryOrDetour("ct_163", "电信163", "AS4134 ChinaNet 163 backbone hops present without CN2 evidence", evidence, detour, true)
	}
	if ct163Total == 1 {
		return inconclusiveRoute("ct_destination_only", "仅见电信目的网", "only destination AS4134 hop observed")
	}
	return inconclusiveRoute("ct_unknown", "未见电信骨干", "AS4809, AS23764, and AS4134 are absent")
}

func classifyUnicomRoute(target TraceTarget, evidence routeHopEvidence, detour routeDetourVerdict) RouteClassification {
	destOn9929 := target.AS == 9929 || evidence.destASN == "AS9929"
	cu9929Carriage := evidence.carriageCount("AS9929")
	cu9929Total := evidence.count("AS9929")
	cugTotal := evidence.count("AS10099")
	cu4837Total := evidence.count("AS4837")
	first9929 := evidence.first("AS9929")
	first4837 := evidence.first("AS4837")

	// 1. CUII / A-Network (AS9929)
	if cu9929Total > 0 {
		if first4837 >= 0 && first4837 < first9929 {
			if detour.detour {
				return detourClassification("cu_9929_detour", "联通9929", detour, "AS4837 precedes AS9929 with detour evidence")
			}
			return RouteClassification{
				Code: "cu_9929_mixed", Label: "联通9929混合 [优化线路]", Confidence: routeConfidenceMixed,
				Rank: routeRankQuality, Tier: RouteTierOptimized,
				Evidence: "AS4837 appears before the AS9929 segment",
			}
		}
		cugInto9929 := cugTotal > 0 && evidence.first("AS10099") < first9929 && cu9929Carriage >= 1
		if !destOn9929 && (cu9929Carriage >= 2 || cugInto9929) {
			if detour.detour {
				return detourClassification("cu_9929_detour", "联通9929", detour, "AS9929 observed with cross-region detour evidence")
			}
			return RouteClassification{
				Code: "cu_9929", Label: "联通9929   [精品线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankPremium, Tier: RouteTierPremium,
				Evidence: "AS9929 CUII premium backbone carries traffic ahead of provincial delivery",
			}
		}
		return RouteClassification{
			Code: "cu_9929_mixed", Label: "联通9929混合 [优化线路]", Confidence: routeConfidenceMixed,
			Rank: routeRankQuality, Tier: RouteTierOptimized,
			Evidence: "AS9929 appears only as trailing destination-network hops; 9929 carriage unconfirmed",
		}
	}

	// 2. Cross-carrier premium borrow for Unicom users (e.g. via CT CN2 GIA or CM CMIN2)
	if !detour.detour {
		if evidence.count("AS4809") >= 1 && (evidence.carriageCount("AS4809") >= 1 || !strings.EqualFold(evidence.destASN, "AS4809")) {
			return RouteClassification{
				Code: "cu_via_cn2", Label: "联通借道CN2 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS4809",
				Evidence: "Unicom return traffic is carried across Telecom AS4809 CN2 premium backbone",
			}
		}
		if evidence.count("AS58807") >= 1 && (evidence.carriageCount("AS58807") >= 1 || !strings.EqualFold(evidence.destASN, "AS58807")) {
			return RouteClassification{
				Code: "cu_via_cmin2", Label: "联通借道CMIN2 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS58807",
				Evidence: "Unicom return traffic is carried across Mobile AS58807 CMIN2 premium backbone",
			}
		}
	}

	// 3. CUG (AS10099) international direct handoff into AS4837
	if cugTotal > 0 {
		if evidence.carriageCount("AS10099") >= 1 && cu4837Total >= 1 && !detour.detour {
			return RouteClassification{
				Code: "cu_cug_4837", Label: "联通CUG直连 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankQuality, Tier: RouteTierOptimized, TransitASN: "AS10099",
				Evidence: "AS10099 CUG carries traffic directly into domestic AS4837 backbone",
			}
		}
		return finalizeOrdinaryOrDetour("cu_cug", "联通CUG", "AS10099 international handoff without AS9929 evidence", evidence, detour, false)
	}

	// 4. Standard China169 (AS4837)
	if evidence.hasBackboneCarriage("AS4837") {
		return finalizeOrdinaryOrDetour("cu_4837", "联通4837", "AS4837 China169 backbone hops present without premium evidence", evidence, detour, true)
	}
	if cu4837Total == 1 {
		return inconclusiveRoute("cu_destination_only", "仅见联通目的网", "only destination AS4837 hop observed")
	}
	return inconclusiveRoute("cu_unknown", "未见联通骨干", "AS9929, AS10099, and AS4837 are absent")
}

func classifyMobileRoute(target TraceTarget, evidence routeHopEvidence, detour routeDetourVerdict) RouteClassification {
	destOnCMIN2 := target.AS == 58807 || evidence.destASN == "AS58807"
	cmin2Carriage := evidence.carriageCount("AS58807")
	cmin2Total := evidence.count("AS58807")
	cmiTotal := evidence.count("AS58453")
	first58807 := evidence.first("AS58807")
	first58453 := evidence.first("AS58453")

	// 1. CMIN2 (AS58807)
	if cmin2Total > 0 {
		if first58453 >= 0 && first58453 < first58807 {
			if detour.detour {
				return detourClassification("cm_cmin2_detour", "移动CMIN2", detour, "AS58453 precedes AS58807 with detour evidence")
			}
			return RouteClassification{
				Code: "cm_cmin2_mixed", Label: "移动CMIN2混合 [优化线路]", Confidence: routeConfidenceMixed,
				Rank: routeRankQuality, Tier: RouteTierOptimized,
				Evidence: "AS58453 appears before the AS58807 segment",
			}
		}
		if !destOnCMIN2 && (cmin2Carriage >= 1 || (target.AS == 9808 && cmin2Total >= 2)) {
			if detour.detour {
				return detourClassification("cm_cmin2_detour", "移动CMIN2", detour, "AS58807 observed with cross-region detour evidence")
			}
			return RouteClassification{
				Code: "cm_cmin2", Label: "移动CMIN2  [精品线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankPremium, Tier: RouteTierPremium,
				Evidence: "AS58807 CMIN2 premium backbone carries traffic ahead of domestic delivery",
			}
		}
		return RouteClassification{
			Code: "cm_cmin2_mixed", Label: "移动CMIN2混合 [优化线路]", Confidence: routeConfidenceMixed,
			Rank: routeRankQuality, Tier: RouteTierOptimized,
			Evidence: "AS58807 appears on a CMIN2-hosted target or trailing delivery hops; carriage unconfirmed",
		}
	}

	// 2. Cross-carrier premium borrow for Mobile users (e.g. via CT CN2 GIA or CU 9929)
	if !detour.detour {
		if evidence.count("AS4809") >= 1 && (evidence.carriageCount("AS4809") >= 1 || !strings.EqualFold(evidence.destASN, "AS4809")) {
			return RouteClassification{
				Code: "cm_via_cn2", Label: "移动借道CN2 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS4809",
				Evidence: "Mobile return traffic is carried across Telecom AS4809 CN2 premium backbone",
			}
		}
		if evidence.count("AS9929") >= 1 && (evidence.carriageCount("AS9929") >= 1 || !strings.EqualFold(evidence.destASN, "AS9929")) {
			return RouteClassification{
				Code: "cm_via_9929", Label: "移动借道9929 [优化线路]", Confidence: routeConfidenceConfirmed,
				Rank: routeRankOptimizedTop, Tier: RouteTierOptimized, TransitASN: "AS9929",
				Evidence: "Mobile return traffic is carried across Unicom AS9929 premium backbone",
			}
		}
	}

	// 3. Standard CMI (AS58453) / CMNET (AS9808)
	if cmiTotal > 0 {
		return finalizeOrdinaryOrDetour("cm_cmi", "移动CMI", "AS58453 CMI hops present without CMIN2 evidence", evidence, detour, true)
	}
	if evidence.count("AS9808") > 0 {
		return finalizeOrdinaryOrDetour("cm_cmnet", "移动CMNET", "AS9808 CMNET hops present without international premium evidence", evidence, detour, true)
	}
	return inconclusiveRoute("cm_unknown", "未见移动骨干", "AS58807, AS58453, and AS9808 are absent")
}

// finalizeOrdinaryOrDetour distinguishes Asia-Pacific commercial optimized
// upstreams (SoftBank AS17676 / IIJ AS2497), clean standard direct paths
// ([普通直连]), and verified geographic/latency detours ([绕路线路]).
func finalizeOrdinaryOrDetour(baseCode, baseName, baseEvidence string, evidence routeHopEvidence, detour routeDetourVerdict, allowRegionalOpt bool) RouteClassification {
	if detour.detour {
		return detourClassification(baseCode+"_detour", baseName, detour, baseEvidence+"; "+detour.reason)
	}
	if allowRegionalOpt {
		if upASN, upTag, upCode := evidence.regionalOptimizedUpstream(); upASN != "" {
			return RouteClassification{
				Code:       baseCode + "_" + upCode,
				Label:      baseName + "·" + upTag + " [优化线路]",
				Confidence: routeConfidenceConfirmed,
				Rank:       routeRankQuality,
				Tier:       RouteTierOptimized,
				TransitASN: upASN,
				Evidence:   baseEvidence + "; direct handoff via " + upASN + " (" + upTag + ")",
			}
		}
	}
	transit := evidence.firstTransitASN()
	return RouteClassification{
		Code:       baseCode,
		Label:      padLinePrefix(baseName) + " [普通直连]",
		Confidence: routeConfidenceConfirmed,
		Rank:       routeRankOrdinary,
		Tier:       RouteTierDirect,
		TransitASN: transit,
		Evidence:   baseEvidence,
	}
}

func detourClassification(code, baseName string, detour routeDetourVerdict, evidenceText string) RouteClassification {
	name := baseName
	if detour.tag != "" {
		name = baseName + "·" + detour.tag
	} else {
		name = padLinePrefix(baseName)
	}
	return RouteClassification{
		Code:       code,
		Label:      name + " [绕路线路]",
		Confidence: routeConfidenceConfirmed,
		Rank:       routeRankDetour,
		Tier:       RouteTierDetour,
		Detour:     true,
		TransitASN: detour.transitASN,
		Evidence:   evidenceText,
	}
}

func padLinePrefix(name string) string {
	switch name {
	case "电信163":
		return "电信163   "
	case "联通4837":
		return "联通4837  "
	case "联通CUG":
		return "联通CUG   "
	case "移动CMI":
		return "移动CMI   "
	case "移动CMNET":
		return "移动CMNET "
	default:
		return name
	}
}

type routeDetourVerdict struct {
	detour     bool
	tag        string // "绕美" | "绕欧" | "绕日" | ""
	transitASN string
	reason     string
}

func detectRouteDetour(originCountry string, evidence routeHopEvidence, carrierPingMs float64, destReached bool) routeDetourVerdict {
	origin := strings.ToUpper(strings.TrimSpace(originCountry))
	originGroup := classifyOriginRegionGroup(origin)
	rtt := evidence.chinaEntryMinRTT()
	transit := evidence.firstTransitASN()

	// 1. Explicit overseas China-carrier POP / regional carrier continent mismatch
	switch originGroup {
	case "HK_TW_MO":
		if evidence.hasGeoHint("US") {
			return routeDetourVerdict{detour: true, tag: "绕美", transitASN: transit, reason: fmt.Sprintf("origin %s hit US carrier POP before entering mainland China", origin)}
		}
		if evidence.hasGeoHint("EU") {
			return routeDetourVerdict{detour: true, tag: "绕欧", transitASN: transit, reason: fmt.Sprintf("origin %s hit EU carrier POP before entering mainland China", origin)}
		}
		if evidence.hasGeoHint("JP") && rtt >= 90 {
			return routeDetourVerdict{detour: true, tag: "绕日", transitASN: transit, reason: fmt.Sprintf("origin %s routed via Japan transit/POP (min China RTT %.1fms)", origin, rtt)}
		}
	case "JP_KR":
		if evidence.hasGeoHint("US") {
			return routeDetourVerdict{detour: true, tag: "绕美", transitASN: transit, reason: fmt.Sprintf("origin %s hit US carrier POP before entering mainland China", origin)}
		}
		if evidence.hasGeoHint("EU") {
			return routeDetourVerdict{detour: true, tag: "绕欧", transitASN: transit, reason: fmt.Sprintf("origin %s hit EU carrier POP before entering mainland China", origin)}
		}
	case "SG_SEA":
		if evidence.hasGeoHint("US") {
			return routeDetourVerdict{detour: true, tag: "绕美", transitASN: transit, reason: fmt.Sprintf("origin %s hit US carrier POP before entering mainland China", origin)}
		}
		if evidence.hasGeoHint("EU") {
			return routeDetourVerdict{detour: true, tag: "绕欧", transitASN: transit, reason: fmt.Sprintf("origin %s hit EU carrier POP before entering mainland China", origin)}
		}
		if evidence.hasGeoHint("JP") && rtt >= 125 {
			return routeDetourVerdict{detour: true, tag: "绕日", transitASN: transit, reason: fmt.Sprintf("origin %s routed via Japan transit/POP (min China RTT %.1fms)", origin, rtt)}
		}
	case "EU":
		if evidence.hasGeoHint("US") && (rtt == 0 || rtt >= 220) {
			return routeDetourVerdict{detour: true, tag: "绕美", transitASN: transit, reason: fmt.Sprintf("origin %s hit US carrier POP on double-ocean path (min China RTT %.1fms)", origin, rtt)}
		}
	}

	// Origin-agnostic hop topology conflict: an early Japan carrier hop followed
	// later by a US/EU China-carrier POP in the very same trace is a detour even
	// when originCountry was not supplied (e.g. standalone --only route).
	if originGroup == "" {
		firstJP := evidence.firstGeoHint("JP")
		firstUS := evidence.firstGeoHint("US")
		firstEU := evidence.firstGeoHint("EU")
		if firstJP >= 0 && firstUS > firstJP {
			return routeDetourVerdict{detour: true, tag: "绕美", transitASN: transit, reason: "Asia-Pacific carrier hop handed off to US China-carrier POP"}
		}
		if firstJP >= 0 && firstEU > firstJP {
			return routeDetourVerdict{detour: true, tag: "绕欧", transitASN: transit, reason: "Asia-Pacific carrier hop handed off to EU China-carrier POP"}
		}
	}

	// 2. Physical speed-of-light / submarine-cable RTT ceiling by VPS origin region
	ceiling := directChinaRTTCeilingMs(originGroup)
	if ceiling <= 0 || rtt <= ceiling {
		return routeDetourVerdict{}
	}
	// Guard against single-hop CoPP noise on unreached traces when nationwide
	// ChinaPing proves the carrier's average RTT is comfortably direct.
	if !destReached && carrierPingMs > 0 && carrierPingMs <= ceiling-15 {
		return routeDetourVerdict{}
	}
	return routeDetourVerdict{
		detour:     true,
		transitASN: transit,
		reason:     fmt.Sprintf("origin %s China-entry min RTT %.1fms exceeds %.0fms direct ceiling", origin, rtt, ceiling),
	}
}

func classifyOriginRegionGroup(countryCode string) string {
	switch strings.ToUpper(strings.TrimSpace(countryCode)) {
	case "HK", "MO", "TW":
		return "HK_TW_MO"
	case "JP", "KR":
		return "JP_KR"
	case "SG", "MY", "TH", "VN", "PH", "ID", "KH":
		return "SG_SEA"
	case "AU", "NZ":
		return "AU_OC"
	case "US", "CA", "MX":
		return "NA"
	case "DE", "GB", "UK", "NL", "FR", "CH", "AT", "BE", "LU", "SE", "NO", "FI", "DK", "PL", "CZ", "IT", "ES", "PT", "IE", "RO", "BG", "HU":
		return "EU"
	default:
		return ""
	}
}

func directChinaRTTCeilingMs(originGroup string) float64 {
	switch originGroup {
	case "HK_TW_MO":
		return 110
	case "JP_KR":
		return 135
	case "SG_SEA":
		return 145
	case "AU_OC":
		return 225
	case "NA":
		return 260
	case "EU":
		return 265
	default:
		return 0
	}
}

func lookupCarrierPingAvg(avgs map[string]float64, normalizedCarrier string) float64 {
	if len(avgs) == 0 {
		return 0
	}
	switch normalizedCarrier {
	case "CT":
		return avgs["ct"]
	case "CU":
		return avgs["cu"]
	case "CM":
		return avgs["cm"]
	default:
		return 0
	}
}

type annotatedHop struct {
	ip     string
	asn    string
	geo    string
	rttMs  float64
	isDest bool
}

// routeHopEvidence is the ordered list of responding hops of one trace.
type routeHopEvidence struct {
	hops           []annotatedHop
	resolvedTarget string
	destASN        string
}

func newRouteHopEvidence(hops []Hop, resolvedTarget string) routeHopEvidence {
	normDest := strings.TrimSpace(resolvedTarget)
	destASN := ""
	if normDest != "" {
		destASN = HopASN(normDest)
	}
	list := make([]annotatedHop, 0, len(hops))
	for _, hop := range hops {
		ip := strings.TrimSpace(hop.IP)
		if hop.Timeout || ip == "" {
			continue
		}
		list = append(list, annotatedHop{
			ip:     ip,
			asn:    HopASN(ip),
			geo:    HopGeoHint(ip),
			rttMs:  hop.RTTMs,
			isDest: normDest != "" && ip == normDest,
		})
	}
	return routeHopEvidence{
		hops:           list,
		resolvedTarget: normDest,
		destASN:        destASN,
	}
}

func (e routeHopEvidence) count(asn string) int {
	total := 0
	for _, h := range e.hops {
		if h.asn == asn {
			total++
		}
	}
	return total
}

func (e routeHopEvidence) first(asn string) int {
	for index, h := range e.hops {
		if h.asn == asn {
			return index
		}
	}
	return -1
}

// carriageCount counts hops of the ASN that are followed later by a hop
// annotated with a different China-carrier ASN: evidence the ASN carried
// traffic onward instead of merely delivering into a destination hosted on it.
func (e routeHopEvidence) carriageCount(asn string) int {
	carriage := 0
	for index, h := range e.hops {
		if h.asn != asn {
			continue
		}
		for _, later := range e.hops[index+1:] {
			if isChinaCarrierASN(later.asn) && later.asn != asn {
				carriage++
				break
			}
		}
	}
	return carriage
}

// hasBackboneCarriage confirms an ordinary domestic backbone (such as AS4134
// 202.97.* or AS4837 219.158.*) when either >=2 hops of that ASN respond or 1
// intermediate backbone router hop responds and forwards traffic onward to at
// least one downstream hop (preventing false "destination only" verdicts when
// provincial metro ASNs follow a single responding 202.97/219.158 gateway).
func (e routeHopEvidence) hasBackboneCarriage(asn string) bool {
	n := e.count(asn)
	if n >= 2 {
		return true
	}
	if n == 0 {
		return false
	}
	idx := e.first(asn)
	if idx < 0 || e.hops[idx].isDest {
		return false
	}
	for _, later := range e.hops[idx+1:] {
		if later.ip != "" && later.ip != e.hops[idx].ip {
			return true
		}
	}
	return false
}

func (e routeHopEvidence) hasGeoHint(region string) bool {
	return e.firstGeoHint(region) >= 0
}

func (e routeHopEvidence) firstGeoHint(region string) int {
	for i, h := range e.hops {
		if h.geo == region {
			return i
		}
	}
	return -1
}

// chinaEntryMinRTT returns the lower-bound valid RTT (> 0.5 ms) from the first
// mainland-China domestic backbone hop through the end of the trace. Taking the
// minimum across domestic hops eliminates single-hop CoPP ICMP delay inversions
// while faithfully preserving the physical undersea round-trip floor.
func (e routeHopEvidence) chinaEntryMinRTT() float64 {
	startIdx := -1
	for i, h := range e.hops {
		if isMainlandDomesticASN(h.asn) && h.geo == "" {
			startIdx = i
			break
		}
	}
	minRTT := 0.0
	if startIdx >= 0 {
		for _, h := range e.hops[startIdx:] {
			if h.rttMs >= 0.5 && (minRTT == 0 || h.rttMs < minRTT) {
				minRTT = h.rttMs
			}
		}
		if minRTT > 0 {
			return minRTT
		}
	}
	// Fallback: minimum valid RTT among the last 2 responding hops when trace
	// has at least 3 responding hops.
	if len(e.hops) >= 3 {
		from := len(e.hops) - 2
		for _, h := range e.hops[from:] {
			if h.rttMs >= 0.5 && (minRTT == 0 || h.rttMs < minRTT) {
				minRTT = h.rttMs
			}
		}
	}
	return minRTT
}

// regionalOptimizedUpstream checks if SoftBank (AS17676) or IIJ (AS2497)
// carried traffic ahead of China carrier entry.
func (e routeHopEvidence) regionalOptimizedUpstream() (asn, tag, codeSuffix string) {
	firstCN := -1
	for i, h := range e.hops {
		if isChinaCarrierASN(h.asn) {
			firstCN = i
			break
		}
	}
	limit := len(e.hops)
	if firstCN >= 0 {
		limit = firstCN
	}
	for i := 0; i < limit; i++ {
		switch e.hops[i].asn {
		case "AS17676":
			return "AS17676", "软银", "sb"
		case "AS2497":
			return "AS2497", "IIJ", "iij"
		}
	}
	return "", "", ""
}

func (e routeHopEvidence) firstTransitASN() string {
	for _, h := range e.hops {
		if h.asn != "" && !isChinaCarrierASN(h.asn) {
			return h.asn
		}
	}
	return ""
}

func isChinaCarrierASN(asn string) bool {
	switch asn {
	case "AS4134", "AS4809", "AS23764",
		"AS4837", "AS9929", "AS10099", "AS19174",
		"AS9808", "AS58453", "AS58807",
		"AS4538", "AS7497":
		return true
	default:
		return false
	}
}

func isMainlandDomesticASN(asn string) bool {
	switch asn {
	case "AS4134", "AS4809", "AS4837", "AS9929", "AS9808", "AS4538", "AS7497":
		return true
	default:
		return false
	}
}

// observedRouteASNs returns the unique annotated hop ASNs in hop order.
func observedRouteASNs(hops []Hop) []string {
	seen := make(map[string]struct{}, 8)
	out := make([]string, 0, 8)
	for _, hop := range hops {
		if hop.Timeout || strings.TrimSpace(hop.IP) == "" {
			continue
		}
		asn := HopASN(hop.IP)
		if asn == "" {
			continue
		}
		if _, ok := seen[asn]; ok {
			continue
		}
		seen[asn] = struct{}{}
		out = append(out, asn)
	}
	return out
}

func normalizeRouteCarrier(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	switch value {
	case "CT", "TELECOM", "电信":
		return "CT"
	case "CU", "UNICOM", "联通":
		return "CU"
	case "CM", "CMCC", "MOBILE", "移动":
		return "CM"
	case "CERNET", "教育网":
		return "CERNET"
	case "CSTNET", "科技网":
		return "CSTNET"
	default:
		return value
	}
}

func inconclusiveRoute(code, label, evidence string) RouteClassification {
	return RouteClassification{
		Code: code, Label: label, Confidence: routeConfidenceInconclusive,
		Rank: routeRankNone, Tier: RouteTierInconclusive, Evidence: evidence,
	}
}
