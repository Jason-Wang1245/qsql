package theme

import "charm.land/lipgloss/v2"

// Overlay draws over on top of base with its top-left corner at (x, y).
func Overlay(base, over string, x, y int) string {
	w, h := lipgloss.Width(base), lipgloss.Height(base)
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	// Layer.Draw ignores X/Y; only a Compositor positions layers.
	comp := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(over).X(x).Y(y).Z(1),
	)
	return lipgloss.NewCanvas(w, h).Compose(comp).Render()
}

// Center draws over centered on base.
func Center(base, over string) string {
	x := (lipgloss.Width(base) - lipgloss.Width(over)) / 2
	y := (lipgloss.Height(base) - lipgloss.Height(over)) / 2
	return Overlay(base, over, x, y)
}

// Modal is the bordered box style used for dialogs.
var Modal = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(Accent).
	Padding(0, 1)
