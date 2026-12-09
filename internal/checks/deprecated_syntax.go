package checks

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// DeprecatedSyntaxRule flags language constructs, names and arguments PHP
// deprecates, as opposed to deprecated functions (DeprecatedFunctionRule):
// `return` in a `finally` block, a constructor or destructor that returns a
// value or yields, a nullable `__debugInfo()` return type, names reserved for
// future keywords (`let`, `is`, `_`, a function called `readonly`, a class
// constant called `namespace`), `define()`'s third argument and
// `SORT_LOCALE_STRING`. What PHP reports and doesn't was checked against PHP
// 8.6's own compiler: methods and class constants may still be called `let`,
// and a closure in a constructor or `finally` block is a function of its own.
type DeprecatedSyntaxRule struct {
	// PHPVersion is the project's lowest supported PHP major.minor; a
	// deprecation from a later version isn't reported. Empty reports all.
	PHPVersion string
	// Shared, when set, shares the file's syntax tree with the other rules.
	Shared *Shared
}

func (r *DeprecatedSyntaxRule) Codes() []rule.Code { return []rule.Code{rule.Deprecated} }

func (r *DeprecatedSyntaxRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if file == nil || r.PHPVersion != "" && compareBuiltinVersionsStrings(r.PHPVersion, "8.4") < 0 {
		return nil
	}
	s := &syntaxScan{rule: r, syntax: r.Shared.tree(source, file.Grammar)}
	s.walk(s.syntax.tree, syntaxContext{})
	return s.findings
}

// Special methods whose body the rule looks into.
const (
	methodOther = iota
	methodConstructor
	methodDestructor
	methodDebugInfo
)

// syntaxContext is where a node is.
type syntaxContext struct {
	// function is set inside a function, method, closure or arrow function,
	// and arrow inside an arrow function, where nothing can return.
	function, arrow bool
	// method is the special method the innermost function is, if any.
	method int
	// yielded points at whether the innermost function has been reported as
	// a generator.
	yielded *bool
	// finally is set in a `finally` block of the innermost function, or of
	// the file's top level.
	finally bool
	// classKind is "class", "interface", "trait" or "enum" among a class-like's
	// members.
	classKind string
}

type syntaxScan struct {
	rule     *DeprecatedSyntaxRule
	syntax   *fileSyntax
	findings []Finding
}

func (s *syntaxScan) report(span ast.Span, since, message string) {
	if s.rule.PHPVersion != "" && compareBuiltinVersionsStrings(s.rule.PHPVersion, since) < 0 {
		return
	}
	s.findings = append(s.findings, s.syntax.at(span, Finding{
		Severity: rule.SeverityWarning,
		Code:     rule.Deprecated,
		Message:  message,
		Tags:     []Tag{TagDeprecated},
	}))
}

func (s *syntaxScan) children(n ast.Node, ctx syntaxContext) {
	ast.Children(n, func(c ast.Node) { s.walk(c, ctx) })
}

func (s *syntaxScan) walk(n ast.Node, ctx syntaxContext) {
	switch n := n.(type) {
	case *ast.ClassDecl:
		s.classLike(n.Name, "class")
		if n.Args != nil {
			s.walk(n.Args, ctx) // an anonymous class's arguments
		}
		s.members(n.Members, "class")
		return
	case *ast.InterfaceDecl:
		s.classLike(n.Name, "interface")
		s.members(n.Members, "interface")
		return
	case *ast.TraitDecl:
		s.classLike(n.Name, "trait")
		s.members(n.Members, "trait")
		return
	case *ast.EnumDecl:
		s.classLike(n.Name, "enum")
		s.members(n.Members, "enum")
		return
	case *ast.FunctionDecl:
		if n.Name != nil {
			switch lower := strings.ToLower(s.syntax.text(n.Name)); lower {
			case "let", "is":
				s.report(n.Name.Span, "8.6", reservedNameMessage(lower, "function name"))
			case "readonly":
				s.report(n.Name.Span, "8.6", `A function called "readonly" is deprecated since PHP 8.6, readonly is a keyword`)
			}
		}
		s.children(n, syntaxContext{function: true})
		return
	case *ast.Closure:
		s.children(n, syntaxContext{function: true})
		return
	case *ast.ArrowFunction:
		s.children(n, syntaxContext{function: true, arrow: true})
		return
	case *ast.Try:
		s.walk(n.Body, ctx)
		for _, c := range n.Catches {
			s.walk(c, ctx)
		}
		if n.Finally != nil {
			finally := ctx
			finally.finally = true
			s.walk(n.Finally, finally)
		}
		return
	case *ast.Return:
		s.returns(n, ctx)
	case *ast.Yield, *ast.YieldFrom:
		s.yields(n, ctx)
	case *ast.Const:
		if !ctx.function {
			for _, item := range n.Items {
				s.constantName(item.Name, "")
			}
		}
	case *ast.Use:
		if !ctx.function {
			s.imports(n)
		}
	case *ast.Call:
		if c, ok := n.Callee.(*ast.ConstFetch); ok && c.Name != nil {
			s.globalCall(c.Name, n.Args)
			if n.Args != nil {
				s.walk(n.Args, ctx)
			}
			return
		}
	case *ast.ConstFetch:
		s.constant(n.Name)
	}
	s.children(n, ctx)
}

// classLike reports a class-like named `let`, `is` or `_`.
func (s *syntaxScan) classLike(name *ast.Identifier, kind string) {
	if name == nil {
		return // an anonymous class
	}
	switch text := s.syntax.text(name); strings.ToLower(text) {
	case "let", "is":
		s.report(name.Span, "8.6", reservedNameMessage(strings.ToLower(text), kind+" name"))
	case "_":
		s.report(name.Span, "8.4", `Using "_" as a class name is deprecated since PHP 8.4`)
	}
}

// members walks a class-like's members: a constant may not be called
// `namespace`, and the methods are functions of their own.
func (s *syntaxScan) members(members []ast.Member, classKind string) {
	inClass := syntaxContext{classKind: classKind}
	for _, m := range members {
		switch m := m.(type) {
		case *ast.ClassConst:
			for _, item := range m.Items {
				s.constantName(item.Name, classKind)
			}
		case *ast.EnumCase:
			// An enum case is one of the enum's constants to PHP.
			s.constantName(m.Name, classKind)
		case *ast.Method:
			s.method(m)
			continue
		}
		s.walk(m, inClass)
	}
}

func (s *syntaxScan) method(m *ast.Method) {
	ctx := syntaxContext{function: true, yielded: new(bool)}
	if m.Name != nil {
		switch strings.ToLower(s.syntax.text(m.Name)) {
		case "__construct":
			ctx.method = methodConstructor
		case "__destruct":
			ctx.method = methodDestructor
		case "__debuginfo":
			ctx.method = methodDebugInfo
			s.debugInfoType(m.ReturnType)
		}
	}
	s.children(m, ctx)
}

// debugInfoType reports `?array` and `array|null` as __debugInfo()'s return
// type.
func (s *syntaxScan) debugInfoType(t ast.Type) {
	nullable := false
	switch t := t.(type) {
	case *ast.NullableType:
		nullable = s.namesType(t.Inner, "array")
	case *ast.UnionType:
		nullable = len(t.Types) == 2 &&
			(s.namesType(t.Types[0], "array") && s.namesType(t.Types[1], "null") ||
				s.namesType(t.Types[0], "null") && s.namesType(t.Types[1], "array"))
	}
	if nullable {
		s.report(t.Bounds(), "8.6", "A nullable return type for __debugInfo() is deprecated since PHP 8.6, declare array and return an empty array instead of null")
	}
}

func (s *syntaxScan) namesType(t ast.Type, name string) bool {
	named, ok := t.(*ast.NamedType)
	return ok && named.Name != nil && strings.EqualFold(strings.TrimPrefix(s.syntax.text(named.Name), `\`), name)
}

// constantName reports a global constant (classKind "") called `let`, `is`
// or `_`, and a class constant called `namespace`.
func (s *syntaxScan) constantName(name *ast.Identifier, classKind string) {
	if name == nil {
		return
	}
	text := s.syntax.text(name)
	lower := strings.ToLower(text)
	switch {
	case classKind == "" && (lower == "let" || lower == "is"):
		s.report(name.Span, "8.6", reservedNameMessage(lower, "constant name"))
	case classKind == "" && text == "_":
		s.report(name.Span, "8.6", `Using "_" as a constant name is deprecated since PHP 8.6`)
	case classKind != "" && lower == "namespace":
		s.report(name.Span, "8.6", "Declaring "+article(classKind)+" "+classKind+` constant called "namespace" is deprecated since PHP 8.6`)
	}
}

// imports checks the names a `use` imports, its alias or else its last
// segment: none may be `let` or `is`, nor `_` for a class or constant.
func (s *syntaxScan) imports(n *ast.Use) {
	for _, item := range n.Items {
		var span ast.Span
		switch {
		case item.Alias != nil:
			span = item.Alias.Span
		case item.Name != nil:
			name := s.syntax.text(item.Name)
			span = ast.Span{Start: item.Name.End - uint32(len(lexer.LastSegment(name))), End: item.Name.End}
		default:
			continue
		}
		name := span.Text(s.syntax.src)
		lower := strings.ToLower(name)
		switch {
		case lower == "let" || lower == "is":
			s.report(span, "8.6", reservedNameMessage(lower, importNoun[item.Kind]))
		case name == "_" && item.Kind == token.Use:
			s.report(span, "8.4", `Using "_" as a class name is deprecated since PHP 8.4`)
		case name == "_" && item.Kind == token.Const:
			s.report(span, "8.6", `Using "_" as a constant name is deprecated since PHP 8.6`)
		}
	}
}

// returns reports a `return` in a `finally` block, and one with a value in a
// constructor or destructor.
func (s *syntaxScan) returns(n *ast.Return, ctx syntaxContext) {
	keyword := ast.Span{Start: n.Start, End: n.Start + uint32(len("return"))}
	if ctx.finally {
		s.report(keyword, "8.6", "Returning from a finally block is deprecated since PHP 8.6, it discards the exception or the value returned by the try block")
	}
	if n.Value == nil || ctx.arrow || ctx.method != methodConstructor && ctx.method != methodDestructor {
		return
	}
	s.report(ast.Span{Start: n.Start, End: s.statementEnd(n)}, "8.6", "Returning a value from a "+methodNoun(ctx.method)+" is deprecated since PHP 8.6")
}

// statementEnd returns where a statement's last token before its `;` or `?>`
// ends.
func (s *syntaxScan) statementEnd(n ast.Stmt) uint32 {
	span := n.Bounds()
	tokens := tokensWithin(s.rule.Shared.lex(s.syntax.src), span.Start, span.End)
	for i := len(tokens) - 1; i >= 0; i-- {
		switch kind := tokens[i].Kind; {
		case kind.IsTrivia(), kind == token.Semicolon, kind == token.CloseTag:
		default:
			return tokens[i].End
		}
	}
	return span.End
}

// yields reports the first yield that makes a constructor or destructor a
// generator.
func (s *syntaxScan) yields(n ast.Node, ctx syntaxContext) {
	if ctx.arrow || ctx.yielded == nil || *ctx.yielded || ctx.method != methodConstructor && ctx.method != methodDestructor {
		return
	}
	*ctx.yielded = true
	start := n.Bounds().Start
	s.report(ast.Span{Start: start, End: start + uint32(len("yield"))}, "8.6", "Making a "+methodNoun(ctx.method)+" a generator with yield is deprecated since PHP 8.6")
}

func methodNoun(method int) string {
	if method == methodDestructor {
		return "destructor"
	}
	return "constructor"
}

// globalCall checks a call to define() or class_alias(), unqualified or
// fully qualified.
func (s *syntaxScan) globalCall(name *ast.Name, args *ast.ArgList) {
	if args == nil || args.RestPlaceholder || name.Kind != token.Identifier && name.Kind != token.NameFullyQualified {
		return
	}
	switch strings.ToLower(strings.TrimPrefix(s.syntax.text(name), `\`)) {
	case "define":
		if len(args.Args) == 0 {
			return
		}
		s.reservedStringName(args.Args[0], "constant name")
		if value, ok := s.stringArgument(args.Args[0]); ok && value == "_" {
			s.report(args.Args[0].Span, "8.6", `Using "_" as a constant name is deprecated since PHP 8.6`)
		}
		if len(args.Args) >= 3 {
			s.report(args.Args[2].Span, "8.6", "define()'s third argument is deprecated since PHP 8.6: case-insensitive constants are no longer supported, so it is ignored; remove it")
		}
	case "class_alias":
		if len(args.Args) >= 2 {
			s.reservedStringName(args.Args[1], "class alias")
		}
	}
}

// reservedStringName reports a string literal argument naming `let` or `is`.
func (s *syntaxScan) reservedStringName(arg *ast.Arg, what string) {
	value, ok := s.stringArgument(arg)
	if lower := strings.ToLower(value); ok && (lower == "let" || lower == "is") {
		s.report(arg.Span, "8.6", reservedNameMessage(lower, what))
	}
}

// stringArgument returns the value of a positional argument that is a plain
// string literal.
func (s *syntaxScan) stringArgument(arg *ast.Arg) (string, bool) {
	if arg == nil || arg.Name != nil || arg.Unpack || arg.Placeholder || arg.Value == nil {
		return "", false
	}
	return s.syntax.stringLiteral(arg.Value)
}

// constant reports SORT_LOCALE_STRING, unqualified or fully qualified.
func (s *syntaxScan) constant(name *ast.Name) {
	const deprecated = "SORT_LOCALE_STRING"
	if name == nil || name.Kind != token.Identifier && name.Kind != token.NameFullyQualified ||
		strings.TrimPrefix(s.syntax.text(name), `\`) != deprecated {
		return
	}
	s.report(ast.Span{Start: name.End - uint32(len(deprecated)), End: name.End}, "8.6", "SORT_LOCALE_STRING is deprecated since PHP 8.6, use one of Collator's sort methods instead")
}

// importNoun is what a `use` import of each kind names.
var importNoun = map[token.Kind]string{token.Use: "class name", token.Function: "function name", token.Const: "constant name"}

// reservedNameMessage says that `let` or `is` is used as what, such as
// "class name".
func reservedNameMessage(name, what string) string {
	return `Using "` + name + `" as ` + article(what) + " " + what + " is deprecated since PHP 8.6, it is reserved for a future keyword"
}

func article(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}
