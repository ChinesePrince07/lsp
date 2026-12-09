package analyzer

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// codeActionsBenchmarkSource is a class without a constructor, so every kind of
// code action, generate constructor included, has work to do on its first line.
func codeActionsBenchmarkSource() string {
	var b strings.Builder
	b.WriteString("<?php\nnamespace App\\Http;\n\n")
	for i := range 30 {
		fmt.Fprintf(&b, "use App\\Models\\Model%d;\n", i)
	}
	b.WriteString("\nfinal class Controller\n{\n")
	for i := range 20 {
		fmt.Fprintf(&b, "    private Model%d $model%d;\n", i, i)
	}
	for i := range 300 {
		fmt.Fprintf(&b, "\n    /**\n     * @param Model%d $model\n     */\n", i%15)
		fmt.Fprintf(&b, "    public function action%d($model): string\n    {\n", i)
		fmt.Fprintf(&b, "        // Model%d is loaded lazily\n", 15+i%15)
		fmt.Fprintf(&b, "        $label = \"model {$model->name} of Model%d\";\n", 15+i%15)
		b.WriteString("        return $label . 'done';\n    }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// BenchmarkCodeActions measures a code action request of every kind on the
// class's line.
func BenchmarkCodeActions(b *testing.B) {
	source := codeActionsBenchmarkSource()
	a, _ := setupRenameAnalyzer(map[string]string{"file:///bench.php": source})
	line := strings.Count(source[:strings.Index(source, "final class")], "\n")
	params := protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///bench.php"},
		Range:        protocol.Range{Start: protocol.Position{Line: line}, End: protocol.Position{Line: line}},
	}
	b.ReportAllocs()
	for b.Loop() {
		actions := a.GetCodeActions("file:///bench.php", source, params)
		if !hasCodeActionTitled(actions, "Generate Constructor") || !hasCodeActionTitled(actions, "Organize Imports") {
			b.Fatalf("missing actions: %v", actions)
		}
	}
}

func hasCodeActionTitled(actions []protocol.CodeAction, title string) bool {
	for _, action := range actions {
		if action.Title == title {
			return true
		}
	}
	return false
}
