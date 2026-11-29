package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Box draws a rounded border of outer size w×h with title embedded in the
// top edge. body is clipped/padded to the inner (w-2)×(h-2) area.
func Box(title, body string, w, h int, focused bool) string {
	if w < 2 || h < 2 {
		return ""
	}
	c := Dim
	if focused {
		c = Accent
	}
	bs := lipgloss.NewStyle().Foreground(c)
	ts := lipgloss.NewStyle().Foreground(Muted)
	if focused {
		ts = lipgloss.NewStyle().Foreground(Accent).Bold(true)
	}
	iw, ih := w-2, h-2

	top := bs.Render("╭")
	if title != "" && iw > 4 {
		t := ansi.Truncate(" "+title+" ", iw-2, "…")
		top += bs.Render("─") + ts.Render(t) + bs.Render(strings.Repeat("─", max(iw-1-lipgloss.Width(t), 0)))
	} else {
		top += bs.Render(strings.Repeat("─", iw))
	}
	top += bs.Render("╮")

	lines := strings.Split(body, "\n")
	out := make([]string, 0, h)
	out = append(out, top)
	side := bs.Render("│")
	for i := 0; i < ih; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		lw := lipgloss.Width(l)
		if lw > iw {
			l = ansi.Truncate(l, iw, "")
			lw = lipgloss.Width(l)
		}
		out = append(out, side+l+strings.Repeat(" ", iw-lw)+side)
	}
	out = append(out, bs.Render("╰"+strings.Repeat("─", iw)+"╯"))
	return strings.Join(out, "\n")
}
