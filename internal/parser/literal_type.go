package parser

import (
	"errors"
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// LiteralExprType is the PHPDoc type of a constant expression, keeping a
// scalar literal's value ('a', 1, -1.5, true, null) and typing an array
// literal as a shape or a list of its common value type. It is empty for an
// expression whose type needs names resolved.
func LiteralExprType(e ast.Expr, src string) string {
	if a, ok := e.(*ast.Array); ok {
		return arrayLiteralType(a, src)
	}
	general, literal := scalarType(e, src)
	if literal != "" {
		return literal
	}
	return general
}

// LiteralValueType is the general type of a constant expression (string,
// int, array, …) without the literal's value, or empty when it needs names
// resolved.
func LiteralValueType(e ast.Expr, src string) string {
	if _, ok := e.(*ast.Array); ok {
		return "array"
	}
	general, _ := scalarType(e, src)
	return general
}

// CastType is the type a cast of the given kind produces, or empty for a
// cast that produces no value.
func CastType(kind token.Kind) string {
	switch kind {
	case token.IntCast:
		return "int"
	case token.FloatCast:
		return "float"
	case token.StringCast:
		return "string"
	case token.BoolCast:
		return "bool"
	case token.ArrayCast:
		return "array"
	case token.ObjectCast:
		return "object"
	case token.UnsetCast:
		return "null"
	}
	return ""
}

func scalarType(e ast.Expr, src string) (general, literal string) {
	switch n := e.(type) {
	case *ast.Literal:
		text := n.Text(src)
		switch n.Kind {
		case token.ConstantString:
			return "string", text
		case token.IntegerLiteral:
			if value, isInt := IntLiteralValue(text); isInt {
				return "int", value
			}
			return "float", ""
		case token.FloatLiteral:
			return "float", decimal(text)
		}
	case *ast.Unary:
		lit, ok := n.Operand.(*ast.Literal)
		if !ok || n.Op != token.Minus && n.Op != token.Plus || lit.Kind != token.IntegerLiteral && lit.Kind != token.FloatLiteral {
			return literalScalars(n, src).String(), ""
		}
		general, literal := scalarType(lit, src)
		if literal != "" && n.Op == token.Minus {
			literal = "-" + literal
		}
		return general, literal
	case *ast.InterpolatedString:
		return "string", ""
	case *ast.ConstFetch:
		switch lower := strings.ToLower(strings.TrimPrefix(n.Text(src), "\\")); lower {
		case "true", "false":
			return "bool", lower
		case "null":
			return "null", "null"
		}
	case *ast.Binary, *ast.InstanceOf:
		return literalScalars(n, src).String(), ""
	case *ast.Cast:
		return CastType(n.Kind), ""
	case *ast.ClassConstFetch:
		if _, named := n.Class.(*ast.ConstFetch); named && strings.EqualFold(n.Name.Bounds().Text(src), "class") {
			return "string", ""
		}
	}
	return "", ""
}

func literalScalars(e ast.Expr, src string) Scalars {
	switch e.(type) {
	case *ast.Array:
		return ScalarArray
	case *ast.Binary, *ast.Unary, *ast.InstanceOf:
		return OperatorType(e, src, func(operand ast.Expr) Scalars { return literalScalars(operand, src) })
	}
	general, _ := scalarType(e, src)
	return ScalarOf(general)
}

// IntLiteralValue is the decimal value of a PHP integer literal as written:
// 0755 and 0o755 are octal, 0x1F hexadecimal, 0b11 binary, and underscores
// separate digits. The value is empty when the literal can't be read, and
// isInt is false for one too large for an int, which PHP reads as a float.
func IntLiteralValue(text string) (value string, isInt bool) {
	if len(text) > 1 && text[0] == '0' && (text[1] == 'o' || text[1] == 'O') {
		text = "0o" + text[2:]
	}
	v, err := strconv.ParseInt(text, 0, 64)
	if err != nil {
		return "", !errors.Is(err, strconv.ErrRange)
	}
	return strconv.FormatInt(v, 10), true
}

func decimal(text string) string {
	for i := 0; i < len(text); i++ {
		if c := text[i]; (c < '0' || c > '9') && c != '.' {
			return ""
		}
	}
	return text
}

func arrayLiteralType(n *ast.Array, src string) string {
	var fields []string
	for _, item := range n.Items {
		if item == nil || item.Key == nil {
			continue
		}
		key, ok := arrayKey(item.Key, src)
		if !ok {
			return "array"
		}
		fields = append(fields, key+": "+arrayValueType(item.Value, src))
	}
	if fields != nil {
		return "array{" + strings.Join(fields, ", ") + "}"
	}
	common := ""
	for i, item := range n.Items {
		if item == nil {
			continue
		}
		if item.Unpack {
			return "array"
		}
		vt := arrayValueType(item.Value, src)
		if i > 0 && vt != common {
			return "array"
		}
		common = vt
	}
	if common == "" {
		return "array"
	}
	return "array<int, " + common + ">"
}

func arrayValueType(e ast.Expr, src string) string {
	if a, ok := e.(*ast.Array); ok {
		if t := arrayLiteralType(a, src); strings.HasPrefix(t, "array{") {
			return t
		}
		return "array"
	}
	if t := LiteralValueType(e, src); t != "" {
		return t
	}
	return "mixed"
}

func arrayKey(key ast.Expr, src string) (string, bool) {
	general, literal := scalarType(key, src)
	if literal == "" {
		return "", false
	}
	switch general {
	case "int":
		return literal, true
	case "string":
		if inner := literal[1 : len(literal)-1]; IsIdentifier(inner) || types.IsIntShapeKey(inner) {
			return inner, true
		}
		return literal, true
	}
	return "", false
}
