package checkup

import (
	"bytes"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestBatch9ThreeColumnMediaBadgeGridAndDualThemeHTML(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	rep := CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		DurationMS: 41200,
		App:        AppInfo{Version: "v0.15.0"},
		System: sysinfo.SystemInfo{
			CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 9654", LogicalCores: 4},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 8 << 30, Type: "DDR5"},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
			Platform:       sysinfo.PlatformDiagnostics{VirtioBalloon: "absent", KSM: "disabled"},
		},
		Ping: PingSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			ProvinceMatrix: &netio.ProvincePingMatrix{
				IPFamily:     "v4",
				PayloadBytes: 1360,
				TotalCells:   3,
				OKCells:      3,
				CarrierAvgMs: map[string]float64{"ct": 42.5, "cu": 115.0, "cm": 185.0},
				Rows: []netio.ProvinceMatrixRow{{
					Code:   "GD",
					NameZH: "广东",
					NameEN: "Guangdong",
					CT:     &netio.ProvinceCellResult{Carrier: "ct", Status: "ok", AvgLatencyMs: 42.5},
					CU:     &netio.ProvinceCellResult{Carrier: "cu", Status: "ok", AvgLatencyMs: 115.0},
					CM:     &netio.ProvinceCellResult{Carrier: "cm", Status: "ok", AvgLatencyMs: 185.0},
				}},
			},
		},
		Media: MediaSection{
			SectionState: SectionState{Enabled: true, Status: "ok"},
			Result: &MediaResult{
				Set:     "globe",
				Summary: MediaSummary{Available: 3, Restricted: 1, Blocked: 2},
				Items: []MediaServiceResult{
					{ID: "netflix", Title: "Netflix", Status: "available", Region: "us"},
					{ID: "youtube", Title: "YouTube", Status: "available", RawStatus: "Restricted", Region: "sg"},
					{ID: "disney", Title: "Disney+", Status: "blocked", Region: "us"},
					{ID: "chatgpt", Title: "ChatGPT", Status: "available", Region: "us"},
					{ID: "claude", Title: "Claude", Status: "available", Region: "us"},
					{ID: "tiktok", Title: "TikTok", Status: "blocked", Region: "hk"},
				},
			},
		},
	}

	// 1. Console renders 3-column media grid (2 rows instead of 6+ rows) and Bento divider
	var con bytes.Buffer
	if err := WriteConsole(&con, rep); err != nil {
		t.Fatalf("WriteConsole error: %v", err)
	}
	conStr := con.String()
	for _, want := range []string{
		"╭─ vmbench 体检摘要",
		"v0.15.0 · 41.2s",
		"├─",
		"▸ [流媒体解锁]",
		"Netflix",
		"ChatGPT",
		"[US]",
		"[自制:SG]",
	} {
		if !strings.Contains(conStr, want) {
			t.Fatalf("Batch 9 console missing %q:\n%s", want, conStr)
		}
	}

	// 2. HTML renders Dual-Theme Dracula/Light Bento page with Verdict rows, Heatmap classes, and Media Grid
	var htmlBuf bytes.Buffer
	if err := WriteHTML(&htmlBuf, rep); err != nil {
		t.Fatalf("WriteHTML error: %v", err)
	}
	htmlStr := htmlBuf.String()
	for _, want := range []string{
		`<meta name="color-scheme" content="light dark">`,
		`id="theme-toggle-btn"`,
		`id="copy-md-btn"`,
		`class="verdict-list"`,
		`class="lat-good"`,
		`class="lat-warn"`,
		`class="lat-bad"`,
		`class="media-grid"`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("Batch 9 HTML missing %q", want)
		}
	}
}
