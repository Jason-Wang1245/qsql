package editor

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"qsql/internal/sqlutil"
	"qsql/internal/ui/theme"
)

const compVisible = 8

type completion struct {
	items     []Item
	sel       int
	offset    int
	prefixLen int
	explicit  bool
}

func (c *completion) move(d int) {
	n := len(c.items)
	if n == 0 {
		return
	}
	c.sel = (c.sel + d + n) % n
	if c.sel < c.offset {
		c.offset = c.sel
	}
	if c.sel >= c.offset+compVisible {
		c.offset = c.sel - compVisible + 1
	}
}

func (m Model) wordBeforeCursor() string {
	l := m.lines[m.cur.row]
	i := m.cur.col
	for i > 0 && isWord(l[i-1]) {
		i--
	}
	return string(l[i:m.cur.col])
}

func (m Model) charBeforeCursor() rune {
	if m.cur.col == 0 {
		return 0
	}
	return m.lines[m.cur.row][m.cur.col-1]
}

// completionContext isolates the statement around the cursor and analyzes it.
func (m Model) completionContext() sqlutil.Context {
	text := []rune(m.Value())
	off := m.offset(m.cur)
	start, end := 0, len(text)
	for _, s := range sqlutil.Split(string(text)) {
		if s.End <= off && s.End > 0 && text[s.End-1] == ';' {
			start = s.End
		}
		if s.End > off {
			end = s.End
			break
		}
	}
	end = max(end, off)
	return sqlutil.Complete(string(text[start:end]), off-start)
}

func (m *Model) openCompletion(explicit bool) {
	if m.Complete == nil {
		return
	}
	ctx := m.completionContext()
	if !explicit && ctx.Prefix == "" && ctx.Kind != sqlutil.CompleteMembers {
		m.comp = nil
		return
	}
	all := m.Complete(ctx)
	labels := make([]string, len(all))
	byLabel := make(map[string]Item, len(all))
	for i, it := range all {
		labels[i] = it.Label
		if _, ok := byLabel[it.Label]; !ok {
			byLabel[it.Label] = it
		}
	}
	ranked := sqlutil.Rank(ctx.Prefix, labels)
	if len(ranked) == 0 {
		m.comp = nil
		return
	}
	items := make([]Item, len(ranked))
	for i, l := range ranked {
		items[i] = byLabel[l]
	}
	m.comp = &completion{items: items, prefixLen: len([]rune(ctx.Prefix)), explicit: explicit}
}

func (m *Model) refreshCompletion() {
	if m.comp == nil {
		return
	}
	m.openCompletion(m.comp.explicit)
}

func (m *Model) acceptCompletion() {
	c := m.comp
	m.comp = nil
	if c == nil || len(c.items) == 0 {
		return
	}
	it := c.items[c.sel]
	ins := it.Insert
	if ins == "" {
		ins = it.Label
	}
	m.checkpoint("complete")
	start := max(m.cur.col-c.prefixLen, 0)
	a := pos{m.cur.row, start}
	m.anchor = &a
	m.insert(ins)
	m.lastEdit = ""
}

var kindStyle = map[string]lipgloss.Style{
	"table":   lipgloss.NewStyle().Foreground(theme.OKC),
	"view":    lipgloss.NewStyle().Foreground(theme.OKC),
	"column":  lipgloss.NewStyle().Foreground(theme.WarnC),
	"keyword": lipgloss.NewStyle().Foreground(lipgloss.Color("#BB9AF7")),
	"schema":  lipgloss.NewStyle().Foreground(lipgloss.Color("#7DCFFF")),
}

// overlayCompletion draws the popup below the cursor line, or above it when
// there is more room there. It never covers the line being typed: the number
// of visible items shrinks to fit the space available.
func (m Model) overlayCompletion(view string, gw int) string {
	c := m.comp
	line := m.cur.row - m.top // cursor line within the view
	below, above := m.height-line-1, line
	avail := max(below, above)
	if avail <= 0 {
		return view
	}
	visible := min(compVisible, len(c.items), avail)
	showCount := len(c.items) > visible && visible < avail // room for the "n/m" row
	if len(c.items) > visible && !showCount && visible > 1 && visible == avail && avail >= 3 {
		visible-- // trade one item row for the counter when the list is clipped
		showCount = true
	}
	offset := min(c.offset, len(c.items)-visible)
	if c.sel < offset {
		offset = c.sel
	}
	if c.sel >= offset+visible {
		offset = c.sel - visible + 1
	}
	end := offset + visible

	labelW, kindW := 0, 0
	for _, it := range c.items[offset:end] {
		labelW = max(labelW, lipgloss.Width(it.Label))
		kindW = max(kindW, len(it.Kind))
	}
	labelW = min(labelW, 40)
	box := lipgloss.NewStyle().Background(lipgloss.Color("#24283B"))
	sel := lipgloss.NewStyle().Background(theme.CursorBg).Bold(true)
	var rows []string
	for i := offset; i < end; i++ {
		it := c.items[i]
		label := it.Label
		if lipgloss.Width(label) > labelW {
			label = string([]rune(label)[:labelW-1]) + "…"
		}
		st := box
		if i == c.sel {
			st = sel
		}
		k := kindStyle[it.Kind].Inherit(st)
		rows = append(rows, st.Render(" "+label+strings.Repeat(" ", labelW-lipgloss.Width(label))+" ")+
			k.Render(padRight(it.Kind, kindW)+" "))
	}
	if showCount {
		rows = append(rows, box.Foreground(theme.Muted).Render(padRight(
			" "+itoa(c.sel+1)+"/"+itoa(len(c.items)), labelW+kindW+3)))
	}
	popup := strings.Join(rows, "\n")
	h := len(rows)
	w := lipgloss.Width(popup)
	x := gw + (m.cur.col - c.prefixLen - m.left)
	y := line + 1
	if h > below {
		y = line - h
	}
	if x+w > m.width {
		x = m.width - w
	}
	return theme.Overlay(view, popup, max(x, 0), max(y, 0))
}

func padRight(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func itoa(i int) string { return strconv.Itoa(i) }
