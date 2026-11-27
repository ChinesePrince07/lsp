package resolve

import (
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type syntaxTree struct {
	root      *ast.File
	src       string
	grammar   token.Version
	lines     ast.Lines
	assigns   map[uint32]assignment
	foreaches []*ast.Foreach
	stmtDoc   ast.Span

	firstVarDocEnd func() map[string]uint32
}

type assignment struct {
	name  string
	value ast.Expr
	doc   ast.Span
	path  []string
}

func newSyntaxTree(src string, tree *ast.File) *syntaxTree {
	t := &syntaxTree{root: tree, src: src, grammar: tree.Version, lines: ast.NewLines(src), assigns: make(map[uint32]assignment)}
	t.firstVarDocEnd = sync.OnceValue(t.namedVarDocs)
	ast.Walk(tree, t.collect)
	return t
}

func (t *syntaxTree) namedVarDocs() map[string]uint32 {
	ends := make(map[string]uint32)
	for _, d := range t.root.Docs {
		text := t.text(d.Doc)
		if !strings.Contains(text, "var") {
			continue
		}
		for _, v := range parser.ParseDocBlock(text).Vars {
			if _, seen := ends[v.Name]; v.Name != "" && !seen {
				ends[v.Name] = d.Doc.End
			}
		}
	}
	return ends
}

func (r *Resolver) syntaxTree(lines []string, file *parser.FileNode) *syntaxTree {
	return r.fileOfLines(lines).syntaxTree(file)
}

func (f *fileState) syntaxTree(file *parser.FileNode) *syntaxTree {
	f.treeMu.Lock()
	defer f.treeMu.Unlock()
	if f.tree != nil && f.tree.grammar == file.Grammar {
		return f.tree
	}
	tree := file.Tree
	if tree == nil || file.Source != f.source {
		tree = parser.ParseTree(f.source, file.Grammar)
	}
	f.tree = newSyntaxTree(f.source, tree)
	return f.tree
}

func (t *syntaxTree) collect(n ast.Node) bool {
	if s, ok := n.(ast.Stmt); ok {
		t.stmtDoc = ast.Span{}
		switch s.(type) {
		case *ast.ExprStmt, *ast.Static:
			t.stmtDoc, _ = t.root.DocBefore(s.Bounds().Start)
		}
	}
	switch n := n.(type) {
	case *ast.Foreach:
		t.foreaches = append(t.foreaches, n)
	case *ast.Assign:
		switch v := n.Target.(type) {
		case *ast.Variable:
			if n.Op == token.Equals || n.Op == token.CoalesceEqual {
				t.assigns[v.Start] = assignment{name: t.text(v), value: n.Value, doc: t.stmtDoc}
			}
		case *ast.List, *ast.Array:
			t.eachDestructured(n.Target, nil, func(target *ast.Variable, path []string) {
				t.assigns[target.Start] = assignment{name: t.text(target), value: n.Value, doc: t.stmtDoc, path: path}
			})
		}
	case *ast.Static:
		if len(n.Vars) > 0 && n.Vars[0].Default != nil {
			t.assigns[n.Start] = assignment{name: t.text(n.Vars[0].Var), value: n.Vars[0].Default, doc: t.stmtDoc}
		}
		for _, v := range n.Vars {
			if v.Default != nil {
				t.assigns[v.Var.Start] = assignment{name: t.text(v.Var), value: v.Default, doc: t.stmtDoc}
			}
		}
	}
	return true
}

func (t *syntaxTree) eachDestructured(pattern ast.Expr, path []string, f func(v *ast.Variable, path []string)) {
	var items []*ast.ArrayItem
	switch n := pattern.(type) {
	case *ast.List:
		items = n.Items
	case *ast.Array:
		items = n.Items
	default:
		return
	}
	for i, item := range items {
		if item == nil || item.Value == nil {
			continue
		}
		key := itoa(i)
		if item.Key != nil {
			key = t.text(item.Key)
		}
		at := append(path[:len(path):len(path)], key)
		if v, ok := item.Value.(*ast.Variable); ok {
			f(v, at)
			continue
		}
		t.eachDestructured(item.Value, at, f)
	}
}

func (t *syntaxTree) text(n ast.Node) string {
	return n.Bounds().Text(t.src)
}

func (t *syntaxTree) offset(p textpos.Position) uint32 {
	end := uint32(len(t.src))
	if p.Line >= len(t.lines) {
		return end
	}
	if p.Line+1 < len(t.lines) {
		end = t.lines[p.Line+1] - 1
	}
	return min(t.lines[p.Line]+uint32(p.Character), end)
}

func (t *syntaxTree) assignmentAt(off uint32, name string) (assignment, bool) {
	a, ok := t.assigns[off]
	return a, ok && a.name == name
}

func (t *syntaxTree) assignmentStartingLine(line int, name string) (assignment, bool) {
	return t.assignmentAt(t.indented(t.offset(textpos.Position{Line: line})), name)
}

func (t *syntaxTree) indented(lineStart uint32) uint32 {
	off := lineStart
	for int(off) < len(t.src) && (t.src[off] == ' ' || t.src[off] == '\t') {
		off++
	}
	return off
}

type assignedValue struct {
	expr     ast.Expr
	called   bool
	declared ast.Type
	path     []string
}

func (t *syntaxTree) valueOf(a assignment) assignedValue {
	v := t.reduce(a.value)
	v.path = a.path
	return v
}

func (t *syntaxTree) reduce(e ast.Expr) assignedValue {
	switch n := e.(type) {
	case *ast.Assign:
		if n.Op == token.Equals {
			return t.reduce(n.Value)
		}
	case *ast.Binary:
		switch {
		case n.Op == token.Pipe:
			return t.pipeStage(n.Right)
		case n.Op == token.Coalesce && isThrow(n.Right):
			return t.reduce(n.Left)
		}
	case *ast.Ternary:
		if n.Then == nil && isThrow(n.Else) {
			return t.reduce(n.Cond)
		}
	case *ast.Clone:
		if n.Operand != nil {
			return t.reduce(n.Operand)
		}
		if len(n.Args.Args) > 0 && n.Args.Args[0].Value != nil {
			return t.reduce(n.Args.Args[0].Value)
		}
	}
	return assignedValue{expr: e}
}

func (t *syntaxTree) pipeStage(stage ast.Expr) assignedValue {
	switch n := stage.(type) {
	case *ast.ArrowFunction:
		if n.ReturnType != nil {
			return assignedValue{declared: n.ReturnType}
		}
		return t.reduce(n.Body)
	case *ast.Closure:
		if n.ReturnType != nil {
			return assignedValue{declared: n.ReturnType}
		}
	}
	if args := callArgs(stage); args != nil && isFirstClassCallable(args) {
		return assignedValue{expr: stage, called: true}
	}
	return assignedValue{expr: stage}
}

func isThrow(e ast.Expr) bool {
	_, ok := e.(*ast.Throw)
	return ok
}

func callArgs(e ast.Expr) *ast.ArgList {
	switch n := e.(type) {
	case *ast.Call:
		return n.Args
	case *ast.MethodCall:
		return n.Args
	case *ast.StaticCall:
		return n.Args
	}
	return nil
}

func isFirstClassCallable(args *ast.ArgList) bool {
	return args.RestPlaceholder && len(args.Args) == 0
}

func (t *syntaxTree) callArgList(args *ast.ArgList) []CallArg {
	if args == nil {
		return nil
	}
	out := make([]CallArg, 0, len(args.Args)+1)
	for _, a := range args.Args {
		arg := CallArg{Spread: a.Unpack, node: a.Value, tree: t}
		arg.Expr = "?"
		if !a.Placeholder {
			arg.Expr = t.text(a.Value)
		}
		if a.Name != nil {
			arg.Name = t.text(a.Name)
		}
		out = append(out, arg)
	}
	if args.RestPlaceholder {
		out = append(out, CallArg{Spread: true, tree: t})
	}
	return out
}

func spreadOnlyVariable(t *syntaxTree, arr *ast.Array) string {
	if len(arr.Items) == 0 {
		return ""
	}
	for _, item := range arr.Items {
		if item == nil || !item.Unpack || item.Key != nil {
			return ""
		}
		if _, ok := item.Value.(*ast.Variable); !ok {
			return ""
		}
	}
	return t.text(arr.Items[0].Value)
}

func isMemberChain(e ast.Expr) bool {
	for {
		switch n := e.(type) {
		case *ast.MethodCall, *ast.PropertyFetch, *ast.StaticCall, *ast.StaticPropertyFetch, *ast.ClassConstFetch:
			return true
		case *ast.ArrayDimFetch:
			e = n.Array
		case *ast.Call:
			e = n.Callee
		default:
			return false
		}
	}
}

func (t *syntaxTree) namespaceAt(file *parser.FileNode, n ast.Node) *parser.NamespaceNode {
	return file.NamespaceAt(t.lines.Position(n.Bounds().Start))
}

func (t *syntaxTree) closureAt(off uint32) (closureNode, ast.Span, bool) {
	path := t.path(off)
	for i := len(path) - 1; i >= 0; i-- {
		var c closureNode
		switch n := path[i].(type) {
		case *ast.Closure:
			c = closureOf(n)
		case *ast.ArrowFunction:
			c = arrowOf(n)
		default:
			continue
		}
		return c, t.closureDoc(path[:i+1]), true
	}
	return closureNode{}, ast.Span{}, false
}

func (t *syntaxTree) closureDoc(path []ast.Node) ast.Span {
	if doc, ok := t.root.DocBefore(path[len(path)-1].Bounds().Start); ok {
		return doc
	}
	for i := len(path) - 2; ; i-- {
		switch n := path[i].(type) {
		case ast.Stmt:
			doc, _ := t.root.DocBefore(n.Bounds().Start)
			return doc
		case ast.Member, *ast.File:
			return ast.Span{}
		}
	}
}
