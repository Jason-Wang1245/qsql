package sqlutil

import (
	"reflect"
	"testing"
)

func texts(ss []Stmt) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Text)
	}
	return out
}

func TestSplit(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"select 1; select 2", []string{"select 1", "select 2"}},
		{"select ';'; select 2;", []string{"select ';'", "select 2"}},
		{`select "a;b" from t;`, []string{`select "a;b" from t`}},
		{"select 1 -- ; comment\n; select 2", []string{"select 1 -- ; comment", "select 2"}},
		{"select /* ; /* nested ; */ */ 1;", []string{"select /* ; /* nested ; */ */ 1"}},
		{"create function f() returns int as $$ select 1; $$ language sql; select 2",
			[]string{"create function f() returns int as $$ select 1; $$ language sql", "select 2"}},
		{"select $tag$ ; $tag$;", []string{"select $tag$ ; $tag$"}},
		{`select E'it\'s;'; select 2`, []string{`select E'it\'s;'`, "select 2"}},
		{"select 'it''s;'", []string{"select 'it''s;'"}},
		{"  ;; -- only comment\n", nil},
	}
	for _, c := range cases {
		if got := texts(Split(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Split(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestStatementAt(t *testing.T) {
	text := "select 1;\nselect 2;\n\nselect 3"
	for pos, want := range map[int]string{0: "select 1", 9: "select 1", 10: "select 2", 19: "select 2", 21: "select 3", 29: "select 3"} {
		s, ok := StatementAt(text, pos)
		if !ok || s.Text != want {
			t.Errorf("StatementAt(%d) = %q, want %q", pos, s.Text, want)
		}
	}
}

func TestComplete(t *testing.T) {
	cases := []struct {
		stmt      string
		kind      CompleteKind
		prefix    string
		qualifier string
	}{
		{"select * from us", CompleteTables, "us", ""},
		{"select * from users u join or", CompleteTables, "or", ""},
		{"select * from a x, b", CompleteTables, "b", ""},
		{"select u.na", CompleteMembers, "na", "u"},
		{`select "My Tbl".`, CompleteMembers, "", "My Tbl"},
		{"select * from users where na", CompleteAny, "na", ""},
		{"sel", CompleteAny, "sel", ""},
		{"update ac", CompleteTables, "ac", ""},
	}
	for _, c := range cases {
		got := Complete(c.stmt, len([]rune(c.stmt)))
		if got.Kind != c.kind || got.Prefix != c.prefix || got.Qualifier != c.qualifier {
			t.Errorf("Complete(%q) = kind %d prefix %q qual %q; want %d %q %q",
				c.stmt, got.Kind, got.Prefix, got.Qualifier, c.kind, c.prefix, c.qualifier)
		}
	}
}

func TestRefs(t *testing.T) {
	got := Refs(`select * from public.users u join "Orders" as o on o.uid = u.id, items where x`)
	want := []Ref{{"public", "users", "u"}, {"", "Orders", "o"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Refs = %+v, want %+v", got, want)
	}
	got = Refs("select * from a, b bb where 1=1")
	want = []Ref{{"", "a", ""}, {"", "b", "bb"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Refs = %+v, want %+v", got, want)
	}
}

func TestRank(t *testing.T) {
	got := Rank("us", []string{"orders", "users", "user_roles", "audit_us", "US"})
	want := []string{"users", "user_roles", "audit_us"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Rank = %q, want %q", got, want)
	}
}
