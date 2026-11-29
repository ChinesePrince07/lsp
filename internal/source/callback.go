package sourcectx

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// Callback is the receiver of a callable array, [receiver, 'method'] or
// array(receiver, 'method'), whose method name is under the cursor. Class is
// the class named by X::class (as written) or by a string (fully qualified,
// with a leading backslash); otherwise Object is the expression that gives
// the object.
type Callback struct {
	Class  string
	Object string
}

func callbackAt(tokens []parser.Token, lines []string, word protocol.Range) *Callback {
	i := stringLiteralSpanning(tokens, word)
	if i < 0 {
		return nil
	}
	comma := parser.PrevSignificant(tokens, i-1)
	if comma < 0 || tokens[comma].Kind != parser.TokenComma {
		return nil
	}
	closing := parser.NextSignificant(tokens, i+1)
	if closing >= 0 && tokens[closing].Kind == parser.TokenComma {
		closing = parser.NextSignificant(tokens, closing+1)
	}
	open := callableArrayOpen(tokens, closing)
	if open < 0 {
		return nil
	}
	first, last := parser.NextSignificant(tokens, open+1), parser.PrevSignificant(tokens, comma-1)
	if first > last || !singleElement(tokens, first, last) {
		return nil
	}
	return callbackReceiver(tokens, lines, first, last)
}

func stringLiteralSpanning(tokens []parser.Token, word protocol.Range) int {
	i := sort.Search(len(tokens), func(i int) bool {
		t := tokens[i]
		return t.Line > word.Start.Line || t.Line == word.Start.Line && t.Column+len(t.Value) > word.Start.Character
	})
	if i < len(tokens) && quotesExactly(tokens[i], word) {
		return i
	}
	return -1
}

func quotesExactly(t parser.Token, word protocol.Range) bool {
	return t.Kind == parser.TokenStringLiteral && t.Line == word.Start.Line && t.Column+1 == word.Start.Character && t.Column+len(t.Value)-1 == word.End.Character
}

func callableArrayOpen(tokens []parser.Token, closing int) int {
	open := parser.MatchingOpen(tokens, closing)
	if open < 0 {
		return -1
	}
	switch tokens[open].Kind {
	case parser.TokenOpenBracket:
		return open
	case parser.TokenOpenParen:
		if prev := parser.PrevSignificant(tokens, open-1); prev >= 0 && tokens[prev].Kind == parser.TokenIdentifier && strings.EqualFold(tokens[prev].Value, "array") {
			return open
		}
	}
	return -1
}

func singleElement(tokens []parser.Token, first, last int) bool {
	depth := 0
	for k := first; k <= last; k++ {
		switch tokens[k].Kind {
		case parser.TokenOpenParen, parser.TokenOpenBracket, parser.TokenOpenBrace:
			depth++
		case parser.TokenCloseParen, parser.TokenCloseBracket, parser.TokenCloseBrace:
			depth--
		case parser.TokenComma, parser.TokenDoubleArrow:
			if depth == 0 {
				return false
			}
		}
	}
	return true
}

func callbackReceiver(tokens []parser.Token, lines []string, first, last int) *Callback {
	if first == last {
		if class, ok := parser.ConstantString(tokens[first]); ok {
			return &Callback{Class: `\` + strings.TrimPrefix(class, `\`)}
		}
	}
	if colons := parser.PrevSignificant(tokens, last-1); colons > first && tokens[colons].Kind == parser.TokenDoubleColon && strings.EqualFold(tokens[last].Value, "class") {
		if class := sourceOf(tokens, lines, first, parser.PrevSignificant(tokens, colons-1)); class != "" {
			return &Callback{Class: class}
		}
		return nil
	}
	if object := sourceOf(tokens, lines, first, last); object != "" {
		return &Callback{Object: object}
	}
	return nil
}

func sourceOf(tokens []parser.Token, lines []string, first, last int) string {
	start, end := tokens[first], tokens[last]
	if start.Line != end.Line {
		return ""
	}
	return lines[start.Line][start.Column : end.Column+len(end.Value)]
}
