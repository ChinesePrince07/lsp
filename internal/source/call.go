package sourcectx

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func isCalled(tokens []parser.Token, word protocol.Range) bool {
	tokens, last := identifierEndingAt(tokens, word.End)
	if last < 0 {
		return false
	}
	if next := parser.NextSignificant(tokens, last+1); next < 0 || tokens[next].Kind != parser.TokenOpenParen {
		return false
	}
	first := last
	for first > 0 && (tokens[first-1].Kind == parser.TokenIdentifier || tokens[first-1].Kind == parser.TokenBackslash) {
		first--
	}
	if declaresName(tokens, first) {
		return false
	}
	if prev := parser.PrevSignificant(tokens, first-1); prev >= 0 && tokens[prev].Kind == parser.TokenNew {
		return false
	}
	return !inAttribute(tokens, first)
}

func isDeclared(tokens []parser.Token, word protocol.Range) bool {
	tokens, last := identifierEndingAt(tokens, word.End)
	return last >= 0 && declaresName(tokens, last)
}

func declaresName(tokens []parser.Token, name int) bool {
	prev := parser.PrevSignificant(tokens, name-1)
	if prev >= 0 && tokens[prev].Kind == parser.TokenAmpersand {
		prev = parser.PrevSignificant(tokens, prev-1)
	}
	return prev >= 0 && tokens[prev].Kind == parser.TokenFunction
}

func identifierEndingAt(tokens []parser.Token, end protocol.Position) ([]parser.Token, int) {
	i := sort.Search(len(tokens), func(i int) bool {
		t := tokens[i]
		return t.Line > end.Line || t.Line == end.Line && t.Column+len(t.Value) >= end.Character
	})
	for _, k := range []int{i - 1, i} {
		if k >= 0 && k < len(tokens) && tokens[k].Kind == parser.TokenStringLiteral && spans(tokens[k], end) {
			return identifierEndingAt(parser.InterpolatedTokens(tokens[k]), end)
		}
	}
	if i == len(tokens) {
		return tokens, -1
	}
	t := tokens[i]
	if t.Kind != parser.TokenIdentifier || t.Line != end.Line || t.Column+len(t.Value) != end.Character {
		return tokens, -1
	}
	return tokens, i
}

func spans(tok parser.Token, pos protocol.Position) bool {
	if pos.Line < tok.Line || pos.Line == tok.Line && pos.Character <= tok.Column {
		return false
	}
	lastLine, lastColumn := tok.Line, tok.Column+len(tok.Value)
	if nl := strings.LastIndexByte(tok.Value, '\n'); nl >= 0 {
		lastLine, lastColumn = tok.Line+strings.Count(tok.Value, "\n"), len(tok.Value)-nl-1
	}
	return pos.Line < lastLine || pos.Line == lastLine && pos.Character < lastColumn
}

func inAttribute(tokens []parser.Token, i int) bool {
	depth := 0
	for k := i - 1; k >= 0; k-- {
		switch tokens[k].Kind {
		case parser.TokenCloseBracket, parser.TokenCloseParen:
			depth++
		case parser.TokenOpenParen:
			if depth > 0 {
				depth--
			}
		case parser.TokenOpenBracket:
			if depth > 0 {
				depth--
				continue
			}
			if k > 0 && tokens[k-1].Kind == parser.TokenHash {
				return true
			}
		case parser.TokenSemicolon, parser.TokenOpenBrace, parser.TokenCloseBrace:
			return false
		}
	}
	return false
}

// Call is the call whose arguments a position is in. The name before its
// parenthesis is either Callee, the cursor context there, or for
// `new class(…)` the anonymous class AnonymousClass names.
type Call struct {
	Callee         *CursorContext
	AnonymousClass string
	Argument       int
	Named          string
}

// CallAt finds the call pos is in the arguments of, and which argument that
// is.
func CallAt(uri, source string, pos protocol.Position, grammars phpparser.GrammarRange) (Call, bool) {
	return NewDocument(uri, source, grammars).CallAt(pos)
}

// CallAt is the package's CallAt on an already parsed document.
func (doc *Document) CallAt(pos protocol.Position) (Call, bool) {
	tokens := doc.Tokens()
	found, ok := callTokensAt(tokens, pos)
	if !ok {
		return Call{}, false
	}
	call := Call{Argument: found.argument, Named: namedArgument(tokens, found)}
	tok := tokens[found.callee]
	switch {
	case tok.Kind == parser.TokenIdentifier, tok.Kind == parser.TokenStatic && constructs(tokens, found.callee):
		call.Callee = doc.At(protocol.Position{Line: tok.Line, Character: tok.Column})
		return call, call.Callee != nil
	case tok.Kind == parser.TokenClass && constructs(tokens, found.callee):
		call.AnonymousClass = doc.file.AnonymousClassNameAt(tok.Line, tok.Column)
		return call, call.AnonymousClass != ""
	}
	return Call{}, false
}

func constructs(tokens []parser.Token, i int) bool {
	prev := parser.PrevSignificant(tokens, i-1)
	if prev >= 0 && tokens[prev].Kind == parser.TokenReadonly && tokens[i].Kind == parser.TokenClass {
		prev = parser.PrevSignificant(tokens, prev-1)
	}
	return prev >= 0 && tokens[prev].Kind == parser.TokenNew
}

// namedArgument is the name of the argument the cursor is in when it is
// written `name: …`, "" otherwise.
func namedArgument(tokens []parser.Token, found callTokens) string {
	start, depth := found.open, 0
	for i := found.open + 1; i < found.cursor; i++ {
		switch tokens[i].Kind {
		case parser.TokenOpenParen, parser.TokenOpenBracket, parser.TokenOpenBrace:
			depth++
		case parser.TokenCloseParen, parser.TokenCloseBracket, parser.TokenCloseBrace:
			depth--
		case parser.TokenComma:
			if depth == 0 {
				start = i
			}
		}
	}
	name := parser.NextSignificant(tokens, start+1)
	if name < 0 || name >= found.cursor || tokens[name].Kind != parser.TokenIdentifier {
		return ""
	}
	if colon := parser.NextSignificant(tokens, name+1); colon < 0 || colon >= found.cursor || tokens[colon].Kind != parser.TokenColon {
		return ""
	}
	return tokens[name].Value
}

// CalledVariableAt finds the call pos is in the arguments of when what is
// called is a variable, `$fn(…)`: the variable's name and position, and
// which argument pos is in. A dynamic member call (`$obj->$name(…)`,
// `Foo::$name(…)`) and `new $class(…)` don't count.
func (doc *Document) CalledVariableAt(pos protocol.Position) (name string, at protocol.Position, argument int, ok bool) {
	tokens := doc.Tokens()
	found, ok := callTokensAt(tokens, pos)
	if !ok || tokens[found.callee].Kind != parser.TokenVariable {
		return "", protocol.Position{}, 0, false
	}
	if prev := parser.PrevSignificant(tokens, found.callee-1); prev >= 0 {
		switch tokens[prev].Kind {
		case parser.TokenArrow, parser.TokenDoubleColon, parser.TokenNew:
			return "", protocol.Position{}, 0, false
		}
	}
	tok := tokens[found.callee]
	return tok.Value, protocol.Position{Line: tok.Line, Character: tok.Column}, found.argument, true
}

// callTokens locates a call in a file's tokens: the token right before its
// `(`, the `(` itself, the first token at or after the cursor, and which
// argument the cursor is in.
type callTokens struct {
	callee, open, cursor, argument int
}

func callTokensAt(tokens []parser.Token, pos protocol.Position) (callTokens, bool) {
	cursor := sort.Search(len(tokens), func(i int) bool { return !tokenEndsBeforePos(tokens[i], pos) })
	depth, argument := 0, 0
	for k := cursor - 1; k >= 0; k-- {
		switch tokens[k].Kind {
		case parser.TokenCloseParen, parser.TokenCloseBracket, parser.TokenCloseBrace:
			depth++
		case parser.TokenOpenBracket:
			if depth > 0 {
				depth--
				continue
			}
			argument = 0
		case parser.TokenOpenBrace:
			if depth == 0 {
				return callTokens{}, false
			}
			depth--
		case parser.TokenOpenParen:
			if depth > 0 {
				depth--
				continue
			}
			name := parser.PrevSignificant(tokens, k-1)
			if name < 0 {
				return callTokens{}, false
			}
			return callTokens{callee: name, open: k, cursor: cursor, argument: argument}, true
		case parser.TokenComma:
			if depth == 0 {
				argument++
			}
		case parser.TokenSemicolon:
			if depth == 0 {
				return callTokens{}, false
			}
		}
	}
	return callTokens{}, false
}

func tokenEndsBeforePos(tok parser.Token, pos protocol.Position) bool {
	return tok.Line < pos.Line || tok.Line == pos.Line && tok.Column+len(tok.Value) <= pos.Character
}
