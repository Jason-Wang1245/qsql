// Package theme holds shared colors, styles and the central keymap.
package theme

import (
	"charm.land/lipgloss/v2"
)

var (
	Accent   = lipgloss.Color("#8B7CF6")
	Muted    = lipgloss.Color("#7A7F8C")
	Dim      = lipgloss.Color("#4B5060")
	Text     = lipgloss.Color("#D7DAE0")
	ErrorC   = lipgloss.Color("#F7768E")
	WarnC    = lipgloss.Color("#E0AF68")
	OKC      = lipgloss.Color("#9ECE6A")
	SelBg    = lipgloss.Color("#2F3446")
	CursorBg = lipgloss.Color("#4A4F7A")
	EditBg   = lipgloss.Color("#4A3F1E")
	DelBg    = lipgloss.Color("#4A2229")
)

var (
	Title    = lipgloss.NewStyle().Bold(true).Foreground(Accent)
	Faint    = lipgloss.NewStyle().Foreground(Muted)
	Err      = lipgloss.NewStyle().Foreground(ErrorC)
	Warn     = lipgloss.NewStyle().Foreground(WarnC)
	OK       = lipgloss.NewStyle().Foreground(OKC)
	Selected = lipgloss.NewStyle().Background(SelBg)
	Header   = lipgloss.NewStyle().Bold(true).Foreground(Accent)
	Null     = lipgloss.NewStyle().Foreground(Dim).Italic(true)
	KeyHint  = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	Status   = lipgloss.NewStyle().Background(lipgloss.Color("#1F2230")).Foreground(Text)
)

// Panel returns a bordered box style sized so the outer dimensions are w×h.
func Panel(focused bool, w, h int) lipgloss.Style {
	c := Dim
	if focused {
		c = Accent
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(c).
		Width(w).Height(h)
}

// Hint renders "key desc" pairs for footers.
func Hint(pairs ...string) string {
	var s string
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			s += Faint.Render("  ")
		}
		s += KeyHint.Render(pairs[i]) + " " + Faint.Render(pairs[i+1])
	}
	return s
}
