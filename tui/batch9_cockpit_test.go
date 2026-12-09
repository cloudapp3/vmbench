package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
	"github.com/cloudapp3/vmbench/tui/theme"
)

func TestBatch9DefaultThemeStaysDraculaAndBannerIsCompact(t *testing.T) {
	if theme.Active.Name != "dracula" {
		t.Fatalf("default active theme = %q, want dracula", theme.Active.Name)
	}

	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	m := NewModel("", "")
	m.width = 120
	m.height = 30
	v := m.View()
	if !strings.Contains(v, "快捷测评台") || !strings.Contains(v, "[r] 一键开跑") {
		t.Fatalf("Dashboard missing Quick-Launch Cockpit card:\n%s", v)
	}

	// Pressing 'p' right on Dashboard cycles preset full -> quick without leaving Dashboard
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	um := updated.(Model)
	if um.page != pageDashboard || um.config.preset != "quick" {
		t.Fatalf("Dashboard 'p' preset cycle failed: page=%d preset=%q", um.page, um.config.preset)
	}

	// Pressing 'r' right on Dashboard launches checkup directly without opening pageConfig
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "1")
	_, cmd := um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if cmd == nil {
		t.Fatal("Dashboard 'r' should emit start cmd directly")
	}
	if _, ok := cmd().(checkupStartMsg); !ok {
		t.Fatalf("Dashboard 'r' cmd() = %T, want checkupStartMsg", cmd())
	}
}

func TestBatch9ConfigSplitPaneAndRunningTelemetryCockpit(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	// 1. Wide Config (>=108 cols) renders 2-column Blueprint side card
	mc := scrollTestModel(t, pageConfig, nil)
	mc.width = 120
	mc.height = 30
	vc := mc.View()
	if !strings.Contains(vc, "执行拓扑与机器快照") {
		t.Fatalf("120-col Config missing split blueprint side card:\n%s", vc)
	}

	// 2. Wide Running (>=94 cols) renders 2-column Live Probe Telemetry Cockpit
	mr := scrollTestModel(t, pageRunning, nil)
	mr.width = 110
	mr.height = 28
	mr.runKind = "checkup"
	mr.checkupSections = []checkupSection{
		{id: checkup.SectionHardware, label: "硬件", status: "done", message: "ok"},
		{id: checkup.SectionPing, label: "延迟", status: "running"},
	}
	updated, _ := updateCheckupEvent(mr, checkup.Event{
		Kind:    checkup.EventItemStart,
		Section: checkup.SectionPing,
		Item:    "China大包矩阵",
	})
	mr = updated.(Model)
	vr := mr.View()
	if !strings.Contains(vr, "测评阶段状态树") || !strings.Contains(vr, "实时实测动态流") || !strings.Contains(vr, "China大包矩阵") {
		t.Fatalf("110-col Running missing split-pane live telemetry cockpit:\n%s", vr)
	}
}

func TestBatch9CheckupResultsLeftNavigatorAndSectionSwitching(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	rep := checkup.CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		System: sysinfo.SystemInfo{
			CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 9654", LogicalCores: 4},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 8 << 30},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
		},
		Hardware: checkup.HardwareSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok", Message: "hw ready"},
		},
		Mail: checkup.MailSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			Results:      []checkup.PortProbe{{Port: 25, Title: "SMTP 25", Status: "open"}},
		},
	}

	m := NewModel("", "")
	m.page = pageCheckupResults
	m.width = 110
	m.height = 28 // <36 opens on Split-Pane Cockpit Overview
	m.checkupReport = &rep

	v1 := m.View()
	if !strings.Contains(v1, "分项导航 [1-9]") {
		t.Fatalf("Cockpit Overview missing left section navigator:\n%s", v1)
	}
	if !strings.Contains(v1, "hw ready") {
		t.Fatalf("Cockpit Overview should focus section 1 (Hardware) initially:\n%s", v1)
	}

	// Pressing '2' jumps right pane immediately to section 2 (Mail Ports -> SMTP 25)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	um := updated.(Model)
	if um.checkupSecCur != 1 {
		t.Fatalf("pressing '2' should select checkupSecCur=1, got %d", um.checkupSecCur)
	}
	v2 := um.View()
	if !strings.Contains(v2, "SMTP 25") {
		t.Fatalf("Cockpit Overview right pane did not switch to Mail section:\n%s", v2)
	}
}
