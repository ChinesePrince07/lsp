package laravel

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

var joinMethods = map[string]bool{
	"join": true, "joinwhere": true, "joinsub": true, "joinlateral": true,
	"leftjoin": true, "leftjoinwhere": true, "leftjoinsub": true, "leftjoinlateral": true,
	"rightjoin": true, "rightjoinwhere": true, "rightjoinsub": true,
	"crossjoin": true, "crossjoinsub": true,
	"straightjoin": true, "straightjoinwhere": true, "straightjoinsub": true,
}

// JoinTokens are a file's tokens as BuilderMayBeJoined reads them.
type JoinTokens struct {
	toks []phpToken
}

// NewJoinTokens reads the tokens lexer.Lex made of src, so a file lexed
// once for other readers isn't lexed again: the code alone, a string as one
// token and `?>` as the `;` it stands for, each with its position.
func NewJoinTokens(src string, lexed []lexer.Token) JoinTokens {
	all := lexer.WholeLiterals(lexer.Significant(lexed))
	lines := ast.NewLines(src)
	toks := make([]phpToken, 0, len(all))
	for _, t := range all {
		kind := t.Kind
		switch kind {
		case token.InlineHTML:
			continue
		case token.CloseTag:
			kind = token.Semicolon
		}
		line, col := lines.Position(t.Start)
		toks = append(toks, phpToken{Kind: kind, Value: t.Text(src), Line: line, Column: col, Offset: int(t.Start)})
	}
	return JoinTokens{toks}
}

// BuilderMayBeJoined reports whether the query builder a call is made on, at
// the member operator (`->`, `?->` or `::`) at line and col, may have joined
// other tables: a join in its own chain or, through doc's scopes, on the
// variable it is called on before the call. A receiver it can't follow may
// be joined.
func BuilderMayBeJoined(code JoinTokens, doc *scope.Document, line, col int) bool {
	tokens := code.toks
	op := tokenAt(tokens, textpos.Position{Line: line, Character: col})
	if op < 0 || !isMemberOperator(tokens[op].Kind) {
		return false
	}
	head := chainHead(tokens, op)
	if chainJoins(tokens, head) || !callChainFrom(tokens, head, op) {
		return true
	}
	if tokens[head].Kind != token.Variable || doc == nil {
		return false
	}
	at := tokenPosition(tokens[head])
	binding := doc.BindingAt(at)
	if binding == nil {
		return false
	}
	return valueJoined(tokens, doc, valueSpan{binding, lastValueWritten(binding, at), at})
}

type valueSpan struct {
	binding  *scope.Binding
	from, to textpos.Position
}

func valueJoined(tokens []phpToken, doc *scope.Document, start valueSpan) bool {
	pending := []valueSpan{start}
	seen := map[valueSpan]bool{}
	for len(pending) > 0 {
		span := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[span] {
			continue
		}
		seen[span] = true
		for _, occurrence := range doc.Occurrences(span.binding) {
			pos := occurrence.Range.Start
			if before(pos, span.from) || !before(pos, span.to) || span != start && overwritten(span.binding, span.from, pos) {
				continue
			}
			i := tokenAt(tokens, pos)
			if i >= 0 && (chainJoins(tokens, i) || assignedJoined(tokens, i)) {
				return true
			}
			if alias, ok := aliasSpan(tokens, doc, i, start.to); ok {
				pending = append(pending, alias)
			}
		}
	}
	return false
}

func aliasSpan(tokens []phpToken, doc *scope.Document, variable int, until textpos.Position) (valueSpan, bool) {
	if variable < 0 {
		return valueSpan{}, false
	}
	if lhs, rhs, ok := variableAssignment(tokens, variable+1); ok && lhs == variable {
		read := tokenPosition(tokens[rhs])
		source := doc.BindingAt(read)
		return valueSpan{source, lastValueWritten(source, read), until}, source != nil
	}
	if lhs, rhs, ok := variableAssignment(tokens, assignmentBefore(tokens, variable)); ok && rhs == variable {
		written := tokenPosition(tokens[lhs])
		target := doc.BindingAt(written)
		return valueSpan{target, written, until}, target != nil
	}
	return valueSpan{}, false
}

func assignmentBefore(tokens []phpToken, variable int) int {
	eq := variable - 1
	if isAmpersand(kindAt(tokens, eq)) {
		return eq - 1
	}
	return eq
}

// variableAssignment reads `$lhs = $rhs;` or `$lhs = &$rhs;` around the `=`
// at eq.
func variableAssignment(tokens []phpToken, eq int) (lhs, rhs int, ok bool) {
	if kindAt(tokens, eq) != token.Equals {
		return -1, -1, false
	}
	lhs, rhs = eq-1, eq+1
	if isAmpersand(kindAt(tokens, rhs)) {
		rhs++
	}
	if kindAt(tokens, lhs) != token.Variable || kindAt(tokens, rhs) != token.Variable {
		return -1, -1, false
	}
	return lhs, rhs, kindAt(tokens, rhs+1) == token.Semicolon
}

// kindAt returns the kind of tokens[i], token.Invalid past either end.
func kindAt(tokens []phpToken, i int) token.Kind {
	if i < 0 || i >= len(tokens) {
		return token.Invalid
	}
	return tokens[i].Kind
}

func isAmpersand(kind token.Kind) bool {
	switch kind {
	case token.Ampersand, token.AmpersandFollowedByVarOrVararg, token.AmpersandNotFollowedByVarOrVararg:
		return true
	}
	return false
}

func overwritten(binding *scope.Binding, from, pos textpos.Position) bool {
	for i := range binding.Rebinds {
		rebind := &binding.Rebinds[i]
		if before(from, rebind.At) && before(rebind.At, pos) && rebind.HoldsAt(pos) && !binding.ReadsItself(i) {
			return true
		}
	}
	return false
}

func tokenPosition(t phpToken) textpos.Position {
	return textpos.Position{Line: t.Line, Character: t.Column}
}

func callChainFrom(tokens []phpToken, head, end int) bool {
	i, ok := chainStart(tokens, head, end)
	for ok && i >= 0 && i < end {
		i, ok = callLink(tokens, i)
	}
	return ok && i == end
}

func chainStart(tokens []phpToken, head, end int) (int, bool) {
	switch tokens[head].Kind {
	case token.Variable:
		return head + 1, true
	case token.DoubleColon:
		return head, kindAt(tokens, head-1) == token.Static
	case token.Identifier, token.NameQualified, token.NameFullyQualified, token.NameRelative:
		i := head + 1
		return i, i == end || kindAt(tokens, i) == token.DoubleColon
	}
	return head, false
}

func callLink(tokens []phpToken, op int) (int, bool) {
	if op >= len(tokens) || !isMemberOperator(tokens[op].Kind) {
		return op, false
	}
	name := op + 1
	if name >= len(tokens) || !tokens[name].Kind.IsSemiReserved() || !opensCall(tokens, name) {
		return op, false
	}
	closing := matchingClose(tokens, name+1)
	return closing + 1, closing >= 0
}

func lastValueWritten(binding *scope.Binding, at textpos.Position) textpos.Position {
	for i := len(binding.Rebinds) - 1; i >= 0; i-- {
		if binding.Rebinds[i].HoldsAt(at) && !binding.ReadsItself(i) {
			return binding.Rebinds[i].At
		}
	}
	return textpos.Position{}
}

func assignedJoined(tokens []phpToken, variable int) bool {
	return kindAt(tokens, variable+1) == token.Equals && chainJoins(tokens, variable+2)
}

func tokenAt(tokens []phpToken, pos textpos.Position) int {
	i := sort.Search(len(tokens), func(i int) bool {
		t := tokens[i]
		return t.Line > pos.Line || t.Line == pos.Line && t.Column >= pos.Character
	})
	if i == len(tokens) || tokens[i].Line != pos.Line || tokens[i].Column != pos.Character {
		return -1
	}
	return i
}

func before(a, b textpos.Position) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character
}

func isMemberOperator(kind token.Kind) bool {
	return isArrow(kind) || kind == token.DoubleColon
}

func chainHead(tokens []phpToken, op int) int {
	head := op
	for {
		start := operandStart(tokens, head-1)
		if start < 0 {
			return head
		}
		if prev := start - 1; prev >= 0 && isMemberOperator(tokens[prev].Kind) {
			head = prev
			continue
		}
		return start
	}
}

func operandStart(tokens []phpToken, end int) int {
	if end < 0 {
		return -1
	}
	switch tokens[end].Kind {
	case token.RightParen, token.RightBracket:
		open := matchingOpen(tokens, end)
		if open < 0 {
			return -1
		}
		if callee := open - 1; callee >= 0 && isCallee(tokens[callee].Kind) {
			return callee
		}
		return open
	case token.Identifier, token.NameQualified, token.NameFullyQualified, token.NameRelative, token.Variable:
		return end
	}
	return -1
}

// matchingOpen returns the index of the `(` or `[` the `)` or `]` at close
// closes, or -1.
func matchingOpen(tokens []phpToken, close int) int {
	closer := tokens[close].Kind
	depth := 0
	for i := close; i >= 0; i-- {
		switch kind := tokens[i].Kind; {
		case kind == closer:
			depth++
		case closers[kind] == closer || kind == token.Attribute && closer == token.RightBracket:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isCallee(kind token.Kind) bool {
	return isName(kind) || kind == token.NameRelative || kind == token.Variable
}

func chainJoins(tokens []phpToken, head int) bool {
	wantOperand, afterOperator := true, false
	for i := head; i >= 0 && i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case isCallee(t.Kind):
			if !wantOperand {
				return false
			}
			if afterOperator && t.Kind == token.Identifier && joinMethods[strings.ToLower(t.Value)] && opensCall(tokens, i) {
				return true
			}
			wantOperand, afterOperator = false, false
		case t.Kind == token.NamespaceSeparator:
			wantOperand = true
		case t.Kind == token.LeftParen || t.Kind == token.LeftBracket:
			closing := matchingClose(tokens, i)
			if closing < 0 {
				return false
			}
			if groupJoins(tokens, i, closing) {
				return true
			}
			i, wantOperand, afterOperator = closing, false, false
		case isMemberOperator(t.Kind):
			if wantOperand {
				return false
			}
			wantOperand, afterOperator = true, true
		default:
			return false
		}
	}
	return false
}

func groupJoins(tokens []phpToken, open, closing int) bool {
	for i := open + 1; i < closing; i++ {
		if tokens[i].Kind != token.Identifier || !joinMethods[strings.ToLower(tokens[i].Value)] || !opensCall(tokens, i) {
			continue
		}
		if isMemberOperator(tokens[i-1].Kind) {
			return true
		}
	}
	return false
}

func opensCall(tokens []phpToken, name int) bool {
	return kindAt(tokens, name+1) == token.LeftParen
}
