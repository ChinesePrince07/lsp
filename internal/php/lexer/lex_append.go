package lexer

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// AppendLex is Lex, appending the tokens to dst: a caller that lexes many
// sources and keeps few of their tokens reuses one buffer, as
// AppendLex(buf[:0], src, version).
func AppendLex(dst []Token, src string, version token.Version) []Token {
	return appendingLexer(dst, src, version).run()
}

// AppendLexCode is LexCode, appending the tokens to dst.
func AppendLexCode(dst []Token, src string, version token.Version) []Token {
	l := appendingLexer(dst, src, version)
	l.scripting(false)
	return l.run()
}

// AppendLexSource is LexSource, appending the tokens to dst.
func AppendLexSource(dst []Token, src string, version token.Version) []Token {
	tokens := AppendLex(dst, src, version)
	if len(tokens) == len(dst)+1 && tokens[len(dst)].Kind == token.InlineHTML {
		return AppendLexCode(tokens[:len(dst)], src, version)
	}
	return tokens
}

func appendingLexer(dst []Token, src string, version token.Version) *lexer {
	return &lexer{version: version, src: src, tokens: slices.Grow(dst, len(src)/5+1), grownLen: len(dst)}
}
