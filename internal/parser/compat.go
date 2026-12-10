package parser

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// Compatibility types kept for older callers that still expect the previous AST shape.
type TypeNode struct {
	Name string
}

type NamespaceNode struct {
	Name      string
	Uses      []UseNode
	StartLine int
	StartCol  int
}

func (f *FileNode) NamespaceAt(line, character int) *NamespaceNode {
	if f == nil {
		return nil
	}
	return namespaceAt(f.Namespaces, line, character)
}

func namespaceAt(namespaces []*NamespaceNode, line, character int) *NamespaceNode {
	after := sort.Search(len(namespaces), func(i int) bool {
		ns := namespaces[i]
		return ns.StartLine > line || (ns.StartLine == line && ns.StartCol > character)
	})
	if after == 0 {
		return nil
	}
	return namespaces[after-1]
}

type UseNode struct {
	FullName  string
	Alias     string
	Kind      string
	StartLine int
	StartCol  int
}

type AttributeDef struct {
	Name string
	Args AttributeArgs
	Line int
}

type AttributeArgs []AttributeArg

type AttributeArg struct {
	Name  string
	Value string
}

func (a AttributeArg) String() string {
	if a.Name == "" {
		return a.Value
	}
	return a.Name + ": " + a.Value
}

func (args AttributeArgs) String() string {
	parts := make([]string, len(args))
	for i, arg := range args {
		parts[i] = arg.String()
	}
	return strings.Join(parts, ", ")
}

func (args AttributeArgs) Get(name string, position int) (string, bool) {
	for _, arg := range args {
		if arg.Name == name {
			return arg.Value, true
		}
	}
	if position >= 0 && position < len(args) && args[position].Name == "" {
		return args[position].Value, true
	}
	return "", false
}

func StringLiteral(value string) (string, bool) {
	return lexer.Unquote(value)
}

type ParamNode struct {
	Name         string
	Attributes   []AttributeDef
	Type         TypeNode
	DefaultValue string
	DefaultType  string
	IsVariadic   bool
	IsReference  bool
	// DocComment is the parameter's own doc comment (PHP 8.6), written
	// before it or after it before the comma.
	DocComment string
}

type PropertyNode struct {
	Name          string
	Type          TypeNode
	DefaultValue  string
	Visibility    string
	SetVisibility string // PHP 8.4 asymmetric visibility (e.g. "private" in public private(set))
	IsStatic      bool
	IsReadonly    bool
	Attributes    []AttributeDef
	DocComment    string
	StartLine     int
	StartCol      int
	Hooks         []PropertyHook // PHP 8.4 property hooks (get/set accessors)
}

// PropertyHook represents a single get or set accessor in a PHP 8.4 property hook block.
type PropertyHook struct {
	Kind string // "get" or "set"
}

type MethodNode struct {
	Attributes []AttributeDef
	Name       string
	Params     []ParamNode
	ReturnType TypeNode
	Visibility string
	IsStatic   bool
	IsAbstract bool
	IsFinal    bool
	ByRef      bool
	DocComment string
	StartLine  int
	StartCol   int
	EndLine    int
}

type ConstantNode struct {
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	Value      string
	ValueType  string
	Type       TypeNode
	Visibility string
	Attributes []AttributeDef
	DocComment string
	StartLine  int
	StartCol   int
}

type ClassNode struct {
	Attributes []AttributeDef
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	Extends    string
	Implements []string
	Traits     []string
	Properties []PropertyNode
	Methods    []MethodNode
	Constants  []ConstantNode
	IsAbstract bool
	IsFinal    bool
	IsReadonly bool
	// Conditional is set for a class declared inside a block (see ClassDef).
	Conditional bool
	StartLine   int
	EndLine     int
	StartCol    int
	DocComment  string
	// TraitUseDoc holds the docblocks above the class's trait `use`
	// statements, where @use gives a trait its type arguments.
	TraitUseDoc string
	TraitRules  TraitAdaptations
	// BodyLine and BodyCol are where an anonymous class's `{` is, set only
	// for AnonymousClasses.
	BodyLine, BodyCol int
}

type InterfaceNode struct {
	Attributes []AttributeDef
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	Extends    []string
	Methods    []MethodNode
	Properties []PropertyNode
	Constants  []ConstantNode
	StartLine  int
	EndLine    int
	StartCol   int
	DocComment string
}

type TraitNode struct {
	Attributes []AttributeDef
	Constants  []ConstantNode
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	Properties []PropertyNode
	Methods    []MethodNode
	Traits     []string
	StartLine  int
	EndLine    int
	StartCol   int
	DocComment string
	// TraitUseDoc holds the docblocks above the trait's own trait `use`
	// statements.
	TraitUseDoc string
	TraitRules  TraitAdaptations
}

type EnumCaseNode struct {
	Name       string
	Value      string
	Attributes []AttributeDef
	DocComment string
	StartLine  int
	StartCol   int
}

type EnumNode struct {
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	BackedType string
	Cases      []EnumCaseNode
	Methods    []MethodNode
	Properties []PropertyNode
	Constants  []ConstantNode
	Traits     []string
	TraitRules TraitAdaptations
	Implements []string
	Attributes []AttributeDef
	StartLine  int
	EndLine    int
	StartCol   int
	DocComment string
}

type FunctionNode struct {
	Attributes []AttributeDef
	EndLine    int
	Name       string
	FullName   string
	Namespace  *NamespaceNode
	Params     []ParamNode
	ReturnType TypeNode
	ByRef      bool
	StartLine  int
	StartCol   int
	DocComment string
}

type FileNode struct {
	Source     string
	Tree       *ast.File
	Grammar    token.Version
	Namespace  string
	Namespaces []*NamespaceNode
	Uses       []UseNode
	Classes    []ClassNode
	// AnonymousClasses are the `new class { ... }` expressions in the file.
	// Their Name is AnonymousClassName and their FullName is unique to the file.
	AnonymousClasses []ClassNode
	Interfaces       []InterfaceNode
	Traits           []TraitNode
	Enums            []EnumNode
	Functions        []FunctionNode
	Constants        []ConstantNode
	Defines          []ConstantNode
	Errors           []ParseError
	Clean            bool
}

// ParseError is a syntax error the parser recovered from, at a 0-based line
// and byte column.
type ParseError struct {
	Message string
	Line    int
	Column  int
}

type DocParam struct {
	Type        string
	ParsedType  *types.TypeExpr
	Name        string
	Description string
}

type DocReturn struct {
	Type        string
	ParsedType  *types.TypeExpr
	Description string
}

type DocThrow struct {
	Type        string
	Description string
}

type DocProperty struct {
	Type        string
	ParsedType  *types.TypeExpr
	Name        string
	Description string
	ReadOnly    bool
	WriteOnly   bool
}

type DocMethod struct {
	ReturnType  string
	ParsedType  *types.TypeExpr
	Name        string
	Params      []DocMethodParam
	Description string
	IsStatic    bool
}

type DocMethodParam struct {
	Type        string
	Name        string
	Default     string
	IsVariadic  bool
	IsReference bool
}

// DocTemplate represents a @template tag: @template T of SomeClass
type DocTemplate struct {
	Name        string // e.g., "T", "TModel"
	Bound       string // e.g., "SomeClass" (from "of SomeClass"), or "" if unbounded
	ParsedBound *types.TypeExpr
	Default     string // e.g., "string" (from "= string"), or "" without a default
}

type DocTypeAlias struct {
	Name       string
	Type       string
	ParsedType *types.TypeExpr
}

type DocImportedTypeAlias struct {
	Name  string
	From  string
	Alias string
}

type DocBlock struct {
	Summary       string
	Tags          map[string][]string
	Params        []DocParam
	Return        DocReturn
	Throws        []DocThrow
	Properties    []DocProperty
	Methods       []DocMethod
	Templates     []DocTemplate
	TypeAliases   []DocTypeAlias
	ImportedTypes []DocImportedTypeAlias
	Deprecated    bool
	DeprecatedMsg string

	// Generic and narrowing tags. Prefixed forms (@phpstan-, @psalm-) win
	// over the plain tag for the same parameter or class, as in PHPStan.
	Extends     []string   // @extends / @template-extends: "Base<A, B>"
	Implements  []string   // @implements / @template-implements
	Uses        []string   // @use / @template-use
	Mixins      []string   // @mixin
	Vars        []DocParam // @var Type [$name]
	ParamOuts   []DocParam // @param-out Type $name
	ClosureThis []DocParam // @param-closure-this Type $name
	Asserts     []DocAssert
	SelfOut     string // @phpstan-self-out / @phpstan-this-out
}

// AssertKind says when a @phpstan-assert tag holds.
type AssertKind int

const (
	AssertAlways  AssertKind = iota // @phpstan-assert: after the call returns
	AssertIfTrue                    // @phpstan-assert-if-true: when the call returned true
	AssertIfFalse                   // @phpstan-assert-if-false: when the call returned false
)

// DocAssert is a @phpstan-assert tag: `@phpstan-assert !Foo $value`.
type DocAssert struct {
	Kind AssertKind
	Type string
	// Target is the parameter it narrows ($value), or $this, or an access on
	// either ($this->prop, $value->method()).
	Target string
	// Negated is set for !Type: the value is not of that type.
	Negated bool
	// Equality is set for =Type: the value is exactly that type, no narrowing
	// by intersection.
	Equality bool
}

func ParseDocBlock(raw string) *DocBlock {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return &DocBlock{}
	}

	doc := &DocBlock{Tags: make(map[string][]string)}
	var buf [8]DocTag
	tagged := buf[:0]

	for line := range docLines(trimmed) {
		if line.isTag {
			doc.Tags[line.tag.Name] = append(doc.Tags[line.tag.Name], line.tag.Value)
			tagged = append(tagged, line.tag)
			continue
		}
		if doc.Summary == "" {
			doc.Summary = line.text
		}
	}
	applyDocTags(doc, tagged)
	return doc
}

func (d *DocBlock) IsEmpty() bool {
	return d.Summary == "" && len(d.Tags) == 0
}

// parseDocParam parses "@param Type $name Description" into structured DocParam.
// Uses ExtractDocTypeString to correctly handle complex types like array{name: string, age: int}.
func parseDocParam(value string) DocParam {
	p := DocParam{}
	value = strings.TrimSpace(value)
	if value == "" {
		return p
	}
	// If value starts with $, there's no type
	if strings.HasPrefix(value, "$") {
		parts := strings.Fields(value)
		p.Name = parts[0]
		if len(parts) > 1 {
			p.Description = strings.Join(parts[1:], " ")
		}
		return p
	}
	// Extract type (handles nested braces/angles)
	p.Type, value = types.ExtractDocTypeString(value)
	p.ParsedType = parseDocTypeExprPtr(p.Type)
	parts := strings.Fields(value)
	idx := 0
	if idx < len(parts) && strings.HasPrefix(parts[idx], "$") {
		p.Name = parts[idx]
		idx++
	}
	if idx < len(parts) {
		p.Description = strings.Join(parts[idx:], " ")
	}
	return p
}

// parseDocVar parses "@var Type [$name] Description", and also the
// name-first order "@var $name Type" that Magento templates and PhpStorm
// use. In that order the word after the name is the type when it can only be
// one: a qualified name or a type with syntax of its own (\Foo\Bar,
// Foo|null, array<int, Foo>), or a single word that ends the tag (Product,
// int). Anything else after the name stays the description, so "@var $x the
// current row" types nothing.
func parseDocVar(value string) DocParam {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "$") {
		return parseDocParam(value)
	}
	name := strings.Fields(value)[0]
	typ, description := types.ExtractDocTypeString(value[len(name):])
	if !startsDocType(typ) || !(strings.ContainsAny(typ, "\\|&?<[{(") || description == "" && isDocWord(typ)) {
		return parseDocParam(value)
	}
	p := DocParam{Name: name, Type: typ, Description: description}
	p.ParsedType = parseDocTypeExprPtr(typ)
	if p.ParsedType == nil {
		return parseDocParam(value)
	}
	return p
}

// startsDocType reports whether s starts the way a type does: with a name, a
// leading backslash or a nullable ?, not with prose like "(optional)".
func startsDocType(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	return c == '\\' || c == '?' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// isDocWord reports whether s is a single name-like word: letters, digits,
// underscores and the dashes PHPDoc keywords use (non-empty-string).
func isDocWord(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80) {
			return false
		}
	}
	return s != "" && s[0] != '-' && !(s[0] >= '0' && s[0] <= '9')
}

// parseDocReturn parses "@return Type Description" into structured DocReturn.
// Uses ExtractDocTypeString to correctly handle complex types like array{key: string}.
func parseDocReturn(value string) DocReturn {
	r := DocReturn{}
	r.Type, r.Description = types.ExtractDocTypeString(value)
	r.ParsedType = parseDocTypeExprPtr(r.Type)
	return r
}

// parseDocThrow parses "@throws Type Description" into structured DocThrow.
func parseDocThrow(value string) DocThrow {
	th := DocThrow{}
	parts := strings.SplitN(value, " ", 2)
	if len(parts) >= 1 {
		th.Type = parts[0]
	}
	if len(parts) >= 2 {
		th.Description = strings.TrimSpace(parts[1])
	}
	return th
}

// parseDocProperty parses "@property Type $name Description" into structured DocProperty.
func parseDocProperty(value string, readOnly, writeOnly bool) DocProperty {
	p := DocProperty{ReadOnly: readOnly, WriteOnly: writeOnly}
	value = strings.TrimSpace(value)
	if value == "" {
		return p
	}
	// If value starts with $, there's no type
	if strings.HasPrefix(value, "$") {
		parts := strings.Fields(value)
		p.Name = strings.TrimPrefix(parts[0], "$")
		if len(parts) > 1 {
			p.Description = strings.Join(parts[1:], " ")
		}
		return p
	}
	// Extract type (handles nested braces/angles)
	p.Type, value = types.ExtractDocTypeString(value)
	p.ParsedType = parseDocTypeExprPtr(p.Type)
	parts := strings.Fields(value)
	idx := 0
	if idx < len(parts) && strings.HasPrefix(parts[idx], "$") {
		p.Name = strings.TrimPrefix(parts[idx], "$")
		idx++
	}
	if idx < len(parts) {
		p.Description = strings.Join(parts[idx:], " ")
	}
	return p
}

// parseDocMethod parses "@method ReturnType name(params) Description" or
// "@method name(params) Description" into structured DocMethod.
func parseDocMethod(value string) DocMethod {
	return readDocMethod(value, nil)
}

func readDocMethod(value string, typeAt func(start int)) DocMethod {
	value = strings.TrimRight(value, " \t\r\n")
	var at func(s string)
	if typeAt != nil {
		at = func(s string) { typeAt(len(value) - len(s)) }
	}
	m := DocMethod{}
	rest := strings.TrimLeft(value, " \t\r\n")
	if r, ok := strings.CutPrefix(rest, "static "); ok {
		m.IsStatic = true
		rest = strings.TrimLeft(r, " \t")
	}
	if rest == "" {
		return m
	}

	typ, afterType := types.ExtractDocTypeString(rest)
	name, list, called := docMethodCall(rest)
	if called && !types.IsCallableName(name) {
		m.setCall(name, list, at)
		return m
	}
	if typedName, typedList, typedCall := docMethodCall(afterType); typedCall {
		m.setReturnType(typ, rest, at)
		m.setCall(typedName, typedList, at)
		return m
	}
	if called {
		m.setCall(name, list, at)
		return m
	}
	if typedName, description := docIdent(afterType); typedName != "" && (description == "" || description[0] == ' ' || description[0] == '\t') {
		m.setReturnType(typ, rest, at)
		m.Name = typedName
		m.Description = strings.TrimSpace(description)
		return m
	}
	if name, after := docIdent(rest); after == "" {
		m.Name = name
	}
	return m
}

func (m *DocMethod) setReturnType(typ, from string, at func(string)) {
	m.ReturnType = typ
	m.ParsedType = parseDocTypeExprPtr(typ)
	if at != nil {
		at(from)
	}
}

func (m *DocMethod) setCall(name, list string, at func(string)) {
	m.Name = name
	if params, description, ok := parseDocMethodParams(list, at); ok {
		m.Params = params
		m.Description = description
	}
}

func docMethodCall(s string) (name, list string, ok bool) {
	name, after := docIdent(s)
	if name == "" {
		return "", "", false
	}
	list, ok = strings.CutPrefix(strings.TrimLeft(after, " \t"), "(")
	return name, list, ok
}

func docIdent(s string) (name, rest string) {
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		return "", s
	}
	n := 0
	for n < len(s) && IsIdentByte(s[n]) {
		n++
	}
	return s[:n], s[n:]
}

func parseDocTypeAlias(value string) DocTypeAlias {
	value = strings.TrimSpace(value)
	if value == "" {
		return DocTypeAlias{}
	}

	parts := strings.Fields(value)
	if len(parts) < 2 {
		return DocTypeAlias{}
	}

	alias := DocTypeAlias{Name: parts[0]}
	alias.Type = strings.TrimSpace(value[len(parts[0]):])
	alias.ParsedType = parseDocTypeExprPtr(alias.Type)
	return alias
}

func parseDocTypeExprPtr(raw string) *types.TypeExpr {
	expr := types.ParseTypeExpr(raw)
	if expr.String() == "" {
		return nil
	}
	return &expr
}

func parseDocImportedTypeAlias(value string) DocImportedTypeAlias {
	parts := strings.Fields(strings.TrimSpace(value))
	if len(parts) < 3 || parts[1] != "from" {
		return DocImportedTypeAlias{}
	}

	alias := DocImportedTypeAlias{
		Name: parts[0],
		From: parts[2],
	}
	if len(parts) >= 5 && parts[3] == "as" {
		alias.Alias = parts[4]
	}
	return alias
}
