package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	vmbench "github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
	"github.com/cloudapp3/vmbench/tui"
)

func TestBatch10DefaultRunAndQuickIncludeBothHardwareAndStreamingUnlock(t *testing.T) {
	// 1. Default `vmbench run` (zero flags) resolves to `full` (all 9 sections including Hardware & Media)
	bfFull := newBenchmarkFlags()
	secFull, _, _, code := bfFull.resolveSections()
	if code != 0 {
		t.Fatalf("default resolveSections code = %d, want 0", code)
	}
	if !secFull.Hardware || !secFull.Media || !secFull.NetworkInfo || !secFull.IPQuality || !secFull.Route || !secFull.Ping || !secFull.Speed {
		t.Fatalf("default run sections missing Hardware/Media: %+v", secFull)
	}

	// 2. `vmbench run -q` (`--quick`) resolves to `quick` and includes BOTH Hardware AND Media (streaming unlock)!
	bfQuick := newBenchmarkFlags()
	bfQuick.quick = true
	secQuick, _, _, code := bfQuick.resolveSections()
	if code != 0 {
		t.Fatalf("-q resolveSections code = %d, want 0", code)
	}
	if !secQuick.Hardware || !secQuick.Media || !secQuick.NetworkInfo || !secQuick.Speed || !secQuick.IPQuality {
		t.Fatalf("quick (-q) sections must include both Hardware and Media: %+v", secQuick)
	}

	// 3. `Presets()` only advertises `full` and `quick`
	presets := checkup.PresetIDs()
	if strings.Join(presets, ",") != "full,quick" {
		t.Fatalf("PresetIDs() = %v, want [full quick]", presets)
	}
}

func TestBatch10VerdictCardIncludesHardwareScoresAndStreamingUnlock(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	rep := checkup.CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		System: sysinfo.SystemInfo{
			CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 9654", PhysicalCores: 2, LogicalCores: 2},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 4 << 30, Type: "DDR5"},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
		},
		Hardware: checkup.HardwareSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			Report: &vmbench.Report{
				Results: vmbench.ResultsSection{
					Workloads: []vmbench.WorkloadEntry{
						{
							Name:   "CPU Single-Core (builtin-go)",
							Result: &vmbench.ResultEntry{ThroughputPerSec: 2650, ThroughputUnit: "events/sec"},
						},
						{
							Name:   "Memory Read Bandwidth (builtin-go)",
							Result: &vmbench.ResultEntry{ThroughputPerSec: 24576, ThroughputUnit: "MiB/s"},
						},
						{
							Name:   "Disk 4K Random Read (builtin-go)",
							Result: &vmbench.ResultEntry{ThroughputPerSec: 12400, ThroughputUnit: "IOPS"},
						},
					},
				},
			},
		},
		Media: checkup.MediaSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			Result: &checkup.MediaResult{
				Set:     "globe",
				Summary: checkup.MediaSummary{Available: 3, Blocked: 1},
				Items: []checkup.MediaServiceResult{
					{ID: "netflix", Title: "Netflix", Status: "available", Region: "hk"},
					{ID: "chatgpt", Title: "ChatGPT", Status: "available", Region: "sg"},
					{ID: "youtube", Title: "YouTube", Status: "available", RawStatus: "Restricted", Region: "hk"},
					{ID: "disney", Title: "Disney+", Status: "blocked"},
				},
			},
		},
	}

	items := checkup.BuildVerdictItems(rep)
	var body strings.Builder
	for _, it := range items {
		body.WriteString(it.Label + ": " + it.Text + "\n")
	}
	text := body.String()
	for _, want := range []string{
		"硬件跑分:",
		"单核",
		"内存",
		"4K读",
		"解锁表现:",
		"解锁 3/4",
		"✓Netflix[HK]",
		"✓ChatGPT[SG]",
		"~YouTube[HK]",
		"✗Disney+",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Verdict items missing %q:\n%s", want, text)
		}
	}
}

func TestBatch10CheckupHardwareBuiltinFallbackWithoutExternalBinaries(t *testing.T) {
	withLang(t, "zh-CN")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "1")
	t.Setenv("VMBENCH_HISTORY_DIR", t.TempDir())

	jsonPath := filepath.Join(t.TempDir(), "checkup-hw.json")
	mdPath := filepath.Join(t.TempDir(), "checkup-hw.md")

	var out bytes.Buffer
	opts, err := checkup.NormalizeOptions(checkup.Options{
		Iterations: 1,
		Filter:     "CPU Single-Core",
		Sections:   checkup.SectionSelector{Hardware: true},
	})
	if err != nil {
		t.Fatalf("NormalizeOptions error: %v", err)
	}
	rep := checkup.Run(nil, opts)
	if rep.Hardware.Status != "ok" || rep.Hardware.Report == nil || len(rep.Hardware.Report.Results.Workloads) == 0 {
		t.Fatalf("checkup hardware builtin-go fallback failed: status=%q msg=%q", rep.Hardware.Status, rep.Hardware.Message)
	}
	gotName := rep.Hardware.Report.Results.Workloads[0].Name
	if !strings.Contains(gotName, "builtin-go") {
		t.Fatalf("expected builtin-go fallback workload, got %q", gotName)
	}
	if err := checkup.WriteConsole(&out, rep); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "硬件跑分") {
		t.Fatalf("console output missing 硬件跑分 verdict:\n%s", out.String())
	}
	_ = jsonPath
	_ = mdPath
}

func TestBatch10TUIHeaderNoDoubleVPrefix(t *testing.T) {
	oldVer := vmbench.Version
	vmbench.Version = "v0.16.1-1-g4e2b524-dirty"
	t.Cleanup(func() { vmbench.Version = oldVer })

	m := tui.NewModel("", "")
	m.SetLangPref("zh-CN")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	v := updated.View()
	if strings.Contains(v, "vv0.16.1") || !strings.Contains(v, "v0.16.1-1-g4e2b524-dirty") {
		t.Fatalf("TUI header version prefix wrong:\n%s", v)
	}
}
