package container

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

var (
	ResolvingFunctions = []string{"app", "resolve"}
	ResolvingMethods   = []string{"get", "make"}
)

const (
	configBinding    = "config"
	configRepository = `Illuminate\Config\Repository`
)

// containerTypes are the types whose get and make resolve from the
// container; get or make on any other class is that class's own method.
var containerTypes = []string{
	`Illuminate\Contracts\Container\Container`,
	`Illuminate\Container\Container`,
	`Illuminate\Foundation\Application`,
	`Psr\Container\ContainerInterface`,
	`Symfony\Component\DependencyInjection\ContainerInterface`,
}

type Abstract struct {
	Name  string
	Class bool
}

func NewEngine(index *symbols.Index, ca *ContainerAnalyzer) *resolve.Engine {
	e := resolve.NewEngine(index)
	if ca != nil {
		e.ContainerCall = ca.CallType
	}
	return e
}

func (ca *ContainerAnalyzer) CallType(r *resolve.Resolver, src string, file *parser.FileNode, call ast.Expr) (resolve.ResolvedType, bool) {
	if cfg, ok := laravel.ParseConfigCall(src, call); ok {
		return ca.configType(cfg)
	}
	args := ResolvingArgs(src, call)
	if args == nil || len(args.Args) == 0 {
		return resolve.ResolvedType{}, false
	}
	if m, ok := call.(*ast.MethodCall); ok && !ca.mayBeContainer(r.ReceiverNodeType(file, m.Object)) {
		return resolve.ResolvedType{}, false
	}
	abstract, ok := AbstractOf(r, src, file, args.Args[0].Value)
	if !ok {
		return resolve.ResolvedType{}, false
	}
	if binding := ca.ResolveDependency(abstract.Name); binding != nil {
		if binding.Concrete == binding.Abstract && !ca.isClass(binding.Concrete) {
			return resolve.ResolvedType{}, true
		}
		return resolve.ResolvedType{FQN: binding.Concrete}, true
	}
	if ca.isClass(abstract.Name) {
		return resolve.ResolvedType{FQN: abstract.Name}, true
	}
	return resolve.ResolvedType{}, false
}

func ResolvingArgs(src string, call ast.Expr) *ast.ArgList {
	switch n := call.(type) {
	case *ast.Call:
		if slices.Contains(ResolvingFunctions, ast.FunctionName(src, n)) {
			return n.Args
		}
	case *ast.MethodCall:
		if slices.Contains(ResolvingMethods, ast.MethodName(src, n)) {
			return n.Args
		}
	}
	return nil
}

// mayBeContainer reports whether a receiver of type rt may be the
// container: its type is unknown, or a part of it is a container type, a
// class that implements one, or a class the index doesn't know.
func (ca *ContainerAnalyzer) mayBeContainer(rt resolve.ResolvedType) bool {
	if rt.IsEmpty() {
		return true
	}
	for _, part := range rt.Parts() {
		fqn := part.BaseFQN()
		switch strings.ToLower(fqn) {
		case "", "mixed", "object":
			return true
		}
		if ca.index.Lookup(fqn) == nil {
			return true
		}
		for _, container := range containerTypes {
			if ca.index.IsSubtypeOf(fqn, container) {
				return true
			}
		}
	}
	return false
}

func (ca *ContainerAnalyzer) isClass(name string) bool {
	sym := ca.index.Lookup(name)
	return sym != nil && sym.IsClassLike()
}

func (ca *ContainerAnalyzer) configType(cfg laravel.ConfigCall) (resolve.ResolvedType, bool) {
	if !cfg.Repository {
		return resolve.ResolvedType{}, true
	}
	if binding := ca.ResolveDependency(configBinding); binding != nil {
		return resolve.ResolvedType{FQN: binding.Concrete}, true
	}
	return resolve.ResolvedType{FQN: configRepository}, true
}

func AbstractOf(r *resolve.Resolver, src string, file *parser.FileNode, e ast.Expr) (Abstract, bool) {
	if value, ok := ast.StringValue(e, src); ok {
		return Abstract{Name: value}, value != ""
	}
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok || !strings.EqualFold(fetch.Name.Bounds().Text(src), "class") {
		return Abstract{}, false
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok {
		return Abstract{}, false
	}
	return Abstract{Name: r.ResolveClassNameLoose(class.Bounds().Text(src), file), Class: true}, true
}
