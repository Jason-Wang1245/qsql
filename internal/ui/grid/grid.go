// Package grid shows query results in a scrollable table with a cell cursor,
// and stages cell edits / row deletes until they are committed.
package grid

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/db"
	"qsql/internal/ui/theme"
)

// CommitMsg asks the workspace to apply staged changes.
type CommitMsg struct {
	Source  db.TableRef
	Changes []db.Change
}

// Previewer renders changes as SQL for the confirmation dialog.
type Previewer func(src db.TableRef, changes []db.Change) []string

const maxColWidth = 40

type action struct {
	kind    string // "edit" | "delete"
	row     int
	col     int
	prev    db.Value
	hadPrev bool
}

type mode int

const (
	modeNormal mode = iota
	modeEdit
	modeConfirm
	modeDetail
)

type Model struct {
	res      *db.Result
	sql      string
	err      string
	running  bool
	started  time.Time
	widths   []int
	row, col int
	top      int
	leftCol  int
	width    int
	height   int
	focused  bool

	edits   map[int]map[int]db.Value
	deletes map[int]bool
	history []action

	mode       mode
	input      textinput.Model
	escArmed   bool
	notice     string
	Preview    Previewer
	committing bool

	// AcceptsEmpty reports whether '' is valid for a column type; when it
	// isn't, an empty edit stages NULL. Nil means every type accepts ''.
	AcceptsEmpty func(typ string) bool
	editWasNull  bool // the cell being edited was NULL when the editor opened
	editTouched  bool // the user changed the editor's text
}

func New() Model {
	in := textinput.New()
	in.Prompt = ""
	return Model{edits: map[int]map[int]db.Value{}, deletes: map[int]bool{}, input: in}
}

func (m *Model) SetSize(w, h int) {
	m.width, m.height = w, h
	m.input.SetWidth(max(w-30, 10))
	m.scroll()
}
func (m *Model) Focus() { m.focused = true }
func (m *Model) Blur()  { m.focused = false; m.escArmed = false }

// Busy reports whether the grid has a modal open that should capture keys.
func (m Model) Busy() bool { return m.mode != modeNormal }

// Pending is the number of staged changes.
func (m Model) Pending() int {
	n := len(m.deletes)
	for r, cols := range m.edits {
		if !m.deletes[r] {
			n += len(cols)
		}
	}
	return n
}

// SetRunning shows a running indicator for sql.
func (m *Model) SetRunning(sql string) {
	m.running, m.started, m.sql, m.err = true, time.Now(), sql, ""
}

// SetError shows a query error, keeping the previous result for context.
func (m *Model) SetError(sql string, err error) {
	m.running, m.committing = false, false
	m.err = err.Error()
	m.sql = sql
}

// SetCommitError keeps staged changes and shows why the commit failed.
func (m *Model) SetCommitError(err error) {
	m.committing = false
	m.notice = theme.Err.Render("commit failed: " + firstLine(err.Error()))
	m.err = err.Error()
}

// SetResult replaces the result and clears staged changes.
func (m *Model) SetResult(sql string, r *db.Result) {
	keepPos := r != nil && m.res != nil && sql == m.sql && len(r.Columns) == len(m.res.Columns)
	m.res, m.sql, m.err, m.running, m.committing = r, sql, "", false, false
	m.edits, m.deletes, m.history = map[int]map[int]db.Value{}, map[int]bool{}, nil
	m.mode, m.notice, m.escArmed = modeNormal, "", false
	if !keepPos {
		m.row, m.col, m.top, m.leftCol = 0, 0, 0, 0
	}
	m.computeWidths()
	m.scroll()
}

func (m Model) LastSQL() string { return m.sql }

func (m *Model) computeWidths() {
	m.widths = nil
	if m.res == nil {
		return
	}
	for i, c := range m.res.Columns {
		w := lipgloss.Width(headerLabel(c))
		for r := 0; r < len(m.res.Rows) && r < 200; r++ {
			w = max(w, lipgloss.Width(display(m.res.Rows[r][i])))
		}
		m.widths = append(m.widths, min(max(w, 4), maxColWidth))
	}
}

func headerLabel(c db.Column) string {
	if c.PK {
		return c.Name + " ●"
	}
	return c.Name
}

func display(v db.Value) string {
	if v == nil {
		return "NULL"
	}
	s := strings.ReplaceAll(*v, "\r\n", "↵")
	s = strings.ReplaceAll(s, "\n", "↵")
	return strings.ReplaceAll(s, "\t", " ")
}

func (m Model) editable() bool { return m.res != nil && m.res.Source != nil }

func (m Model) rowsHeight() int { return max(m.height-3, 1) } // header + rule + footer

func (m *Model) scroll() {
	if m.res == nil || len(m.res.Columns) == 0 {
		return
	}
	n := len(m.res.Rows)
	m.row = min(max(m.row, 0), max(n-1, 0))
	m.col = min(max(m.col, 0), len(m.res.Columns)-1)
	h := m.rowsHeight()
	if m.row < m.top {
		m.top = m.row
	}
	if m.row >= m.top+h {
		m.top = m.row - h + 1
	}
	if m.col < m.leftCol {
		m.leftCol = m.col
	}
	for m.leftCol < m.col && !m.colVisible(m.col) {
		m.leftCol++
	}
}

func (m Model) gutterWidth() int {
	if m.res == nil {
		return 0
	}
	return len(strconv.Itoa(len(m.res.Rows))) + 2
}

func (m Model) colVisible(c int) bool {
	x := m.gutterWidth()
	for i := m.leftCol; i <= c; i++ {
		x += m.widths[i] + 3
	}
	return x <= m.width
}

// cellValue returns the staged value if any, else the original.
func (m Model) cellValue(r, c int) (db.Value, bool) {
	if cols, ok := m.edits[r]; ok {
		if v, ok := cols[c]; ok {
			return v, true
		}
	}
	return m.res.Rows[r][c], false
}

// --- update ---

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if !m.focused {
		return m, nil
	}
	switch m.mode {
	case modeEdit:
		return m.updateEdit(msg)
	case modeConfirm:
		return m.updateConfirm(msg)
	case modeDetail:
		if k, ok := msg.(tea.KeyPressMsg); ok && (k.String() == "esc" || k.String() == "enter" || k.String() == "y" || k.String() == "q") {
			m.mode = modeNormal
		}
		return m, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || m.res == nil || len(m.res.Columns) == 0 {
		return m, nil
	}
	keys := theme.Keys
	if k.String() != "esc" {
		m.escArmed = false
	}
	switch s := k.String(); {
	case s == "up" || s == "k":
		m.row--
	case s == "down" || s == "j":
		m.row++
	case s == "left" || s == "h":
		m.col--
	case s == "right" || s == "l" || s == "tab":
		m.col++
	case s == "pgup":
		m.row -= m.rowsHeight()
	case s == "pgdown":
		m.row += m.rowsHeight()
	case s == "home" || s == "0":
		m.col = 0
	case s == "end" || s == "$":
		m.col = len(m.res.Columns) - 1
	case s == "g" || s == "ctrl+home":
		m.row = 0
	case s == "G" || s == "ctrl+end":
		m.row = len(m.res.Rows) - 1
	case key.Matches(k, keys.CopyCell):
		if len(m.res.Rows) > 0 {
			m.mode = modeDetail
		}
	case key.Matches(k, keys.CellEdit):
		return m.startEdit()
	case key.Matches(k, keys.RowDelete):
		m.toggleDelete()
	case key.Matches(k, keys.CellNull):
		m.nullCell()
	case key.Matches(k, keys.Undo):
		m.undo()
	case key.Matches(k, keys.Commit):
		if m.Pending() > 0 && !m.committing {
			m.mode = modeConfirm
		}
	case key.Matches(k, keys.Discard):
		if m.Pending() > 0 {
			if m.escArmed {
				m.edits, m.deletes, m.history = map[int]map[int]db.Value{}, map[int]bool{}, nil
				m.notice, m.escArmed = theme.Faint.Render("discarded staged changes"), false
			} else {
				m.escArmed = true
				m.notice = theme.Warn.Render("press esc again to discard all staged changes")
			}
		}
	}
	m.scroll()
	return m, nil
}

func (m Model) readOnlyNotice() string {
	why := "read-only"
	if m.res != nil && m.res.ReadOnlyWhy != "" {
		why += ": " + m.res.ReadOnlyWhy
	}
	return theme.Warn.Render(why)
}

func (m Model) startEdit() (Model, tea.Cmd) {
	if len(m.res.Rows) == 0 {
		return m, nil
	}
	if !m.editable() {
		m.notice = m.readOnlyNotice()
		return m, nil
	}
	if m.deletes[m.row] {
		m.notice = theme.Warn.Render("row is marked for deletion")
		return m, nil
	}
	v, _ := m.cellValue(m.row, m.col)
	m.input.SetValue("")
	m.input.Placeholder = ""
	m.editWasNull, m.editTouched = v == nil, false
	if v != nil {
		m.input.SetValue(*v)
	} else {
		m.input.Placeholder = "NULL"
	}
	m.input.CursorEnd()
	m.mode = modeEdit
	return m, m.input.Focus()
}

func (m Model) updateEdit(msg tea.Msg) (Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case k.String() == "esc":
			m.mode = modeNormal
			m.input.Blur()
			return m, nil
		case k.String() == "enter":
			if v, ok := m.editResult(); ok {
				m.stage(m.row, m.col, v)
			}
			m.mode = modeNormal
			m.input.Blur()
			return m, nil
		case key.Matches(k, theme.Keys.SetNull):
			m.stage(m.row, m.col, nil)
			m.mode = modeNormal
			m.input.Blur()
			return m, nil
		}
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.editTouched = true
	}
	return m, cmd
}

func (m Model) acceptsEmpty(typ string) bool {
	return m.AcceptsEmpty == nil || m.AcceptsEmpty(typ)
}

// editResult decides what pressing enter in the cell editor stages. ok is
// false when nothing should be staged.
//   - an empty box on a type that rejects ” (uuid, int, timestamp…) → NULL
//   - a NULL cell confirmed without typing anything → stays NULL
//   - otherwise the text as typed (” included, for text-like types)
func (m Model) editResult() (db.Value, bool) {
	val := m.input.Value()
	switch {
	case val == "" && !m.acceptsEmpty(m.res.Columns[m.col].Type):
		return nil, true
	case val == "" && m.editWasNull && !m.editTouched:
		return nil, false
	}
	return db.Str(val), true
}

func eq(a, b db.Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (m *Model) stage(r, c int, v db.Value) {
	prev, had := m.cellValue(r, c)
	if eq(prev, v) {
		return
	}
	if !had {
		prev = nil
	}
	m.history = append(m.history, action{kind: "edit", row: r, col: c, prev: prev, hadPrev: had})
	if eq(v, m.res.Rows[r][c]) { // edited back to the original value
		delete(m.edits[r], c)
		if len(m.edits[r]) == 0 {
			delete(m.edits, r)
		}
	} else {
		if m.edits[r] == nil {
			m.edits[r] = map[int]db.Value{}
		}
		m.edits[r][c] = v
	}
	m.notice = ""
}

// nullCell stages NULL for the highlighted cell.
func (m *Model) nullCell() {
	if len(m.res.Rows) == 0 {
		return
	}
	if !m.editable() {
		m.notice = m.readOnlyNotice()
		return
	}
	if m.deletes[m.row] {
		m.notice = theme.Warn.Render("row is marked for deletion")
		return
	}
	col := m.res.Columns[m.col]
	// Origin is set only when column metadata came from the table, so
	// Nullable is trustworthy then.
	if col.Origin != "" && !col.Nullable {
		m.notice = theme.Warn.Render(col.Name + " is NOT NULL")
		return
	}
	m.stage(m.row, m.col, nil)
}

func (m *Model) toggleDelete() {
	if len(m.res.Rows) == 0 {
		return
	}
	if !m.editable() {
		m.notice = m.readOnlyNotice()
		return
	}
	m.history = append(m.history, action{kind: "delete", row: m.row})
	if m.deletes[m.row] {
		delete(m.deletes, m.row)
	} else {
		m.deletes[m.row] = true
	}
	m.notice = ""
}

func (m *Model) undo() {
	if len(m.history) == 0 {
		return
	}
	a := m.history[len(m.history)-1]
	m.history = m.history[:len(m.history)-1]
	m.row = a.row
	switch a.kind {
	case "delete":
		if m.deletes[a.row] {
			delete(m.deletes, a.row)
		} else {
			m.deletes[a.row] = true
		}
	case "edit":
		m.col = a.col
		if a.hadPrev {
			if m.edits[a.row] == nil {
				m.edits[a.row] = map[int]db.Value{}
			}
			m.edits[a.row][a.col] = a.prev
		} else {
			delete(m.edits[a.row], a.col)
			if len(m.edits[a.row]) == 0 {
				delete(m.edits, a.row)
			}
		}
	}
	m.scroll()
}

// Changes builds the staged change list: updates first, then deletes, in row order.
func (m Model) Changes() []db.Change {
	if !m.editable() {
		return nil
	}
	res := m.res
	pkCols := make([]db.Column, len(res.PKIdx))
	for i, idx := range res.PKIdx {
		pkCols[i] = res.Columns[idx]
	}
	pkVals := func(r int) []db.Value {
		out := make([]db.Value, len(res.PKIdx))
		for i, idx := range res.PKIdx {
			out[i] = res.Rows[r][idx]
		}
		return out
	}
	var out []db.Change
	rows := make([]int, 0, len(m.edits))
	for r := range m.edits {
		if !m.deletes[r] {
			rows = append(rows, r)
		}
	}
	sort.Ints(rows)
	for _, r := range rows {
		cols := make([]int, 0, len(m.edits[r]))
		for c := range m.edits[r] {
			cols = append(cols, c)
		}
		sort.Ints(cols)
		for _, c := range cols {
			out = append(out, db.Change{Kind: db.ChangeUpdate, PKCols: pkCols, PKVals: pkVals(r),
				Col: res.Columns[c], NewValue: m.edits[r][c]})
		}
	}
	dels := make([]int, 0, len(m.deletes))
	for r := range m.deletes {
		dels = append(dels, r)
	}
	sort.Ints(dels)
	for _, r := range dels {
		out = append(out, db.Change{Kind: db.ChangeDelete, PKCols: pkCols, PKVals: pkVals(r)})
	}
	return out
}

func (m Model) updateConfirm(msg tea.Msg) (Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch k.String() {
	case "y", "enter", "ctrl+s":
		m.mode = modeNormal
		m.committing = true
		m.notice = theme.Faint.Render("committing…")
		cm := CommitMsg{Source: *m.res.Source, Changes: m.Changes()}
		return m, func() tea.Msg { return cm }
	case "n", "esc", "q":
		m.mode = modeNormal
	}
	return m, nil
}

// --- view ---

var (
	editCell   = lipgloss.NewStyle().Background(theme.EditBg).Foreground(theme.WarnC)
	deleteRow  = lipgloss.NewStyle().Background(theme.DelBg).Foreground(theme.ErrorC).Strikethrough(true)
	cursorCell = lipgloss.NewStyle().Background(theme.CursorBg).Bold(true)
	cursorRow  = lipgloss.NewStyle().Background(lipgloss.Color("#232634"))
	sepStyle   = lipgloss.NewStyle().Foreground(theme.Dim)
)

func (m Model) View() string {
	w, h := max(m.width, 1), max(m.height, 1)
	body := m.body(w, h)
	frame := lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(body)
	switch m.mode {
	case modeConfirm:
		return theme.Center(frame, m.confirmView(w, h))
	case modeDetail:
		return theme.Center(frame, m.detailView(w, h))
	}
	return frame
}

func (m Model) body(w, h int) string {
	switch {
	case m.running:
		return theme.Faint.Render(fmt.Sprintf("running… (%s)  ctrl+c to cancel", time.Since(m.started).Round(100*time.Millisecond)))
	case m.err != "" && m.res == nil:
		return theme.Err.Render(ansi.Wrap(m.err, w, " "))
	case m.res == nil:
		return theme.Faint.Render("Write a query above and press ctrl+enter (or F5) to run the statement under the cursor.")
	}
	var footer string
	if m.err != "" {
		footer = theme.Err.Render("error: " + firstLine(m.err))
	}
	if !m.res.HasRows {
		msg := theme.OK.Render(m.res.Tag) + theme.Faint.Render(fmt.Sprintf("  (%s)", m.res.Duration.Round(time.Millisecond)))
		if m.err != "" {
			msg = theme.Err.Render(ansi.Wrap(m.err, w, " "))
		}
		return msg
	}

	lines := make([]string, 0, h)
	gw := m.gutterWidth()
	sep := sepStyle.Render("│")

	// header
	var hb strings.Builder
	hb.WriteString(strings.Repeat(" ", gw))
	cols := m.visibleCols(w)
	for _, c := range cols {
		label := fit(headerLabel(m.res.Columns[c]), m.widths[c])
		st := theme.Header
		if c == m.col && m.focused {
			st = st.Underline(true)
		}
		hb.WriteString(sep + " " + st.Render(label) + " ")
	}
	lines = append(lines, ansi.Truncate(hb.String(), w, ""))
	lines = append(lines, sepStyle.Render(strings.Repeat("─", w)))

	rh := m.rowsHeight()
	for r := m.top; r < len(m.res.Rows) && r < m.top+rh; r++ {
		var b strings.Builder
		marker := " "
		switch {
		case m.deletes[r]:
			marker = theme.Err.Render("-")
		case len(m.edits[r]) > 0:
			marker = theme.Warn.Render("*")
		}
		b.WriteString(theme.Faint.Render(padLeft(strconv.Itoa(r+1), gw-1)) + marker)
		for _, c := range cols {
			v, edited := m.cellValue(r, c)
			text := fit(display(v), m.widths[c])
			st := lipgloss.NewStyle()
			if v == nil {
				st = theme.Null
			}
			if r == m.row && m.focused {
				st = st.Inherit(cursorRow)
			}
			if edited {
				st = editCell
			}
			if m.deletes[r] {
				st = deleteRow
			}
			if r == m.row && c == m.col && m.focused {
				st = cursorCell.Inherit(st)
			}
			b.WriteString(sep + st.Render(" "+text+" "))
		}
		lines = append(lines, ansi.Truncate(b.String(), w, ""))
	}
	if len(m.res.Rows) == 0 {
		lines = append(lines, theme.Faint.Render("(no rows)"))
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	if footer == "" {
		footer = m.footer()
	}
	if m.mode == modeEdit {
		col := m.res.Columns[m.col]
		footer = theme.KeyHint.Render("edit "+col.Name) + theme.Faint.Render(" ("+col.Type+") ") +
			m.input.View() + "  " + theme.Hint("enter", "stage", "ctrl+n", "NULL", "esc", "cancel")
		if !m.acceptsEmpty(col.Type) {
			footer += theme.Faint.Render("  (empty = NULL)")
		}
	}
	lines = append(lines[:min(len(lines), h-1)], ansi.Truncate(footer, w, "…"))
	return strings.Join(lines, "\n")
}

func (m Model) footer() string {
	r := m.res
	parts := []string{}
	n := fmt.Sprintf("%d rows", len(r.Rows))
	if len(r.Rows) == 1 {
		n = "1 row"
	}
	if r.Truncated {
		n = fmt.Sprintf("first %d rows", len(r.Rows))
	}
	parts = append(parts, n, r.Duration.Round(time.Millisecond).String())
	if r.Source != nil {
		parts = append(parts, theme.OK.Render("editable: "+r.Source.Schema+"."+r.Source.Name))
	} else {
		parts = append(parts, theme.Faint.Render("read-only"))
	}
	if p := m.Pending(); p > 0 {
		parts = append(parts, theme.Warn.Render(fmt.Sprintf("%d staged · ctrl+s commit · ctrl+z undo", p)))
	}
	s := theme.Faint.Render(strings.Join(parts[:2], " · ")) + theme.Faint.Render(" · ") + strings.Join(parts[2:], theme.Faint.Render(" · "))
	if m.notice != "" {
		s += "  " + m.notice
	}
	return s
}

func (m Model) visibleCols(w int) []int {
	var out []int
	x := m.gutterWidth()
	for c := m.leftCol; c < len(m.widths); c++ {
		out = append(out, c)
		x += m.widths[c] + 3
		if x >= w {
			break
		}
	}
	return out
}

func (m Model) confirmView(w, h int) string {
	stmts := []string{}
	if m.Preview != nil {
		stmts = m.Preview(*m.res.Source, m.Changes())
	}
	maxLines := max(h-6, 1)
	inner := max(min(w-6, 100), 20)
	var lines []string
	for i, s := range stmts {
		if i >= maxLines {
			lines = append(lines, theme.Faint.Render(fmt.Sprintf("… and %d more", len(stmts)-i)))
			break
		}
		lines = append(lines, ansi.Truncate(s, inner, "…"))
	}
	title := theme.Title.Render(fmt.Sprintf("Commit %d change(s) in one transaction?", len(stmts)))
	hint := theme.Hint("y/enter", "commit", "n/esc", "cancel")
	return theme.Modal.Render(title + "\n\n" + strings.Join(lines, "\n") + "\n\n" + hint)
}

func (m Model) detailView(w, h int) string {
	v, _ := m.cellValue(m.row, m.col)
	text := "NULL"
	if v != nil {
		text = *v
	}
	inner := max(min(w-6, 100), 20)
	wrapped := strings.Split(ansi.Wrap(text, inner, " "), "\n")
	if len(wrapped) > h-6 {
		wrapped = append(wrapped[:max(h-7, 1)], theme.Faint.Render("…"))
	}
	col := m.res.Columns[m.col]
	title := theme.Title.Render(col.Name) + theme.Faint.Render(" "+col.Type+fmt.Sprintf("  row %d", m.row+1))
	return theme.Modal.Render(title + "\n\n" + strings.Join(wrapped, "\n") + "\n\n" + theme.Hint("esc", "close"))
}

func fit(s string, w int) string {
	if lipgloss.Width(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

func padLeft(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return strings.Repeat(" ", w-len(s)) + s
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
