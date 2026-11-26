package sourcectx

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
)

type ContextSymbolKind string

const (
	ContextSymbolUnknown    ContextSymbolKind = "unknown"
	ContextSymbolIdentifier ContextSymbolKind = "identifier"
	ContextSymbolVariable   ContextSymbolKind = "variable"
)

type AccessKind string

const (
	AccessNone     AccessKind = "none"
	AccessInstance AccessKind = "instance"
	AccessNullsafe AccessKind = "nullsafe"
	AccessStatic   AccessKind = "static"
)

type ScopeKind string

const (
	ScopeUnknown  ScopeKind = "unknown"
	ScopeFunction ScopeKind = "function"
	ScopeMethod   ScopeKind = "method"
	ScopeClosure  ScopeKind = "closure"
)

type Scope struct {
	Kind       ScopeKind
	Name       string
	ClassFQN   string
	MethodName string
	StartLine  int
	EndLine    int
}

type NameContext struct {
	URI             string
	Position        protocol.Position
	SymbolText      string
	SymbolKind      ContextSymbolKind
	AccessKind      AccessKind
	SubjectExpr     string
	EnclosingFQN    string
	WordRange       protocol.Range
	Line            string
	JoinedLine      string
	JoinedWordStart int
	File            *parser.FileNode
	Called          bool
	FunctionCall    bool
	Callback        *Callback
	Declared        bool
}

type CursorContext struct {
	NameContext
	Scope *Scope
}

func (c *CursorContext) Name() *NameContext {
	if c == nil {
		return nil
	}
	return &c.NameContext
}

func (c *NameContext) MemberAccess() resolve.MemberAccess {
	return resolve.MemberAccessOf(c.Called, c.AccessKind == AccessStatic, c.SymbolText)
}

type MemberContext struct {
	Prefix     string
	Filter     string
	AccessKind AccessKind
}

type Document struct {
	uri     string
	source  string
	lines   []string
	offsets ast.Lines
	result  *parser.ParseResult
	tree    *ast.File
	file    *parser.FileNode
	fqns    map[*ast.Identifier]string
}

func NewDocument(uri, source string, grammars phpparser.GrammarRange) *Document {
	result := parser.New().Parse(source)
	tree := parser.ParseTreeIn(source, grammars)
	return &Document{uri: uri, source: source, lines: result.Lines, offsets: ast.NewLines(source), result: result, tree: tree, file: parser.FileNodeOf(source, tree)}
}

func (d *Document) Tokens() []parser.Token {
	return d.result.Tokens
}

// Lines returns the document's source split into lines. Read them, don't
// change them.
func (d *Document) Lines() []string {
	return d.lines
}

func (d *Document) URI() string {
	return d.uri
}

func (d *Document) File() *parser.FileNode {
	return d.file
}

func Analyze(uri, source string, pos protocol.Position, grammars phpparser.GrammarRange) *CursorContext {
	return NewDocument(uri, source, grammars).At(pos)
}

func (d *Document) At(pos protocol.Position) *CursorContext {
	name, at := d.nameAt(pos)
	if name == nil {
		return nil
	}
	return &CursorContext{NameContext: *name, Scope: at.scope()}
}

func (d *Document) NameAt(pos protocol.Position) *NameContext {
	name, _ := d.nameAt(pos)
	return name
}

func (d *Document) nameAt(pos protocol.Position) (*NameContext, cursorDeclarations) {
	if pos.Line < 0 || pos.Line >= len(d.lines) {
		return nil, cursorDeclarations{}
	}
	line := d.lines[pos.Line]
	word, wordRange := wordAtLine(line, pos)
	joinedLine, joinedWordStart := resolve.JoinChainLines(d.lines, pos.Line, wordRange.Start.Character)
	accessKind, subjectExpr := detectAccess(joinedLine, joinedWordStart)
	called := isCalled(d.result.Tokens, wordRange)
	at := d.declarationsAt(pos)
	return &NameContext{
		URI:             d.uri,
		Position:        pos,
		SymbolText:      word,
		SymbolKind:      classifySymbolKind(word),
		AccessKind:      accessKind,
		SubjectExpr:     subjectExpr,
		EnclosingFQN:    at.classFQN,
		WordRange:       wordRange,
		Line:            line,
		JoinedLine:      joinedLine,
		JoinedWordStart: joinedWordStart,
		File:            at.fileView(),
		Called:          called,
		FunctionCall:    called && accessKind == AccessNone,
		Callback:        callbackAt(d.result.Tokens, d.lines, wordRange),
		Declared:        isDeclared(d.result.Tokens, wordRange),
	}, at
}

func WordAt(source string, pos protocol.Position) (string, protocol.Range) {
	lines := strings.Split(source, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "", protocol.Range{}
	}
	return wordAtLine(lines[pos.Line], pos)
}

func wordAtLine(line string, pos protocol.Position) (string, protocol.Range) {
	if pos.Character > len(line) {
		return "", protocol.Range{}
	}

	ch := pos.Character
	if ch < len(line) && line[ch] == '$' {
		start := ch
		end := ch + 1
		for end < len(line) && resolve.IsWordChar(line[end]) {
			end++
		}
		if end > start+1 {
			return line[start:end], protocol.Range{
				Start: protocol.Position{Line: pos.Line, Character: start},
				End:   protocol.Position{Line: pos.Line, Character: end},
			}
		}
		return "", protocol.Range{}
	}

	start := pos.Character
	for start > 0 && resolve.IsWordChar(line[start-1]) {
		start--
	}
	if start > 0 && line[start-1] == '$' {
		start--
	}
	end := pos.Character
	for end < len(line) && resolve.IsWordChar(line[end]) {
		end++
	}
	if start >= end {
		return "", protocol.Range{}
	}
	return line[start:end], protocol.Range{
		Start: protocol.Position{Line: pos.Line, Character: start},
		End:   protocol.Position{Line: pos.Line, Character: end},
	}
}

func DetectMemberContext(trimmed string) (MemberContext, bool) {
	for i := len(trimmed) - 1; i >= 2; i-- {
		if i >= 2 && trimmed[i-2] == '?' && trimmed[i-1] == '-' && trimmed[i] == '>' {
			filter := trimmed[i+1:]
			if isMemberFilter(filter) {
				return MemberContext{Prefix: trimmed[:i+1], Filter: filter, AccessKind: AccessNullsafe}, true
			}
		}
		if trimmed[i-1] == '-' && trimmed[i] == '>' {
			filter := trimmed[i+1:]
			if isMemberFilter(filter) {
				return MemberContext{Prefix: trimmed[:i+1], Filter: filter, AccessKind: AccessInstance}, true
			}
		}
		if trimmed[i-1] == ':' && trimmed[i] == ':' {
			filter := trimmed[i+1:]
			if isMemberFilter(filter) {
				return MemberContext{Prefix: trimmed[:i+1], Filter: filter, AccessKind: AccessStatic}, true
			}
		}
	}
	return MemberContext{}, false
}

func detectAccess(line string, wordStart int) (AccessKind, string) {
	i := wordStart
	for i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') {
		i--
	}
	if i >= 3 && line[i-3] == '?' && line[i-2] == '-' && line[i-1] == '>' {
		return AccessNullsafe, strings.TrimSpace(line[:i-3])
	}
	if i >= 2 && line[i-2] == '-' && line[i-1] == '>' {
		return AccessInstance, strings.TrimSpace(line[:i-2])
	}
	if i >= 2 && line[i-2] == ':' && line[i-1] == ':' {
		return AccessStatic, strings.TrimSpace(line[:i-2])
	}
	return AccessNone, ""
}

func classifySymbolKind(word string) ContextSymbolKind {
	if strings.HasPrefix(word, "$") {
		return ContextSymbolVariable
	}
	if word != "" {
		return ContextSymbolIdentifier
	}
	return ContextSymbolUnknown
}

func isMemberFilter(filter string) bool {
	return filter != "" && !strings.ContainsAny(filter, " \t(=;,")
}

type cursorDeclarations struct {
	doc      *Document
	pos      protocol.Position
	offset   uint32
	ns       *parser.NamespaceNode
	classFQN string
	scoped   ast.Node
	scopeFQN string
}

func (d *Document) declarationsAt(pos protocol.Position) cursorDeclarations {
	at := cursorDeclarations{doc: d, pos: pos, offset: offsetOf(d.source, d.offsets, pos), ns: d.file.NamespaceAt(pos.Line, pos.Character)}
	var last *ast.Namespace
	for _, stmt := range d.tree.Stmts {
		if stmt.Bounds().Start > at.offset {
			break
		}
		if ns, ok := stmt.(*ast.Namespace); ok {
			last = ns
		}
		at.enclose(stmt)
	}
	if last != nil && last.Braced && at.offset > last.End {
		at.ns = &parser.NamespaceNode{}
	}
	return at
}

func (at *cursorDeclarations) fileView() *parser.FileNode {
	if at.ns == nil {
		return at.doc.file
	}
	view := *at.doc.file
	view.Namespace, view.Uses = at.ns.Name, importsBefore(at.ns.Uses, at.pos.Line, at.pos.Character)
	return &view
}

func (at *cursorDeclarations) enclose(n ast.Node) {
	if span := n.Bounds(); at.offset < span.Start || at.offset > span.End {
		return
	}
	switch n := n.(type) {
	case *ast.ClassDecl:
		if n.Name == nil {
			at.enterAnonymousClass()
		} else {
			at.enterClass(n.Name)
		}
		at.encloseAttributes(n.Attrs)
		if n.Args != nil {
			at.enclose(n.Args)
		}
		at.encloseMembers(n.Members)
		return
	case *ast.InterfaceDecl:
		at.enterClass(n.Name)
		at.encloseAttributes(n.Attrs)
		at.encloseMembers(n.Members)
		return
	case *ast.TraitDecl:
		at.enterClass(n.Name)
		at.encloseAttributes(n.Attrs)
		at.encloseMembers(n.Members)
		return
	case *ast.EnumDecl:
		at.enterClass(n.Name)
		at.encloseAttributes(n.Attrs)
		at.encloseMembers(n.Members)
		return
	case *ast.Method, *ast.FunctionDecl, *ast.Closure, *ast.ArrowFunction:
		at.scoped, at.scopeFQN = n, at.classFQN
	}
	ast.Children(n, at.enclose)
}

func (at *cursorDeclarations) encloseAttributes(groups []*ast.AttributeGroup) {
	for _, group := range groups {
		if group != nil {
			at.enclose(group)
		}
	}
}

func (at *cursorDeclarations) encloseMembers(members []ast.Member) {
	i := sort.Search(len(members), func(i int) bool { return members[i].Bounds().End >= at.offset })
	for ; i < len(members) && members[i].Bounds().Start <= at.offset; i++ {
		at.enclose(members[i])
	}
}

func (at *cursorDeclarations) scope() *Scope {
	switch n := at.scoped.(type) {
	case *ast.Method:
		name := n.Name.Text(at.doc.source)
		return &Scope{Kind: ScopeMethod, Name: name, ClassFQN: at.scopeFQN, MethodName: name, StartLine: at.line(n.Name.Start), EndLine: at.endLine(n.Span)}
	case *ast.FunctionDecl:
		return &Scope{Kind: ScopeFunction, Name: n.Name.Text(at.doc.source), StartLine: at.line(n.Name.Start), EndLine: at.endLine(n.Span)}
	case *ast.Closure, *ast.ArrowFunction:
		span := n.Bounds()
		return &Scope{Kind: ScopeClosure, ClassFQN: at.scopeFQN, StartLine: at.line(span.Start), EndLine: at.endLine(span)}
	}
	return nil
}

func (at *cursorDeclarations) enterClass(name *ast.Identifier) {
	if name == nil {
		return
	}
	at.classFQN = at.doc.classFQN(at.ns, name)
	at.scoped = nil
}

func (d *Document) classFQN(ns *parser.NamespaceNode, name *ast.Identifier) string {
	if fqn, ok := d.fqns[name]; ok {
		return fqn
	}
	fqn := name.Text(d.source)
	if ns != nil && ns.Name != "" {
		fqn = ns.Name + "\\" + fqn
	}
	if d.fqns == nil {
		d.fqns = make(map[*ast.Identifier]string)
	}
	d.fqns[name] = fqn
	return fqn
}

func (at *cursorDeclarations) enterAnonymousClass() {
	anon := at.doc.file.AnonymousClassAt(at.pos.Line, at.pos.Character)
	if anon == nil || anon.FullName == at.classFQN {
		return
	}
	at.classFQN = anon.FullName
	at.scoped = nil
}

func (at *cursorDeclarations) line(offset uint32) int {
	line, _ := at.doc.offsets.Position(offset)
	return line
}

func (at *cursorDeclarations) endLine(span ast.Span) int {
	return at.line(max(span.End, span.Start+1) - 1)
}

func offsetOf(src string, lines ast.Lines, pos protocol.Position) uint32 {
	start := lines[pos.Line]
	end := uint32(len(src))
	if pos.Line+1 < len(lines) {
		end = lines[pos.Line+1] - 1
	}
	return min(start+uint32(max(pos.Character, 0)), end)
}

func importsBefore(uses []parser.UseNode, line, character int) []parser.UseNode {
	end := sort.Search(len(uses), func(i int) bool {
		return uses[i].StartLine > line || uses[i].StartLine == line && uses[i].StartCol > character
	})
	return uses[:end:end]
}
