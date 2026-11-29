package postgres

import (
	"context"

	"qsql/internal/db"
)

const schemaSQL = `
SELECT n.nspname, c.relname, c.relkind::text, a.attname,
       format_type(a.atttypid, a.atttypmod), NOT a.attnotnull,
       EXISTS (SELECT 1 FROM pg_index i
               WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY(i.indkey))
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
WHERE c.relkind IN ('r','p','v','m','f')
  AND n.nspname NOT IN ('pg_catalog','information_schema')
  AND n.nspname NOT LIKE 'pg\_toast%' AND n.nspname NOT LIKE 'pg\_temp%'
ORDER BY n.nspname = 'public' DESC, n.nspname, c.relname, a.attnum`

var relKinds = map[string]string{"r": "table", "p": "table", "v": "view", "m": "matview", "f": "foreign"}

func (c *Conn) Schema(ctx context.Context) ([]db.Schema, error) {
	rows, err := c.pool.Query(ctx, schemaSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []db.Schema
	for rows.Next() {
		var nsp, rel, kind, col, typ string
		var nullable, pk bool
		if err := rows.Scan(&nsp, &rel, &kind, &col, &typ, &nullable, &pk); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != nsp {
			out = append(out, db.Schema{Name: nsp})
		}
		s := &out[len(out)-1]
		if len(s.Tables) == 0 || s.Tables[len(s.Tables)-1].Name != rel {
			s.Tables = append(s.Tables, db.Table{Schema: nsp, Name: rel, Kind: relKinds[kind]})
		}
		t := &s.Tables[len(s.Tables)-1]
		t.Columns = append(t.Columns, db.Column{Name: col, Type: typ, PK: pk, Nullable: nullable})
	}
	return out, rows.Err()
}
