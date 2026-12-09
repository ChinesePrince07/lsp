package parser

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/types"
)

func parseDocMethodParams(list string, typeAt func(s string)) (params []DocMethodParam, description string, ok bool) {
	rest := strings.TrimSpace(list)
	for rest != "" {
		switch rest[0] {
		case ')':
			return params, strings.TrimSpace(rest[1:]), true
		case ',':
			rest = strings.TrimSpace(rest[1:])
			continue
		}
		if params == nil {
			params = make([]DocMethodParam, 0, strings.Count(rest, ",")+1)
		}
		var param DocMethodParam
		param, rest = parseDocMethodParam(rest, typeAt)
		params = append(params, param)
	}
	return nil, "", false
}

func parseDocMethodParam(s string, typeAt func(s string)) (DocMethodParam, string) {
	var param DocMethodParam
	if s[0] != '$' && s[0] != '&' && !strings.HasPrefix(s, "...") {
		if typeAt != nil {
			typeAt(s)
		}
		param.Type, s = types.ExtractParamListType(s)
	}
	if rest, ok := strings.CutPrefix(s, "&"); ok {
		param.IsReference = true
		s = strings.TrimSpace(rest)
	}
	if rest, ok := strings.CutPrefix(s, "..."); ok {
		param.IsVariadic = true
		s = strings.TrimSpace(rest)
	}
	if strings.HasPrefix(s, "$") {
		n := 1
		for n < len(s) && IsIdentByte(s[n]) {
			n++
		}
		param.Name, s = s[:n], s[n:]
	}
	code, rest := docParamCode(s)
	if value, ok := strings.CutPrefix(code, "="); ok {
		param.Default = strings.TrimSpace(value)
	}
	return param, rest
}

func docParamCode(s string) (code, rest string) {
	s = strings.TrimSpace(s)
	if s == "" || s[0] == ',' || s[0] == ')' {
		return "", s
	}
	tokens := lexer.LexCode(s, token.Latest)
	depth := 0
	for i := 0; i < len(tokens); i++ {
		switch tok := tokens[i]; tok.Kind {
		case token.LeftParen, token.LeftBracket, token.LeftBrace, token.Attribute:
			depth++
		case token.RightBracket, token.RightBrace:
			depth--
		case token.RightParen:
			if depth == 0 {
				return strings.TrimSpace(s[:tok.Start]), s[tok.Start:]
			}
			depth--
		case token.Comma:
			if depth == 0 {
				return strings.TrimSpace(s[:tok.Start]), s[tok.Start:]
			}
		default:
			if lexer.OpensLiteral(tok.Kind) {
				i = lexer.LiteralEnd(tokens, i)
			}
		}
	}
	return s, ""
}
