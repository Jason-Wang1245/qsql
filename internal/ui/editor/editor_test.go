package editor

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/sqlutil"
)

func typeText(m Model, s string) Model {
	for _, r := range s {
		var msg tea.KeyPressMsg
		if r == '\n' {
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		} else {
			msg = tea.KeyPressMsg{Code: r, Text: string(r)}
		}
		m, _ = m.Update(msg)
	}
	return m
}

func key(m Model, code rune, mod tea.KeyMod) Model {
	m, _ = m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return m
}

func newEd() Model {
	m := New()
	m.SetSize(60, 10)
	m.Focus()
	return m
}

func TestTypingUndoRedo(t *testing.T) {
	m := typeText(newEd(), "select 1;\n  select 2")
	if m.Value() != "select 1;\n  select 2" {
		t.Fatalf("value = %q", m.Value())
	}
	if m.CurrentSQL() != "select 2" {
		t.Fatalf("current = %q", m.CurrentSQL())
	}
	m = key(m, tea.KeyBackspace, 0)
	m = key(m, 'z', tea.ModCtrl)
	if m.Value() != "select 1;\n  select 2" {
		t.Fatalf("after undo = %q", m.Value())
	}
	m = key(m, 'y', tea.ModCtrl)
	if m.Value() != "select 1;\n  select " {
		t.Fatalf("after redo = %q", m.Value())
	}
}

func TestAutoIndentAndSelection(t *testing.T) {
	m := typeText(newEd(), "  a\nb")
	if m.Value() != "  a\n  b" {
		t.Fatalf("indent: %q", m.Value())
	}
	m = key(m, tea.KeyHome, tea.ModShift) // select "b"... smart home goes to indent
	m = typeText(m, "c")
	if m.Value() != "  a\n  c" {
		t.Fatalf("replace selection: %q", m.Value())
	}
}

func TestRunMsg(t *testing.T) {
	m := typeText(newEd(), "select 1;\nselect 2;")
	m.cur = pos{0, 3}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyF5})
	if cmd == nil {
		t.Fatal("no cmd")
	}
	if r := cmd().(RunMsg); r.SQL != "select 1" {
		t.Fatalf("run sql = %q", r.SQL)
	}
}

func TestCompletionAccept(t *testing.T) {
	m := newEd()
	var gotCtx sqlutil.Context
	m.Complete = func(ctx sqlutil.Context) []Item {
		gotCtx = ctx
		return []Item{{Label: "users", Kind: "table"}, {Label: "user_roles", Kind: "table"}, {Label: "Orders", Insert: `"Orders"`, Kind: "table"}}
	}
	m = typeText(m, "select * from us")
	if m.comp == nil || gotCtx.Kind != sqlutil.CompleteTables {
		t.Fatalf("completion not open: %+v", gotCtx)
	}
	m = key(m, tea.KeyTab, 0)
	if m.Value() != "select * from users" {
		t.Fatalf("accepted = %q", m.Value())
	}
	m = typeText(m, " join ord")
	m = key(m, tea.KeyTab, 0)
	if !strings.HasSuffix(m.Value(), `join "Orders"`) {
		t.Fatalf("quoted insert = %q", m.Value())
	}
	// enter also accepts, including on an auto-opened popup
	m = typeText(m, " join us")
	m = key(m, tea.KeyEnter, 0)
	if !strings.HasSuffix(m.Value(), " join users") || m.comp != nil {
		t.Fatalf("enter = %q", m.Value())
	}
	// with the popup dismissed, enter inserts a newline
	m = key(m, tea.KeyEnter, 0)
	if !strings.HasSuffix(m.Value(), " join users\n") {
		t.Fatalf("newline = %q", m.Value())
	}
}

func TestViewRenders(t *testing.T) {
	m := typeText(newEd(), "select 'x' -- hi\nfrom t where a = 1")
	v := m.View()
	if strings.Count(v, "\n") != 9 {
		t.Fatalf("expected 10 lines, got %d", strings.Count(v, "\n")+1)
	}
	m.SetSize(3, 1)
	_ = m.View()
}

// The popup must never cover the line being typed, wherever the cursor is.
func TestCompletionNeverCoversCursorLine(t *testing.T) {
	items := make([]Item, 20)
	for i := range items {
		items[i] = Item{Label: "users_" + string(rune('a'+i)), Kind: "table"}
	}
	for _, h := range []int{2, 4, 7, 12} {
		for row := 0; row < h; row++ {
			m := New()
			m.SetSize(60, h)
			m.Focus()
			m.Complete = func(sqlutil.Context) []Item { return items }
			m = typeText(m, strings.Repeat("\n", row)+"select * from us")
			if m.comp == nil {
				t.Fatalf("h=%d row=%d: popup not open", h, row)
			}
			plain := strings.Split(ansiStrip(m.View()), "\n")
			if len(plain) != h {
				t.Fatalf("h=%d row=%d: %d lines", h, row, len(plain))
			}
			cur := m.cur.row - m.top
			if !strings.Contains(plain[cur], "select * from us") {
				t.Fatalf("h=%d row=%d: cursor line covered: %q", h, row, plain[cur])
			}
		}
	}
}

func ansiStrip(s string) string { return ansi.Strip(s) }

func TestCtrlEnterRuns(t *testing.T) {
	m := typeText(newEd(), "select 1;\nselect 2")
	m.Complete = func(sqlutil.Context) []Item { return []Item{{Label: "select_x"}} }
	m.openCompletion(true) // an open popup must not swallow ctrl+enter
	before := m.Value()
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+enter did not run")
	}
	if r := cmd().(RunMsg); r.SQL != "select 2" {
		t.Fatalf("run sql = %q", r.SQL)
	}
	if m.Value() != before || m.comp != nil {
		t.Fatalf("ctrl+enter changed buffer or left popup open: %q", m.Value())
	}
}

func TestWordDelete(t *testing.T) {
	cases := []struct {
		name string
		code rune
		mod  tea.KeyMod
		home bool // move cursor to line start first
		want string
	}{
		{"ctrl+backspace", tea.KeyBackspace, tea.ModCtrl, false, "select foo_bar from "},
		{"ctrl+h (legacy ctrl+backspace)", 'h', tea.ModCtrl, false, "select foo_bar from "},
		{"alt+backspace", tea.KeyBackspace, tea.ModAlt, false, "select foo_bar from "},
		{"ctrl+delete", tea.KeyDelete, tea.ModCtrl, true, " foo_bar from t1"},
		{"alt+delete", tea.KeyDelete, tea.ModAlt, true, " foo_bar from t1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := typeText(newEd(), "select foo_bar from t1")
			m.comp = nil
			if c.home {
				m = key(m, tea.KeyHome, 0)
			}
			m = key(m, c.code, c.mod)
			if m.Value() != c.want {
				t.Fatalf("got %q, want %q", m.Value(), c.want)
			}
			m = key(m, 'z', tea.ModCtrl)
			if m.Value() != "select foo_bar from t1" {
				t.Fatalf("undo: %q", m.Value())
			}
		})
	}
}
