package i18n

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// Display-width-aware helpers for mixed ASCII/CJK output. Plain fmt padding
// ("%-20s") and rune-count truncation count every rune as one cell, so
// translated text (Chinese labels are two cells per rune) misaligns columns
// and can overflow fixed-width layouts.

// StringWidth returns the display width of s in terminal cells.
func StringWidth(s string) int {
	return runewidth.StringWidth(s)
}

// CellWidth returns the visible terminal cell width of s, transparently
// stripping ANSI escape sequences when present.
func CellWidth(s string) int {
	if strings.Contains(s, "\x1b") {
		return ansi.StringWidth(s)
	}
	return runewidth.StringWidth(s)
}

// TruncateCells truncates s to at most max display cells, appending "…" when
// truncation occurs. Never splits a double-width rune across the boundary.
func TruncateCells(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= max {
		return s
	}
	return runewidth.Truncate(s, max, "…")
}

// PadCells pads s with spaces on the right to exactly width display cells,
// truncating first when s is wider (re-padding after a boundary-straddling
// cut keeps the promise of an exact cell count). Drop-in replacement for
// fmt's "%-Ns".
func PadCells(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) > width {
		s = runewidth.Truncate(s, width, "")
	}
	return runewidth.FillRight(s, width)
}

// PadStyledCells pads an optionally ANSI-styled string s with trailing spaces
// so its visible width equals width terminal cells.
func PadStyledCells(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if !strings.Contains(s, "\x1b") {
		return PadCells(s, width)
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, "")
		w = ansi.StringWidth(s)
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

// StyledWidth and TruncateStyled are ANSI-aware variants for strings that
// already carry terminal escape sequences: the plain runewidth helpers count
// escape runes as visible cells, so truncating a styled line with them
// corrupts both the width math and the sequences.
func StyledWidth(s string) int {
	return ansi.StringWidth(s)
}

func TruncateStyled(s string, max int) string {
	if max <= 0 {
		return ""
	}
	return ansi.Truncate(s, max, "")
}
