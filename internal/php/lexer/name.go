package lexer

import "strings"

// LastSegment returns what follows the last `\` of a name as written:
// `View` for `View`, `Facades\View` and `\Illuminate\Support\Facades\View`.
func LastSegment(name string) string {
	return name[strings.LastIndexByte(name, '\\')+1:]
}
