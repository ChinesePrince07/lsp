package container

import (
	"strconv"
	"strings"
)

// decodeYAMLQuotedScalar reads a single-line quoted scalar and its optional
// trailing comment. A hash inside the matched quotes is part of the value.
func decodeYAMLQuotedScalar(s string) (string, bool) {
	quote := s[0]
	var decoded strings.Builder
	start := 1
	for i := start; i < len(s); i++ {
		switch {
		case s[i] == quote:
			if quote == '\'' && i+1 < len(s) && s[i+1] == quote {
				decoded.WriteString(s[start : i+1])
				i++
				start = i + 1
				continue
			}
			tail := strings.TrimSpace(s[i+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return "", false
			}
			if start == 1 {
				return s[start:i], true
			}
			decoded.WriteString(s[start:i])
			return decoded.String(), true
		case quote == '"' && s[i] == '\\':
			value, tail, ok := decodeYAMLEscape(s[i:])
			if !ok {
				return "", false
			}
			decoded.WriteString(s[start:i])
			decoded.WriteRune(value)
			i = len(s) - len(tail) - 1
			start = i + 1
		}
	}
	return "", false
}

func decodeYAMLEscape(s string) (rune, string, bool) {
	if len(s) < 2 {
		return 0, "", false
	}
	var value rune
	switch s[1] {
	case '0':
		value = 0
	case 'e':
		value = '\x1b'
	case ' ', '\t', '/':
		value = rune(s[1])
	case 'N':
		value = '\u0085'
	case '_':
		value = '\u00a0'
	case 'L':
		value = '\u2028'
	case 'P':
		value = '\u2029'
	case 'a', 'b', 'f', 'n', 'r', 't', 'v', '"', '\\', 'x', 'u', 'U':
		value, _, tail, err := strconv.UnquoteChar(s, '"')
		return value, tail, err == nil
	default:
		return 0, "", false
	}
	return value, s[2:], true
}
