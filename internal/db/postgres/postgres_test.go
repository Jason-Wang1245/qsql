package postgres

import (
	"reflect"
	"strings"
	"testing"

	"qsql/internal/db"
)

func TestParseURL(t *testing.T) {
	c, err := Driver{}.ParseURL("postgresql://bob:p%40ss@db.example.com:6543/shop?sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	want := db.ConnConfig{Driver: "postgres", Host: "db.example.com", Port: 6543, User: "bob", Password: "p@ss", Database: "shop", SSLMode: "require"}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v\nwant %+v", c, want)
	}
	c, err = Driver{}.ParseURL("postgres://u@/d")
	if err != nil || c.Host != "localhost" || c.Port != 5432 || c.SSLMode != "prefer" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	if _, err := (Driver{}).ParseURL("mysql://x"); err == nil {
		t.Fatal("expected scheme error")
	}
}

func TestDSNRoundTrip(t *testing.T) {
	in := db.ConnConfig{Driver: "postgres", Host: "h", Port: 1234, User: "a b", Password: "p:@/?#", Database: "d", SSLMode: "disable"}
	out, err := Driver{}.ParseURL(DSN(in))
	if err != nil {
		t.Fatal(err)
	}
	if out.User != in.User || out.Password != in.Password || out.Host != in.Host || out.Port != in.Port || out.Database != in.Database || out.SSLMode != in.SSLMode {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

func TestStatementSQL(t *testing.T) {
	src := db.TableRef{Schema: "public", Name: `We"ird`}
	pk := []db.Column{{Name: "id", Origin: "id"}, {Name: "Key", Origin: "Key"}}
	upd := db.Change{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{db.Str("1"), db.Str("a")},
		Col: db.Column{Name: "alias", Origin: "Name"}, NewValue: db.Str("O'Brien")}
	sql, args := statementSQL(src, upd)
	if sql != `UPDATE "public"."We""ird" SET "Name" = $1 WHERE "id" = $2 AND "Key" = $3` {
		t.Fatalf("sql = %s", sql)
	}
	if !reflect.DeepEqual(args, []any{"O'Brien", "1", "a"}) {
		t.Fatalf("args = %v", args)
	}
	upd.NewValue = nil
	sql, args = statementSQL(src, upd)
	if !strings.Contains(sql, `SET "Name" = NULL WHERE "id" = $1`) || len(args) != 2 {
		t.Fatalf("null: %s %v", sql, args)
	}
	del := db.Change{Kind: db.ChangeDelete, PKCols: pk[:1], PKVals: []db.Value{db.Str("7")}}
	got := (&Conn{}).Preview(src, []db.Change{del, {Kind: db.ChangeUpdate, PKCols: pk[:1], PKVals: []db.Value{db.Str("7")},
		Col: db.Column{Name: "n"}, NewValue: db.Str("it's")}})
	want := []string{`DELETE FROM "public"."We""ird" WHERE "id" = '7';`, `UPDATE "public"."We""ird" SET "n" = 'it''s' WHERE "id" = '7';`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %q", got)
	}
}

func TestAcceptsEmptyString(t *testing.T) {
	d := Dialect{}
	for typ, want := range map[string]bool{
		"text": true, "character varying(20)": true, "varchar": true, "character(3)": true, "bpchar": true,
		"public.citext": true, "bytea": true, "name": true,
		"uuid": false, "integer": false, "int4": false, "timestamp with time zone": false, "jsonb": false,
		"boolean": false, "numeric(10,2)": false, "text[]": false, "character varying(20)[]": false,
	} {
		if got := d.AcceptsEmptyString(typ); got != want {
			t.Errorf("AcceptsEmptyString(%q) = %v, want %v", typ, got, want)
		}
	}
}
