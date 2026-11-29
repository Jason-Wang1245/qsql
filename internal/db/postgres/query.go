package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"qsql/internal/db"
)

// Query runs one statement on the session connection using the simple
// protocol, so every value comes back in PostgreSQL's own text form.
func (c *Conn) Query(ctx context.Context, sql string) (*db.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	uc, err := c.userConn(ctx)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	rows, err := uc.Query(ctx, sql, pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return nil, err
	}
	fds := rows.FieldDescriptions()
	res := &db.Result{HasRows: len(fds) > 0}
	tm := uc.Conn().TypeMap()
	for _, fd := range fds {
		typ := fmt.Sprintf("oid:%d", fd.DataTypeOID)
		if t, ok := tm.TypeForOID(fd.DataTypeOID); ok {
			typ = t.Name
		}
		res.Columns = append(res.Columns, db.Column{Name: fd.Name, Type: typ})
	}
	for rows.Next() {
		if len(res.Rows) >= db.MaxRows {
			res.Truncated = true
			continue // drain remaining rows so the connection stays usable
		}
		raw := rows.RawValues()
		row := make([]db.Value, len(raw))
		for i, b := range raw {
			if b != nil {
				row[i] = db.Str(string(b))
			}
		}
		res.Rows = append(res.Rows, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tag := rows.CommandTag()
	res.Tag = tag.String()
	res.RowsAffected = tag.RowsAffected()
	res.Duration = time.Since(start)

	if res.HasRows {
		c.resolveSource(ctx, fds, res)
	}
	return res, nil
}

// resolveSource decides whether a result is editable: every column must come
// straight from the same table, and that table's primary key must be present.
func (c *Conn) resolveSource(ctx context.Context, fds []pgconn.FieldDescription, res *db.Result) {
	oid := fds[0].TableOID
	for _, fd := range fds {
		if fd.TableOID == 0 || fd.TableAttributeNumber == 0 {
			res.ReadOnlyWhy = "result has computed columns"
			return
		}
		if fd.TableOID != oid {
			res.ReadOnlyWhy = "result spans multiple tables"
			return
		}
	}
	var nsp, rel, kind string
	err := c.pool.QueryRow(ctx,
		`SELECT n.nspname, c.relname, c.relkind::text FROM pg_class c
		 JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.oid = $1`, oid).Scan(&nsp, &rel, &kind)
	if err != nil {
		res.ReadOnlyWhy = "could not resolve source table"
		return
	}
	if kind != "r" && kind != "p" {
		res.ReadOnlyWhy = "source is a " + relKinds[kind]
		return
	}
	rows, err := c.pool.Query(ctx,
		`SELECT a.attnum, a.attname, format_type(a.atttypid, a.atttypmod), a.attnotnull,
		        COALESCE(a.attnum = ANY(i.indkey), false)
		 FROM pg_attribute a
		 LEFT JOIN pg_index i ON i.indrelid = a.attrelid AND i.indisprimary
		 WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped`, oid)
	if err != nil {
		res.ReadOnlyWhy = "could not load table columns"
		return
	}
	type attr struct {
		name, typ   string
		notnull, pk bool
	}
	attrs := map[int16]attr{}
	var pkCount int
	for rows.Next() {
		var num int16
		var a attr
		if err := rows.Scan(&num, &a.name, &a.typ, &a.notnull, &a.pk); err != nil {
			rows.Close()
			res.ReadOnlyWhy = "could not load table columns"
			return
		}
		attrs[num] = a
		if a.pk {
			pkCount++
		}
	}
	rows.Close()
	if pkCount == 0 {
		res.ReadOnlyWhy = fmt.Sprintf("%s.%s has no primary key", nsp, rel)
		return
	}
	seenPK := map[string]bool{}
	var pkIdx []int
	for i, fd := range fds {
		a := attrs[int16(fd.TableAttributeNumber)]
		col := &res.Columns[i]
		col.Origin, col.Type, col.PK, col.Nullable = a.name, a.typ, a.pk, !a.notnull
		if a.pk && !seenPK[a.name] {
			seenPK[a.name] = true
			pkIdx = append(pkIdx, i)
		}
	}
	if len(seenPK) != pkCount {
		res.ReadOnlyWhy = "primary key columns not all selected"
		return
	}
	res.Source = &db.TableRef{Schema: nsp, Name: rel}
	res.PKIdx = pkIdx
}

// statementSQL renders a change as SQL with $n placeholders and its args.
// Args are sent as text via the simple protocol, so PostgreSQL resolves each
// literal against the column type exactly as if it had been typed.
func statementSQL(src db.TableRef, ch db.Change) (string, []any) {
	d := Dialect{}
	var b strings.Builder
	var args []any
	arg := func(v db.Value) string {
		if v == nil {
			return "NULL"
		}
		args = append(args, *v)
		return fmt.Sprintf("$%d", len(args))
	}
	table := d.QuoteIdent(src.Schema) + "." + d.QuoteIdent(src.Name)
	switch ch.Kind {
	case db.ChangeUpdate:
		fmt.Fprintf(&b, "UPDATE %s SET %s = %s", table, d.QuoteIdent(originOf(ch.Col)), arg(ch.NewValue))
	case db.ChangeDelete:
		fmt.Fprintf(&b, "DELETE FROM %s", table)
	}
	b.WriteString(" WHERE ")
	for i, pc := range ch.PKCols {
		if i > 0 {
			b.WriteString(" AND ")
		}
		fmt.Fprintf(&b, "%s = %s", d.QuoteIdent(originOf(pc)), arg(ch.PKVals[i]))
	}
	return b.String(), args
}

func originOf(c db.Column) string {
	if c.Origin != "" {
		return c.Origin
	}
	return c.Name
}

// Preview renders changes as literal SQL for the confirmation dialog.
func (c *Conn) Preview(src db.TableRef, changes []db.Change) []string {
	out := make([]string, 0, len(changes))
	for _, ch := range changes {
		sql, args := statementSQL(src, ch)
		for i := len(args); i >= 1; i-- { // replace high indexes first ($10 before $1)
			sql = strings.ReplaceAll(sql, fmt.Sprintf("$%d", i), QuoteLiteral(args[i-1].(string)))
		}
		out = append(out, sql+";")
	}
	return out
}

// Apply runs all changes in one transaction; each must touch exactly one row.
func (c *Conn) Apply(ctx context.Context, src db.TableRef, changes []db.Change) error {
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, ch := range changes {
		sql, args := statementSQL(src, ch)
		tag, err := tx.Exec(ctx, sql, append([]any{pgx.QueryExecModeSimpleProtocol}, args...)...)
		if err != nil {
			return fmt.Errorf("%w\n  in: %s", err, sql)
		}
		if n := tag.RowsAffected(); n != 1 {
			return fmt.Errorf("expected 1 row affected, got %d; rolled back\n  in: %s", n, sql)
		}
	}
	return tx.Commit(ctx)
}
