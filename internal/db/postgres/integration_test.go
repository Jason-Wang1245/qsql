package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"qsql/internal/db"
)

// Run with: QSQL_TEST_DSN=postgres://postgres:pw@localhost:5432/postgres?sslmode=disable go test ./internal/db/postgres/
func openTest(t *testing.T) *Conn {
	t.Helper()
	dsn := os.Getenv("QSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("QSQL_TEST_DSN not set")
	}
	cfg, err := Driver{}.ParseURL(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c, err := Driver{}.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	for _, s := range []string{
		`DROP SCHEMA IF EXISTS qsql_test CASCADE`,
		`CREATE SCHEMA qsql_test`,
		`CREATE TABLE qsql_test.users (id serial PRIMARY KEY, name varchar(20) NOT NULL, meta jsonb, created timestamptz DEFAULT now())`,
		`CREATE TABLE qsql_test.logs (msg text)`,
		`CREATE TABLE qsql_test.pairs (a int, b text, v text, PRIMARY KEY (a, b))`,
		`INSERT INTO qsql_test.users (name, meta) VALUES ('ann', '{"x":1}'), ('bob', NULL), ('cy', '[]')`,
		`INSERT INTO qsql_test.logs VALUES ('hello')`,
		`INSERT INTO qsql_test.pairs VALUES (1, 'x', 'one'), (1, 'y', 'two')`,
	} {
		if _, err := c.Query(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() { _, _ = c.Query(context.Background(), `DROP SCHEMA qsql_test CASCADE`) })
	return c.(*Conn)
}

func TestIntegrationSchema(t *testing.T) {
	c := openTest(t)
	schemas, err := c.Schema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found *db.Table
	for _, s := range schemas {
		for i, tb := range s.Tables {
			if s.Name == "qsql_test" && tb.Name == "users" {
				found = &s.Tables[i]
			}
		}
	}
	if found == nil || len(found.Columns) != 4 || !found.Columns[0].PK || found.Columns[1].Type != "character varying(20)" {
		t.Fatalf("users table: %+v", found)
	}
}

func TestIntegrationEditability(t *testing.T) {
	c := openTest(t)
	ctx := context.Background()
	cases := map[string]string{
		`SELECT * FROM qsql_test.users`:                               "",
		`SELECT name, id AS ident FROM qsql_test.users`:               "",
		`SELECT name FROM qsql_test.users`:                            "primary key columns not all selected",
		`SELECT id, upper(name) FROM qsql_test.users`:                 "result has computed columns",
		`SELECT * FROM qsql_test.logs`:                                "qsql_test.logs has no primary key",
		`SELECT u.id, l.msg FROM qsql_test.users u, qsql_test.logs l`: "result spans multiple tables",
		`SELECT * FROM qsql_test.pairs`:                               "",
	}
	for sql, why := range cases {
		res, err := c.Query(ctx, sql)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		if why == "" && res.Source == nil {
			t.Errorf("%s: expected editable, got %q", sql, res.ReadOnlyWhy)
		}
		if why != "" && (res.Source != nil || res.ReadOnlyWhy != why) {
			t.Errorf("%s: expected read-only %q, got source=%v why=%q", sql, why, res.Source, res.ReadOnlyWhy)
		}
	}
	res, _ := c.Query(ctx, `SELECT name, id AS ident FROM qsql_test.users ORDER BY id`)
	if res.Columns[1].Origin != "id" || len(res.PKIdx) != 1 || res.PKIdx[0] != 1 {
		t.Fatalf("alias origin: %+v pk=%v", res.Columns, res.PKIdx)
	}
	if res.Rows[1][0] == nil || *res.Rows[1][0] != "bob" {
		t.Fatalf("row values: %v", res.Rows)
	}
}

func TestIntegrationApply(t *testing.T) {
	c := openTest(t)
	ctx := context.Background()
	res, err := c.Query(ctx, `SELECT * FROM qsql_test.users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	pk := []db.Column{res.Columns[0]}
	src := *res.Source
	changes := []db.Change{
		{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{res.Rows[0][0]}, Col: res.Columns[1], NewValue: db.Str("O'Neil")},
		{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{res.Rows[0][0]}, Col: res.Columns[2], NewValue: nil},
		{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{res.Rows[1][0]}, Col: res.Columns[2], NewValue: db.Str(`{"y": [1,2]}`)},
		{Kind: db.ChangeDelete, PKCols: pk, PKVals: []db.Value{res.Rows[2][0]}},
	}
	if err := c.Apply(ctx, src, changes); err != nil {
		t.Fatal(err)
	}
	res, _ = c.Query(ctx, `SELECT name, meta FROM qsql_test.users ORDER BY id`)
	if len(res.Rows) != 2 || *res.Rows[0][0] != "O'Neil" || res.Rows[0][1] != nil || *res.Rows[1][1] != `{"y": [1, 2]}` {
		t.Fatalf("after apply: %v", dump(res))
	}

	// a failing change rolls back the whole batch
	bad := []db.Change{
		{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{db.Str("1")}, Col: res.Columns[0], NewValue: db.Str("zed")},
		{Kind: db.ChangeUpdate, PKCols: pk, PKVals: []db.Value{db.Str("1")}, Col: db.Column{Name: "name", Origin: "name"}, NewValue: db.Str(strings.Repeat("x", 30))},
	}
	if err := c.Apply(ctx, src, bad); err == nil {
		t.Fatal("expected varchar(20) overflow error")
	}
	res, _ = c.Query(ctx, `SELECT name FROM qsql_test.users WHERE id = 1`)
	if *res.Rows[0][0] != "O'Neil" {
		t.Fatalf("not rolled back: %v", dump(res))
	}
	// missing row is reported
	missing := []db.Change{{Kind: db.ChangeDelete, PKCols: pk, PKVals: []db.Value{db.Str("999")}}}
	if err := c.Apply(ctx, src, missing); err == nil || !strings.Contains(err.Error(), "expected 1 row") {
		t.Fatalf("expected row-count error, got %v", err)
	}
	// composite primary key
	pres, _ := c.Query(ctx, `SELECT * FROM qsql_test.pairs ORDER BY b`)
	pkc := []db.Column{pres.Columns[0], pres.Columns[1]}
	if err := c.Apply(ctx, *pres.Source, []db.Change{{Kind: db.ChangeUpdate, PKCols: pkc, PKVals: []db.Value{pres.Rows[1][0], pres.Rows[1][1]}, Col: pres.Columns[2], NewValue: db.Str("TWO")}}); err != nil {
		t.Fatal(err)
	}
	pres, _ = c.Query(ctx, `SELECT v FROM qsql_test.pairs ORDER BY b`)
	if *pres.Rows[0][0] != "one" || *pres.Rows[1][0] != "TWO" {
		t.Fatalf("composite: %v", dump(pres))
	}
}

func TestIntegrationCancelAndSession(t *testing.T) {
	c := openTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := c.Query(ctx, `SELECT pg_sleep(10)`)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("cancel: err=%v after %s", err, time.Since(start))
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "cancel") {
		t.Logf("cancel error: %v", err)
	}
	// session survives (or is transparently re-established) and keeps state
	bg := context.Background()
	if _, err := c.Query(bg, `SET application_name = 'qsql-test'`); err != nil {
		t.Fatal(err)
	}
	res, err := c.Query(bg, `SHOW application_name`)
	if err != nil || *res.Rows[0][0] != "qsql-test" {
		t.Fatalf("session state: %v %v", err, dump(res))
	}
	// truncation
	res, err = c.Query(bg, `SELECT g FROM generate_series(1, 1500) g`)
	if err != nil || len(res.Rows) != db.MaxRows || !res.Truncated {
		t.Fatalf("truncation: %v rows=%d", err, len(res.Rows))
	}
	// non-row statement
	res, err = c.Query(bg, `UPDATE qsql_test.users SET name = name`)
	if err != nil || res.HasRows || res.Tag != "UPDATE 3" || res.RowsAffected != 3 {
		t.Fatalf("update tag: %v %+v", err, res)
	}
}

func dump(r *db.Result) [][]string {
	if r == nil {
		return nil
	}
	var out [][]string
	for _, row := range r.Rows {
		var s []string
		for _, v := range row {
			if v == nil {
				s = append(s, "<NULL>")
			} else {
				s = append(s, *v)
			}
		}
		out = append(out, s)
	}
	return out
}
