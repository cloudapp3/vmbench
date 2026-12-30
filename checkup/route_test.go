package checkup

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/nodecatalog"
)

func TestSummarizeRouteResultsUsesDestinationStatus(t *testing.T) {
	reached := true
	notReached := false
	tests := []struct {
		name        string
		results     []netio.TraceProbeResult
		wantStatus  string
		wantMessage string
	}{
		{name: "none", wantStatus: "error", wantMessage: "no traceroute targets selected"},
		{
			name: "all destinations reached",
			results: []netio.TraceProbeResult{
				{Status: netio.TraceStatusOK, DestinationReached: &reached},
				{Status: netio.TraceStatusOK, DestinationReached: &reached},
			},
			wantStatus:  "ok",
			wantMessage: "2/2 destinations reached",
		},
		{
			name: "hops without destination are partial",
			results: []netio.TraceProbeResult{
				{Status: netio.TraceStatusPartial, DestinationReached: &notReached, Hops: []netio.Hop{{TTL: 1, IP: "192.0.2.1"}}},
				{Status: netio.TraceStatusError, DestinationReached: &notReached, Error: "command missing"},
			},
			wantStatus:  "partial",
			wantMessage: "0/2 destinations reached; 1 partial; 1 errors",
		},
		{
			name: "legacy error-free result remains readable",
			results: []netio.TraceProbeResult{
				{Hops: []netio.Hop{{TTL: 1, IP: "192.0.2.1"}}},
			},
			wantStatus:  "ok",
			wantMessage: "1/1 destinations reached",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, message := summarizeRouteResults(tt.results)
			if status != tt.wantStatus || message != tt.wantMessage {
				t.Fatalf("summarizeRouteResults() = %q, %q; want %q, %q", status, message, tt.wantStatus, tt.wantMessage)
			}
		})
	}
}

func TestRouteTargetsForManifestExcludesPremiumHostedTargetsByDefault(t *testing.T) {
	manifest, err := nodecatalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	defaultTargets := routeTargetsForManifest(manifest, DefaultRoutePresets(), "v4")
	if len(defaultTargets) == 0 {
		t.Fatal("expected non-empty default IPv4 route targets")
	}
	for _, target := range defaultTargets {
		if target.AS == 4809 || target.AS == 9929 || target.AS == 58807 {
			t.Fatalf("premium-hosted target %s (AS%d) leaked into default return-route sweep", target.ID, target.AS)
		}
	}
	withPremium := routeTargetsForManifest(manifest, []string{"gz", "premium"}, "v4")
	sawPremium := false
	for _, target := range withPremium {
		if target.AS == 4809 || target.AS == 9929 || target.AS == 58807 {
			sawPremium = true
			break
		}
	}
	if !sawPremium {
		t.Fatal("expected explicit 'premium' preset to retain premium-hosted targets")
	}
}

func TestReconcileRouteSectionAppliesHostOriginDetourDetection(t *testing.T) {
	reached := true
	report := CheckupReport{
		NetworkInfo: NetworkInfoSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Result: &NetworkIdentityResult{
				PublicIPv4: &PublicIPIdentity{IP: "203.0.113.10", CountryCode: "JP"},
			},
		},
		Route: RouteSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Results: []RouteRun{
				{
					Target:             netio.TraceTarget{Name: "SH CT 163", City: "Shanghai", Carrier: "CT", AS: 4134},
					ResolvedTarget:     "101.95.1.1",
					DestinationReached: &reached,
					Status:             netio.TraceStatusOK,
					Hops: []netio.Hop{
						{TTL: 1, IP: "10.0.0.1", RTTMs: 0.5},
						{TTL: 5, IP: "218.30.48.141", RTTMs: 112.0},
						{TTL: 7, IP: "202.97.50.1", RTTMs: 215.0},
						{TTL: 8, IP: "202.97.51.1", RTTMs: 219.0},
					},
				},
			},
		},
	}
	reconcileRouteSection(context.Background(), &report)
	got := report.Route.Results[0]
	if got.Classification == nil || !got.Classification.Detour || RouteLineTone(got) != "err" {
		t.Fatalf("reconcileRouteSection() classification = %+v, tone = %q; want detour/err", got.Classification, RouteLineTone(got))
	}
	if report.Route.Summary != "CT:163·绕美" {
		t.Fatalf("report.Route.Summary = %q, want %q", report.Route.Summary, "CT:163·绕美")
	}
}

func TestWriteConsoleIncludesRouteReachabilityEvidence(t *testing.T) {
	notReached := false
	report := CheckupReport{Route: RouteSection{
		SectionState: SectionState{Enabled: true, Status: "partial", Message: "0/1 destinations reached; 1 partial"},
		Results: []RouteRun{{
			Target:             netio.TraceTarget{Name: "Route target", City: "Chengdu", Carrier: "CERNET"},
			ResolvedTarget:     "203.0.113.8",
			DestinationReached: &notReached,
			Status:             netio.TraceStatusPartial,
			ProbeProtocol:      "tcp",
			ProbeTool:          "traceroute",
			Hops:               []netio.Hop{{TTL: 1, IP: "192.0.2.1"}},
		}},
	}}
	var output bytes.Buffer
	if err := WriteConsole(&output, report); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"destinations reached", "Resolved", "203.0.113.8", "Unknown line", "partial (unreached)"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("console output missing %q:\n%s", want, output.String())
		}
	}
}

func TestRouteLineTextPrefersClassificationLabel(t *testing.T) {
	classification := &netio.RouteClassification{
		Code: "ct_163", Label: "电信163   [普通直连]", Confidence: "confirmed", Rank: 2,
	}
	if got := RouteLineText(netio.TraceProbeResult{Classification: classification}); got != "电信163 [普通直连]" {
		t.Fatalf("RouteLineText() = %q; want collapsed label", got)
	}
}

func TestRouteLineTextTranslatesObservedASNs(t *testing.T) {
	tests := []struct {
		name string
		asns []string
		want string
	}{
		{
			name: "AS4809 with AS4134 is the CN2 GT hand-off",
			asns: []string{"AS4134", "AS4809"},
			want: "电信CN2GT [优化线路] 电信163 [普通直连]",
		},
		{
			name: "AS4809 alone indicates the CN2 GIA backbone",
			asns: []string{"AS4809"},
			want: "电信CN2GIA [精品线路]",
		},
		{
			name: "plain 163 evidence stays visible",
			asns: []string{"AS4134"},
			want: "电信163 [普通直连]",
		},
		{
			name: "international transit ASN alone produces unknown line",
			asns: []string{"AS2914", "AS64512"},
			want: "Unknown line",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RouteLineText(netio.TraceProbeResult{ObservedASNs: tt.asns}); got != tt.want {
				t.Fatalf("RouteLineText(%v) = %q; want %q", tt.asns, got, tt.want)
			}
		})
	}
}

func TestRouteLineTextIgnoresInconclusiveClassification(t *testing.T) {
	classification := &netio.RouteClassification{
		Code: "cu_unknown", Label: "线路证据不足", Confidence: "inconclusive",
	}
	result := netio.TraceProbeResult{Classification: classification, ObservedASNs: []string{"AS9929"}}
	if got := RouteLineText(result); got != "联通9929 [精品线路]" {
		t.Fatalf("RouteLineText() = %q; want observed ASN fallback", got)
	}
	if got := RouteLineText(netio.TraceProbeResult{Classification: classification}); got != "Unknown line" {
		t.Fatalf("RouteLineText() = %q; want unknown-line fallback", got)
	}
}

func TestRouteLineTextWithoutEvidenceIsLocalized(t *testing.T) {
	if got := RouteLineText(netio.TraceProbeResult{}); got == "" {
		t.Fatal("RouteLineText() = empty; want a non-empty unknown-line label")
	}
}

func TestRouteLineToneGradesEvidence(t *testing.T) {
	tests := []struct {
		name   string
		result netio.TraceProbeResult
		want   string
	}{
		{
			name: "premium classification is ok",
			result: netio.TraceProbeResult{Classification: &netio.RouteClassification{
				Code: "ct_cn2_gia", Label: "电信CN2GIA [精品线路]", Confidence: "confirmed", Rank: 5,
			}},
			want: "ok",
		},
		{
			name: "plain 163 direct is muted",
			result: netio.TraceProbeResult{Classification: &netio.RouteClassification{
				Code: "ct_163", Label: "电信163 [普通直连]", Confidence: "confirmed", Rank: 2,
			}},
			want: "muted",
		},
		{
			name: "detour classification is err",
			result: netio.TraceProbeResult{Classification: &netio.RouteClassification{
				Code: "ct_163_detour", Label: "电信163 [绕路线路]", Confidence: "confirmed", Rank: 1, Detour: true,
			}},
			want: "err",
		},
		{
			name: "inconclusive with quality ASN evidence is ok",
			result: netio.TraceProbeResult{
				Classification: &netio.RouteClassification{Code: "cu_unknown", Confidence: "inconclusive"},
				ObservedASNs:   []string{"AS9929"},
			},
			want: "ok",
		},
		{
			name:   "plain ASN evidence without classification is muted",
			result: netio.TraceProbeResult{ObservedASNs: []string{"AS4134"}},
			want:   "muted",
		},
		{
			name:   "no evidence is warn",
			result: netio.TraceProbeResult{},
			want:   "warn",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RouteLineTone(tt.result); got != tt.want {
				t.Fatalf("RouteLineTone() = %q; want %q", got, tt.want)
			}
		})
	}
}
