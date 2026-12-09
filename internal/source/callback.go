package sourcectx

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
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

// callbackAt is the callable array whose method name is the string that
// holds exactly the word from start to end, read from the document's code
// tokens.
func (d *Document) callbackAt(tokens []lexer.Token, start, end uint32) *Callback {
	i := sort.Search(len(tokens), func(i int) bool { return tokens[i].End > start })
	if i == len(tokens) || tokens[i].Kind != token.ConstantString || tokens[i].Start+1 != start || tokens[i].End-1 != end {
		return nil
	}
	comma := i - 1
	if comma < 0 || tokens[comma].Kind != token.Comma {
		return nil
	}
	closing := i + 1
	if closing < len(tokens) && tokens[closing].Kind == token.Comma {
		closing++
	}
	open := callableArrayOpen(tokens, closing)
	if open < 0 {
		return nil
	}
	first, last := open+1, comma-1
	if first > last || !singleElement(tokens, first, last) {
		return nil
	}
	return d.callbackReceiver(tokens, first, last)
}

// callableArrayOpen is the index of the `[` or `array(` that the bracket at
// closing closes, or -1.
func callableArrayOpen(tokens []lexer.Token, closing int) int {
	if closing >= len(tokens) {
		return -1
	}
	var open token.Kind
	switch tokens[closing].Kind {
	case token.RightBracket:
		open = token.LeftBracket
	case token.RightParen:
		open = token.LeftParen
	default:
		return -1
	}
	depth := 0
	for k := closing; k >= 0; k-- {
		switch kind := tokens[k].Kind; {
		case kind == tokens[closing].Kind:
			depth++
		case kind == open || open == token.LeftBracket && kind == token.Attribute:
			depth--
			if depth > 0 {
				continue
			}
			if kind == token.LeftBracket || kind == token.LeftParen && k > 0 && tokens[k-1].Kind == token.Array {
				return k
			}
			return -1
		}
	}
	return -1
}

func singleElement(tokens []lexer.Token, first, last int) bool {
	depth := 0
	for k := first; k <= last; k++ {
		switch kind := tokens[k].Kind; {
		case opensBracket(kind):
			depth++
		case closesBracket(kind):
			depth--
		case kind == token.Comma || kind == token.DoubleArrow:
			if depth == 0 {
				return false
			}
		}
	}
	return true
}

func (d *Document) callbackReceiver(tokens []lexer.Token, first, last int) *Callback {
	if first == last && tokens[first].Kind == token.ConstantString {
		if class, ok := lexer.Unquote(tokens[first].Text(d.source)); ok {
			return &Callback{Class: `\` + strings.TrimPrefix(class, `\`)}
		}
	}
	if colons := last - 1; colons > first && tokens[colons].Kind == token.DoubleColon && strings.EqualFold(tokens[last].Text(d.source), "class") {
		if class := d.sourceOf(tokens, first, colons-1); class != "" {
			return &Callback{Class: class}
		}
		return nil
	}
	if object := d.sourceOf(tokens, first, last); object != "" {
		return &Callback{Object: object}
	}
	return nil
}

// sourceOf is the source from tokens[first] through tokens[last] when both
// start on one line, "" otherwise.
func (d *Document) sourceOf(tokens []lexer.Token, first, last int) string {
	start, end := tokens[first], tokens[last]
	if d.Position(start.Start).Line != d.Position(end.Start).Line {
		return ""
	}
	return d.source[start.Start:end.End]
}
