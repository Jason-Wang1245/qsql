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
