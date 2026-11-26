package checks

import (
	"cmp"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

type referenceKind uint8

const (
	referenceUse referenceKind = iota
	referenceAttribute
	referenceTypeTest
)

type classReference struct {
	name *ast.Name
	kind referenceKind
}

type functionCall struct {
	name      *ast.Name
	args      *ast.ArgList
	statement bool
}

type memberReference struct {
	owner     ast.Expr
	name      *ast.IdentifierExpr
	args      *ast.ArgList
	static    bool
	presence  bool
	statement bool
}

func (m memberReference) call() bool {
	return m.args != nil
}

type references struct {
	classes       []classReference
	calls         []functionCall
	constructions []functionCall
	constants     []*ast.Name
	members       []memberReference
	closures      []ast.Span
}

func collectReferences(tree *ast.File) *references {
	refs := &references{}
	named := map[*ast.ConstFetch]bool{}
	present := map[ast.Expr]bool{}
	statements := map[ast.Expr]bool{}
	member := func(n ast.Expr, owner, name ast.Expr, args *ast.ArgList, static bool) {
		if id, ok := name.(*ast.IdentifierExpr); ok {
			refs.members = append(refs.members, memberReference{owner: owner, name: id, args: args, static: static, presence: present[n], statement: statements[n]})
		}
	}
	class := func(e ast.Expr, kind referenceKind) {
		if c, ok := e.(*ast.ConstFetch); ok {
			named[c] = true
			if c.Name != nil {
				refs.classes = append(refs.classes, classReference{name: c.Name, kind: kind})
			}
		}
	}
	classes := func(kind referenceKind, names ...*ast.Name) {
		for _, n := range names {
			if n != nil {
				refs.classes = append(refs.classes, classReference{name: n, kind: kind})
			}
		}
	}
	ast.Walk(tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ExprStmt:
			statements[n.Expr] = true
		case *ast.Closure:
			refs.closures = append(refs.closures, n.Span)
		case *ast.ArrowFunction:
			refs.closures = append(refs.closures, n.Span)
		case *ast.Isset:
			for _, v := range n.Vars {
				markPresence(present, v)
			}
		case *ast.Unset:
			for _, v := range n.Vars {
				markPresence(present, v)
			}
		case *ast.Empty:
			markPresence(present, n.Operand)
		case *ast.Binary:
			if n.Op == token.Coalesce {
				markPresence(present, n.Left)
			}
		case *ast.Assign:
			if n.Op == token.CoalesceEqual {
				present[n.Target] = true
			}
		case *ast.PropertyFetch:
			member(n, n.Object, n.Name, nil, false)
		case *ast.MethodCall:
			member(n, n.Object, n.Name, n.Args, false)
		case *ast.ClassConstFetch:
			member(n, n.Class, n.Name, nil, true)
			class(n.Class, referenceUse)
		case *ast.StaticCall:
			member(n, n.Class, n.Name, n.Args, true)
			class(n.Class, referenceUse)
		case *ast.Call:
			if c, ok := n.Callee.(*ast.ConstFetch); ok {
				named[c] = true
				if c.Name != nil && c.Name.Kind != token.Static {
					refs.calls = append(refs.calls, functionCall{name: c.Name, args: n.Args, statement: statements[n]})
				}
			}
		case *ast.ConstFetch:
			if !named[n] && n.Name != nil {
				refs.constants = append(refs.constants, n.Name)
			}
		case *ast.New:
			class(n.Class, referenceUse)
			if c, ok := n.Class.(*ast.ConstFetch); ok && c.Name != nil && c.Name.Kind != token.Static && n.Args != nil {
				refs.constructions = append(refs.constructions, functionCall{name: c.Name, args: n.Args})
			}
		case *ast.InstanceOf:
			class(n.Class, referenceTypeTest)
		case *ast.StaticPropertyFetch:
			class(n.Class, referenceUse)
		case *ast.Catch:
			classes(referenceTypeTest, n.Types...)
		case *ast.ClassDecl:
			classes(referenceUse, n.Extends)
			classes(referenceUse, n.Implements...)
		case *ast.InterfaceDecl:
			classes(referenceUse, n.Extends...)
		case *ast.EnumDecl:
			classes(referenceUse, n.Implements...)
		case *ast.Attribute:
			if n.Name != nil {
				refs.classes = append(refs.classes, classReference{name: n.Name, kind: referenceAttribute})
			}
		}
		return true
	})
	slices.SortStableFunc(refs.members, func(a, b memberReference) int { return cmp.Compare(a.name.Start, b.name.Start) })
	slices.SortStableFunc(refs.classes, func(a, b classReference) int { return cmp.Compare(a.name.Start, b.name.Start) })
	return refs
}

func markPresence(present map[ast.Expr]bool, e ast.Expr) {
	for e != nil {
		present[e] = true
		switch n := e.(type) {
		case *ast.PropertyFetch:
			e = n.Object
		case *ast.ArrayDimFetch:
			e = n.Array
		default:
			return
		}
	}
}
