// Package sqlutil holds dialect-light SQL text helpers: statement splitting
// and autocomplete context detection. Offsets are rune indexes.
package sqlutil

import "unicode"

// Stmt is one statement within a larger buffer. Start/End are rune offsets of
// the statement including its terminating ';' (if any).
type Stmt struct {
	Text       string
	Start, End int
}

// Split breaks text into statements on top-level semicolons, ignoring ones in
// quotes, quoted identifiers, comments and dollar-quoted bodies. Blank
// statements are dropped.
func Split(text string) []Stmt {
	r := []rune(text)
	var out []Stmt
	start := 0
	emit := func(end int) {
		if !isBlank(r[start:end]) {
			st := start
			for st < end && unicode.IsSpace(r[st]) {
				st++
			}
			out = append(out, Stmt{Text: trimSQL(string(r[st:end])), Start: st, End: end})
		}
		start = end
	}
	for i := 0; i < len(r); {
		switch {
		case r[i] == ';':
			i++
			emit(i)
		case r[i] == '\'':
			esc := i > 0 && (r[i-1] == 'E' || r[i-1] == 'e') && (i < 2 || !isIdent(r[i-2]))
			i = skipQuoted(r, i, '\'', esc)
		case r[i] == '"':
			i = skipQuoted(r, i, '"', false)
		case r[i] == '-' && i+1 < len(r) && r[i+1] == '-':
			for i < len(r) && r[i] != '\n' {
				i++
			}
		case r[i] == '/' && i+1 < len(r) && r[i+1] == '*':
			i = skipBlockComment(r, i)
		case r[i] == '$':
			if tag, ok := dollarTag(r, i); ok && (i == 0 || !isIdent(r[i-1])) {
				i = skipDollar(r, i, tag)
			} else {
				i++
			}
		default:
			i++
		}
	}
	if start < len(r) {
		emit(len(r))
	}
	return out
}

// StatementAt returns the statement containing rune offset pos. A cursor just
// past a ';' (or in trailing whitespace) belongs to the preceding statement.
func StatementAt(text string, pos int) (Stmt, bool) {
	stmts := Split(text)
	if len(stmts) == 0 {
		return Stmt{}, false
	}
	r := []rune(text)
	for i, s := range stmts {
		if pos >= s.Start && pos <= s.End {
			return s, true
		}
		if pos < s.Start {
			if i > 0 && !containsNewline(r[stmts[i-1].End:pos]) {
				return stmts[i-1], true
			}
			return s, true
		}
	}
	return stmts[len(stmts)-1], true
}

func containsNewline(r []rune) bool {
	for _, c := range r {
		if c == '\n' {
			return true
		}
	}
	return false
}

func skipQuoted(r []rune, i int, q rune, backslash bool) int {
	i++
	for i < len(r) {
		switch {
		case backslash && r[i] == '\\':
			i += 2
		case r[i] == q:
			if i+1 < len(r) && r[i+1] == q {
				i += 2
			} else {
				return i + 1
			}
		default:
			i++
		}
	}
	return i
}

func skipBlockComment(r []rune, i int) int {
	depth := 0
	for i < len(r) {
		if r[i] == '/' && i+1 < len(r) && r[i+1] == '*' {
			depth++
			i += 2
		} else if r[i] == '*' && i+1 < len(r) && r[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		} else {
			i++
		}
	}
	return i
}

// dollarTag reads a $tag$ opener at i, returning the full tag including '$'s.
func dollarTag(r []rune, i int) (string, bool) {
	j := i + 1
	for j < len(r) && (r[j] == '_' || unicode.IsLetter(r[j]) || (j > i+1 && unicode.IsDigit(r[j]))) {
		j++
	}
	if j < len(r) && r[j] == '$' {
		return string(r[i : j+1]), true
	}
	return "", false
}

func skipDollar(r []rune, i int, tag string) int {
	t := []rune(tag)
	i += len(t)
	for i+len(t) <= len(r) {
		if string(r[i:i+len(t)]) == tag {
			return i + len(t)
		}
		i++
	}
	return len(r)
}

// isBlank reports whether r has only whitespace, ';' and comments.
func isBlank(r []rune) bool {
	for i := 0; i < len(r); {
		switch {
		case unicode.IsSpace(r[i]) || r[i] == ';':
			i++
		case r[i] == '-' && i+1 < len(r) && r[i+1] == '-':
			for i < len(r) && r[i] != '\n' {
				i++
			}
		case r[i] == '/' && i+1 < len(r) && r[i+1] == '*':
			i = skipBlockComment(r, i)
		default:
			return false
		}
	}
	return true
}

// trimSQL trims surrounding whitespace and a trailing ';'.
func trimSQL(s string) string {
	r := []rune(s)
	for len(r) > 0 && (unicode.IsSpace(r[len(r)-1]) || r[len(r)-1] == ';') {
		r = r[:len(r)-1]
	}
	for len(r) > 0 && unicode.IsSpace(r[0]) {
		r = r[1:]
	}
	return string(r)
}

func isIdent(c rune) bool {
	return c == '_' || c == '$' || unicode.IsLetter(c) || unicode.IsDigit(c)
}
