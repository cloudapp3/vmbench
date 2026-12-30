package netio

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func fixtureTraceResult(carrier, resolved string, hopIPs []string) TraceProbeResult {
	hops := make([]Hop, 0, len(hopIPs))
	for i, ip := range hopIPs {
		hops = append(hops, Hop{TTL: i + 1, IP: ip, RTTMs: float64(i+1) * 5})
	}
	return TraceProbeResult{
		Target:         TraceTarget{Name: "fixture", Carrier: carrier, City: "Guangzhou"},
		ResolvedTarget: resolved,
		Status:         TraceStatusOK,
		Hops:           hops,
	}
}

func classifyFixture(t *testing.T, carrier, resolved string, hopIPs []string) TraceProbeResult {
	t.Helper()
	return classifyFixtureWithContext(t, carrier, resolved, hopIPs, RouteClassifyContext{})
}

func classifyFixtureWithContext(t *testing.T, carrier, resolved string, hopIPs []string, meta RouteClassifyContext) TraceProbeResult {
	t.Helper()
	results := []TraceProbeResult{fixtureTraceResult(carrier, resolved, hopIPs)}
	ClassifyTraceResultsWithContext(context.Background(), results, meta)
	if results[0].Classification == nil {
		t.Fatal("expected classification to be set")
	}
	return results[0]
}

func TestClassifyTraceResultsTelecom163Direct(t *testing.T) {
	result := classifyFixture(t, "CT", "14.22.48.18", []string{"10.0.0.1", "202.97.10.1", "202.97.20.1", "113.10.200.1"})
	if result.Classification.Code != "ct_163" || result.Classification.Tier != RouteTierDirect {
		t.Errorf("got code=%q tier=%q label=%q, want ct_163 direct", result.Classification.Code, result.Classification.Tier, result.Classification.Label)
	}
	if !strings.Contains(result.Classification.Label, "普通直连") {
		t.Errorf("label = %q, want 普通直连", result.Classification.Label)
	}
}

func TestClassifyTraceResultsSingleIntermediateBackboneHopIsConfirmed(t *testing.T) {
	// Regression for live JP/AP traces where only 1 hop of 219.158.*.* or
	// 202.97.*.* responds before handing off to provincial metro routers.
	cu := classifyFixture(t, "CU", "120.80.88.88", []string{"10.0.0.1", "219.158.10.1", "120.80.1.1", "120.80.88.88"})
	if cu.Classification.Code != "cu_4837" || cu.Classification.Confidence != routeConfidenceConfirmed {
		t.Fatalf("single intermediate 4837 hop = %+v, want confirmed cu_4837", cu.Classification)
	}
	ct := classifyFixture(t, "CT", "101.95.1.1", []string{"10.0.0.1", "202.97.10.1", "101.95.1.1"})
	if ct.Classification.Code != "ct_163" || ct.Classification.Confidence != routeConfidenceConfirmed {
		t.Fatalf("single intermediate 163 hop = %+v, want confirmed ct_163", ct.Classification)
	}
}

func TestClassifyTraceResultsTelecomCN2GIAAndUSWestHandoff(t *testing.T) {
	// CTGNet handoff + >=2 CN2 hops -> CN2 GIA
	result := classifyFixture(t, "CT", "202.96.128.86", []string{"10.0.0.1", "203.22.10.1", "59.43.10.1", "59.43.20.1", "202.97.10.1"})
	if result.Classification.Code != "ct_cn2_gia" || result.Classification.Rank != routeRankPremium {
		t.Errorf("got %+v, want ct_cn2_gia premium", result.Classification)
	}

	// US-West DMIT/BWH/xTom pattern: 218.30.48.141 (CHINANET-US LAX peering) -> 59.43.*.* -> 59.43.*.* -> provincial delivery
	usGIA := classifyFixtureWithContext(t, "CT", "121.11.148.218",
		[]string{"193.41.250.1", "218.30.48.141", "59.43.246.233", "59.43.250.169", "202.97.94.1"},
		RouteClassifyContext{OriginCountry: "US"},
	)
	if usGIA.Classification.Code != "ct_cn2_gia" || usGIA.Classification.Tier != RouteTierPremium {
		t.Fatalf("US-West CN2 GIA misclassified as %+v, want ct_cn2_gia premium", usGIA.Classification)
	}

	// CTGNet + 1 CN2 hop -> CTGNet GIA
	ctgGIA := classifyFixture(t, "CT", "14.22.48.18", []string{"10.0.0.1", "69.194.169.94", "59.43.245.78", "202.97.93.74", "14.22.48.18"})
	if ctgGIA.Classification.Code != "ct_ctg_gia" || ctgGIA.Classification.Rank != routeRankPremium {
		t.Fatalf("CTGNet + 1 CN2 hop = %+v, want ct_ctg_gia premium", ctgGIA.Classification)
	}
}

func TestClassifyTraceResultsTelecomCN2DestinationDelivery(t *testing.T) {
	result := classifyFixture(t, "CT", "59.43.1.1", []string{"10.0.0.1", "129.250.6.70", "59.43.38.193", "59.43.159.17"})
	if result.Classification.Code != "ct_cn2_mixed" || result.Classification.Confidence != routeConfidenceMixed {
		t.Errorf("got %+v, want ct_cn2_mixed", result.Classification)
	}
}

func TestClassifyTraceResultsTelecomCTGNetHandoffModes(t *testing.T) {
	// International CTGNet handoff alone without domestic 163/CN2 stays conservative ordinary direct.
	incomplete := classifyFixture(t, "CT", "14.22.48.18", []string{"10.0.0.1", "129.250.6.70", "203.22.177.85", "69.194.169.94"})
	if incomplete.Classification.Code != "ct_ctgnet" || incomplete.Classification.Rank != routeRankOrdinary {
		t.Fatalf("incomplete CTGNet = %+v, want ct_ctgnet rank 2", incomplete.Classification)
	}
	if !strings.Contains(incomplete.Classification.Label, "普通直连") {
		t.Errorf("label %q should read as 普通直连", incomplete.Classification.Label)
	}

	// CTGNet carrying directly into domestic 163 without detour is optimized direct (163PP/CTG direct).
	ctgDirect := classifyFixture(t, "CT", "14.22.48.18", []string{"10.0.0.1", "69.194.169.94", "202.97.93.74", "14.22.48.18"})
	if ctgDirect.Classification.Code != "ct_ctg_163" || ctgDirect.Classification.Tier != RouteTierOptimized {
		t.Fatalf("CTG->163 = %+v, want ct_ctg_163 optimized", ctgDirect.Classification)
	}
}

func TestClassifyTraceResultsUnicom9929AndCUG(t *testing.T) {
	// True 9929 return -> premium rank 5
	result := classifyFixture(t, "CU", "120.80.88.88", []string{"10.0.0.1", "218.105.10.1", "218.105.20.1", "219.158.10.1"})
	if result.Classification.Code != "cu_9929" || result.Classification.Rank != routeRankPremium {
		t.Errorf("got %+v, want cu_9929 premium", result.Classification)
	}
	if !strings.Contains(result.Classification.Label, "精品线路") {
		t.Errorf("label = %q, want 精品线路", result.Classification.Label)
	}

	// CUG (162.219.*.*) -> 1 hop 9929 -> 4837 -> premium 9929
	cug9929 := classifyFixture(t, "CU", "202.106.50.1", []string{"10.0.0.1", "162.219.85.85", "218.105.131.101", "219.158.10.1"})
	if cug9929.Classification.Code != "cu_9929" || cug9929.Classification.Rank != routeRankPremium {
		t.Errorf("CUG+9929 = %+v, want cu_9929 premium", cug9929.Classification)
	}

	// CUG (162.219.*.*) -> 4837 -> optimized CUG direct
	cug4837 := classifyFixture(t, "CU", "202.106.50.1", []string{"10.0.0.1", "162.219.85.85", "219.158.10.1", "202.106.50.1"})
	if cug4837.Classification.Code != "cu_cug_4837" || cug4837.Classification.Tier != RouteTierOptimized {
		t.Errorf("CUG+4837 = %+v, want cu_cug_4837 optimized", cug4837.Classification)
	}

	// Destination hosted on 9929 -> mixed
	dest9929 := classifyFixture(t, "CU", "218.105.1.1", []string{"10.0.0.1", "27.111.230.201", "218.105.2.165", "58.248.32.2"})
	if dest9929.Classification.Code != "cu_9929_mixed" {
		t.Errorf("dest on 9929 = %+v, want cu_9929_mixed", dest9929.Classification)
	}
}

func TestClassifyTraceResultsMobileCMIvsCMIN2(t *testing.T) {
	// Ordinary CMI (223.120.0.0/17) -> CMNET (221.183.*.*)
	ordinary := classifyFixture(t, "CM", "120.196.165.24", []string{"10.0.0.1", "223.120.2.117", "223.120.2.86", "221.183.92.21"})
	if ordinary.Classification.Code != "cm_cmi" || ordinary.Classification.Rank != routeRankOrdinary {
		t.Errorf("ordinary CMI = %+v, want cm_cmi rank 2", ordinary.Classification)
	}
	if want := []string{"AS58453", "AS9808"}; !reflect.DeepEqual(ordinary.ObservedASNs, want) {
		t.Errorf("observed ASNs = %v, want %v", ordinary.ObservedASNs, want)
	}

	// True CMIN2 in 223.120.128.0/17 delivering to ordinary CMNET user -> confirmed CMIN2 premium
	cmin2 := classifyFixture(t, "CM", "221.179.155.161", []string{"10.0.0.1", "223.120.197.1", "223.120.161.5", "221.183.89.1"})
	if cmin2.Classification.Code != "cm_cmin2" || cmin2.Classification.Rank != routeRankPremium {
		t.Errorf("223.120.128.0/17 CMIN2 = %+v, want cm_cmin2 premium", cmin2.Classification)
	}

	// CMIN2-hosted target (223.120.200.1 in AS58807) -> unconfirmed mixed delivery
	cmin2Target := classifyFixture(t, "CM", "223.120.200.1", []string{"10.0.0.1", "223.120.130.21", "223.120.140.5", "221.183.92.153"})
	if cmin2Target.Classification.Code != "cm_cmin2_mixed" || cmin2Target.Classification.Confidence != routeConfidenceMixed {
		t.Errorf("CMIN2-hosted target = %+v, want cm_cmin2_mixed", cmin2Target.Classification)
	}
}

func TestClassifyTraceResultsCrossCarrierBorrowAndRegionalOptimized(t *testing.T) {
	// Telecom borrowing Unicom 9929 (classic LAX 9929/CMIN2 optimized VPS)
	ctVia9929 := classifyFixture(t, "CT", "219.141.147.210", []string{"10.0.0.1", "162.219.85.85", "218.105.131.101", "219.141.147.210"})
	if ctVia9929.Classification.Code != "ct_via_9929" || ctVia9929.Classification.Tier != RouteTierOptimized {
		t.Fatalf("CT via 9929 = %+v, want ct_via_9929 optimized", ctVia9929.Classification)
	}

	// Telecom borrowing Mobile CMIN2 (classic DMIT EB)
	ctViaCMIN2 := classifyFixture(t, "CT", "202.96.128.86", []string{"10.0.0.1", "223.120.197.1", "223.120.161.5", "202.97.94.1"})
	if ctViaCMIN2.Classification.Code != "ct_via_cmin2" || ctViaCMIN2.Classification.Tier != RouteTierOptimized {
		t.Fatalf("CT via CMIN2 = %+v, want ct_via_cmin2 optimized", ctViaCMIN2.Classification)
	}

	// Japan SoftBank (AS17676) direct into Unicom 4837
	jpSB := classifyFixtureWithContext(t, "CU", "202.106.50.1",
		[]string{"10.0.0.1", "221.110.187.105", "219.158.10.1", "219.158.20.1"},
		RouteClassifyContext{OriginCountry: "JP"},
	)
	if jpSB.Classification.Code != "cu_4837_sb" || jpSB.Classification.Tier != RouteTierOptimized {
		t.Fatalf("JP SoftBank = %+v, want cu_4837_sb optimized", jpSB.Classification)
	}
}

func TestClassifyTraceResultsDetourVsCoPPSpike(t *testing.T) {
	// 1. Japan VPS hitting CHINANET-US (218.30.48.141) -> 电信163·绕美 [绕路线路]
	jpDetourUS := TraceProbeResult{
		Target:         TraceTarget{Name: "SH CT 163", Carrier: "CT", City: "Shanghai"},
		ResolvedTarget: "101.95.1.1",
		Status:         TraceStatusOK,
		Hops: []Hop{
			{TTL: 1, IP: "10.0.0.1", RTTMs: 0.5},
			{TTL: 3, IP: "129.250.6.70", RTTMs: 108.0},
			{TTL: 5, IP: "218.30.48.141", RTTMs: 112.0},
			{TTL: 7, IP: "202.97.50.1", RTTMs: 218.0},
			{TTL: 8, IP: "202.97.51.1", RTTMs: 221.0},
		},
	}
	results := []TraceProbeResult{jpDetourUS}
	ClassifyTraceResultsWithContext(context.Background(), results, RouteClassifyContext{OriginCountry: "JP"})
	got := results[0].Classification
	if got == nil || !got.Detour || got.Tier != RouteTierDetour || got.Rank != routeRankDetour || !strings.Contains(got.Label, "绕美") {
		t.Fatalf("JP->US->CN detour = %+v, want detour with 绕美", got)
	}

	// 2. Japan VPS with silent overseas hops but 195ms China-entry floor -> 联通4837 [绕路线路]
	jpHighRTT := TraceProbeResult{
		Target:         TraceTarget{Name: "SH CU 169", Carrier: "CU", City: "Shanghai"},
		ResolvedTarget: "112.64.1.1",
		Status:         TraceStatusOK,
		Hops: []Hop{
			{TTL: 1, IP: "10.0.0.1", RTTMs: 0.6},
			{TTL: 7, IP: "219.158.10.1", RTTMs: 192.4},
			{TTL: 8, IP: "219.158.20.1", RTTMs: 196.1},
		},
	}
	results = []TraceProbeResult{jpHighRTT}
	ClassifyTraceResultsWithContext(context.Background(), results, RouteClassifyContext{OriginCountry: "JP"})
	got = results[0].Classification
	if got == nil || !got.Detour || got.Code != "cu_4837_detour" || !strings.Contains(got.Label, "绕路线路") {
		t.Fatalf("JP 192ms detour = %+v, want cu_4837_detour", got)
	}

	// 3. CoPP single-hop RTT spike (hop 6 CMI 102.5ms -> hop 7 CMNET 50.9ms, exact user trace!) must NOT trigger detour!
	jpCoPPSpike := TraceProbeResult{
		Target:         TraceTarget{Name: "BJ CM CMNET", Carrier: "CM", City: "Beijing"},
		ResolvedTarget: "221.179.155.161",
		Status:         TraceStatusOK,
		Hops: []Hop{
			{TTL: 6, IP: "223.120.2.1", RTTMs: 102.5},
			{TTL: 7, IP: "221.183.10.1", RTTMs: 50.9},
		},
	}
	results = []TraceProbeResult{jpCoPPSpike}
	ClassifyTraceResultsWithContext(context.Background(), results, RouteClassifyContext{OriginCountry: "JP"})
	got = results[0].Classification
	if got == nil || got.Detour || got.Code != "cm_cmi" || got.Tier != RouteTierDirect {
		t.Fatalf("CoPP spike trace misclassified as %+v, want clean cm_cmi direct", got)
	}
}

func TestClassifyTraceResultsUnknownCarrier(t *testing.T) {
	result := classifyFixture(t, "CERNET", "202.97.1.1", []string{"10.0.0.1", "202.97.10.1"})
	if result.Classification.Confidence != routeConfidenceInconclusive {
		t.Errorf("confidence = %q, want inconclusive", result.Classification.Confidence)
	}
}

func TestClassifyTraceResultsSkipsEmptyAndUnresolvable(t *testing.T) {
	noHops := fixtureTraceResult("CT", "202.97.1.1", nil)
	notResolved := fixtureTraceResult("CT", "", []string{"202.97.10.1"})
	ClassifyTraceResults(context.Background(), []TraceProbeResult{noHops, notResolved})
	if noHops.Classification != nil {
		t.Error("expected no classification for result without hops")
	}
	if notResolved.Classification != nil {
		t.Error("expected no classification for result without resolved target")
	}
}

func TestClassifyTraceResultsNilContext(t *testing.T) {
	results := []TraceProbeResult{
		fixtureTraceResult("CM", "223.120.1.1", []string{"10.0.0.1", "223.120.10.1"}),
	}
	ClassifyTraceResults(nil, results)
	if results[0].Classification == nil {
		t.Fatal("expected classification with nil context")
	}
}
