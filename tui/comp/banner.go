package comp

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cloudapp3/vmbench/tui/theme"
)

// Banner renders a sleek 1-line cockpit status ribbon instead of a 6-row ASCII
// block logo so compact SSH windows keep maximum vertical viewport space.
func Banner(width int) string {
	t := theme.Active
	pill := lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Bg).
		Background(t.Primary).
		Padding(0, 1).
		Render("◆ VMBENCH")

	if width < 48 {
		return pill
	}
	railW := width - lipgloss.Width(pill) - 6
	if railW > 56 {
		railW = 56
	}
	if railW < 6 {
		return pill
	}
	rail := lipgloss.NewStyle().
		Foreground(t.Border).
		Render(" " + strings.Repeat("─", railW))
	return pill + rail
}

func TaglineRow(width int, tagline string) string {
	t := theme.Active
	style := lipgloss.NewStyle().Foreground(t.Muted)
	return style.Render(tagline)
}
