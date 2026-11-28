package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func callbackMethod(r *resolve.Resolver, ctx *sourcectx.NameContext) (resolve.ResolvedType, *symbols.Symbol) {
	owner := callbackOwner(r, ctx)
	if owner.BaseFQN() == "" {
		return owner, nil
	}
	return owner, r.AccessedMemberOn(owner, ctx.SymbolText, resolve.CallAccess)
}

func callbackOwner(r *resolve.Resolver, ctx *sourcectx.NameContext) resolve.ResolvedType {
	callback := ctx.Callback
	if callback.Class == "" {
		object := callbackObject(ctx.File, ctx.Offset)
		if object == nil {
			return resolve.ResolvedType{}
		}
		return r.NodeType(ctx.File, object)
	}
	if fqn, ok := r.ClassKeywordFQN(callback.Class, ctx.Position, ctx.File); ok {
		return resolve.ResolvedType{FQN: fqn}
	}
	return resolve.ResolvedType{FQN: r.ResolveClassName(callback.Class, ctx.File)}
}

func callbackObject(file *parser.FileNode, off uint32) ast.Expr {
	var object ast.Expr
	ast.Walk(file.Tree, func(n ast.Node) bool {
		span := n.Bounds()
		if off < span.Start || off > span.End {
			return false
		}
		if array, ok := n.(*ast.Array); ok && len(array.Items) >= 2 && array.Items[0] != nil {
			object = array.Items[0].Value
		}
		return true
	})
	return object
}
