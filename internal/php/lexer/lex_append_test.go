package lexer

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestAppendLexIsLexIntoAReusedBuffer(t *testing.T) {
	var buf []Token
	all := append(append(append([]string{}, snippets...), malformedSnippets...), "", "<?php __halt_compiler(); raw", "$a = f(); // a snippet", "<p>html</p>")
	for _, src := range all {
		buf = AppendLex(buf[:0], src, token.Latest)
		if want := Lex(src, token.Latest); !slices.Equal(buf, want) {
			t.Errorf("AppendLex(%q) = %v, want %v", src, buf, want)
		}
		buf = AppendLexCode(buf[:0], src, token.Latest)
		if want := LexCode(src, token.Latest); !slices.Equal(buf, want) {
			t.Errorf("AppendLexCode(%q) = %v, want %v", src, buf, want)
		}
		buf = AppendLexSource(buf[:0], src, token.Latest)
		if want := LexSource(src, token.Latest); !slices.Equal(buf, want) {
			t.Errorf("AppendLexSource(%q) = %v, want %v", src, buf, want)
		}
	}
	kept := []Token{{Kind: token.Comment, Start: 0, End: 2}}
	got := AppendLex(kept, "<?php $a;", token.Latest)
	if want := append([]Token{kept[0]}, Lex("<?php $a;", token.Latest)...); !slices.Equal(got, want) {
		t.Errorf("AppendLex keeps the tokens already in dst: %v, want %v", got, want)
	}
}
