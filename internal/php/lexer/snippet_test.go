package lexer

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestLexSourceReadsASourceWithoutAnOpenTagAsCode(t *testing.T) {
	for _, tc := range []struct {
		src   string
		first token.Kind
	}{
		{"Room::SIZE;", token.Identifier},
		{"<?php Room::SIZE;", token.OpenTag},
		{"<p>a</p><?php echo 1;", token.InlineHTML},
	} {
		tokens := LexSource(tc.src, token.Latest)
		if len(tokens) == 0 || tokens[0].Kind != tc.first {
			t.Errorf("%q: first token %v, want %v", tc.src, tokens, tc.first)
		}
	}
}
