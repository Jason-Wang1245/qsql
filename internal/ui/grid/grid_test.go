package grid

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"qsql/internal/db"
)

func press(m Model, keys ...string) Model {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "ctrl+z":
			msg = tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}
		case "ctrl+n":
			msg = tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
		case "ctrl+s":
			msg = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
		default:
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		m, _ = m.Update(msg)
	}
	return m
}

func sample(editable bool) *db.Result {
	r := &db.Result{
		HasRows: true,
		Columns: []db.Column{{Name: "id", PK: true, Origin: "id"}, {Name: "name", Origin: "name"}},
		Rows:    [][]db.Value{{db.Str("1"), db.Str("ann")}, {db.Str("2"), nil}, {db.Str("3"), db.Str("cy")}},
	}
	if editable {
		r.Source = &db.TableRef{Schema: "public", Name: "users"}
		r.PKIdx = []int{0}
	} else {
		r.ReadOnlyWhy = "no primary key"
	}
	return r
}

func newGrid(editable bool) Model {
	m := New()
	m.SetSize(80, 12)
	m.Focus()
	m.SetResult("select", sample(editable))
	return m
}

func TestStageEditDeleteUndo(t *testing.T) {
	m := newGrid(true)
	m = press(m, "right", "e")
	if m.mode != modeEdit {
		t.Fatal("expected edit mode")
	}
	m.input.SetValue("ANN")
	m = press(m, "enter")
	m = press(m, "down", "e", "ctrl+n") // NULL -> NULL is a no-op
	m = press(m, "down", "d")
	if m.Pending() != 2 {
		t.Fatalf("pending = %d", m.Pending())
	}
	ch := m.Changes()
	if len(ch) != 2 || ch[0].Kind != db.ChangeUpdate || *ch[0].NewValue != "ANN" || *ch[0].PKVals[0] != "1" ||
		ch[1].Kind != db.ChangeDelete || *ch[1].PKVals[0] != "3" {
		t.Fatalf("changes = %+v", ch)
	}
	m = press(m, "ctrl+z")
	if m.Pending() != 1 || m.deletes[2] {
		t.Fatal("undo delete failed")
	}
	m = press(m, "ctrl+z")
	if m.Pending() != 0 {
		t.Fatal("undo edit failed")
	}
}

func TestEditBackToOriginalClearsStage(t *testing.T) {
	m := newGrid(true)
	m = press(m, "right", "e")
	m.input.SetValue("x")
	m = press(m, "enter", "e")
	m.input.SetValue("ann")
	m = press(m, "enter")
	if m.Pending() != 0 {
		t.Fatalf("pending = %d", m.Pending())
	}
}

func TestDiscardNeedsDoubleEsc(t *testing.T) {
	m := newGrid(true)
	m = press(m, "d", "esc")
	if m.Pending() != 1 {
		t.Fatal("single esc should not discard")
	}
	m = press(m, "esc")
	if m.Pending() != 0 {
		t.Fatal("double esc should discard")
	}
}

func TestReadOnly(t *testing.T) {
	m := newGrid(false)
	m = press(m, "e", "d")
	if m.mode != modeNormal || m.Pending() != 0 {
		t.Fatal("read-only grid accepted edits")
	}
}

func TestCommitEmitsMsg(t *testing.T) {
	m := newGrid(true)
	m = press(m, "d", "ctrl+s")
	if m.mode != modeConfirm {
		t.Fatal("expected confirm")
	}
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	cm, ok := cmd().(CommitMsg)
	if !ok || len(cm.Changes) != 1 || cm.Source.Name != "users" {
		t.Fatalf("commit msg = %#v", cm)
	}
}

func TestViewSizes(t *testing.T) {
	for _, sz := range [][2]int{{1, 1}, {10, 4}, {200, 50}} {
		m := newGrid(true)
		m.SetSize(sz[0], sz[1])
		_ = m.View()
	}
}

// uuidGrid has a NULL and a non-NULL uuid cell plus a NULL text cell.
func uuidGrid() Model {
	m := New()
	m.SetSize(80, 12)
	m.Focus()
	m.AcceptsEmpty = func(typ string) bool { return typ == "text" }
	m.SetResult("select", &db.Result{
		HasRows: true,
		Columns: []db.Column{{Name: "id", PK: true, Type: "integer"}, {Name: "ref", Type: "uuid"}, {Name: "note", Type: "text"}},
		Rows: [][]db.Value{
			{db.Str("1"), nil, nil},
			{db.Str("2"), db.Str("6f1c2a8e-0000-4000-8000-000000000000"), db.Str("hi")},
		},
		Source: &db.TableRef{Schema: "public", Name: "t"}, PKIdx: []int{0},
	})
	return m
}

func typeInto(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestNullCellConfirmedUntouchedStaysNull(t *testing.T) {
	m := uuidGrid()
	m = press(m, "right", "e", "enter") // NULL uuid
	m = press(m, "right", "e", "enter") // NULL text
	if m.Pending() != 0 {
		t.Fatalf("pending = %d, changes = %+v", m.Pending(), m.Changes())
	}
}

func TestEmptyUUIDBecomesNull(t *testing.T) {
	m := uuidGrid()
	m = press(m, "down", "right", "e")
	m.input.SetValue("") // user cleared the box
	m = press(m, "enter")
	ch := m.Changes()
	if len(ch) != 1 || ch[0].NewValue != nil {
		t.Fatalf("want one NULL update, got %+v", ch)
	}
	// typing then deleting on a NULL uuid cell is still NULL, never ''
	m = uuidGrid()
	m = press(m, "right", "e")
	m = typeInto(m, "x")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = press(m, "enter")
	if m.Pending() != 0 {
		t.Fatalf("NULL uuid edited back to empty should stay NULL, got %+v", m.Changes())
	}
}

func TestTextEmptyStringStillPossible(t *testing.T) {
	m := uuidGrid()
	// clearing a non-NULL text value stages ''
	m = press(m, "down", "right", "right", "e")
	m.input.SetValue("")
	m = press(m, "enter")
	ch := m.Changes()
	if len(ch) != 1 || ch[0].NewValue == nil || *ch[0].NewValue != "" {
		t.Fatalf("want '' update, got %+v", ch)
	}
	// on a NULL text cell, typing then deleting deliberately stages ''
	m = uuidGrid()
	m = press(m, "right", "right", "e")
	m = typeInto(m, "x")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = press(m, "enter")
	ch = m.Changes()
	if len(ch) != 1 || ch[0].NewValue == nil || *ch[0].NewValue != "" {
		t.Fatalf("want '' update on touched NULL text cell, got %+v", ch)
	}
}

func nullableGrid() Model {
	m := New()
	m.SetSize(80, 12)
	m.Focus()
	m.SetResult("select", &db.Result{
		HasRows: true,
		Columns: []db.Column{
			{Name: "id", PK: true, Origin: "id", Type: "integer"},
			{Name: "nick", Origin: "nick", Type: "text", Nullable: true},
			{Name: "email", Origin: "email", Type: "text"}, // NOT NULL
		},
		Rows:   [][]db.Value{{db.Str("1"), db.Str("al"), db.Str("a@x")}},
		Source: &db.TableRef{Schema: "public", Name: "u"}, PKIdx: []int{0},
	})
	return m
}

func TestDelKeySetsNull(t *testing.T) {
	for _, code := range []rune{tea.KeyDelete, tea.KeyBackspace} {
		m := nullableGrid()
		m = press(m, "right")
		m, _ = m.Update(tea.KeyPressMsg{Code: code})
		ch := m.Changes()
		if len(ch) != 1 || ch[0].Col.Name != "nick" || ch[0].NewValue != nil {
			t.Fatalf("key %v: want NULL update of nick, got %+v", code, ch)
		}
		// pressing again on an already-NULL cell is a no-op; undo restores
		m, _ = m.Update(tea.KeyPressMsg{Code: code})
		m = press(m, "ctrl+z")
		if m.Pending() != 0 {
			t.Fatalf("key %v: undo failed, pending=%d", code, m.Pending())
		}
	}
}

func TestDelKeyRespectsNotNullAndReadOnly(t *testing.T) {
	m := nullableGrid()
	m = press(m, "right", "right")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.Pending() != 0 {
		t.Fatal("NOT NULL column was nulled")
	}
	ro := newGrid(false)
	ro, _ = ro.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if ro.Pending() != 0 {
		t.Fatal("read-only grid accepted NULL")
	}
}
