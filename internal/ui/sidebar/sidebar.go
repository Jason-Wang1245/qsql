// Package sidebar renders the schema → table → column tree.
package sidebar

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/db"
	"qsql/internal/ui/theme"
)

// SelectTableMsg asks to query a table's rows.
type SelectTableMsg struct{ Schema, Table string }

// ReloadMsg asks to reload the schema.
type ReloadMsg struct{}

type nodeKind int

const (
	nodeSchema nodeKind = iota
	nodeTable
	nodeColumn
)

type node struct {
	kind   nodeKind
	schema string
	table  *db.Table
	col    *db.Column
	key    string
}

type Model struct {
	schemas   []db.Schema
	expanded  map[string]bool
	nodes     []node
	cursor    int
	offset    int
	width     int
	height    int
	focused   bool
	filter    textinput.Model
	filtering bool
	loading   bool
	err       string
}

func New() Model {
	f := textinput.New()
	f.Prompt = "/ "
	f.Placeholder = "filter tables"
	return Model{expanded: map[string]bool{}, filter: f, loading: true}
}

func (m *Model) SetSize(w, h int) {
	m.width, m.height = w, h
	m.filter.SetWidth(max(w-3, 1))
	m.clamp()
}
func (m *Model) Focus()           { m.focused = true }
func (m *Model) Blur()            { m.focused = false }
func (m *Model) SetLoading()      { m.loading = true; m.err = "" }
func (m *Model) SetError(e error) { m.loading = false; m.err = e.Error() }

// Filtering reports whether the filter input is capturing keys.
func (m Model) Filtering() bool { return m.filtering }

// SetSchemas replaces the tree content, preserving expansion state.
func (m *Model) SetSchemas(s []db.Schema) {
	first := m.schemas == nil
	m.schemas, m.loading, m.err = s, false, ""
	if first {
		for _, sc := range s {
			if len(s) <= 3 || sc.Name == "public" {
				m.expanded["s:"+sc.Name] = true
			}
		}
	}
	m.rebuild()
}

func (m *Model) rebuild() {
	f := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	var cur string
	if m.cursor < len(m.nodes) {
		cur = m.nodes[m.cursor].key
	}
	m.nodes = m.nodes[:0]
	for si := range m.schemas {
		sc := &m.schemas[si]
		var tables []*db.Table
		for ti := range sc.Tables {
			if f == "" || strings.Contains(strings.ToLower(sc.Tables[ti].Name), f) {
				tables = append(tables, &sc.Tables[ti])
			}
		}
		if f != "" && len(tables) == 0 {
			continue
		}
		sk := "s:" + sc.Name
		m.nodes = append(m.nodes, node{kind: nodeSchema, schema: sc.Name, key: sk})
		if !m.expanded[sk] && f == "" {
			continue
		}
		for _, t := range tables {
			tk := "t:" + sc.Name + "." + t.Name
			m.nodes = append(m.nodes, node{kind: nodeTable, schema: sc.Name, table: t, key: tk})
			if m.expanded[tk] {
				for ci := range t.Columns {
					m.nodes = append(m.nodes, node{kind: nodeColumn, schema: sc.Name, table: t, col: &t.Columns[ci],
						key: tk + "." + t.Columns[ci].Name})
				}
			}
		}
	}
	m.cursor = 0
	for i, n := range m.nodes {
		if n.key == cur {
			m.cursor = i
		}
	}
	if f != "" && cur == "" {
		m.firstTable()
	}
	m.clamp()
}

func (m *Model) firstTable() {
	for i, n := range m.nodes {
		if n.kind == nodeTable {
			m.cursor = i
			return
		}
	}
}

func (m *Model) clamp() {
	if m.cursor >= len(m.nodes) {
		m.cursor = len(m.nodes) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if h > 0 && m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
}

func (m Model) listHeight() int {
	h := m.height - 1 // title row
	if m.filtering || m.filter.Value() != "" {
		h--
	}
	return max(h, 1)
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || !m.focused {
		return m, nil
	}
	if m.filtering {
		switch k.String() {
		case "esc":
			m.filtering = false
			m.filter.SetValue("")
			m.filter.Blur()
			m.rebuild()
			return m, nil
		case "enter", "down", "up":
			m.filtering = false
			m.filter.Blur()
			if k.String() == "enter" {
				m.firstTable()
			}
			m.clamp()
			return m, nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.cursor = 0
		m.rebuild()
		m.firstTable()
		return m, cmd
	}
	keys := theme.Keys
	switch {
	case k.String() == "up" || k.String() == "k":
		m.cursor--
	case k.String() == "down" || k.String() == "j":
		m.cursor++
	case k.String() == "pgup":
		m.cursor -= m.listHeight()
	case k.String() == "pgdown":
		m.cursor += m.listHeight()
	case k.String() == "home" || k.String() == "g":
		m.cursor = 0
	case k.String() == "end" || k.String() == "G":
		m.cursor = len(m.nodes) - 1
	case k.String() == "left" || k.String() == "h":
		m.collapse()
	case k.String() == "right" || k.String() == "l":
		m.expand()
	case key.Matches(k, keys.TreeToggle):
		m.toggle()
	case key.Matches(k, keys.TreeFilter):
		m.filtering = true
		return m, m.filter.Focus()
	case k.String() == "esc" && m.filter.Value() != "":
		m.filter.SetValue("")
		m.rebuild()
	case key.Matches(k, keys.TreeReload):
		return m, func() tea.Msg { return ReloadMsg{} }
	case key.Matches(k, keys.TreeSelect):
		if n, ok := m.current(); ok && n.table != nil {
			s, t := n.schema, n.table.Name
			return m, func() tea.Msg { return SelectTableMsg{Schema: s, Table: t} }
		}
	}
	m.clamp()
	return m, nil
}

func (m Model) current() (node, bool) {
	if m.cursor < 0 || m.cursor >= len(m.nodes) {
		return node{}, false
	}
	return m.nodes[m.cursor], true
}

func (m *Model) toggle() {
	n, ok := m.current()
	if !ok || n.kind == nodeColumn {
		return
	}
	m.expanded[n.key] = !m.expanded[n.key]
	m.rebuild()
}

func (m *Model) expand() {
	if n, ok := m.current(); ok && n.kind != nodeColumn && !m.expanded[n.key] {
		m.expanded[n.key] = true
		m.rebuild()
	}
}

func (m *Model) collapse() {
	n, ok := m.current()
	if !ok {
		return
	}
	switch {
	case n.kind != nodeColumn && m.expanded[n.key]:
		m.expanded[n.key] = false
		m.rebuild()
	default: // jump to parent
		for i := m.cursor - 1; i >= 0; i-- {
			if m.nodes[i].kind < n.kind {
				m.cursor = i
				return
			}
		}
	}
}

var (
	schemaStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#7DCFFF")).Bold(true)
	tableStyle  = lipgloss.NewStyle().Foreground(theme.Text)
	viewStyle   = lipgloss.NewStyle().Foreground(theme.OKC)
	colStyle    = lipgloss.NewStyle().Foreground(theme.Muted)
	pkStyle     = lipgloss.NewStyle().Foreground(theme.WarnC)
)

func (m Model) View() string {
	w := max(m.width, 1)
	lines := []string{theme.Title.Render(ansi.Truncate("Tables", w, "…"))}
	if m.filtering || m.filter.Value() != "" {
		lines = append(lines, m.filter.View())
	}
	switch {
	case m.err != "":
		lines = append(lines, theme.Err.Render(ansi.Wordwrap(m.err, w, " ")))
	case m.loading:
		lines = append(lines, theme.Faint.Render("loading…"))
	case len(m.nodes) == 0:
		lines = append(lines, theme.Faint.Render("no tables"))
	}
	h := m.listHeight()
	for i := m.offset; i < len(m.nodes) && i < m.offset+h; i++ {
		n := m.nodes[i]
		var s string
		switch n.kind {
		case nodeSchema:
			s = arrow(m.expanded[n.key] || m.filter.Value() != "") + schemaStyle.Render(n.schema)
		case nodeTable:
			st := tableStyle
			if n.table.Kind != "table" {
				st = viewStyle
			}
			s = "  " + arrow(m.expanded[n.key]) + st.Render(n.table.Name)
			if n.table.Kind != "table" {
				s += theme.Faint.Render(" " + n.table.Kind)
			}
		case nodeColumn:
			name := n.col.Name
			if n.col.PK {
				name = pkStyle.Render(name + " ●")
			}
			s = "      " + name + " " + colStyle.Render(n.col.Type)
		}
		s = ansi.Truncate(s, w, "…")
		if i == m.cursor && m.focused {
			s = theme.Selected.Width(w).Render(s)
		} else if i == m.cursor {
			s = lipgloss.NewStyle().Background(lipgloss.Color("#232634")).Width(w).Render(s)
		}
		lines = append(lines, s)
	}
	return lipgloss.NewStyle().Width(w).Height(m.height).MaxHeight(m.height).Render(strings.Join(lines, "\n"))
}

func arrow(open bool) string {
	if open {
		return theme.Faint.Render("▾ ")
	}
	return theme.Faint.Render("▸ ")
}
