package completion

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/phparray"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// arrayKeyContext holds the parsed context for array key completion.
type arrayKeyContext struct {
	VarName    string
	AccessKeys []string
	Partial    string
	Quote      string
}

func arrayKeyContextOf(src string, dim ast.StringDim) (*arrayKeyContext, bool) {
	v, ok := dim.Base.(*ast.Variable)
	if !ok {
		return nil, false
	}
	return &arrayKeyContext{VarName: v.Bounds().Text(src), AccessKeys: dim.Keys, Partial: dim.Partial, Quote: dim.Quote}, true
}

func (p *Provider) completeArrayKeys(source string, pos protocol.Position, ctx *arrayKeyContext, file *parser.FileNode) []protocol.CompletionItem {
	keys := p.resolveArrayKeysFromType(p.engine.Resolver(), source, pos, ctx.VarName, file)
	if len(keys) == 0 {
		keys = scanLiteralArrayKeys(source, pos, ctx.VarName)
	}

	for _, accessKey := range ctx.AccessKeys {
		var nestedType string
		for _, f := range keys {
			if f.Key == accessKey {
				nestedType = f.Type
				break
			}
		}
		if nestedType == "" {
			return nil
		}
		keys = types.ParseArrayShape(nestedType)
		if len(keys) == 0 {
			return nil
		}
	}

	if len(keys) == 0 {
		return nil
	}

	q := "'"
	if ctx.Quote == "\"" {
		q = "\""
	}

	var items []protocol.CompletionItem
	lpartial := strings.ToLower(ctx.Partial)
	for _, k := range keys {
		if k.Key == "" {
			continue
		}
		if lpartial != "" && !strings.HasPrefix(strings.ToLower(k.Key), lpartial) {
			continue
		}
		detail := k.Type
		if k.Optional {
			detail += " (optional)"
		}

		insertText := k.Key
		if ctx.Quote == "" {
			insertText = q + k.Key + q
		}

		sortText := "0" + k.Key
		if k.Optional {
			sortText = "1" + k.Key
		}

		items = append(items, protocol.CompletionItem{
			Label:      k.Key,
			Kind:       protocol.CompletionItemKindProperty,
			Detail:     detail,
			InsertText: insertText,
			SortText:   sortText,
		})
	}
	return items
}

func (p *Provider) resolveArrayKeysFromType(r *resolve.Resolver, source string, pos protocol.Position, varName string, file *parser.FileNode) []types.ShapeField {
	if file == nil {
		return nil
	}

	bare := strings.TrimPrefix(varName, "$")

	for _, cls := range file.Classes {
		for _, m := range cls.Methods {
			if pos.Line >= m.StartLine {
				if m.DocComment != "" {
					if fields := extractShapeFromDocParams(m.DocComment, bare); len(fields) > 0 {
						return fields
					}
				}
				for _, param := range m.Params {
					if param.Name == varName {
						if fields := types.ParseArrayShape(param.Type.Name); len(fields) > 0 {
							return fields
						}
					}
				}
			}
		}
	}
	for _, fn := range file.Functions {
		if pos.Line >= fn.StartLine {
			if fn.DocComment != "" {
				if fields := extractShapeFromDocParams(fn.DocComment, bare); len(fields) > 0 {
					return fields
				}
			}
			for _, param := range fn.Params {
				if param.Name == varName {
					if fields := types.ParseArrayShape(param.Type.Name); len(fields) > 0 {
						return fields
					}
				}
			}
		}
	}

	lines := r.Lines(source)
	if fields := types.ParseArrayShape(r.VarDocType(varName, lines, pos, file)); len(fields) > 0 {
		return fields
	}

	for i := pos.Line; i >= 0 && i >= pos.Line-200; i-- {
		if i >= len(lines) {
			continue
		}
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(trimmed, varName) {
			continue
		}
		rest := strings.TrimSpace(trimmed[len(varName):])
		if !strings.HasPrefix(rest, "=") {
			continue
		}
		rhs := strings.TrimSpace(rest[1:])

		if p.arrayResolver != nil {
			if fields := p.arrayResolver.ResolveCallReturnKeys(rhs, source); len(fields) > 0 {
				return fields
			}
		}

		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
		value := assignedValueAt(file, sourcectx.Offset(source, protocol.Position{Line: i, Character: indent}))
		if value == nil {
			break
		}
		r := p.engine.Resolver()
		if fields := types.ParseArrayShape(r.NodeType(file, value).FullString()); len(fields) > 0 {
			return fields
		}

		if call, ok := value.(*ast.MethodCall); ok && p.arrayResolver != nil {
			classFQN, methodName := r.NodeType(file, call.Object).BaseFQN(), call.Name.Bounds().Text(file.Source)
			if fields := p.arrayResolver.ResolveMethodReturnKeys(classFQN, methodName); classFQN != "" && len(fields) > 0 {
				return fields
			}
		}
		break
	}

	return nil
}

func extractShapeFromDocParams(docComment, paramBare string) []types.ShapeField {
	doc := parser.ParseDocBlock(docComment)
	target := "$" + paramBare
	for _, param := range doc.Params {
		if param.Name == target {
			return types.ParseArrayShape(param.Type)
		}
	}
	for _, v := range doc.Vars {
		if v.Name == target {
			return types.ParseArrayShape(v.Type)
		}
	}
	return nil
}

func assignedValueAt(file *parser.FileNode, target uint32) ast.Expr {
	if file == nil || file.Tree == nil {
		return nil
	}
	var value ast.Expr
	for _, stmt := range file.Tree.Stmts {
		ast.Walk(stmt, func(n ast.Node) bool {
			if value != nil {
				return false
			}
			if a, ok := n.(*ast.Assign); ok && a.Target.Bounds().Start == target {
				value = a.Value
				return false
			}
			return true
		})
	}
	return value
}

func scanLiteralArrayKeys(source string, pos protocol.Position, varName string) []types.ShapeField {
	lines := strings.Split(source, "\n")
	var keys []types.ShapeField
	seen := make(map[string]bool)

	for i := pos.Line; i >= 0 && i >= pos.Line-200; i-- {
		if i >= len(lines) {
			continue
		}
		trimmed := strings.TrimSpace(lines[i])

		if strings.HasPrefix(trimmed, varName) {
			rest := strings.TrimSpace(trimmed[len(varName):])
			if strings.HasPrefix(rest, "=") {
				rhs := strings.TrimSpace(rest[1:])
				if strings.HasPrefix(rhs, "[") || strings.HasPrefix(strings.ToLower(rhs), "array(") {
					arrayText := phparray.CollectArrayLiteral(lines, i)
					parsed := phparray.ParseLiteralToShape(arrayText)
					if len(parsed) > 0 {
						keys = parsed
						break
					}
				}
			}
		}

		if k := extractIncrementalKey(trimmed, varName); k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, types.ShapeField{Key: k})
		}
	}

	for i := pos.Line + 1; i < len(lines) && i <= pos.Line+50; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if k := extractIncrementalKey(trimmed, varName); k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, types.ShapeField{Key: k})
		}
	}

	return keys
}

func extractIncrementalKey(trimmed, varName string) string {
	if !strings.HasPrefix(trimmed, varName+"[") {
		return ""
	}
	after := trimmed[len(varName)+1:]
	if len(after) < 3 || (after[0] != '\'' && after[0] != '"') {
		return ""
	}
	q := after[0]
	endQ := strings.IndexByte(after[1:], q)
	if endQ <= 0 {
		return ""
	}
	rest := strings.TrimSpace(after[endQ+2:])
	if !strings.HasPrefix(rest, "]") {
		return ""
	}
	afterBracket := strings.TrimSpace(rest[1:])
	if !strings.HasPrefix(afterBracket, "=") {
		return ""
	}
	return after[1 : endQ+1]
}
