package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// BenchmarkDocumentHighlightsLaravel highlights names in Eloquent's
// Builder.php (2,340 lines), a real file dense in member calls, doc types and
// interpolated strings.
func BenchmarkDocumentHighlightsLaravel(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "laravel"))
	if err != nil {
		b.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "vendor", "laravel", "framework")); err != nil {
		b.Skip("testdata/laravel/vendor is missing: run `composer install --working-dir testdata/laravel`")
	}
	ws := workspace.New(workspace.Options{RootPath: root, Framework: "laravel"})
	ws.IndexWorkspace()
	ws.IndexComposerDependencies()
	a := NewAnalyzer(ws.Index, nil)
	path := filepath.Join(root, "vendor", "laravel", "framework", "src", "Illuminate", "Database", "Eloquent", "Builder.php")
	content, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	source := string(content)
	uri := symbols.PathToURI(path)
	for _, c := range []struct{ name, needle string }{
		{"class", "class Builder"},
		{"method", "function where"},
		{"property", "protected $query"},
	} {
		i := strings.Index(source, c.needle) + len(c.needle) - 1
		pos := protocol.Position{Line: strings.Count(source[:i], "\n"), Character: i - strings.LastIndex(source[:i], "\n") - 1}
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(a.GetDocumentHighlights(uri, source, pos)) == 0 {
					b.Fatal("the declaration is highlighted")
				}
			}
		})
	}
}
