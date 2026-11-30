package lexer

import (
	"strconv"
	"strings"
)

var doubleQuotedEscapes = map[byte]byte{'\\': '\\', '"': '"', '$': '$', 'n': '\n', 't': '\t', 'r': '\r', 'v': '\v', 'f': '\f', 'e': 0x1b}

func Unquote(lit string) (string, bool) {
	if len(lit) < 2 || (lit[0] != '\'' && lit[0] != '"') || lit[len(lit)-1] != lit[0] {
		return "", false
	}
	body := lit[1 : len(lit)-1]
	if lit[0] == '\'' {
		return singleQuotedValue(body), true
	}
	var out strings.Builder
	out.Grow(len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '$' {
			return "", false
		}
		if c != '\\' || i+1 == len(body) {
			out.WriteByte(c)
			continue
		}
		next := body[i+1]
		if decoded, ok := doubleQuotedEscapes[next]; ok {
			out.WriteByte(decoded)
			i++
			continue
		}
		if n, width := escapedNumber(body[i+1:]); width > 0 {
			out.WriteString(n)
			i += width
			continue
		}
		out.WriteByte(c)
	}
	return out.String(), true
}

func singleQuotedValue(body string) string {
	if !strings.Contains(body, `\`) {
		return body
	}
	var out strings.Builder
	out.Grow(len(body))
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) && (body[i+1] == '\\' || body[i+1] == '\'') {
			i++
		}
		out.WriteByte(body[i])
	}
	return out.String()
}

func escapedNumber(s string) (string, int) {
	switch {
	case s[0] >= '0' && s[0] <= '7':
		end := 1
		for end < len(s) && end < 3 && s[end] >= '0' && s[end] <= '7' {
			end++
		}
		v, _ := strconv.ParseUint(s[:end], 8, 16)
		return string([]byte{byte(v)}), end
	case s[0] == 'x' && len(s) > 1 && isHexDigit(s[1]):
		end := 2
		if end < len(s) && isHexDigit(s[end]) {
			end++
		}
		v, _ := strconv.ParseUint(s[1:end], 16, 8)
		return string([]byte{byte(v)}), end
	case s[0] == 'u' && len(s) > 2 && s[1] == '{':
		close := strings.IndexByte(s, '}')
		if close < 0 {
			return "", 0
		}
		v, err := strconv.ParseUint(s[2:close], 16, 32)
		if err != nil {
			return "", 0
		}
		return string(rune(v)), close + 1
	}
	return "", 0
}
