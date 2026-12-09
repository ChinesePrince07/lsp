package scope

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// readsVariablesByName reports whether the code at token i reaches the
// variables of the scope it is in by name rather than by writing them, so
// that no reading of the scope's source can say which variables it uses or
// sets: `$$name`, `${expr}`, `include`/`require`, `eval(…)`, `extract(…)`,
// `compact(…)`, `get_defined_vars()` and `parse_str()` without a result
// argument. `"${expr}"` in a string is told apart where strings are read.
func readsVariablesByName(t *tokens, i int) bool {
	prev := token.Invalid
	if i > 0 {
		prev = t.kind(i - 1)
	}
	if t.kind(i) != token.Dollar && (prev == token.Function || isMemberName(prev)) {
		// A method or function named after the construct: `function
		// include()`, `$view->include(…)`, `Loader::eval(…)`.
		return false
	}
	switch t.kind(i) {
	case token.Dollar:
		// `static::$$name` names a property; `$obj->$$name` reads $$name.
		return prev != token.DoubleColon
	case token.Include, token.IncludeOnce, token.Require, token.RequireOnce:
		return prev != token.Const && t.kind(i+1) != token.Colon
	case token.Eval:
		return t.kind(i+1) == token.LeftParen
	case token.Identifier, token.NameFullyQualified:
		if t.kind(i+1) != token.LeftParen || prev == token.New {
			return false
		}
		switch strings.ToLower(strings.TrimPrefix(t.text(i), `\`)) {
		case "compact", "extract", "get_defined_vars":
			return true
		case "parse_str":
			return argumentCount(t, i+1) < 2
		}
	}
	return false
}

func isMemberName(prev token.Kind) bool {
	return isMemberAccess(prev) || prev == token.DoubleColon
}

// argumentCount is the number of arguments of the call whose `(` is at open,
// or 0 when they can't be counted, as with a spread.
func argumentCount(t *tokens, open int) int {
	end := t.matchingClose(open)
	if end < 0 {
		return 0
	}
	count := 0
	for i := open + 1; i < end; i++ {
		if t.kind(i) == token.Ellipsis {
			return 0
		}
		count++
		for ; i < end && t.kind(i) != token.Comma; i++ {
			if opensBracket(t.kind(i)) {
				if close := t.matchingClose(i); close > i {
					i = close
				}
			}
		}
	}
	return count
}

// markReadsByName marks the innermost scope as reading its variables by
// name, and the scopes an arrow function shares its variables with.
func markReadsByName(active []scopeFrame) {
	for s := active[len(active)-1].scope; s != nil; s = s.Parent {
		s.AccessesVariablesByName = true
		if !s.ExprBody {
			return
		}
	}
}
