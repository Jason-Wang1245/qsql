// Package workspace is the main query screen: sidebar, editor, results.
package workspace

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/db"
	"qsql/internal/sqlutil"
	"qsql/internal/ui/editor"
	"qsql/internal/ui/grid"
	"qsql/internal/ui/sidebar"
	"qsql/internal/ui/theme"
)

// DisconnectMsg tells the app to return to the connection screen.
type DisconnectMsg struct{ Status string }

type focus int

const (
	focusSidebar focus = iota
	focusEditor
	focusResults
)

var paneNames = map[focus]string{focusSidebar: "sidebar", focusEditor: "editor", focusResults: "results"}

type schemaMsg struct {
	schemas []db.Schema
	err     error
}

type queryDoneMsg struct {
	id  int
	sql string
	res *db.Result
	err error
}

type commitDoneMsg struct {
	n   int
	err error
}

type tickMsg struct{ id int }

type Model struct {
	conn db.Conn
	cfg  db.ConnConfig
	cat  *catalog // shared with the editor's completer

	sidebar sidebar.Model
	editor  editor.Model
	grid    grid.Model

	focus       focus
	showSidebar bool
	showHelp    bool
	width       int
	height      int

	queryID   int
	running   bool
	cancel    context.CancelFunc
	status    string
	quitArmed bool
}

func New(conn db.Conn, cfg db.ConnConfig) Model {
	m := Model{
		conn: conn, cfg: cfg, cat: &catalog{dialect: conn.Dialect()},
		sidebar: sidebar.New(), editor: editor.New(), grid: grid.New(),
		focus: focusEditor, showSidebar: false, // hidden until ctrl+b or alt+1
	}
	editor.LexerName = m.cat.dialect.LexerName()
	m.editor.Complete = m.cat.complete
	m.grid.Preview = conn.Preview
	m.grid.AcceptsEmpty = m.cat.dialect.AcceptsEmptyString
	m.editor.Focus()
	m.status = theme.OK.Render("connected")
	return m
}

func (m Model) Init() tea.Cmd { return m.loadSchema() }

func (m Model) loadSchema() tea.Cmd {
	conn := m.conn
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s, err := conn.Schema(ctx)
		return schemaMsg{s, err}
	}
}

func (m *Model) SetSize(w, h int) {
	m.width, m.height = w, h
	m.layout()
}

func (m Model) sidebarWidth() int {
	if !m.showSidebar || m.width < 60 {
		return 0
	}
	return min(max(m.width/4, 22), 40)
}

func (m *Model) layout() {
	mainH := max(m.height-1, 6)
	sw := m.sidebarWidth()
	rw := m.width - sw
	eh := max(mainH*2/5, 5)
	rh := max(mainH-eh, 4)
	m.sidebar.SetSize(max(sw-2, 1), max(mainH-2, 1))
	m.editor.SetSize(max(rw-2, 1), max(eh-2, 1))
	m.grid.SetSize(max(rw-2, 1), max(rh-2, 1))
}

func (m *Model) setFocus(f focus) {
	if f == focusSidebar && m.sidebarWidth() == 0 {
		f = focusEditor
	}
	m.focus = f
	m.sidebar.Blur()
	m.editor.Blur()
	m.grid.Blur()
	switch f {
	case focusSidebar:
		m.sidebar.Focus()
	case focusEditor:
		m.editor.Focus()
	case focusResults:
		m.grid.Focus()
	}
}

func (m *Model) cycleFocus(d int) {
	order := []focus{focusSidebar, focusEditor, focusResults}
	if m.sidebarWidth() == 0 {
		order = order[1:]
	}
	idx := 0
	for i, f := range order {
		if f == m.focus {
			idx = i
		}
	}
	m.setFocus(order[(idx+d+len(order))%len(order)])
}

// capturing reports whether a child component is in a modal state and needs
// raw keys (so global shortcuts like "?" must not fire).
func (m Model) capturing() bool {
	return (m.focus == focusResults && m.grid.Busy()) || (m.focus == focusSidebar && m.sidebar.Filtering())
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case schemaMsg:
		if msg.err != nil {
			m.sidebar.SetError(msg.err)
			m.status = theme.Err.Render("schema: " + firstLine(msg.err.Error()))
			return m, nil
		}
		m.cat.schemas = msg.schemas
		m.sidebar.SetSchemas(msg.schemas)
		return m, nil

	case queryDoneMsg:
		if msg.id != m.queryID {
			return m, nil
		}
		m.running, m.cancel = false, nil
		if msg.err != nil {
			m.grid.SetError(msg.sql, msg.err)
			m.status = theme.Err.Render(firstLine(msg.err.Error()))
			return m, nil
		}
		m.grid.SetResult(msg.sql, msg.res)
		m.status = theme.OK.Render(msg.res.Tag) + theme.Faint.Render(" in "+msg.res.Duration.Round(time.Millisecond).String())
		if isDDL(msg.res.Tag) {
			m.sidebar.SetLoading()
			return m, m.loadSchema()
		}
		return m, nil

	case tickMsg:
		if m.running && msg.id == m.queryID {
			return m, tick(msg.id)
		}
		return m, nil

	case commitDoneMsg:
		if msg.err != nil {
			m.grid.SetCommitError(msg.err)
			m.status = theme.Err.Render("commit failed, rolled back: " + firstLine(msg.err.Error()))
			return m, nil
		}
		m.status = theme.OK.Render(fmt.Sprintf("committed %d change(s)", msg.n))
		return m, m.run(m.grid.LastSQL())

	case grid.CommitMsg:
		conn := m.conn
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			return commitDoneMsg{n: len(msg.Changes), err: conn.Apply(ctx, msg.Source, msg.Changes)}
		}

	case editor.RunMsg:
		return m, m.run(msg.SQL)

	case sidebar.SelectTableMsg:
		sql := fmt.Sprintf("SELECT * FROM %s LIMIT 100;", m.cat.qualified(msg.Schema, msg.Table))
		m.editor.AppendStatement(sql)
		cmd := m.run(strings.TrimSuffix(sql, ";"))
		return m, cmd

	case sidebar.ReloadMsg:
		m.sidebar.SetLoading()
		return m, m.loadSchema()

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	// forward other messages (cursor blink, paste) to the focused component
	return m.forward(msg)
}

func (m Model) handleKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	keys := theme.Keys
	if m.showHelp {
		if k.String() == "esc" || k.String() == "q" || k.String() == "?" || key.Matches(k, keys.Help) {
			m.showHelp = false
		}
		return m, nil
	}
	if !key.Matches(k, keys.Cancel) {
		m.quitArmed = false
	}
	switch {
	case key.Matches(k, keys.Cancel):
		if m.running && m.cancel != nil {
			m.cancel()
			m.status = theme.Warn.Render("cancelling…")
			return m, nil
		}
		if p := m.grid.Pending(); p > 0 && !m.quitArmed {
			m.quitArmed = true
			m.status = theme.Warn.Render(fmt.Sprintf("%d staged change(s) not committed — ctrl+c again to quit", p))
			return m, nil
		}
		m.conn.Close()
		return m, tea.Quit
	case key.Matches(k, keys.Disconnect):
		if p := m.grid.Pending(); p > 0 && !m.quitArmed {
			m.quitArmed = true
			m.status = theme.Warn.Render(fmt.Sprintf("%d staged change(s) not committed — ctrl+q again to disconnect", p))
			return m, nil
		}
		if m.cancel != nil {
			m.cancel()
		}
		m.conn.Close()
		return m, func() tea.Msg { return DisconnectMsg{Status: "disconnected from " + m.cfg.Name} }
	case key.Matches(k, keys.ToggleSidebar):
		m.showSidebar = !m.showSidebar
		if !m.showSidebar && m.focus == focusSidebar {
			m.setFocus(focusEditor)
		}
		m.layout()
		return m, nil
	case key.Matches(k, keys.NextPane):
		m.cycleFocus(1)
		return m, nil
	case key.Matches(k, keys.PrevPane) && !m.capturing():
		m.cycleFocus(-1)
		return m, nil
	case key.Matches(k, keys.FocusSidebar):
		if !m.showSidebar {
			m.showSidebar = true
			m.layout()
		}
		m.setFocus(focusSidebar)
		return m, nil
	case key.Matches(k, keys.FocusEditor):
		m.setFocus(focusEditor)
		return m, nil
	case key.Matches(k, keys.FocusResults):
		m.setFocus(focusResults)
		return m, nil
	case key.Matches(k, keys.Help), k.String() == "?" && m.focus != focusEditor && !m.capturing():
		m.showHelp = true
		return m, nil
	case key.Matches(k, keys.Run) && m.focus != focusEditor && !m.capturing():
		// F5 from any pane re-runs the editor statement
		if sql := m.editor.CurrentSQL(); sql != "" {
			return m, m.run(sql)
		}
		return m, nil
	}
	return m.forward(k)
}

func (m Model) forward(msg tea.Msg) (Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.focus {
	case focusSidebar:
		m.sidebar, cmd = m.sidebar.Update(msg)
	case focusEditor:
		m.editor, cmd = m.editor.Update(msg)
	case focusResults:
		m.grid, cmd = m.grid.Update(msg)
	}
	return m, cmd
}

func (m *Model) run(sql string) tea.Cmd {
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return nil
	}
	if m.running {
		m.status = theme.Warn.Render("a query is already running (ctrl+c to cancel)")
		return nil
	}
	if p := m.grid.Pending(); p > 0 && sql != m.grid.LastSQL() {
		m.status = theme.Warn.Render(fmt.Sprintf("%d staged change(s): commit (ctrl+s) or discard (esc esc) in results first", p))
		return nil
	}
	m.queryID++
	id := m.queryID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel, m.running = cancel, true
	m.grid.SetRunning(sql)
	m.status = theme.Faint.Render("running…")
	conn := m.conn
	return tea.Batch(tick(id), func() tea.Msg {
		defer cancel()
		res, err := conn.Query(ctx, sql)
		if ctx.Err() == context.Canceled && err != nil {
			err = fmt.Errorf("query cancelled: %w", err)
		}
		return queryDoneMsg{id: id, sql: sql, res: res, err: err}
	})
}

func tick(id int) tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{id} })
}

var ddlRe = regexp.MustCompile(`^(CREATE|ALTER|DROP|COMMENT|RENAME)\b`)

func isDDL(tag string) bool { return ddlRe.MatchString(tag) }

var simpleIdent = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)

// catalog is the loaded schema plus dialect helpers, used for completion.
type catalog struct {
	schemas []db.Schema
	dialect db.Dialect
}

func (m *catalog) ident(s string) string {
	if simpleIdent.MatchString(s) && !isKeyword(m.dialect, s) {
		return s
	}
	return m.dialect.QuoteIdent(s)
}

func isKeyword(d db.Dialect, s string) bool {
	u := strings.ToUpper(s)
	for _, k := range d.Keywords() {
		if k == u {
			return true
		}
	}
	return false
}

func (m *catalog) qualified(schema, table string) string {
	if schema == m.dialect.DefaultSchema() {
		return m.ident(table)
	}
	return m.ident(schema) + "." + m.ident(table)
}

// completer supplies autocomplete candidates from the loaded schema.
func (m *catalog) complete(ctx sqlutil.Context) []editor.Item {
	var items []editor.Item
	addTables := func(filterSchema string) {
		for _, s := range m.schemas {
			if filterSchema != "" && !strings.EqualFold(s.Name, filterSchema) {
				continue
			}
			for _, t := range s.Tables {
				ins := m.ident(t.Name)
				label := t.Name
				if filterSchema == "" && s.Name != m.dialect.DefaultSchema() {
					label, ins = s.Name+"."+t.Name, m.qualified(s.Name, t.Name)
				}
				items = append(items, editor.Item{Label: label, Insert: ins, Kind: t.Kind})
			}
		}
	}
	addColumns := func(t *db.Table) {
		for _, c := range t.Columns {
			items = append(items, editor.Item{Label: c.Name, Insert: m.ident(c.Name), Kind: "column"})
		}
	}
	addKeywords := func() {
		lower := ctx.Prefix != "" && ctx.Prefix == strings.ToLower(ctx.Prefix)
		for _, k := range m.dialect.Keywords() {
			ins := k
			if lower {
				ins = strings.ToLower(k)
			}
			items = append(items, editor.Item{Label: k, Insert: ins, Kind: "keyword"})
		}
	}

	switch ctx.Kind {
	case sqlutil.CompleteTables:
		addTables("")
		for _, s := range m.schemas {
			if s.Name != m.dialect.DefaultSchema() {
				items = append(items, editor.Item{Label: s.Name, Insert: m.ident(s.Name), Kind: "schema"})
			}
		}
	case sqlutil.CompleteMembers:
		q := ctx.Qualifier
		for _, r := range ctx.Refs {
			if strings.EqualFold(r.Alias, q) || (r.Alias == "" && strings.EqualFold(r.Table, q)) {
				if t := m.findTable(r.Schema, r.Table); t != nil {
					addColumns(t)
					return items
				}
			}
		}
		if t := m.findTable("", q); t != nil {
			addColumns(t)
			return items
		}
		addTables(q) // qualifier is a schema
	default:
		for _, r := range ctx.Refs {
			if t := m.findTable(r.Schema, r.Table); t != nil {
				addColumns(t)
			}
		}
		addTables("")
		addKeywords()
	}
	return items
}

func (m *catalog) findTable(schema, name string) *db.Table {
	var fallback *db.Table
	for si := range m.schemas {
		s := &m.schemas[si]
		for ti := range s.Tables {
			t := &s.Tables[ti]
			if !strings.EqualFold(t.Name, name) {
				continue
			}
			if schema != "" {
				if strings.EqualFold(s.Name, schema) {
					return t
				}
				continue
			}
			if s.Name == m.dialect.DefaultSchema() {
				return t
			}
			if fallback == nil {
				fallback = t
			}
		}
	}
	return fallback
}

// --- view ---

func (m Model) View() string {
	if m.width < 40 || m.height < 10 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			theme.Warn.Render("window too small"))
	}
	mainH := max(m.height-1, 6)
	sw := m.sidebarWidth()
	rw := m.width - sw
	eh := max(mainH*2/5, 5)
	rh := max(mainH-eh, 4)

	editorTitle := "Query"
	if m.running {
		editorTitle = "Query · running…"
	}
	resultsTitle := "Results"
	if p := m.grid.Pending(); p > 0 {
		resultsTitle = fmt.Sprintf("Results · %d staged", p)
	}
	right := lipgloss.JoinVertical(lipgloss.Left,
		theme.Box(editorTitle, m.editor.View(), rw, eh, m.focus == focusEditor),
		theme.Box(resultsTitle, m.grid.View(), rw, rh, m.focus == focusResults),
	)
	main := right
	if sw > 0 {
		left := theme.Box(m.cfg.Database, m.sidebar.View(), sw, mainH, m.focus == focusSidebar)
		main = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}
	screen := lipgloss.JoinVertical(lipgloss.Left, main, m.statusBar())
	if m.showHelp {
		screen = theme.Center(screen, helpView(m.width, m.height))
	}
	return screen
}

func (m Model) statusBar() string {
	conn := theme.OK.Render("●") + " " + m.cfg.Name +
		theme.Faint.Render(fmt.Sprintf("  %s@%s:%d/%s", m.cfg.User, m.cfg.Host, m.cfg.Port, m.cfg.Database))
	right := theme.Faint.Render("["+paneNames[m.focus]+"]  ") + theme.Hint("f1", "help", "ctrl+enter", "run", "ctrl+b", "sidebar", "f6", "pane", "ctrl+q", "disconnect")
	mid := m.status
	gap := m.width - lipgloss.Width(conn) - lipgloss.Width(right) - 4
	if gap < lipgloss.Width(mid)+2 {
		right = theme.Faint.Render("[" + paneNames[m.focus] + "]  f1 help")
		gap = m.width - lipgloss.Width(conn) - lipgloss.Width(right) - 4
	}
	mid = ansi.Truncate(mid, max(gap-2, 0), "…")
	pad := max(gap-lipgloss.Width(mid), 1)
	line := " " + conn + "  " + mid + strings.Repeat(" ", pad) + right + " "
	return ansi.Truncate(line, m.width, "")
}

func helpView(w, h int) string {
	sections := theme.HelpSections()
	descW := 60
	render := func(secs []int) string {
		var b strings.Builder
		for n, i := range secs {
			if n > 0 {
				b.WriteString("\n")
			}
			b.WriteString(theme.Header.Render(sections[i].Title) + "\n")
			for _, kb := range sections[i].Bindings {
				hp := kb.Help()
				b.WriteString(lipgloss.NewStyle().Width(20).Foreground(theme.Accent).Render("  "+hp.Key) + theme.Faint.Render(ansi.Truncate(hp.Desc, descW, "…")) + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	all := make([]int, len(sections))
	for i := range all {
		all[i] = i
	}
	body := render(all)
	if lipgloss.Height(body)+6 > h {
		half := (len(sections) + 1) / 2
		descW = max((w-4-4)/2-20, 8) // modal border+padding, column gap, key column
		body = lipgloss.JoinHorizontal(lipgloss.Top, render(all[:half]), "    ", render(all[half:]))
	}
	return theme.Modal.Render(theme.Title.Render("Keyboard shortcuts") + "\n\n" + body + "\n\n" + theme.Hint("esc", "close"))
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
