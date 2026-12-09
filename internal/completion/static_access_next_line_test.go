package completion

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestStaticAccessTypedAboveAFinishedOneCompletes(t *testing.T) {
	src := "<?php\nclass Foo { const ONE = 1; public static function make(): void {} }\nclass Bar { public static function baz(): void {} }\nfunction run() {\n    Foo::\n    Bar::baz();\n}\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	p := NewProvider(idx, nil, "none")
	line := strings.Split(src, "\n")[4]
	got := map[string]bool{}
	for _, it := range p.GetCompletions("file:///a.php", src, protocol.Position{Line: 4, Character: len(line)}) {
		got[it.Label] = true
	}
	if !got["ONE"] || !got["make"] {
		t.Errorf("Foo:: typed above Bar::baz(); should offer ONE and make; got %v", got)
	}
}
