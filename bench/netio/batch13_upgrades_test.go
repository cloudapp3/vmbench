package netio

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oneclickvirt/UnlockTests/executor"
	"github.com/oneclickvirt/UnlockTests/model"
)

func TestSelectSTUNServersPrioritizesRFC5780Endpoints(t *testing.T) {
	v4 := selectSTUNServers("ipv4")
	if len(v4) != natServerCount {
		t.Fatalf("len(selectSTUNServers(ipv4)) = %d, want %d", len(v4), natServerCount)
	}
	if v4[0] != "stun.hot-chilli.net:3478" {
		t.Fatalf("first ipv4 STUN server = %q, want stun.hot-chilli.net:3478", v4[0])
	}
	if natStepTimeout >= natProbeTimeout || natProbeTimeout > 10*time.Second {
		t.Fatalf("expected tight STUN step/overall timeouts, got step=%v overall=%v", natStepTimeout, natProbeTimeout)
	}
}

func TestProbeNetworkIdentitySkipsSTUNOnDirectPublicIP(t *testing.T) {
	deps := validNetworkIdentityDependencies()
	deps.skipSTUNOnDirect = true
	deps.localAddresses = func() ([]LocalGlobalAddress, []error) {
		return []LocalGlobalAddress{{Interface: "ens18", Address: "198.51.100.20", IPVersion: "v4"}}, nil
	}
	stunCalled := false
	deps.stunNAT = func(context.Context, string) *NATProbeEvidence {
		stunCalled = true
		return &NATProbeEvidence{Status: "ok", NATType: "Full Cone"}
	}
	result, err := probeNetworkIdentity(context.Background(), "v4", deps)
	if err != nil {
		t.Fatalf("probeNetworkIdentity() error = %v", err)
	}
	if stunCalled {
		t.Fatal("expected STUN probe to be skipped when public IPv4 is directly bound to local interface")
	}
	if result.STUNNAT == nil || result.STUNNAT.Status != "skipped" {
		t.Fatalf("STUNNAT = %+v, want skipped direct-interface evidence", result.STUNNAT)
	}
}

func TestProbeNetworkIdentityRunsSTUNAndSupplementaryProbesConcurrentlyOnNAT(t *testing.T) {
	deps := validNetworkIdentityDependencies()
	deps.skipSTUNOnDirect = true
	var active, peak int32
	track := func() {
		cur := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		atomic.AddInt32(&active, -1)
	}
	deps.stunNAT = func(context.Context, string) *NATProbeEvidence {
		track()
		return &NATProbeEvidence{Status: "ok", NATType: "Full Cone"}
	}
	deps.ipBGP = func(context.Context, string) *IPBGPEvidence {
		track()
		return &IPBGPEvidence{Status: "ok", ASN: "AS64500", Country: "US", RIR: "ARIN"}
	}
	deps.cidrNeighbors = func(context.Context, string) *CIDRNeighborsEvidence {
		track()
		return &CIDRNeighborsEvidence{Status: "unavailable", Message: "upstream prefix map unavailable"}
	}

	result, err := probeNetworkIdentity(context.Background(), "v4", deps)
	if err != nil {
		t.Fatalf("probeNetworkIdentity() error = %v", err)
	}
	if atomic.LoadInt32(&peak) < 2 {
		t.Fatalf("expected supplementary probes to run concurrently, peak concurrency = %d", peak)
	}
	if result.STUNNAT == nil || result.STUNNAT.NATType != "Full Cone" {
		t.Fatalf("STUNNAT = %+v, want Full Cone on NAT host", result.STUNNAT)
	}
	if result.OriginVerdict == nil || result.OriginVerdict.RegistryCountry != "US" {
		t.Fatalf("OriginVerdict = %+v, want enriched RIR verdict after ipBGP", result.OriginVerdict)
	}
}

func TestSanitizeNeighborFetchErrorDenoisesInvalidPNG(t *testing.T) {
	challenge, msg := sanitizeNeighborFetchError(errors.New("invalid PNG format"))
	if !challenge || msg != "upstream prefix map unavailable (bgp.tools challenge)" {
		t.Fatalf("sanitizeNeighborFetchError(invalid PNG) = (%v, %q)", challenge, msg)
	}
	challenge, msg = sanitizeNeighborFetchError(errors.New("dial tcp: connection refused"))
	if challenge || msg != "dial tcp: connection refused" {
		t.Fatalf("sanitizeNeighborFetchError(conn refused) = (%v, %q)", challenge, msg)
	}
}

func TestClassifyStructuredMediaStatusSeparatesTimeoutFromBlocked(t *testing.T) {
	// Real Moack capture: upstream UnlockTests returns Status="Banned" with Error="timeout".
	timedOut := executor.StructuredResult{
		Name: "Disney+", Status: model.StatusBanned, Error: "timeout", IPVersion: "ipv4",
	}
	if got := classifyStructuredMediaStatus(timedOut); got != "timeout" {
		t.Fatalf("classifyStructuredMediaStatus(Banned+timeout) = %q, want timeout", got)
	}

	// Real block: Status="Banned" with Error="blocked" or Region="kr".
	realBlock := executor.StructuredResult{
		Name: "Claude", Status: model.StatusBanned, Region: "kr", Error: "blocked", IPVersion: "ipv4",
	}
	if got := classifyStructuredMediaStatus(realBlock); got != "blocked" {
		t.Fatalf("classifyStructuredMediaStatus(Banned+blocked) = %q, want blocked", got)
	}

	// Transport failure mislabeled Banned -> unknown (never false-positive blocked).
	dnsErr := executor.StructuredResult{
		Name: "TikTok", Status: model.StatusBanned, Error: "dns_failed", IPVersion: "ipv4",
	}
	if got := classifyStructuredMediaStatus(dnsErr); got != "unknown" {
		t.Fatalf("classifyStructuredMediaStatus(Banned+dns_failed) = %q, want unknown", got)
	}

	built := buildMediaResult("globe", "ipv4", []executor.StructuredResult{
		{Name: "Netflix", Status: model.StatusYes, Region: "kr", IPVersion: "ipv4"},
		timedOut,
		realBlock,
		dnsErr,
	})
	if built.Summary.Available != 1 || built.Summary.Blocked != 1 || built.Summary.Timeout != 1 || built.Summary.Unknown != 1 {
		t.Fatalf("unexpected MediaSummary: %+v", built.Summary)
	}
}

func TestClassifyCERNETAndCSTNETRoutes(t *testing.T) {
	// Real Moack BJ CERNET hops: 202.112.38.142 -> 118.229.4.74 -> 101.6.15.130
	cernet := classifyFixture(t, "CERNET", "101.6.15.130", []string{
		"172.18.1.2", "38.150.75.1", "202.112.38.142", "118.229.4.74", "101.6.15.130",
	})
	if cernet.Classification.Code != "cernet_4538" || cernet.Classification.Confidence != "confirmed" {
		t.Fatalf("CERNET classification = %+v, want confirmed cernet_4538", cernet.Classification)
	}

	// Real Moack BJ CSTNET hops: 63.220.198.25 -> 159.226.254.229 -> 159.226.254.13
	cstnet := classifyFixture(t, "CSTNET", "159.226.254.13", []string{
		"172.18.1.2", "63.220.198.25", "159.226.254.229", "159.226.254.13",
	})
	if cstnet.Classification.Code != "cstnet_7497" || cstnet.Classification.Confidence != "confirmed" {
		t.Fatalf("CSTNET classification = %+v, want confirmed cstnet_7497", cstnet.Classification)
	}

	// IPv6 CERNET & CSTNET HopASN lookup
	if got := HopASN("2001:da8:200::1"); got != "AS4538" {
		t.Fatalf("HopASN(CERNET v6) = %q, want AS4538", got)
	}
	if got := HopASN("2400:dd00:1::1"); got != "AS7497" {
		t.Fatalf("HopASN(CSTNET v6) = %q, want AS7497", got)
	}
}
