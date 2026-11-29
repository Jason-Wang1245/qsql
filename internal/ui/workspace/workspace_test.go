package workspace

import (
	"context"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/db"
	"qsql/internal/db/postgres"
	"qsql/internal/sqlutil"
	"qsql/internal/ui/sidebar"
)

type fakeConn struct{ queries []string }

func (f *fakeConn) Schema(context.Context) ([]db.Schema, error) {
	return []db.Schema{{Name: "public", Tables: []db.Table{
		{Schema: "public", Name: "users", Kind: "table", Columns: []db.Column{{Name: "id", Type: "integer", PK: true}, {Name: "email", Type: "text"}}},
		{Schema: "public", Name: "Orders", Kind: "table", Columns: []db.Column{{Name: "id", Type: "integer", PK: true}, {Name: "user_id", Type: "integer"}}},
	}}, {Name: "audit", Tables: []db.Table{{Schema: "audit", Name: "log", Kind: "table"}}}}, nil
}
func (f *fakeConn) Query(_ context.Context, sql string) (*db.Result, error) {
	f.queries = append(f.queries, sql)
	return &db.Result{HasRows: true, Tag: "SELECT 1", Columns: []db.Column{{Name: "id", PK: true}, {Name: "email"}},
		Rows: [][]db.Value{{db.Str("1"), db.Str("a@example.com")}}, Source: &db.TableRef{Schema: "public", Name: "users"}, PKIdx: []int{0}}, nil
}
func (f *fakeConn) Preview(src db.TableRef, ch []db.Change) []string      { return nil }
func (f *fakeConn) Apply(context.Context, db.TableRef, []db.Change) error { return nil }
func (f *fakeConn) Dialect() db.Dialect                                   { return postgres.Dialect{} }
func (f *fakeConn) Close()                                                {}

// drain runs a command and feeds resulting messages back (batches flattened).
func drain(m Model, cmd tea.Cmd) Model {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
			continue
		case tickMsg:
			continue
		}
		var next tea.Cmd
		m, next = m.Update(msg)
		queue = append(queue, next)
	}
	return m
}

func setup(t *testing.T) (Model, *fakeConn) {
	fc := &fakeConn{}
	m := New(fc, db.ConnConfig{Name: "local", User: "u", Host: "localhost", Port: 5432, Database: "app"})
	m.SetSize(120, 36)
	m = drain(m, m.Init())
	return m, fc
}

func TestSelectTableRuns(t *testing.T) {
	m, fc := setup(t)
	m = drain(m, func() tea.Msg { return sidebar.SelectTableMsg{Schema: "public", Table: "Orders"} })
	if len(fc.queries) != 1 || fc.queries[0] != `SELECT * FROM "Orders" LIMIT 100` {
		t.Fatalf("queries = %q", fc.queries)
	}
	m = drain(m, func() tea.Msg { return sidebar.SelectTableMsg{Schema: "audit", Table: "log"} })
	if fc.queries[1] != `SELECT * FROM audit.log LIMIT 100` {
		t.Fatalf("queries = %q", fc.queries)
	}
	if !strings.Contains(m.editor.Value(), `"Orders"`) {
		t.Fatalf("editor = %q", m.editor.Value())
	}
}

func TestCompleter(t *testing.T) {
	m, _ := setup(t)
	labels := func(items []string) string { return strings.Join(items, ",") }
	get := func(stmt string) string {
		var out []string
		for _, it := range m.cat.complete(sqlutil.Complete(stmt, len(stmt))) {
			out = append(out, it.Label+"="+it.Insert)
		}
		return labels(out)
	}
	if got := get("select * from users u where u."); got != "id=id,email=email" {
		t.Fatalf("alias columns: %s", got)
	}
	if got := get("select * from audit."); got != "log=log" {
		t.Fatalf("schema tables: %s", got)
	}
	if got := get("select * from "); !strings.Contains(got, `Orders="Orders"`) || !strings.Contains(got, "audit.log=audit.log") {
		t.Fatalf("tables: %s", got)
	}
}

func TestRenderSnapshot(t *testing.T) {
	m, _ := setup(t)
	m = drain(m, func() tea.Msg { return sidebar.SelectTableMsg{Schema: "public", Table: "users"} })
	for _, sz := range [][2]int{{120, 36}, {50, 12}, {20, 6}} {
		m.SetSize(sz[0], sz[1])
		v := m.View()
		lines := strings.Split(v, "\n")
		if len(lines) != sz[1] {
			t.Errorf("%v: %d lines", sz, len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > sz[0] {
				t.Errorf("%v: line %d width %d", sz, i, w)
			}
		}
		if p := os.Getenv("QSQL_SNAPSHOT"); p != "" && sz[0] == 120 {
			_ = os.WriteFile(p, []byte(ansi.Strip(v)), 0o644)
		}
	}
}

func TestSidebarHiddenByDefault(t *testing.T) {
	m, _ := setup(t)
	if m.showSidebar || m.sidebarWidth() != 0 || strings.Contains(m.View(), "Tables") {
		t.Fatal("sidebar should start hidden")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !m.showSidebar || !strings.Contains(m.View(), "Tables") {
		t.Fatal("ctrl+b should show the sidebar")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	m, _ = m.Update(tea.KeyPressMsg{Code: '1', Mod: tea.ModAlt})
	if !m.showSidebar || m.focus != focusSidebar {
		t.Fatal("alt+1 should reveal and focus the sidebar")
	}
}
