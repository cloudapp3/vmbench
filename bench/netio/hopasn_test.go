package netio

import (
	"context"
	"testing"
)

func TestHopASNIpv4CarrierAndTransitRules(t *testing.T) {
	cases := map[string]string{
		"202.97.10.1":    "AS4134",
		"59.43.10.1":     "AS4809",
		"69.194.10.1":    "AS23764",
		"203.22.177.85":  "AS23764",
		"219.158.10.1":   "AS4837",
		"218.105.10.1":   "AS9929",
		"210.51.10.1":    "AS9929",
		"210.14.161.62":  "AS9929",
		"162.219.85.85":  "AS10099",
		"202.77.23.137":  "AS10099",
		"207.254.177.1":  "AS19174",
		"223.118.10.1":   "AS58453",
		"223.118.34.1":   "AS58807", // CMIN2 /21 inside 223.118/16
		"223.119.28.10":  "AS58807", // CMIN2 Japan N2
		"223.119.74.10":  "AS58807", // CMIN2 US N2
		"223.120.10.1":   "AS58453", // Ordinary CMI in 223.120.0.0/17
		"223.120.127.9":  "AS58453", // Ordinary CMI upper boundary
		"223.120.128.1":  "AS58807", // CMIN2 223.120.128.0/17 lower boundary
		"223.120.161.5":  "AS58807", // CMIN2 Shanghai gateway
		"223.120.197.1":  "AS58807", // CMIN2 Los Angeles gateway
		"221.183.10.1":   "AS9808",
		"221.179.155.1":  "AS9808",
		"221.110.187.1":  "AS17676", // SoftBank BBTEC
		"210.130.133.29": "AS2497",  // IIJ
		"106.187.12.49":  "AS2516",  // KDDI
		"129.250.6.70":   "AS2914",  // NTT
		"154.54.12.1":    "AS174",   // Cogent
		"62.115.125.1":   "AS1299",  // Arelion
		"4.69.140.1":     "AS3356",  // Lumen
		"184.105.64.1":   "AS6939",  // Hurricane Electric
		"63.218.249.1":   "AS3491",  // PCCW
		"218.30.48.141":  "",        // CHINANET-US peering handoff kept out of domestic AS4134
		"8.8.8.8":        "",
		"96.9.228.95":    "",
		"192.168.1.1":    "",
		"127.0.0.1":      "",
		"not-an-ip":      "",
	}
	for ip, want := range cases {
		if got := HopASN(ip); got != want {
			t.Errorf("HopASN(%q) = %q, want %q", ip, got, want)
		}
	}
}

func TestHopGeoHints(t *testing.T) {
	cases := map[string]string{
		"218.30.48.141":     "US",
		"2605:9d80:8081::a": "US",
		"207.254.177.1":     "US",
		"223.119.74.1":      "US",
		"223.119.88.1":      "EU",
		"46.19.162.1":       "EU",
		"223.119.28.1":      "JP",
		"221.110.187.1":     "JP",
		"210.130.1.1":       "JP",
		"202.97.10.1":       "",
	}
	for ip, want := range cases {
		if got := HopGeoHint(ip); got != want {
			t.Errorf("HopGeoHint(%q) = %q, want %q", ip, got, want)
		}
	}
}

func TestHopASNIpv6LongestPrefixMatch(t *testing.T) {
	if got := HopASN("2400:9380:8001::1"); got != "AS4134" {
		t.Errorf("HopASN ipv6 163 = %q, want AS4134", got)
	}
	// 2402:4f00:f000::/36 (CMIN2 AS58807) must beat 2402:4f00::/32 (CMI AS58453).
	if got := HopASN("2402:4f00:f000::1"); got != "AS58807" {
		t.Errorf("HopASN ipv6 CMIN2 = %q, want AS58807", got)
	}
	if got := HopASN("2402:4f00:100::1"); got != "AS58453" {
		t.Errorf("HopASN ipv6 CMI = %q, want AS58453", got)
	}
	if got := HopASN("2001:4860:4860::8888"); got != "" {
		t.Errorf("HopASN non-carrier ipv6 = %q, want empty", got)
	}
}

func TestClassifyTraceResultsAnnotatesHopASNs(t *testing.T) {
	results := []TraceProbeResult{
		fixtureTraceResult("CT", "202.97.1.1", []string{"10.0.0.1", "202.97.10.1", "8.8.4.4"}),
	}
	ClassifyTraceResults(context.Background(), results)
	hops := results[0].Hops
	if hops[0].ASN != "" {
		t.Errorf("private hop annotated as %q, want empty", hops[0].ASN)
	}
	if hops[1].ASN != "AS4134" {
		t.Errorf("carrier hop annotated as %q, want AS4134", hops[1].ASN)
	}
	if hops[2].ASN != "" {
		t.Errorf("non-carrier hop annotated as %q, want empty", hops[2].ASN)
	}
}
