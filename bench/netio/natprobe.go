package netio

import (
	"context"
	"strings"
	"time"

	"github.com/oneclickvirt/gostun/model"
	"github.com/oneclickvirt/gostun/stuncheck"
)

// NATServerResult records one STUN server view of the NAT.
type NATServerResult struct {
	Server  string `json:"server"`
	Status  string `json:"status"`
	NATType string `json:"nat_type,omitempty"`
	Error   string `json:"error,omitempty"`
}

// NATProbeEvidence stores the STUN-based NAT classification (gostun,
// Apache-2.0): cone/symmetric type, mapping/filtering behavior, port
// preservation, and hairpin capability. It supplements the conservative
// address-comparison heuristic in NATHeuristic and never gates the section.
type NATProbeEvidence struct {
	Status            string            `json:"status"` // ok | partial | error | unsupported
	NATType           string            `json:"nat_type,omitempty"`
	MappingBehavior   string            `json:"mapping_behavior,omitempty"`
	FilteringBehavior string            `json:"filtering_behavior,omitempty"`
	PortPreservation  string            `json:"port_preservation,omitempty"`
	Hairpin           string            `json:"hairpin,omitempty"`
	Partial           bool              `json:"partial,omitempty"`
	Successful        int               `json:"successful,omitempty"`
	Failed            int               `json:"failed,omitempty"`
	Results           []NATServerResult `json:"results,omitempty"`
	Message           string            `json:"message,omitempty"`
}

// natProbeTimeout bounds the whole multi-server STUN classification so dead
// UDP paths can never stall Stage 2 behind a 45s timeout.
const natProbeTimeout = 7 * time.Second

// natStepTimeout bounds each per-server STUN binding / RFC 5780 transaction.
// Passing natProbeTimeout into ProbeConfig.Timeout previously caused gostun to
// wait the full overall budget on a single dead UDP packet.
const natStepTimeout = 2 * time.Second

// natServerCount caps the servers tried per family so restricted networks
// fail fast instead of exhausting every candidate.
const natServerCount = 4

var (
	preferredSTUNServersIPv4 = []string{
		"stun.hot-chilli.net:3478",
		"stun.fitauto.ru:3478",
		"stun.ipfire.org:3478",
		"stun.flashdance.cx:3478",
	}
	preferredSTUNServersIPv6 = []string{
		"stun.hot-chilli.net:3478",
		"stun.ipfire.org:3478",
		"stun.flashdance.cx:3478",
		"stun.f.haeder.net:3478",
	}
)

func selectSTUNServers(family string) []string {
	merge := func(primary, fallback []string, limit int) []string {
		seen := make(map[string]struct{}, limit)
		out := make([]string, 0, limit)
		for _, list := range [][]string{primary, fallback} {
			for _, srv := range list {
				srv = strings.TrimSpace(srv)
				if srv == "" {
					continue
				}
				if _, ok := seen[srv]; ok {
					continue
				}
				seen[srv] = struct{}{}
				out = append(out, srv)
				if len(out) >= limit {
					return out
				}
			}
		}
		return out
	}
	switch family {
	case "ipv6":
		return merge(preferredSTUNServersIPv6, model.GetDefaultServers("ipv6"), natServerCount)
	case "both":
		v4 := merge(preferredSTUNServersIPv4, model.GetDefaultServers("ipv4"), natServerCount)
		v6 := merge(preferredSTUNServersIPv6, model.GetDefaultServers("ipv6"), natServerCount)
		return merge(v4, v6, natServerCount*2)
	default:
		return merge(preferredSTUNServersIPv4, model.GetDefaultServers("ipv4"), natServerCount)
	}
}

// DirectInterfaceNATEvidence returns the fast-path STUN evidence used when
// every observed public IP is directly assigned to a local interface, meaning
// there is no local NAT translation layer to classify via RFC 5780 UDP probes.
func DirectInterfaceNATEvidence() *NATProbeEvidence {
	return &NATProbeEvidence{
		Status:  "skipped",
		Message: "public IP is directly assigned to a local interface; no NAT layer to classify",
	}
}

// ProbeNATType runs the gostun STUN classification for the requested family
// ("v4", "v6", or "dual"). UDP-restricted environments surface as a
// structured error evidence entry.
func ProbeNATType(ctx context.Context, ipVersion string) *NATProbeEvidence {
	family := "ipv4"
	switch strings.ToLower(strings.TrimSpace(ipVersion)) {
	case "v6", "ipv6", "6":
		family = "ipv6"
	case "dual", "both", "all":
		family = "both"
	}
	servers := selectSTUNServers(family)
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, natProbeTimeout)
	defer cancel()
	summary := stuncheck.ProbeNAT(probeCtx, stuncheck.ProbeConfig{
		Servers:       servers,
		IPVersion:     family,
		Timeout:       natStepTimeout,
		MaxConcurrent: natServerCount,
	})
	return natEvidenceFromSummary(&summary)
}

// natEvidenceFromSummary maps a gostun NATSummary onto the vmbench wire
// shape; mapping is pure so tests can drive it from fixtures.
func natEvidenceFromSummary(summary *stuncheck.NATSummary) *NATProbeEvidence {
	if summary == nil {
		return &NATProbeEvidence{Status: "error", Message: "no NAT summary"}
	}
	evidence := &NATProbeEvidence{
		Partial:    summary.Partial,
		Successful: summary.Successful,
		Failed:     summary.Failed,
	}
	for _, report := range summary.Results {
		item := NATServerResult{
			Server:  report.Server,
			Status:  string(report.Status),
			NATType: report.NATType,
			Error:   report.Error,
		}
		evidence.Results = append(evidence.Results, item)
		if evidence.NATType == "" && report.NATType != "" && strings.EqualFold(string(report.Status), string(stuncheck.CapabilityAvailable)) {
			evidence.NATType = report.NATType
			evidence.MappingBehavior = report.MappingBehavior
			evidence.FilteringBehavior = report.FilteringBehavior
			evidence.PortPreservation = string(report.PortPreservation)
			evidence.Hairpin = string(report.Hairpin)
		}
	}
	switch {
	case summary.Successful > 0 && summary.Failed == 0:
		evidence.Status = "ok"
	case summary.Successful > 0:
		evidence.Status = "partial"
	case strings.TrimSpace(summary.Error) != "":
		evidence.Status = "error"
		evidence.Message = summary.Error
	default:
		evidence.Status = "unsupported"
		evidence.Message = "no STUN server produced a conclusive response"
	}
	if evidence.NATType == "" && evidence.Status != "error" {
		evidence.NATType = "Inconclusive"
	}
	if evidence.MappingBehavior == "" && summary.MappingConsistency != "" {
		evidence.MappingBehavior = string(summary.MappingConsistency)
	}
	if evidence.PortPreservation == "" && summary.PortPreservationConsistency != "" {
		evidence.PortPreservation = string(summary.PortPreservationConsistency)
	}
	if evidence.Hairpin == "" && summary.HairpinConsistency != "" {
		evidence.Hairpin = string(summary.HairpinConsistency)
	}
	return evidence
}
