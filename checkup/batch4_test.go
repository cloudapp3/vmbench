package checkup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/checkupcompare"
	"github.com/cloudapp3/vmbench/i18n"
)

func TestBuildGlobalSpeedGroupCoversSixHubsWithMirrorFallback(t *testing.T) {
	origProber := globalNodeProber
	origPreflighter := globalHubMirrorsPreflighter
	t.Cleanup(func() {
		globalNodeProber = origProber
		globalHubMirrorsPreflighter = origPreflighter
	})
	globalHubMirrorsPreflighter = nil

	calls := map[string]int{}
	globalNodeProber = func(_ context.Context, node netio.SpeedNode, window time.Duration, _ float64) (*netio.GlobalProbeResult, error) {
		calls[node.ID]++
		// Simulate primary HK mirror failing so fallback HK mirror takes over.
		if node.ID == "download-leaseweb-hk" {
			return &netio.GlobalProbeResult{Bytes: 512, Elapsed: 2 * time.Second}, errors.New("simulated mirror busy")
		}
		if node.ID == "download-nearoute-hk" && (node.TrafficBytes != netio.GlobalHubTrafficBytes-512 || window != netio.GlobalHubDownloadWindow-2*time.Second) {
			t.Fatalf("fallback did not inherit the remaining budget: %d bytes, %s", node.TrafficBytes, window)
		}
		return &netio.GlobalProbeResult{
			Node:      node,
			Bytes:     16 * 1024 * 1024,
			Elapsed:   200 * time.Millisecond,
			LatencyMs: 38.5,
		}, nil
	}

	group := buildGlobalSpeedGroup(context.Background(), Options{})
	if group.Status != "ok" || group.Available != 6 || group.Failed != 0 {
		t.Fatalf("buildGlobalSpeedGroup = status %q, %d ok/%d failed, want ok 6/0", group.Status, group.Available, group.Failed)
	}
	if calls["download-leaseweb-hk"] != 1 || calls["download-nearoute-hk"] != 1 {
		t.Fatalf("expected HK primary->fallback retry, got calls=%v", calls)
	}
	for _, p := range group.Providers {
		if p.DownloadMbps <= 0 || p.LatencyMs <= 0 {
			t.Fatalf("provider %s missing speed or latency: %+v", p.ID, p)
		}
	}
}

func TestRunPingSectionProvincesScopeAndRendering(t *testing.T) {
	origProber := provinceMatrixProber
	t.Cleanup(func() { provinceMatrixProber = origProber })

	provinceMatrixProber = func(_ context.Context, ipVersion string) (*netio.ProvincePingMatrix, error) {
		return &netio.ProvincePingMatrix{
			Revision:     "2026-12-07.1",
			IPFamily:     ipVersion,
			PayloadBytes: 1360,
			TotalCells:   3,
			OKCells:      3,
			CarrierAvgMs: map[string]float64{"ct": 141.2, "cu": 152.4, "cm": 166.8},
			Rows: []netio.ProvinceMatrixRow{
				{
					Code:   "BJ",
					NameZH: "北京",
					NameEN: "Beijing",
					CT:     &netio.ProvinceCellResult{Carrier: "ct", Status: "ok", Target: "ct.example:80", ProbeProtocol: "tcp-large", PayloadBytes: 1360, AvgLatencyMs: 141.2},
					CU:     &netio.ProvinceCellResult{Carrier: "cu", Status: "ok", Target: "cu.example:80", ProbeProtocol: "tcp-large", PayloadBytes: 1360, AvgLatencyMs: 152.4},
					CM:     &netio.ProvinceCellResult{Carrier: "cm", Status: "ok", Target: "192.0.2.3", ProbeProtocol: "icmp-large", PayloadBytes: 1360, AvgLatencyMs: 166.8, PacketLoss: 25},
				},
			},
		}, nil
	}

	opts := PrepareOptions(Options{
		Sections:  SectionSelector{Ping: true},
		PingScope: PingScopeProvinces,
		IPVersion: "v4",
	})
	rep := NewCheckupReport(opts)
	runPingSection(context.Background(), opts, &rep)

	if rep.Ping.Status != "ok" || rep.Ping.ProvinceMatrix == nil {
		t.Fatalf("Ping section = %+v, want ok with ProvinceMatrix", rep.Ping)
	}

	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	var md bytes.Buffer
	if err := WriteMarkdown(&md, rep); err != nil {
		t.Fatalf("WriteMarkdown error: %v", err)
	}
	for _, want := range []string{"大陆 31 省三网大包回程延迟", "电信均值 141.2 ms", "北京", "141ms", "167ms(25%)", "vmbench 体检摘要"} {
		if !strings.Contains(md.String(), want) {
			t.Fatalf("markdown missing %q:\n%s", want, md.String())
		}
	}
	summary, details, found := strings.Cut(md.String(), "<details>")
	if !found || strings.Count(summary, "\n| **") != 5 ||
		!strings.Contains(summary, "| **综合表现** | 本次无可用数据 |") ||
		!strings.Contains(details, "<summary>") {
		t.Fatalf("expected five summary rows and collapsed details:\n%s", md.String())
	}

	var htmlBuf bytes.Buffer
	if err := WriteHTML(&htmlBuf, rep); err != nil {
		t.Fatalf("WriteHTML error: %v", err)
	}
	if !strings.Contains(htmlBuf.String(), "141.2ms") || !strings.Contains(htmlBuf.String(), "<th scope=\"row\">北京</th>") {
		t.Fatalf("HTML missing province matrix rows")
	}

	// Verify checkupcompare diffs 31-province cells cleanly across two reports.
	rep2 := rep
	rep2.ReportID = "rep-2"
	matCopy := *rep.Ping.ProvinceMatrix
	rowCopy := matCopy.Rows[0]
	ctCopy := *rowCopy.CT
	ctCopy.AvgLatencyMs = 120.0
	rowCopy.CT = &ctCopy
	matCopy.Rows = []netio.ProvinceMatrixRow{rowCopy}
	rep2.Ping.ProvinceMatrix = &matCopy

	b1, _ := json.Marshal(rep)
	b2, _ := json.Marshal(rep2)
	cmpRes, err := checkupcompare.Compare([][]byte{b1, b2})
	if err != nil {
		t.Fatalf("checkupcompare.Compare error: %v", err)
	}
	foundProvMetric := false
	for _, m := range cmpRes.Metrics {
		if m.Name == "province_bj_ct/latency" && m.Comparable {
			foundProvMetric = true
			break
		}
	}
	if !foundProvMetric {
		t.Fatalf("expected comparable province_bj_ct/latency in compare output, got %+v", cmpRes.Metrics)
	}
}

func TestIPQualityMultiDBRenderingAndDigest(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	tTrue := true
	tFalse := false
	rep := CheckupReport{
		IPQuality: IPQualitySection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Result: &netio.IPQualityResult{
				BasicInfo: &netio.IPBasicInfo{IP: "203.0.113.9", CountryCode: "HK", ASN: 4760, Org: "Acme Cloud"},
				OriginVerdict: &netio.IPOriginVerdict{
					Kind:       netio.IPOriginBroadcast,
					Confidence: "confirmed",
					Reason:     "Geo HK != RDAP US",
				},
				Usage: &netio.IPUsageClassification{
					ASNType:           netio.IPUsageISP,
					ASNTypeSource:     "IPinfo+PeeringDB",
					CompanyType:       netio.IPUsageHosting,
					CompanyTypeSource: "IPinfo",
					Consistent:        false,
					MatchStatus:       "mismatch",
				},
				Databases: []netio.IPDatabaseAssessment{
					{Database: "Scamalytics", Status: "ok", Score: "12/100 (low)", CompanyType: netio.IPUsageHosting, Hosting: &tTrue, VPN: &tFalse, CountryCode: "HK"},
					{Database: "IPinfo", Status: "ok", Score: "hosting", ASNType: netio.IPUsageISP, CompanyType: netio.IPUsageHosting, Hosting: &tTrue, CountryCode: "HK"},
				},
				RiskFactors: &netio.IPRiskFactors{
					Hosting: []string{"Scamalytics", "IPinfo"},
				},
				Score: &netio.IPScore{Total: 94, MaxTotal: 100, Level: "Low"},
			},
		},
	}

	var con bytes.Buffer
	if err := WriteConsole(&con, rep); err != nil {
		t.Fatalf("WriteConsole error: %v", err)
	}
	for _, want := range []string{"属性分类", "ISP (家宽/运营商)", "Hosting (机房托管)", "属性不一致", "Scamalytics", "12/100 (低风险)", "家宽/运营商 / 机房托管"} {
		if !strings.Contains(con.String(), want) {
			t.Fatalf("console output missing %q:\n%s", want, con.String())
		}
	}

	digest := OneLineDigest(rep)
	if !strings.Contains(digest, "ISP≠Hosting") || !strings.Contains(digest, "Scamalytics 12/100 (low)") {
		t.Fatalf("digest missing dual-usage or Scamalytics score: %q", digest)
	}
}
