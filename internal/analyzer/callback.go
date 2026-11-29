package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func callbackMethod(r *resolve.Resolver, ctx *sourcectx.NameContext, source string) (resolve.ResolvedType, *symbols.Symbol) {
	owner := callbackOwner(r, ctx, source)
	if owner.BaseFQN() == "" {
		return owner, nil
	}
	return owner, r.AccessedMemberOn(owner, ctx.SymbolText, resolve.CallAccess)
}

func callbackOwner(r *resolve.Resolver, ctx *sourcectx.NameContext, source string) resolve.ResolvedType {
	callback := ctx.Callback
	if callback.Class == "" {
		return r.ChainType(callback.Object, source, ctx.Position, ctx.File)
	}
	if fqn, ok := r.ClassKeywordFQN(callback.Class, ctx.Position, ctx.File); ok {
		return resolve.ResolvedType{FQN: fqn}
	}
	return resolve.ResolvedType{FQN: r.ResolveClassName(callback.Class, ctx.File)}
}
