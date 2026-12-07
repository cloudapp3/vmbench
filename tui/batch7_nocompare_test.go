package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	vmbench "github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/i18n"
)

func TestTUIDashboardAndHelpHideCompareWhenFeatureOff(t *testing.T) {
	if vmbench.FeatureCompare {
		t.Skip("FeatureCompare is enabled")
	}

	oldLang := i18n.Lang()
	t.Cleanup(func() { _ = i18n.SetLang(oldLang) })
	for _, lang := range []string{"zh-CN", "en"} {
		_ = i18n.SetLang(lang)
		m := NewModel("a.json", "b.json")
		m.width = 100
		m.height = 80
		if m.page != pageDashboard {
			t.Fatalf("[%s] NewModel with compare paths landed on page %v, want pageDashboard when FeatureCompare=false", lang, m.page)
		}
		dash := m.View()
		if strings.Contains(dash, i18n.T("tui.menu.compare")) {
			t.Fatalf("[%s] dashboard menu still renders compare entry:\n%s", lang, dash)
		}

		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		helpView := updated.(Model).View()
		for _, forbidden := range []string{
			i18n.T("tui.help.sec.compare"),
			i18n.T("tui.help.sec.comparePicker"),
		} {
			if forbidden != "" && strings.Contains(helpView, forbidden) {
				t.Fatalf("[%s] help overlay still renders hidden compare section %q:\n%s", lang, forbidden, helpView)
			}
		}
	}
}
