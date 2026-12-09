package analyzer

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// constructorClass is what generating a constructor needs to know about a
// class: its properties, and where its first property and method are.
type constructorClass struct {
	nameLine       int
	properties     []constructorProperty
	methodLine     int
	hasConstructor bool
}

type constructorProperty struct {
	name       string
	typ        string
	line       int
	static     bool
	hasDefault bool
}

func (a *Analyzer) generateConstructorCodeAction(uri string, toks codeTokens, tree *ast.File, only []protocol.CodeActionKind, pos protocol.Position) *protocol.CodeAction {
	if tree == nil || !protocol.CodeActionRefactor.In(only) {
		return nil
	}

	decl, ok := classDeclNamedOnLine(toks, tree, pos.Line)
	if !ok {
		return nil
	}
	class := constructorClassOf(toks, decl)
	if class.hasConstructor {
		return nil
	}

	props := constructorEligibleProperties(class.properties)
	if len(props) == 0 {
		return nil
	}

	insertPos, ok := classBodyEnd(toks, decl)
	if !ok {
		return nil
	}

	memberIndent, indentUnit := constructorIndent(toks, class)
	newText := renderGeneratedConstructor(props, memberIndent, indentUnit)
	return &protocol.CodeAction{
		Title: "Generate Constructor",
		Kind:  protocol.CodeActionRefactor,
		Edit: &protocol.WorkspaceEdit{
			Changes: map[string][]protocol.TextEdit{
				uri: {{
					Range:   protocol.Range{Start: insertPos, End: insertPos},
					NewText: newText,
				}},
			},
		},
	}
}

// classDeclNamedOnLine finds the class whose name is on line, entering only
// the nodes that reach that line.
func classDeclNamedOnLine(toks codeTokens, tree *ast.File, line int) (*ast.ClassDecl, bool) {
	if line < 0 || line >= len(toks.lines) {
		return nil, false
	}
	start, end := toks.lines[line], uint32(toks.lineEnd(line))
	var found *ast.ClassDecl
	ast.Walk(tree, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		span := n.Bounds()
		if span.End < start || span.Start > end {
			return false
		}
		if decl, ok := n.(*ast.ClassDecl); ok && decl.Name != nil && start <= decl.Name.Start && decl.Name.Start <= end {
			found = decl
			return false
		}
		return true
	})
	return found, found != nil
}

func constructorClassOf(toks codeTokens, decl *ast.ClassDecl) constructorClass {
	class := constructorClass{nameLine: toks.lineOf(decl.Name.Start), methodLine: -1}
	for _, member := range decl.Members {
		switch m := member.(type) {
		case *ast.Method:
			if m.Name != nil && strings.EqualFold(m.Name.Text(toks.src), "__construct") {
				class.hasConstructor = true
			}
			if class.methodLine < 0 && m.Name != nil {
				class.methodLine = toks.lineOf(m.Name.Start)
			}
		case *ast.Property:
			static := false
			for _, mod := range m.Modifiers {
				static = static || mod.Kind == token.Static
			}
			typ := ""
			if m.Type != nil {
				typ = m.Type.Bounds().Text(toks.src)
			}
			for _, item := range m.Items {
				if item.Var == nil {
					continue
				}
				class.properties = append(class.properties, constructorProperty{
					name:       item.Var.Text(toks.src),
					typ:        typ,
					line:       toks.lineOf(item.Var.Start),
					static:     static,
					hasDefault: item.Default != nil,
				})
			}
		}
	}
	return class
}

func constructorEligibleProperties(properties []constructorProperty) []constructorProperty {
	eligible := make([]constructorProperty, 0, len(properties))
	for _, prop := range properties {
		if prop.static || prop.hasDefault {
			continue
		}
		eligible = append(eligible, prop)
	}
	return eligible
}

// classBodyEnd is where the class's closing brace is, found by matching the
// first brace after its name, so a class whose body is never closed has none.
func classBodyEnd(toks codeTokens, decl *ast.ClassDecl) (protocol.Position, bool) {
	i := sort.Search(len(toks.all), func(i int) bool { return toks.all[i].Start >= decl.Name.End })
	for ; i < len(toks.all); i++ {
		switch toks.all[i].Kind {
		case token.LeftBrace:
			end := lexer.MatchingClose(toks.all, i)
			if end < 0 {
				return protocol.Position{}, false
			}
			return toks.position(toks.all[end].Start), true
		case token.Semicolon:
			return protocol.Position{}, false
		}
	}
	return protocol.Position{}, false
}

func constructorIndent(toks codeTokens, class constructorClass) (memberIndent, indentUnit string) {
	classIndent := leadingWhitespace(toks.line(class.nameLine))
	memberIndent = leadingWhitespace(toks.line(class.properties[0].line))
	if memberIndent == "" && class.methodLine >= 0 {
		memberIndent = leadingWhitespace(toks.line(class.methodLine))
	}

	indentUnit = "    "
	if strings.HasPrefix(memberIndent, classIndent) && len(memberIndent) > len(classIndent) {
		indentUnit = memberIndent[len(classIndent):]
	}
	if memberIndent == "" {
		if strings.Contains(classIndent, "\t") {
			indentUnit = "\t"
		}
		memberIndent = classIndent + indentUnit
	}
	return memberIndent, indentUnit
}

// renderGeneratedConstructor writes the constructor on its own lines. It goes
// before the class's closing brace, after at least one property.
func renderGeneratedConstructor(props []constructorProperty, memberIndent, indentUnit string) string {
	var b strings.Builder
	b.WriteByte('\n')

	b.WriteString(memberIndent)
	b.WriteString("public function __construct(")
	for i, prop := range props {
		if i > 0 {
			b.WriteString(", ")
		}
		if prop.typ != "" {
			b.WriteString(prop.typ)
			b.WriteByte(' ')
		}
		b.WriteString(prop.name)
	}
	b.WriteString(")\n")
	b.WriteString(memberIndent)
	b.WriteString("{\n")

	bodyIndent := memberIndent + indentUnit
	for _, prop := range props {
		name := strings.TrimPrefix(prop.name, "$")
		b.WriteString(bodyIndent)
		b.WriteString("$this->")
		b.WriteString(name)
		b.WriteString(" = ")
		b.WriteString(prop.name)
		b.WriteString(";\n")
	}

	b.WriteString(memberIndent)
	b.WriteString("}\n")
	return b.String()
}
