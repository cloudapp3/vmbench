package netio

import (
	"context"
	"net"
	"strings"
)

// RouteClassifyContext provides optional host-level evidence (the VPS's own
// origin country code and nationwide ChinaPing carrier latency averages) so the
// offline classifier can separate standard direct routes from trans-oceanic or
// cross-regional detours without issuing external network requests.
type RouteClassifyContext struct {
	OriginCountry    string
	CarrierPingAvgMs map[string]float64
}

// ClassifyTraceResults enriches already-collected traceroute results with a
// per-target return-route line classification using hop evidence alone.
func ClassifyTraceResults(ctx context.Context, results []TraceProbeResult) {
	ClassifyTraceResultsWithContext(ctx, results, RouteClassifyContext{})
}

// ClassifyTraceResultsWithContext enriches traceroute results using both
// hop-level ASN/geo/RTT evidence and optional host origin + ChinaPing context.
// Classification verdicts and hop annotations always share the exact same
// HopASN prefix table so they can never disagree.
func ClassifyTraceResultsWithContext(ctx context.Context, results []TraceProbeResult, meta RouteClassifyContext) {
	_ = ctx // classification is 100% deterministic CPU-only evaluation
	for i := range results {
		result := &results[i]
		if len(result.Hops) == 0 {
			continue
		}
		resolved := strings.TrimSpace(result.ResolvedTarget)
		if resolved == "" || net.ParseIP(resolved) == nil {
			continue
		}
		annotateHopASNs(result)
		classification := classifyReturnRouteWithContext(result.Target, resolved, result.Hops, result.DestinationReached, meta)
		result.Classification = &classification
		result.ObservedASNs = observedRouteASNs(result.Hops)
	}
}

// annotateHopASNs labels each responding hop with a carrier or major transit
// backbone ASN where the address matches a verified prefix.
func annotateHopASNs(result *TraceProbeResult) {
	for i := range result.Hops {
		if result.Hops[i].Timeout || result.Hops[i].IP == "" {
			continue
		}
		result.Hops[i].ASN = HopASN(result.Hops[i].IP)
	}
}
