package editor

import (
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"charm.land/lipgloss/v2"
)

type tokClass uint8

const (
	clsNone tokClass = iota
	clsKeyword
	clsString
	clsNumber
	clsComment
	clsOperator
	clsBuiltin
	clsIdent
)

var classStyles = map[tokClass]lipgloss.Style{
	clsNone:     lipgloss.NewStyle(),
	clsKeyword:  lipgloss.NewStyle().Foreground(lipgloss.Color("#BB9AF7")).Bold(true),
	clsString:   lipgloss.NewStyle().Foreground(lipgloss.Color("#9ECE6A")),
	clsNumber:   lipgloss.NewStyle().Foreground(lipgloss.Color("#FF9E64")),
	clsComment:  lipgloss.NewStyle().Foreground(lipgloss.Color("#5C6370")).Italic(true),
	clsOperator: lipgloss.NewStyle().Foreground(lipgloss.Color("#89DDFF")),
	clsBuiltin:  lipgloss.NewStyle().Foreground(lipgloss.Color("#7DCFFF")),
	clsIdent:    lipgloss.NewStyle().Foreground(lipgloss.Color("#E0AF68")),
}

// LexerName can be overridden per dialect before the first render.
var LexerName = "postgresql"

var lexer chroma.Lexer

func classify(t chroma.TokenType) tokClass {
	switch {
	case t.InCategory(chroma.Comment):
		return clsComment
	case t == chroma.LiteralStringName: // "quoted identifier" in the postgres lexer
		return clsIdent
	case t.InSubCategory(chroma.LiteralString):
		return clsString
	case t.InSubCategory(chroma.LiteralNumber):
		return clsNumber
	case t.InCategory(chroma.Keyword):
		return clsKeyword
	case t == chroma.NameBuiltin || t == chroma.NameFunction:
		return clsBuiltin
	case t.InCategory(chroma.Operator):
		return clsOperator
	}
	return clsNone
}

// highlight returns a token class per rune, per line.
func highlight(text string, nLines int) [][]tokClass {
	out := make([][]tokClass, 1, nLines)
	if lexer == nil {
		lexer = lexers.Get(LexerName)
		if lexer == nil {
			lexer = lexers.Fallback
		}
		lexer = chroma.Coalesce(lexer)
	}
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return out
	}
	for tok := it(); tok != chroma.EOF; tok = it() {
		cls := classify(tok.Type)
		for _, r := range tok.Value {
			if r == '\n' {
				out = append(out, nil)
				continue
			}
			out[len(out)-1] = append(out[len(out)-1], cls)
		}
	}
	return out
}
