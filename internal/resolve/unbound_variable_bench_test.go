package resolve

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func BenchmarkUnboundVariableAmongFunctionsWithClosures(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\nclass User {}\n")
	for n := range 300 {
		src.WriteString("function f" + strconv.Itoa(n) + "(): void {\n    $cb = function () {\n        $user = new User();\n    };\n}\n")
	}
	src.WriteString("function run(): void {\n")
	for range 150 {
		src.WriteString("    echo 1;\n")
	}
	src.WriteString("    echo $nope;\n}\n")
	source := src.String()
	idx := symbols.NewIndex()
	idx.IndexFile("file:///closures.php", source)
	file := parser.ParseFile(source, token.Latest)
	lines := SplitLines(source)
	r := NewResolver(idx)
	read := len(lines) - 3
	pos := textpos.Position{Line: read, Character: strings.Index(lines[read], "$nope") + 2}
	b.ReportAllocs()
	for b.Loop() {
		if got := r.ResolveVariableTypeTyped("$nope", lines, pos, file); !got.IsEmpty() {
			b.Fatalf("$nope = %q", got.FullString())
		}
	}
}
