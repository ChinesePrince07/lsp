package checks

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// UnreachableCodeRule detects statements after unconditional return, throw,
// exit/die, continue, or break within the same block scope.
type UnreachableCodeRule struct {
	// Shared, when set, shares the file's parse with the other rules.
	Shared *Shared
}

func (r *UnreachableCodeRule) Codes() []rule.Code { return []rule.Code{rule.UnreachableCode} }

// Check looks into the bodies of functions and of the methods of named
// classes, traits and enums, with everything nested in them: closures,
// functions and anonymous classes. Code at the top level of a file isn't
// checked.
func (r *UnreachableCodeRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if file == nil {
		return nil
	}
	scan := &unreachableScan{syntax: r.Shared.tree(source, file.Grammar)}
	ast.Walk(scan.syntax.tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FunctionDecl:
			if n.Body != nil {
				scan.node(n.Body)
			}
			return false
		case *ast.ClassDecl:
			if n.Name != nil {
				scan.methods(n.Members)
				return false
			}
		case *ast.TraitDecl:
			scan.methods(n.Members)
			return false
		case *ast.EnumDecl:
			scan.methods(n.Members)
			return false
		}
		return true
	})
	return scan.findings
}

type unreachableScan struct {
	syntax   *fileSyntax
	findings []Finding
}

func (u *unreachableScan) methods(members []ast.Member) {
	for _, m := range members {
		if m, ok := m.(*ast.Method); ok && m.Body != nil {
			u.node(m.Body)
		}
	}
}

// node checks every statement list in n.
func (u *unreachableScan) node(n ast.Node) {
	switch n := n.(type) {
	case *ast.Block:
		u.statements(n.Stmts)
		return
	case *ast.Case:
		if n.Cond != nil {
			u.node(n.Cond)
		}
		u.statements(n.Stmts)
		return
	}
	ast.Children(n, u.node)
}

// statements reports the statements of a block, or of a switch case, that
// follow one that always leaves it, up to a goto label, which can be jumped
// to. What it reports isn't looked into further: it is all unreachable.
func (u *unreachableScan) statements(stmts []ast.Stmt) {
	for i := 0; i < len(stmts); i++ {
		u.node(stmts[i])
		if !leavesBlock(stmts[i]) {
			continue
		}
		end := i + 1
		for end < len(stmts) && !isLabel(stmts[end]) {
			end++
		}
		if end > i+1 {
			u.findings = append(u.findings, u.syntax.at(ast.Span{Start: stmts[i+1].Bounds().Start, End: stmts[end-1].Bounds().End}, Finding{
				Severity: rule.SeverityWarning,
				Code:     rule.UnreachableCode,
				Message:  "Unreachable code detected",
			}))
		}
		i = end - 1
	}
}

// leavesBlock reports whether a statement always leaves its block: return,
// break, continue, or a throw, exit or die of its own. `$a ?? throw $e;`
// doesn't.
func leavesBlock(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Return, *ast.Break, *ast.Continue:
		return true
	case *ast.ExprStmt:
		switch e := s.Expr.(type) {
		case *ast.Throw, *ast.Exit:
			return !e.Parenthesized() && e.Bounds().Start == s.Start
		}
	}
	return false
}

func isLabel(s ast.Stmt) bool {
	_, ok := s.(*ast.Label)
	return ok
}
