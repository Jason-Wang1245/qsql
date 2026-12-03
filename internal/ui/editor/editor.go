// Package editor is a multiline SQL editor with syntax highlighting and an
// autocomplete popup. bubbles/textarea can't color individual tokens, so this
// is a small purpose-built buffer.
package editor

import (
	"strconv"
	"strings"
	"unicode"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"qsql/internal/sqlutil"
	"qsql/internal/ui/theme"
)

// RunMsg asks the workspace to execute SQL.
type RunMsg struct{ SQL string }

// Item is one autocomplete candidate.
type Item struct {
	Label  string // shown and matched
	Insert string // inserted text (e.g. quoted identifier); defaults to Label
	Kind   string // "table", "column", "keyword", "schema"
}

// Completer produces candidates for a completion context.
type Completer func(ctx sqlutil.Context) []Item

type pos struct{ row, col int }

type snapshot struct {
	lines [][]rune
	cur   pos
}

type Model struct {
	lines   [][]rune
	cur     pos
	anchor  *pos // selection anchor; nil = no selection
	goalCol int  // preferred column for vertical movement
	top     int
	left    int
	width   int
	height  int
	focused bool

	undo, redo []snapshot
	lastEdit   string

	hl [][]tokClass

	Complete Completer
	comp     *completion
}

func New() Model {
	return Model{lines: [][]rune{{}}, hl: [][]tokClass{nil}}
}

func (m *Model) SetSize(w, h int) { m.width, m.height = max(w, 1), max(h, 1); m.scroll() }
func (m *Model) Focus()           { m.focused = true }
func (m *Model) Blur()            { m.focused = false; m.comp = nil }
func (m Model) Focused() bool     { return m.focused }

// Value returns the whole buffer.
func (m Model) Value() string {
	parts := make([]string, len(m.lines))
	for i, l := range m.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// SetValue replaces the buffer (undoable) and puts the cursor at the end.
func (m *Model) SetValue(s string) {
	m.checkpoint("set")
	m.lines = splitLines(s)
	m.cur = pos{len(m.lines) - 1, len(m.lines[len(m.lines)-1])}
	m.anchor = nil
	m.changed()
}

// AppendStatement adds sql on its own paragraph at the end of the buffer (or
// replaces an empty buffer), leaving the cursor inside it.
func (m *Model) AppendStatement(sql string) {
	if strings.TrimSpace(m.Value()) == "" {
		m.SetValue(sql)
		return
	}
	m.SetValue(strings.TrimRight(m.Value(), " \n\t") + "\n\n" + sql)
}

// CurrentSQL returns the selection if any, else the statement at the cursor.
func (m Model) CurrentSQL() string {
	if s, e, ok := m.selection(); ok {
		return strings.TrimSpace(m.textRange(s, e))
	}
	st, ok := sqlutil.StatementAt(m.Value(), m.offset(m.cur))
	if !ok {
		return ""
	}
	return st.Text
}

func splitLines(s string) [][]rune {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	parts := strings.Split(s, "\n")
	out := make([][]rune, len(parts))
	for i, p := range parts {
		out[i] = []rune(p)
	}
	return out
}

func (m Model) offset(p pos) int {
	n := 0
	for i := 0; i < p.row && i < len(m.lines); i++ {
		n += len(m.lines[i]) + 1
	}
	return n + p.col
}

func less(a, b pos) bool { return a.row < b.row || (a.row == b.row && a.col < b.col) }

func (m Model) selection() (pos, pos, bool) {
	if m.anchor == nil || *m.anchor == m.cur {
		return pos{}, pos{}, false
	}
	a, b := *m.anchor, m.cur
	if less(b, a) {
		a, b = b, a
	}
	return a, b, true
}

func (m Model) textRange(s, e pos) string {
	if s.row == e.row {
		return string(m.lines[s.row][s.col:e.col])
	}
	var b strings.Builder
	b.WriteString(string(m.lines[s.row][s.col:]))
	for r := s.row + 1; r < e.row; r++ {
		b.WriteString("\n" + string(m.lines[r]))
	}
	b.WriteString("\n" + string(m.lines[e.row][:e.col]))
	return b.String()
}

// --- editing primitives ---

func (m *Model) checkpoint(kind string) {
	if kind == "type" && m.lastEdit == "type" {
		return // coalesce runs of typing into one undo step
	}
	m.lastEdit = kind
	cp := make([][]rune, len(m.lines))
	for i, l := range m.lines {
		cp[i] = append([]rune(nil), l...)
	}
	m.undo = append(m.undo, snapshot{cp, m.cur})
	if len(m.undo) > 500 {
		m.undo = m.undo[1:]
	}
	m.redo = nil
}

func (m *Model) changed() { m.hl = highlight(m.Value(), len(m.lines)); m.scroll() }

func (m *Model) deleteSelection() bool {
	s, e, ok := m.selection()
	if !ok {
		m.anchor = nil
		return false
	}
	tail := append([]rune(nil), m.lines[e.row][e.col:]...)
	m.lines[s.row] = append(m.lines[s.row][:s.col], tail...)
	m.lines = append(m.lines[:s.row+1], m.lines[e.row+1:]...)
	m.cur, m.anchor = s, nil
	return true
}

func (m *Model) insert(text string) {
	m.deleteSelection()
	ins := splitLines(text)
	line := m.lines[m.cur.row]
	tail := append([]rune(nil), line[m.cur.col:]...)
	head := append(append([]rune(nil), line[:m.cur.col]...), ins[0]...)
	if len(ins) == 1 {
		m.lines[m.cur.row] = append(head, tail...)
		m.cur.col = len(head)
	} else {
		newLines := [][]rune{head}
		newLines = append(newLines, ins[1:len(ins)-1]...)
		last := ins[len(ins)-1]
		newLines = append(newLines, append(append([]rune(nil), last...), tail...))
		rest := append([][]rune(nil), m.lines[m.cur.row+1:]...)
		m.lines = append(append(m.lines[:m.cur.row], newLines...), rest...)
		m.cur = pos{m.cur.row + len(ins) - 1, len(last)}
	}
	m.goalCol = m.cur.col
	m.changed()
}

func (m *Model) backspace() {
	if m.deleteSelection() {
		m.changed()
		return
	}
	if m.cur.col > 0 {
		l := m.lines[m.cur.row]
		m.lines[m.cur.row] = append(l[:m.cur.col-1], l[m.cur.col:]...)
		m.cur.col--
	} else if m.cur.row > 0 {
		prev := m.lines[m.cur.row-1]
		m.cur = pos{m.cur.row - 1, len(prev)}
		m.lines[m.cur.row] = append(prev, m.lines[m.cur.row+1]...)
		m.lines = append(m.lines[:m.cur.row+1], m.lines[m.cur.row+2:]...)
	}
	m.goalCol = m.cur.col
	m.changed()
}

func (m *Model) deleteForward() {
	if m.deleteSelection() {
		m.changed()
		return
	}
	l := m.lines[m.cur.row]
	if m.cur.col < len(l) {
		m.lines[m.cur.row] = append(l[:m.cur.col], l[m.cur.col+1:]...)
	} else if m.cur.row+1 < len(m.lines) {
		m.lines[m.cur.row] = append(l, m.lines[m.cur.row+1]...)
		m.lines = append(m.lines[:m.cur.row+1], m.lines[m.cur.row+2:]...)
	}
	m.changed()
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (m Model) wordLeft(p pos) pos {
	if p.col == 0 {
		if p.row == 0 {
			return p
		}
		return pos{p.row - 1, len(m.lines[p.row-1])}
	}
	l := m.lines[p.row]
	c := p.col
	for c > 0 && !isWord(l[c-1]) {
		c--
	}
	for c > 0 && isWord(l[c-1]) {
		c--
	}
	return pos{p.row, c}
}

func (m Model) wordRight(p pos) pos {
	l := m.lines[p.row]
	if p.col >= len(l) {
		if p.row+1 >= len(m.lines) {
			return p
		}
		return pos{p.row + 1, 0}
	}
	c := p.col
	for c < len(l) && !isWord(l[c]) {
		c++
	}
	for c < len(l) && isWord(l[c]) {
		c++
	}
	return pos{p.row, c}
}

// move sets the cursor, extending the selection when sel is true.
func (m *Model) move(p pos, sel bool, keepGoal bool) {
	if sel {
		if m.anchor == nil {
			a := m.cur
			m.anchor = &a
		}
	} else {
		m.anchor = nil
	}
	m.cur = p
	if !keepGoal {
		m.goalCol = p.col
	}
	m.lastEdit = ""
	m.scroll()
}

func (m *Model) vertical(d int, sel bool) {
	r := min(max(m.cur.row+d, 0), len(m.lines)-1)
	m.move(pos{r, min(m.goalCol, len(m.lines[r]))}, sel, true)
}

func (m *Model) scroll() {
	if m.height <= 0 {
		return
	}
	if m.cur.row < m.top {
		m.top = m.cur.row
	}
	if m.cur.row >= m.top+m.height {
		m.top = m.cur.row - m.height + 1
	}
	tw := m.textWidth()
	if m.cur.col < m.left {
		m.left = m.cur.col
	}
	if m.cur.col >= m.left+tw {
		m.left = m.cur.col - tw + 1
	}
}

func (m Model) gutterWidth() int { return len(strconv.Itoa(len(m.lines))) + 2 }
func (m Model) textWidth() int   { return max(m.width-m.gutterWidth(), 1) }

// --- update ---

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if !m.focused {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m.checkpoint("paste")
		m.insert(msg.Content)
		m.comp = nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	key := k.String()

	if m.comp != nil {
		switch key {
		case "up", "ctrl+p":
			m.comp.move(-1)
			return m, nil
		case "down", "ctrl+n":
			m.comp.move(1)
			return m, nil
		case "tab", "enter":
			m.acceptCompletion()
			return m, nil
		case "esc":
			m.comp = nil
			return m, nil
		}
	}

	if bkey.Matches(k, theme.Keys.Run) {
		m.comp = nil
		if sql := m.CurrentSQL(); sql != "" {
			return m, func() tea.Msg { return RunMsg{SQL: sql} }
		}
		return m, nil
	}

	switch key {
	case "ctrl+space":
		m.openCompletion(true)
		return m, nil
	case "tab":
		if m.wordBeforeCursor() != "" || m.charBeforeCursor() == '.' {
			m.openCompletion(true)
			return m, nil
		}
		m.checkpoint("type")
		m.insert("    ")
		return m, nil
	case "enter":
		m.checkpoint("newline")
		indent := leadingSpace(m.lines[m.cur.row])
		m.insert("\n" + indent)
		return m, nil
	case "backspace":
		m.checkpoint("delete")
		m.backspace()
		m.refreshCompletion()
		return m, nil
	// Delete word left. Most terminals send ctrl+backspace as ^H, which
	// arrives as ctrl+h; kitty-protocol terminals report ctrl+backspace.
	case "ctrl+backspace", "ctrl+h", "alt+backspace", "ctrl+w":
		m.checkpoint("delete")
		if _, _, ok := m.selection(); !ok {
			a := m.wordLeft(m.cur)
			m.anchor = &a
		}
		m.backspace()
		m.comp = nil
		return m, nil
	// Delete word right.
	case "ctrl+delete", "alt+delete", "alt+d":
		m.checkpoint("delete")
		if _, _, ok := m.selection(); !ok {
			a := m.wordRight(m.cur)
			m.anchor = &a
		}
		m.deleteForward()
		m.comp = nil
		return m, nil
	case "delete":
		m.checkpoint("delete")
		m.deleteForward()
		return m, nil
	case "ctrl+z":
		m.undoStep()
		return m, nil
	case "ctrl+y":
		m.redoStep()
		return m, nil
	case "ctrl+a":
		last := len(m.lines) - 1
		m.anchor = &pos{0, 0}
		m.cur = pos{last, len(m.lines[last])}
		m.scroll()
		return m, nil
	case "esc":
		m.anchor = nil
		return m, nil
	}

	sel := strings.Contains(key, "shift+")
	base := strings.Replace(key, "shift+", "", 1)
	switch base {
	case "left":
		p := m.cur
		if s, _, ok := m.selection(); ok && !sel {
			p = s
		} else if p.col > 0 {
			p.col--
		} else if p.row > 0 {
			p = pos{p.row - 1, len(m.lines[p.row-1])}
		}
		m.move(p, sel, false)
		m.comp = nil
		return m, nil
	case "right":
		p := m.cur
		if _, e, ok := m.selection(); ok && !sel {
			p = e
		} else if p.col < len(m.lines[p.row]) {
			p.col++
		} else if p.row+1 < len(m.lines) {
			p = pos{p.row + 1, 0}
		}
		m.move(p, sel, false)
		m.comp = nil
		return m, nil
	case "up":
		m.vertical(-1, sel)
		return m, nil
	case "down":
		m.vertical(1, sel)
		return m, nil
	case "pgup":
		m.vertical(-m.height, sel)
		return m, nil
	case "pgdown":
		m.vertical(m.height, sel)
		return m, nil
	case "home":
		// smart home: first non-space, then column 0
		ind := len(leadingSpace(m.lines[m.cur.row]))
		c := ind
		if m.cur.col == ind {
			c = 0
		}
		m.move(pos{m.cur.row, c}, sel, false)
		return m, nil
	case "end":
		m.move(pos{m.cur.row, len(m.lines[m.cur.row])}, sel, false)
		return m, nil
	case "ctrl+home":
		m.move(pos{0, 0}, sel, false)
		return m, nil
	case "ctrl+end":
		last := len(m.lines) - 1
		m.move(pos{last, len(m.lines[last])}, sel, false)
		return m, nil
	case "alt+left", "ctrl+left":
		m.move(m.wordLeft(m.cur), sel, false)
		return m, nil
	case "alt+right", "ctrl+right":
		m.move(m.wordRight(m.cur), sel, false)
		return m, nil
	}

	// printable text
	if k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		m.checkpoint("type")
		if strings.TrimSpace(k.Text) == "" {
			m.lastEdit = "space" // break undo coalescing at word boundaries
		}
		m.insert(k.Text)
		switch {
		case k.Text == ".":
			m.openCompletion(false)
		case m.comp != nil:
			m.refreshCompletion()
		case len([]rune(m.wordBeforeCursor())) >= 2 && isWord([]rune(k.Text)[0]):
			m.openCompletion(false)
		}
	}
	return m, nil
}

func leadingSpace(l []rune) string {
	i := 0
	for i < len(l) && l[i] == ' ' {
		i++
	}
	return string(l[:i])
}

func (m *Model) undoStep() {
	if len(m.undo) == 0 {
		return
	}
	s := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.redo = append(m.redo, snapshot{m.lines, m.cur})
	m.lines, m.cur, m.anchor, m.lastEdit = s.lines, s.cur, nil, ""
	m.changed()
}

func (m *Model) redoStep() {
	if len(m.redo) == 0 {
		return
	}
	s := m.redo[len(m.redo)-1]
	m.redo = m.redo[:len(m.redo)-1]
	m.undo = append(m.undo, snapshot{m.lines, m.cur})
	m.lines, m.cur, m.anchor, m.lastEdit = s.lines, s.cur, nil, ""
	m.changed()
}

// --- view ---

func (m Model) View() string {
	gw := m.gutterWidth()
	tw := m.textWidth()
	selS, selE, hasSel := m.selection()
	gutter := lipgloss.NewStyle().Foreground(theme.Dim)
	gutterCur := lipgloss.NewStyle().Foreground(theme.Muted)
	selStyle := lipgloss.NewStyle().Background(theme.CursorBg)
	cursorStyle := lipgloss.NewStyle().Reverse(true)

	out := make([]string, 0, m.height)
	for y := 0; y < m.height; y++ {
		r := m.top + y
		if r >= len(m.lines) {
			out = append(out, gutter.Render(padLeft("~", gw-1))+" "+strings.Repeat(" ", tw))
			continue
		}
		g := gutter
		if r == m.cur.row {
			g = gutterCur
		}
		var b strings.Builder
		b.WriteString(g.Render(padLeft(strconv.Itoa(r+1), gw-1)) + " ")

		line := m.lines[r]
		var seg []rune
		var segStyle lipgloss.Style
		var segKey int = -1
		flush := func() {
			if len(seg) > 0 {
				b.WriteString(segStyle.Render(string(seg)))
				seg = seg[:0]
			}
		}
		for x := 0; x < tw; x++ {
			c := m.left + x
			ch := ' '
			cls := clsNone
			p := pos{r, c}
			if c < len(line) {
				ch = line[c]
				if r < len(m.hl) && c < len(m.hl[r]) {
					cls = m.hl[r][c]
				}
			} else {
				isCursor := m.focused && p == m.cur
				selNL := c == len(line) && hasSel && inSel(p, selS, selE)
				if !isCursor && !selNL {
					// past end of line: pad the rest unstyled
					flush()
					b.WriteString(strings.Repeat(" ", tw-x))
					break
				}
			}
			key := int(cls)
			st := classStyles[cls]
			if hasSel && inSel(p, selS, selE) {
				key += 100
				st = st.Background(theme.CursorBg)
				if c >= len(line) {
					st = selStyle
				}
			}
			if m.focused && p == m.cur {
				key = 1000
				st = cursorStyle
			}
			if key != segKey {
				flush()
				segKey, segStyle = key, st
			}
			seg = append(seg, ch)
		}
		flush()
		out = append(out, b.String())
	}
	view := strings.Join(out, "\n")
	if m.comp != nil && m.focused && len(m.comp.items) > 0 {
		view = m.overlayCompletion(view, gw)
	}
	return view
}

func inSel(p, s, e pos) bool { return !less(p, s) && less(p, e) }

func padLeft(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return strings.Repeat(" ", w-len(s)) + s
}
