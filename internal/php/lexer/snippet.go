package lexer

import "github.com/Tusk-PHP/lsp/internal/php/token"

// LexSource lexes src as a file, or, when it has no open tag at all, as a
// snippet of code: an editor may hold PHP without `<?php`, and its names
// are still code.
func LexSource(src string, version token.Version) []Token {
	tokens := Lex(src, version)
	if len(tokens) == 1 && tokens[0].Kind == token.InlineHTML {
		return LexCode(src, version)
	}
	return tokens
}
