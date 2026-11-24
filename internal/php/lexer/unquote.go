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
		if isNumericEscape(next) {
			return "", false
		}
		out.WriteByte(c)
	}
	return out.String(), true
}

func isNumericEscape(c byte) bool {
	return c == 'x' || c == 'u' || '0' <= c && c <= '7'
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

func StringValue(value string) (string, bool) {
	if len(value) < 2 || value[0] != value[len(value)-1] || value[0] != '\'' && value[0] != '"' {
		return "", false
	}
	body := value[1 : len(value)-1]
	if !strings.ContainsRune(body, '\\') {
		return body, true
	}
	if value[0] == '\'' {
		return singleQuotedValue(body), true
	}
	return doubleQuotedValue(body), true
}

func doubleQuotedValue(body string) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' || i+1 == len(body) {
			b.WriteByte(c)
			continue
		}
		next := body[i+1]
		if escaped, ok := doubleQuotedEscapes[next]; ok {
			b.WriteByte(escaped)
			i++
			continue
		}
		if n, width := escapedNumber(body[i+1:]); width > 0 {
			b.WriteString(n)
			i += width
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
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
