package checkup

import (
	"bytes"
	"strings"
	"testing"

	vmbench "github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestHumanFirstCheckupConsoleAndTwoColumnProvinceMatrix(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	tTrue := true
	reached := true

	rows := make([]netio.ProvinceMatrixRow, 0, 6)
	for _, p := range []struct{ code, zh, en string }{
		{"BJ", "北京", "Beijing"},
		{"SH", "上海", "Shanghai"},
		{"GD", "广东", "Guangdong"},
		{"JS", "江苏", "Jiangsu"},
		{"ZJ", "浙江", "Zhejiang"},
		{"SC", "四川", "Sichuan"},
	} {
		rows = append(rows, netio.ProvinceMatrixRow{
			Code:   p.code,
			NameZH: p.zh,
			NameEN: p.en,
			CT:     &netio.ProvinceCellResult{Carrier: "ct", Status: "ok", ProbeProtocol: "tcp-large", PayloadBytes: 1360, AvgLatencyMs: 138},
			CU:     &netio.ProvinceCellResult{Carrier: "cu", Status: "ok", ProbeProtocol: "tcp-large", PayloadBytes: 1360, AvgLatencyMs: 145},
			CM:     &netio.ProvinceCellResult{Carrier: "cm", Status: "ok", ProbeProtocol: "icmp-large", PayloadBytes: 1360, AvgLatencyMs: 152},
		})
	}

	rep := CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		Message:    "9/9 sections ok",
		System: sysinfo.SystemInfo{
			CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 7763", PhysicalCores: 2, LogicalCores: 2},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 4 * 1024 * 1024 * 1024, Type: "DDR4"},
			OS:             sysinfo.OSInfo{Name: "Debian 13", Kernel: "6.12.0"},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
			Platform:       sysinfo.PlatformDiagnostics{VirtioBalloon: "absent", KSM: "disabled"},
		},
		Hardware: HardwareSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Report: &vmbench.Report{
				Results: vmbench.ResultsSection{
					Workloads: []vmbench.WorkloadEntry{
						{
							Name:     "CPU Single-Core (sysbench)",
							Category: "Integer",
							Result:   &vmbench.ResultEntry{MedianMS: 5002.1, ThroughputPerSec: 2410, ThroughputUnit: "events/sec", Detail: "sysbench cpu --threads=1 --cpu-max-prime=20000 run"},
						},
						{
							Name:     "Memory Sequential Read (sysbench)",
							Category: "Memory",
							Result:   &vmbench.ResultEntry{MedianMS: 5000.4, ThroughputPerSec: 29124, ThroughputUnit: "MiB/s", Detail: "sysbench memory --memory-oper=read"},
						},
						{
							Name:     "Disk 4K Random Read Q1 (fio)",
							Category: "Disk",
							Result:   &vmbench.ResultEntry{MedianMS: 5011.0, ThroughputPerSec: 8420, ThroughputUnit: "IOPS", AvgNSPerAccess: 118764.8, LatencyP99NS: 420000, Detail: "fio --rw=randread --bs=4k"},
						},
					},
				},
			},
		},
		NetworkInfo: NetworkInfoSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Result: &NetworkIdentityResult{
				PublicIPv4:    &PublicIPIdentity{IP: "203.0.113.10", IPVersion: "v4", ASN: 4760, Org: "Acme Cloud", CountryCode: "HK"},
				OriginVerdict: &netio.IPOriginVerdict{Kind: netio.IPOriginBroadcast, RegistryCountry: "US", GeoCountry: "HK"},
				NAT:           []NATHeuristic{{IPVersion: "v4", Status: "direct"}},
			},
		},
		Route: RouteSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Results: []RouteRun{{
				Target:             netio.TraceTarget{Name: "广州电信", City: "Guangzhou", Carrier: "CT"},
				ResolvedTarget:     "202.96.209.133",
				DestinationReached: &reached,
				Status:             netio.TraceStatusOK,
				Classification:     &netio.RouteClassification{Code: "ct_cn2_gia", Label: "电信CN2GIA [精品线路]", Confidence: "confirmed", Rank: 5},
			}},
		},
		Ping: PingSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			ProvinceMatrix: &netio.ProvincePingMatrix{
				Revision:     "2026-12-07.1",
				IPFamily:     "v4",
				PayloadBytes: 1360,
				TotalCells:   18,
				OKCells:      18,
				CarrierAvgMs: map[string]float64{"ct": 138, "cu": 145, "cm": 152},
				Rows:         rows,
			},
		},
		Speed: SpeedSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Result: &SpeedResult{
				Summary: &SpeedSummary{DownloadMbps: 942, UploadMbps: 880},
				Groups: []SpeedProviderGroup{{
					ID: "global", Provider: SpeedProviderGlobal, ProviderLabel: "Global Interconnect", Status: "ok", Available: 2,
					Providers: []SpeedProviderResult{
						{ID: "global-hk", Provider: SpeedProviderGlobal, Status: "ok", Region: "中国香港", Node: "Hong Kong (Leaseweb)", DownloadMbps: 942, LatencyMs: 12.4},
						{ID: "global-us-west", Provider: SpeedProviderGlobal, Status: "ok", Region: "美国西岸", Node: "Los Angeles (Clouvider)", DownloadMbps: 615, LatencyMs: 142.0},
					},
				}},
			},
		},
		IPQuality: IPQualitySection{
			SectionState: SectionState{Enabled: true, Status: "ok", Message: "score 94/100 (Excellent)"},
			Result: &netio.IPQualityResult{
				BasicInfo:     &netio.IPBasicInfo{IP: "203.0.113.10", CountryCode: "HK", ASN: 4760, Org: "Acme Cloud"},
				OriginVerdict: &netio.IPOriginVerdict{Kind: netio.IPOriginBroadcast, RegistryCountry: "US", GeoCountry: "HK"},
				Usage:         &netio.IPUsageClassification{ASNType: netio.IPUsageISP, CompanyType: netio.IPUsageHosting, Consistent: false, MatchStatus: "mismatch"},
				Databases: []netio.IPDatabaseAssessment{
					{Database: "Scamalytics", Status: "ok", Score: "2/100 (low)", RiskLevel: "low", CountryCode: "HK"},
					{Database: "IPinfo", Status: "ok", Score: "hosting", ASNType: netio.IPUsageISP, CompanyType: netio.IPUsageHosting, Hosting: &tTrue, CountryCode: "HK"},
				},
				Port25:      &netio.PortProbe{Port: 25, Status: "open"},
				RiskSummary: &netio.IPRiskSummary{DNSBLSupported: true, DNSBLListedCount: 0},
				Score:       &netio.IPScore{Total: 94, MaxTotal: 100, Level: "Excellent"},
			},
		},
		Reachability: ReachabilitySection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Results: []ReachabilityResult{
				{ID: "google", Category: "website", Status: "reachable", LatencyMs: 8.4},
				{ID: "telegram_dc1", Category: "telegram", Status: "reachable", LatencyMs: 168.0},
				{ID: "telegram_dc5", Category: "telegram", Status: "reachable", LatencyMs: 31.5},
			},
		},
		Mail: MailSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Results: []PortProbe{
				{Port: 25, Status: "open"},
				{Port: 465, Status: "open"},
				{Port: 587, Status: "open"},
			},
		},
	}

	var buf bytes.Buffer
	if err := WriteConsole(&buf, rep); err != nil {
		t.Fatalf("WriteConsole error: %v", err)
	}
	out := buf.String()
	t.Logf("\n%s", out)

	// Verify human-friendly highlights & absence of raw debug clutter!
	for _, want := range []string{
		"╭─ vmbench 体检摘要",
		"机型配置",
		"超售体检",
		"网络底细",
		"CPU 单核算力",
		"28.44 GiB/s",
		"118.8 µs (p99 420.0 µs)",
		"主流偏上",
		"│", // 2-column side-by-side 31-province divider
		"最快: DC5 亚太(新加坡) 31.5 ms",
		"发信正常：25 端口已放行",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("human console missing %q:\n%s", want, out)
		}
	}

	for _, banned := range []string{
		"9/9 sections ok",
		"--cpu-max-prime=20000",
		"118764.8",
		"fio --rw=randread",
	} {
		if strings.Contains(out, banned) {
			t.Fatalf("human console leaked debug clutter %q:\n%s", banned, out)
		}
	}
}
