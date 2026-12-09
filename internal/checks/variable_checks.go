package checks

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func alwaysDefined(name string) bool {
	return name == "$this" || name == "$argv" || name == "$argc" || scope.IsAutoGlobal(name)
}

// skipScopeFunctions are function names whose presence in a scope body
// means we cannot reliably analyze variables in that scope.
// These must be called with parentheses.
var skipScopeFunctions = map[string]bool{
	"extract": true,
	"compact": true,
	"eval":    true,
}

// skipScopeKeywords are PHP language constructs (no parentheses required) that,
// when used in a scope, make variable analysis unreliable.
var skipScopeKeywords = map[string]bool{
	"include":      true,
	"include_once": true,
	"require":      true,
	"require_once": true,
}

// UndefinedVariableRule flags reads of variables that have no binding in scope.
type UndefinedVariableRule struct {
	// IncludedFile marks a file that other code includes, such as a .phtml
	// template: its top-level variables ($block, $escaper in Magento) are set
	// by the includer, so they aren't reported there. Functions and closures
	// in the file are still checked.
	IncludedFile bool
	// Shared, when set, shares the file's parse with the other rules.
	Shared *Shared
}

func (r *UndefinedVariableRule) Codes() []rule.Code { return []rule.Code{rule.UndefinedVariable} }

func (r *UndefinedVariableRule) Check(file *parser.FileNode, source string, index *symbols.Index) []Finding {
	if file == nil {
		return nil
	}
	return checkUndefinedVariables(file, source, outArgChecker(file, index), r.IncludedFile, r.Shared)
}

// UnusedVariableRule flags local variable assignments with no subsequent read.
type UnusedVariableRule struct {
	// Shared, when set, shares the file's parse with the other rules.
	Shared *Shared
}

func (r *UnusedVariableRule) Codes() []rule.Code { return []rule.Code{rule.UnusedVariable} }

func (r *UnusedVariableRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if file == nil {
		return nil
	}
	return checkUnusedVariables(source, r.Shared)
}

// outArgChecker reports whether a call's argument may be written to, as $matches
// is by preg_match. Calls that can't be looked up may do so, since reporting a
// variable they define would be wrong.
func outArgChecker(file *parser.FileNode, index *symbols.Index) func(scope.OutArgument) bool {
	return func(out scope.OutArgument) bool {
		if out.Callee == "" {
			return true
		}
		fqns, ok := resolve.FunctionNames(out.Callee, file.NamespaceAt(out.Line, out.Column))
		if !ok {
			return true
		}
		for _, fqn := range fqns {
			for _, fn := range file.Functions {
				if fn.FullName != fqn {
					continue
				}
				params := make([]symbols.ParamInfo, 0, len(fn.Params))
				for _, p := range fn.Params {
					params = append(params, symbols.ParamInfo{IsVariadic: p.IsVariadic, IsReference: p.IsReference})
				}
				return argIsReference(params, out.Index, true)
			}
			if index == nil {
				continue
			}
			if sym := index.Lookup(fqn); sym != nil && sym.Kind == symbols.KindFunction {
				return argIsReference(sym.Params, out.Index, sym.URI != "builtin")
			}
		}
		return true
	}
}

// argIsReference looks up an argument's parameter. Builtin signatures can be
// missing or leave out trailing parameters, so past the end of one (complete is
// false) the argument may still be a reference.
func argIsReference(params []symbols.ParamInfo, arg int, complete bool) bool {
	if arg < len(params) {
		return params[arg].IsReference
	}
	if !complete {
		return true
	}
	if len(params) == 0 {
		return false
	}
	last := params[len(params)-1]
	return last.IsVariadic && last.IsReference
}

// checkUndefinedVariables detects reads of undefined variables.
func checkUndefinedVariables(file *parser.FileNode, source string, outArg func(scope.OutArgument) bool, includedFile bool, shared *Shared) []Finding {
	doc := (&scope.Collector{OutArg: outArg}).Collect(source)
	if doc == nil {
		return nil
	}

	// Build a set of all declared/resolved positions from the bindings.
	// A position is "known" if it appears as a Decl or Reference of any binding.
	type posKey struct{ line, col int }
	knownPositions := make(map[posKey]bool)
	for _, b := range doc.Bindings {
		knownPositions[posKey{b.Decl.Start.Line, b.Decl.Start.Character}] = true
		for _, ref := range b.References {
			knownPositions[posKey{ref.Start.Line, ref.Start.Character}] = true
		}
		for _, write := range b.Writes {
			knownPositions[posKey{write.Start.Line, write.Start.Character}] = true
		}
	}
	for _, property := range doc.Properties {
		knownPositions[posKey{property.Start.Line, property.Start.Character}] = true
	}

	// Read the tokens to find all variable occurrences not tracked by the
	// scope collector. Strings are whole tokens: a variable read inside one
	// isn't reported.
	code := shared.codeTokens(source)

	// A plain PHP view gets its top-level variables from whatever includes
	// it, just like a .phtml template.
	includedFile = includedFile || isPlainView(file, source, shared.lex(source))

	// Determine which scopes are "tainted" (contain skip functions).
	taintedScopes := findTaintedScopes(doc, code)

	var findings []Finding
	for ti, tok := range code.tokens {
		if tok.Kind != token.Variable {
			continue
		}
		name := tok.Text(source)
		if alwaysDefined(name) {
			continue
		}
		if isExistenceCheck(code, ti) {
			continue
		}
		pos := code.position(ti)
		if includedFile && inIncluderScope(doc.ScopeAt(pos)) {
			continue
		}
		// Skip variables inside tainted scopes.
		if isScopesTainted(doc, pos, taintedScopes) {
			continue
		}
		if knownPositions[posKey{pos.Line, pos.Character}] {
			// Known position — this is either a declaration or a resolved reference.
			continue
		}
		// This variable occurrence was not tracked by the scope collector,
		// which means resolveVariable returned nil for it (undefined read).
		// But we must be conservative: skip it after an ampersand, as a
		// by-reference assignment target (&$x) or argument.
		if isAmpersand(code.kind(ti - 1)) {
			continue
		}
		findings = append(findings, Finding{
			StartLine: pos.Line,
			StartCol:  pos.Character,
			EndLine:   pos.Line,
			EndCol:    pos.Character + len(name),
			Severity:  rule.SeverityWarning,
			Code:      rule.UndefinedVariable,
			Message:   "Undefined variable " + name,
		})
	}
	return findings
}

// checkUnusedVariables detects local variable assignments with no reads.
func checkUnusedVariables(source string, shared *Shared) []Finding {
	doc := scope.Collect(source)
	if doc == nil {
		return nil
	}

	// Determine which scopes are "tainted".
	taintedScopes := findTaintedScopes(doc, shared.codeTokens(source))

	// Build a set of bindings that are captured as closure-use origins.
	// A BindingVariable that is someone's Origin should not be flagged as unused.
	closureOrigins := make(map[*scope.Binding]bool)
	for _, b := range doc.Bindings {
		if b.Kind == scope.BindingClosureUse && b.Origin != nil {
			closureOrigins[b.Origin] = true
		}
	}

	var findings []Finding
	for _, b := range doc.Bindings {
		// Only flag plain variable assignments (not parameters, foreach, catch, closure-use, destructure, import).
		if b.Kind != scope.BindingVariable {
			continue
		}
		// Skip underscore-prefixed names ($_ or $_foo).
		name := strings.TrimPrefix(b.Name, "$")
		if name == "_" || strings.HasPrefix(name, "_") {
			continue
		}
		// Skip variables in tainted scopes.
		if isScopesTainted(doc, b.Decl.Start, taintedScopes) {
			continue
		}
		// Skip if there are any references (reads) after the declaration.
		if len(b.References) > 0 {
			continue
		}
		// Skip if this binding is captured as a closure-use origin.
		if closureOrigins[b] {
			continue
		}
		// Skip by-reference bindings (=$x where left is &$var, or global $x, static $x)
		if isReferenceOrGlobalBinding(source, b) {
			continue
		}
		findings = append(findings, Finding{
			StartLine: b.Decl.Start.Line,
			StartCol:  b.Decl.Start.Character,
			EndLine:   b.Decl.End.Line,
			EndCol:    b.Decl.End.Character,
			Severity:  rule.SeverityHint,
			Code:      rule.UnusedVariable,
			Message:   "Variable $" + name + " is assigned but never read",
			Tags:      []Tag{TagUnnecessary},
		})
	}
	return findings
}

// findTaintedScopes returns a set of scope pointers whose body contains calls
// to functions or use of language constructs that make variable analysis
// unreliable. A method or a namespaced function of the same name counts too,
// as it always has.
func findTaintedScopes(doc *scope.Document, code *fileCodeTokens) map[*scope.Scope]bool {
	tainted := make(map[*scope.Scope]bool)
	for i, tok := range code.tokens {
		switch tok.Kind {
		case token.Identifier, token.NameQualified, token.NameFullyQualified, token.NameRelative, token.Eval,
			token.Include, token.IncludeOnce, token.Require, token.RequireOnce:
		default:
			continue
		}
		lower := strings.ToLower(lexer.LastSegment(tok.Text(code.src)))
		if skipScopeFunctions[lower] {
			// These must be followed by '(' to be a real call.
			if code.kind(i+1) != token.LeftParen {
				continue
			}
		} else if !skipScopeKeywords[lower] {
			// Language constructs don't need parentheses.
			continue
		}
		if s := doc.ScopeAt(code.position(i)); s != nil {
			tainted[s] = true
		}
	}
	return tainted
}

// isScopesTainted checks if the scope containing pos is in the tainted set.
func isScopesTainted(doc *scope.Document, pos textpos.Position, tainted map[*scope.Scope]bool) bool {
	s := doc.ScopeAt(pos)
	return s != nil && tainted[s]
}

func isAmpersand(kind token.Kind) bool {
	switch kind {
	case token.Ampersand, token.AmpersandFollowedByVarOrVararg, token.AmpersandNotFollowedByVarOrVararg:
		return true
	}
	return false
}

// isReferenceOrGlobalBinding checks whether a binding was created by a
// by-reference assignment (`$a = &$b`), a `global $x`, or `static $x` declaration.
// These bindings should not be flagged as "unused" even if they have no reads.
func isReferenceOrGlobalBinding(source string, b *scope.Binding) bool {
	lines := strings.Split(source, "\n")
	line := b.Decl.Start.Line
	if line < 0 || line >= len(lines) {
		return false
	}
	lineText := lines[line]
	// Check for global/static keyword on the declaration line.
	trimmed := strings.TrimSpace(lineText)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "global ") || strings.HasPrefix(lower, "static ") {
		return true
	}
	// Check for by-reference assignment: "= &$var" or "&$var ="
	col := b.Decl.Start.Character
	prefix := lineText[:col]
	trimmedPrefix := strings.TrimRight(prefix, " \t")
	if strings.HasSuffix(trimmedPrefix, "&") {
		return true
	}
	// Check for "= &" pattern after the variable
	suffix := ""
	if col+len(b.Name) < len(lineText) {
		suffix = lineText[col+len(b.Name):]
	}
	trimmedSuffix := strings.TrimLeft(suffix, " \t")
	if strings.HasPrefix(trimmedSuffix, "= &") || strings.HasPrefix(trimmedSuffix, "=&") {
		return true
	}
	return false
}

// isExistenceCheck reports whether the variable at code.tokens[i] is the
// subject of a construct that accepts an undefined variable: isset(),
// empty(), unset(), or the left side of ?? and ??=. Only the variable being
// tested counts, with any [...], ->prop or ::prop after it: in
// isset( $a[ $key ] ), an undefined $key still warns.
func isExistenceCheck(code *fileCodeTokens, i int) bool {
	// isset( $x, $y ) / empty( $x ) / unset( $x, $y )
	switch prev := i - 1; code.kind(prev) {
	case token.LeftParen, token.Comma:
		if open := enclosingOpenParen(code, prev); open > 0 {
			switch code.kind(open - 1) {
			case token.Isset, token.Unset:
				return true
			case token.Empty:
				return code.kind(prev) == token.LeftParen
			}
		}
	}
	// $x ?? … / $x['k']->p ??= …
	for j := i + 1; j < len(code.tokens); {
		switch code.kind(j) {
		case token.LeftBracket:
			closing := lexer.MatchingClose(code.tokens, j)
			if closing < 0 {
				return false
			}
			j = closing + 1
		case token.ObjectOperator, token.NullsafeObjectOperator, token.DoubleColon:
			if next := code.kind(j + 1); next != token.Identifier && next != token.Variable {
				return false
			}
			j += 2
		case token.Coalesce, token.CoalesceEqual:
			return true
		default:
			return false
		}
	}
	return false
}

// enclosingOpenParen returns the index of the unmatched ( at or before i, or -1.
func enclosingOpenParen(code *fileCodeTokens, i int) int {
	depth := 0
	for ; i >= 0; i-- {
		switch code.kind(i) {
		case token.RightParen, token.RightBracket:
			depth++
		case token.LeftBracket, token.Attribute:
			if depth > 0 {
				depth--
			}
		case token.LeftParen:
			if depth == 0 {
				return i
			}
			depth--
		case token.Semicolon, token.CloseTag, token.LeftBrace, token.RightBrace:
			return -1
		}
	}
	return -1
}

// inIncluderScope reports whether a scope sees the including code's variables:
// the file's top level, or an arrow function there, which captures them.
func inIncluderScope(s *scope.Scope) bool {
	for s != nil && s.Kind == scope.ScopeClosure && s.ExprBody {
		s = s.Parent
	}
	return s == nil || s.Kind == scope.ScopeFile
}
