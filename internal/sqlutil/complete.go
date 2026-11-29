package sqlutil

import (
	"sort"
	"strings"
	"unicode"
)

// CompleteKind says what kind of names fit at the cursor.
type CompleteKind int

const (
	CompleteAny     CompleteKind = iota // keywords, tables, columns
	CompleteTables                      // after FROM / JOIN / UPDATE / INTO
	CompleteMembers                     // after "qualifier." – columns of a table, or tables of a schema
)

// Context describes the completion situation at a cursor.
type Context struct {
	Kind      CompleteKind
	Prefix    string // the partial word being typed (unquoted)
	Qualifier string // for CompleteMembers: the identifier before the dot
	Refs      []Ref  // tables referenced by the statement
}

// Ref is a table reference found in a statement, e.g. "FROM public.users u".
type Ref struct {
	Schema, Table, Alias string
}

var tableKeywords = map[string]bool{"FROM": true, "JOIN": true, "UPDATE": true, "INTO": true, "TABLE": true}

// Complete analyzes stmt (a single statement) with the cursor at rune offset pos.
func Complete(stmt string, pos int) Context {
	r := []rune(stmt)
	if pos > len(r) {
		pos = len(r)
	}
	start := pos
	for start > 0 && isIdent(r[start-1]) {
		start--
	}
	ctx := Context{Prefix: string(r[start:pos]), Refs: Refs(stmt)}
	if start > 0 && r[start-1] == '.' {
		ctx.Kind = CompleteMembers
		ctx.Qualifier = identBefore(r, start-1)
		return ctx
	}
	toks := tokenize(string(r[:start]))
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		if t.kw && tableKeywords[t.upper] {
			ctx.Kind = CompleteTables
			break
		}
		// keep walking back over a FROM list: "FROM a x, b y, "
		if t.text == "," || (!t.kw && t.word) || t.upper == "AS" {
			continue
		}
		break
	}
	return ctx
}

// identBefore reads the (possibly quoted) identifier ending just before rune index end.
func identBefore(r []rune, end int) string {
	if end > 0 && r[end-1] == '"' {
		i := end - 2
		for i >= 0 && r[i] != '"' {
			i--
		}
		if i >= 0 {
			return string(r[i+1 : end-1])
		}
		return ""
	}
	i := end
	for i > 0 && isIdent(r[i-1]) {
		i--
	}
	return string(r[i:end])
}

// Refs extracts table references following FROM/JOIN/UPDATE/INTO.
func Refs(stmt string) []Ref {
	toks := tokenize(stmt)
	var out []Ref
	for i := 0; i < len(toks); i++ {
		if !(toks[i].kw && tableKeywords[toks[i].upper]) {
			continue
		}
		inFrom := toks[i].upper == "FROM"
		j := i + 1
		for {
			if j >= len(toks) || !toks[j].word || toks[j].kw {
				break
			}
			ref := Ref{Table: toks[j].ident}
			j++
			if j+1 < len(toks) && toks[j].text == "." && toks[j+1].word {
				ref.Schema, ref.Table = ref.Table, toks[j+1].ident
				j += 2
			}
			if j < len(toks) && toks[j].upper == "AS" {
				j++
			}
			if j < len(toks) && toks[j].word && !toks[j].kw {
				ref.Alias = toks[j].ident
				j++
			}
			out = append(out, ref)
			if inFrom && j < len(toks) && toks[j].text == "," {
				j++
				continue
			}
			break
		}
	}
	return out
}

type token struct {
	text, upper, ident string
	word, kw           bool
}

// reserved words that end a table reference (are never aliases)
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`SELECT FROM WHERE AND OR NOT IN IS NULL ON JOIN INNER LEFT RIGHT FULL OUTER CROSS
		NATURAL USING GROUP BY ORDER HAVING LIMIT OFFSET UNION INTERSECT EXCEPT INSERT INTO VALUES UPDATE SET
		DELETE RETURNING WITH AS TABLE WINDOW FETCH FOR LATERAL ONLY DEFAULT`) {
		reserved[w] = true
	}
}

// tokenize is a forgiving lexer: words (bare or "quoted"), and single
// punctuation characters. String literals and comments are skipped.
func tokenize(s string) []token {
	r := []rune(s)
	var out []token
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '-' && i+1 < len(r) && r[i+1] == '-':
			for i < len(r) && r[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(r) && r[i+1] == '*':
			i = skipBlockComment(r, i)
		case c == '\'':
			i = skipQuoted(r, i, '\'', false)
			out = append(out, token{text: "'"})
		case c == '"':
			j := skipQuoted(r, i, '"', false)
			inner := strings.ReplaceAll(string(r[i+1:max(i+1, j-1)]), `""`, `"`)
			out = append(out, token{text: string(r[i:j]), ident: inner, word: true})
			i = j
		case isIdent(c):
			j := i
			for j < len(r) && isIdent(r[j]) {
				j++
			}
			w := string(r[i:j])
			up := strings.ToUpper(w)
			out = append(out, token{text: w, upper: up, ident: strings.ToLower(w), word: true, kw: reserved[up]})
			i = j
		default:
			out = append(out, token{text: string(c)})
			i++
		}
	}
	return out
}

// Rank filters candidates by prefix: case-insensitive prefix matches first
// (shorter first), then subsequence ("fuzzy") matches. Empty prefix keeps all.
func Rank(prefix string, cands []string) []string {
	p := strings.ToLower(prefix)
	type scored struct {
		s     string
		score int
	}
	var hits []scored
	seen := map[string]bool{}
	for _, c := range cands {
		if seen[c] {
			continue
		}
		seen[c] = true
		lc := strings.ToLower(c)
		switch {
		case p == "":
			hits = append(hits, scored{c, 0})
		case lc == p:
			continue // already fully typed
		case strings.HasPrefix(lc, p):
			hits = append(hits, scored{c, 1})
		case subsequence(p, lc):
			hits = append(hits, scored{c, 2})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return len(hits[i].s) < len(hits[j].s)
	})
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.s
	}
	return out
}

func subsequence(p, s string) bool {
	pr := []rune(p)
	k := 0
	for _, c := range s {
		if k < len(pr) && c == pr[k] {
			k++
		}
	}
	return k == len(pr)
}
