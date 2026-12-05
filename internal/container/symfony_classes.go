package container

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	asAliasFQN = `Symfony\Component\DependencyInjection\Attribute\AsAlias`
	whenFQN    = `Symfony\Component\DependencyInjection\Attribute\When`
	whenNotFQN = `Symfony\Component\DependencyInjection\Attribute\WhenNot`
)

func (ca *ContainerAnalyzer) parseSymfonyClasses(path string, content string) []part {
	uri := symbols.PathToURI(path)
	calls := newConfigCalls(content, ca.index.GrammarOf(uri))
	conditions, parts := calls.classAttributes(path)
	var always classBindings
	var conditional []part
	for i, cls := range calls.file.Classes {
		interfaces := calls.interfacesOf(cls)
		bindings := make(classBindings, 0, 1+len(interfaces))
		bindings = append(bindings, ServiceBinding{Abstract: cls.FullName, Concrete: cls.FullName, Singleton: true, Source: path, DefinitionURI: uri})
		for _, iface := range interfaces {
			bindings = append(bindings, ServiceBinding{Abstract: iface, Concrete: cls.FullName, Singleton: true, Source: path, DefinitionURI: uri})
		}
		if w, ok := conditions[i]; ok {
			conditional = append(conditional, part{phase: phaseSymfonyClass, when: w, contribution: bindings})
			continue
		}
		always = append(always, bindings...)
	}
	if len(always) > 0 {
		parts = append(parts, part{phase: phaseSymfonyClass, contribution: always})
	}
	return append(parts, conditional...)
}

func (c configCalls) interfacesOf(cls parser.ClassNode) []string {
	interfaces := make([]string, len(cls.Implements))
	for i, iface := range cls.Implements {
		interfaces[i] = parser.ResolveImportedName(iface, c.file.Namespace, c.file.Uses, "class")
	}
	return interfaces
}

func (c configCalls) classAttributes(path string) (map[int]when, []part) {
	var (
		conditions map[int]when
		always     attributeAliases
		parts      []part
	)
	ast.Walk(c.tree, func(n ast.Node) bool {
		decl, ok := n.(*ast.ClassDecl)
		if !ok || decl.Name == nil {
			return true
		}
		i, ok := c.classAt(decl.Name.Start)
		if !ok {
			return true
		}
		cls := &c.file.Classes[i]
		classWhen := c.whenAttributes(decl.Attrs)
		if !classWhen.always() {
			if conditions == nil {
				conditions = make(map[int]when)
			}
			conditions[i] = classWhen
		}
		for _, group := range decl.Attrs {
			for _, attr := range group.Attrs {
				if !c.isAttribute(attr, asAliasFQN) {
					continue
				}
				id, aliasWhen := c.asAlias(attr, cls)
				if id == "" {
					continue
				}
				def := serviceDefinition{id: id, source: path, at: c.position(attr), class: cls.FullName, alias: cls.FullName}
				if w := classWhen.and(aliasWhen); !w.always() {
					parts = append(parts, part{phase: phaseSymfonyAttributeAlias, when: w, contribution: attributeAliases{def}})
					continue
				}
				always = append(always, def)
			}
		}
		return true
	})
	if len(always) > 0 {
		parts = slices.Insert(parts, 0, part{phase: phaseSymfonyAttributeAlias, contribution: always})
	}
	return conditions, parts
}

func (c configCalls) asAlias(attr *ast.Attribute, cls *parser.ClassNode) (string, when) {
	if target := c.argument(attr.Args, "target", 3); target != nil && !c.isNull(target) {
		return "", when{}
	}
	var w when
	if envs := c.argument(attr.Args, "when", 2); envs != nil {
		w = c.environments(envs)
	}
	id := c.argument(attr.Args, "id", 0)
	if id != nil && !c.isNull(id) {
		return c.serviceName(id), w
	}
	interfaces := c.interfacesOf(*cls)
	if cls.Extends != "" || len(interfaces) != 1 {
		return "", when{}
	}
	return interfaces[0], w
}

func (c configCalls) environments(e ast.Expr) when {
	if env, ok := ast.StringValue(e, c.src); ok {
		return onlyIn(env)
	}
	array, ok := e.(*ast.Array)
	if !ok {
		return never
	}
	envs := make([]string, 0, len(array.Items))
	for _, item := range array.Items {
		if item == nil || item.Unpack {
			return never
		}
		env, ok := ast.StringValue(item.Value, c.src)
		if !ok {
			return never
		}
		envs = append(envs, env)
	}
	if len(envs) == 0 {
		return when{}
	}
	return onlyIn(envs...)
}

func (c configCalls) whenAttributes(groups []*ast.AttributeGroup) when {
	var in, out []string
	for _, group := range groups {
		for _, attr := range group.Attrs {
			var list *[]string
			switch {
			case c.isAttribute(attr, whenFQN):
				list = &in
			case c.isAttribute(attr, whenNotFQN):
				list = &out
			default:
				continue
			}
			env, ok := ast.StringValue(c.argument(attr.Args, "env", 0), c.src)
			if !ok {
				return never
			}
			*list = append(*list, env)
		}
	}
	switch {
	case len(in) > 0 && len(out) > 0:
		return never
	case len(in) > 0:
		return onlyIn(in...)
	case len(out) > 0:
		return notIn(out...)
	}
	return when{}
}

func (c configCalls) configuratorWhen() when {
	w, _ := c.returnedWhen(c.tree.Stmts)
	return w
}

func (c configCalls) returnedWhen(stmts []ast.Stmt) (when, bool) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Namespace:
			if w, ok := c.returnedWhen(stmt.Stmts); ok {
				return w, true
			}
		case *ast.Return:
			switch fn := stmt.Value.(type) {
			case *ast.Closure:
				return c.whenAttributes(fn.Attrs), true
			case *ast.ArrowFunction:
				return c.whenAttributes(fn.Attrs), true
			}
			return when{}, true
		}
	}
	return when{}, false
}

func (c configCalls) isAttribute(attr *ast.Attribute, fqn string) bool {
	if attr.Name == nil {
		return false
	}
	line, col := c.lines.Position(attr.Name.Start)
	return strings.EqualFold(c.file.NamespaceAt(line, col).ResolveClassName(c.text(attr.Name)), fqn)
}

func (c configCalls) classAt(offset uint32) (int, bool) {
	line, col := c.lines.Position(offset)
	for i := range c.file.Classes {
		if cls := &c.file.Classes[i]; cls.StartLine == line && cls.StartCol == col {
			return i, true
		}
	}
	return 0, false
}
