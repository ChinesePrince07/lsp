package parser

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
)

func ResolveImportedName(name, namespace string, uses []UseNode, kind string) string {
	if name == "" {
		return ""
	}
	if fqn, ok := strings.CutPrefix(name, "\\"); ok {
		return fqn
	}
	if fqn, ok := namespaceRelative(name, namespace); ok {
		return fqn
	}
	first, rest, qualified := strings.Cut(name, "\\")
	for _, u := range uses {
		if u.Kind != kind || !strings.EqualFold(u.Alias, first) {
			continue
		}
		if qualified {
			return u.FullName + "\\" + rest
		}
		return u.FullName
	}
	if namespace != "" {
		return namespace + "\\" + name
	}
	return name
}

// ResolveClassName resolves a class name written in the namespace block,
// through the block's namespace and imports.
func (ns *NamespaceNode) ResolveClassName(name string) string {
	if ns == nil {
		return ResolveImportedName(name, "", nil, "class")
	}
	return ResolveImportedName(name, ns.Name, ns.Uses, "class")
}

func namespaceRelative(name, namespace string) (string, bool) {
	const keyword = "namespace"
	if len(name) <= len(keyword) || !strings.EqualFold(name[:len(keyword)], keyword) {
		return "", false
	}
	rest, ok := strings.CutPrefix(strings.TrimLeft(name[len(keyword):], " \t\r\n"), "\\")
	if !ok {
		return "", false
	}
	rest = strings.TrimLeft(rest, " \t\r\n")
	if namespace == "" {
		return rest, true
	}
	return namespace + "\\" + rest, true
}

func DeclaredClasses(src string, tree *ast.File) map[string]*ast.ClassDecl {
	classes := map[string]*ast.ClassDecl{}
	namespace := ""
	var visit func(stmts []ast.Stmt)
	visit = func(stmts []ast.Stmt) {
		for _, stmt := range stmts {
			switch n := stmt.(type) {
			case *ast.Namespace:
				namespace = ""
				if n.Name != nil {
					namespace = n.Name.Bounds().Text(src)
				}
				visit(n.Stmts)
			case *ast.ClassDecl:
				if n.Name != nil {
					classes[ResolveImportedName(n.Name.Bounds().Text(src), namespace, nil, "class")] = n
				}
			}
		}
	}
	visit(tree.Stmts)
	return classes
}
