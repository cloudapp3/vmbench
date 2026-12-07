package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestCheckupResultsTabSwitchesToDetailCardsOnCompactSSHWindow(t *testing.T) {
	_ = i18n.SetLang("zh-CN")
	t.Cleanup(func() { _ = i18n.SetLang("en") })

	rep := compactCheckupReportFixture()
	rep.Status = "ok"
	rep.System = sysinfo.SystemInfo{
		CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 7763", LogicalCores: 2},
		Memory:         sysinfo.MemoryInfo{TotalBytes: 4 * 1024 * 1024 * 1024},
		Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
	}

	// Simulate a typical 100x28 laptop SSH terminal (< 36 rows).
	m := NewModel("", "")
	m.page = pageCheckupResults
	m.width = 100
	m.height = 28
	m.checkupReport = &rep

	// Initial view on <36 rows opens on 1-screen overview with visible Tab switcher.
	v1 := m.View()
	if !strings.Contains(v1, "一屏总览") || !strings.Contains(v1, "分项详情卡") {
		t.Fatalf("expected Tab strip on compact terminal:\n%s", v1)
	}

	// Pressing Tab unlocks full scrollable Detail Cards even on a 28-row SSH window!
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	um := updated.(Model)
	if !checkupShowingCards(um) {
		t.Fatal("pressing Tab on 28-row terminal must switch to Detail Cards view")
	}
	v2 := um.View()
	if !strings.Contains(v2, "体检核心结论") {
		t.Fatalf("Detail Cards view missing summary verdict card:\n%s", v2)
	}

	// Pressing Down / 'j' scrolls smoothly through the cards.
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	um = updated.(Model)
	if um.scroll.offset <= 0 {
		t.Fatalf("pressing 'j' on Detail Cards should scroll down, got offset=%d", um.scroll.offset)
	}
}
