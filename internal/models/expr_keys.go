package models

import (
	"github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/types"
)

func (r *FrameworkArrayResolver) Keys(res *resolve.Resolver, file *parser.FileNode, e ast.Expr) []types.ShapeField {
	if keys := shapeFields(res.NodeType(file, e)); len(keys) > 0 {
		return keys
	}
	v, ok := e.(*ast.Variable)
	if !ok {
		return r.valueKeys(res, file, e)
	}
	if value, ok := res.AssignedValue(file, v); ok {
		if keys := r.valueKeys(res, file, value); len(keys) > 0 {
			return keys
		}
	}
	return offsetWrites(file, v)
}

func shapeFields(rt resolve.ResolvedType) []types.ShapeField {
	fields := make([]types.ShapeField, 0, len(rt.Fields))
	for _, f := range rt.Fields {
		fields = append(fields, types.ShapeField{Key: f.Key, Type: f.Type.FullString(), Optional: f.Optional})
	}
	return fields
}

func (r *FrameworkArrayResolver) valueKeys(res *resolve.Resolver, file *parser.FileNode, value ast.Expr) []types.ShapeField {
	if r == nil {
		return nil
	}
	src := file.Source
	if call, ok := value.(*ast.MethodCall); ok {
		return r.ResolveMethodReturnKeys(res.NodeType(file, call.Object).BaseFQN(), ast.MethodName(src, call))
	}
	if r.framework != "laravel" {
		return nil
	}
	cfg, ok := laravel.ParseConfigCall(src, value)
	if !ok || !cfg.Repository && cfg.Key == "" {
		return nil
	}
	return r.ConfigKeys(cfg.Key)
}

// offsetWrites returns the keys written one by one to v ($v['k'] = …) in the
// function that v belongs to. An arrow function sees its parent's variables,
// and a closure those it imports with use, so the writes of the functions
// they capture from count too.
func offsetWrites(file *parser.FileNode, v *ast.Variable) []types.ShapeField {
	src := file.Source
	name := v.Bounds().Text(src)
	scopes := enclosingFunctions(file.Tree, v.Start)
	first := len(scopes) - 1
	for first > 0 && captures(scopes[first], name, src) {
		first--
	}
	var keys []types.ShapeField
	seen := make(map[string]bool)
	for _, body := range scopes[first:] {
		ast.Walk(body, func(n ast.Node) bool {
			if n != body && isFunctionLike(n) {
				return false
			}
			assign, ok := n.(*ast.Assign)
			if !ok || assign.Op != token.Equals {
				return true
			}
			dim, ok := assign.Target.(*ast.ArrayDimFetch)
			if !ok {
				return true
			}
			if target, ok := dim.Array.(*ast.Variable); !ok || target.Bounds().Text(src) != name {
				return true
			}
			if key, ok := ast.StringValue(dim.Dim, src); ok && !seen[key] {
				seen[key] = true
				keys = append(keys, types.ShapeField{Key: key})
			}
			return true
		})
	}
	return keys
}

// enclosingFunctions returns root and the function-like nodes around off,
// outermost first.
func enclosingFunctions(root ast.Node, off uint32) []ast.Node {
	found := []ast.Node{root}
	ast.Walk(root, func(n ast.Node) bool {
		span := n.Bounds()
		if off < span.Start || off > span.End {
			return false
		}
		if isFunctionLike(n) {
			found = append(found, n)
		}
		return true
	})
	return found
}

// captures reports whether fn takes the variable name from the function
// around it: an arrow function does unless a parameter shadows it, a closure
// when its use list names it.
func captures(fn ast.Node, name, src string) bool {
	switch f := fn.(type) {
	case *ast.ArrowFunction:
		for _, p := range f.Params {
			if p.Var != nil && p.Var.Bounds().Text(src) == name {
				return false
			}
		}
		return true
	case *ast.Closure:
		for _, u := range f.Uses {
			if u.Var != nil && u.Var.Bounds().Text(src) == name {
				return true
			}
		}
	}
	return false
}

func isFunctionLike(n ast.Node) bool {
	switch n.(type) {
	case *ast.FunctionDecl, *ast.Method, *ast.Closure, *ast.ArrowFunction:
		return true
	}
	return false
}
