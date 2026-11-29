package postgres

import "strings"

// Dialect is the PostgreSQL SQL dialect.
type Dialect struct{}

// QuoteIdent double-quotes an identifier, escaping embedded quotes.
func (Dialect) QuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// QuoteLiteral single-quotes a string literal (standard_conforming_strings).
func QuoteLiteral(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
}

func (Dialect) LexerName() string     { return "postgresql" }
func (Dialect) DefaultSchema() string { return "public" }

// textTypes are base types for which ” is a valid literal.
var textTypes = map[string]bool{
	"text": true, "character varying": true, "varchar": true, "character": true, "char": true,
	"bpchar": true, "\"char\"": true, "name": true, "citext": true, "bytea": true,
}

// AcceptsEmptyString takes a type name as format_type or the pgx type map
// spells it, e.g. "character varying(20)", "public.citext" or "uuid".
func (Dialect) AcceptsEmptyString(typ string) bool {
	t := strings.ToLower(strings.TrimSpace(typ))
	if strings.HasSuffix(t, "[]") {
		return false // arrays need '{}'
	}
	if i := strings.IndexByte(t, '('); i >= 0 {
		t = strings.TrimSpace(t[:i]) // drop length modifiers
	}
	if i := strings.LastIndexByte(t, '.'); i >= 0 {
		t = t[i+1:] // drop schema qualifier
	}
	return textTypes[t]
}

func (Dialect) Keywords() []string { return keywords }

var keywords = strings.Fields(`
SELECT FROM WHERE AND OR NOT IN IS NULL LIKE ILIKE BETWEEN EXISTS AS ON JOIN INNER LEFT RIGHT FULL OUTER CROSS
NATURAL USING GROUP BY ORDER HAVING LIMIT OFFSET DISTINCT ALL ANY UNION INTERSECT EXCEPT CASE WHEN THEN ELSE END
INSERT INTO VALUES UPDATE SET DELETE RETURNING TRUNCATE WITH RECURSIVE CREATE ALTER DROP TABLE VIEW INDEX
SEQUENCE SCHEMA DATABASE FUNCTION TRIGGER PRIMARY KEY FOREIGN REFERENCES UNIQUE CHECK DEFAULT CONSTRAINT
ADD COLUMN RENAME TO CASCADE RESTRICT IF BEGIN COMMIT ROLLBACK SAVEPOINT TRANSACTION EXPLAIN ANALYZE VERBOSE
GRANT REVOKE ASC DESC NULLS FIRST LAST TRUE FALSE CAST COALESCE NULLIF COUNT SUM AVG MIN MAX NOW
LATERAL FILTER OVER PARTITION WINDOW ROWS RANGE CONFLICT DO NOTHING MATERIALIZED REFRESH VACUUM SHOW
INTEGER BIGINT SMALLINT SERIAL BIGSERIAL TEXT VARCHAR BOOLEAN NUMERIC TIMESTAMP TIMESTAMPTZ DATE UUID JSON JSONB
`)
