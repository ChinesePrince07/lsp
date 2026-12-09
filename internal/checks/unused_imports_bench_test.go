package checks

import (
	"fmt"
	"strings"
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
)

// unusedImportsBenchmarkSource is a controller importing 40 classes and 4
// functions: 30 classes and 2 functions are used in code or doc comments, the
// rest are named only in comments and strings.
func unusedImportsBenchmarkSource() string {
	var b strings.Builder
	b.WriteString("<?php\nnamespace App\\Http;\n\n")
	for i := range 40 {
		fmt.Fprintf(&b, "use App\\Models\\Model%d;\n", i)
	}
	for i := range 4 {
		fmt.Fprintf(&b, "use function App\\Support\\helper%d;\n", i)
	}
	b.WriteString("\n#[Model0]\nfinal class Controller extends Model1 implements Model2\n{\n")
	for i := range 400 {
		fmt.Fprintf(&b, "    /**\n     * @param Model%d $model\n     * @return array<int, Model%d>\n     */\n", 3+i%10, 13+i%10)
		fmt.Fprintf(&b, "    public function action%d($model, ?Model%d $other = null): array\n    {\n", i, 23+i%7)
		fmt.Fprintf(&b, "        // Model%d is loaded lazily\n", 30+i%10)
		fmt.Fprintf(&b, "        $label = \"model {$model->name} of Model%d\";\n", 30+i%10)
		fmt.Fprintf(&b, "        return [helper%d($label), $model instanceof Model%d];\n    }\n\n", i%2, 3+i%10)
	}
	b.WriteString("}\n")
	return b.String()
}

// BenchmarkUnusedImportsRule measures the rule on a file whose syntax tree
// the diagnostics run already holds, as it does for every rule.
func BenchmarkUnusedImportsRule(b *testing.B) {
	source := unusedImportsBenchmarkSource()
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		r := &UnusedImportsRule{Shared: &Shared{}}
		file := r.Shared.ParseFile(source, phpparser.AnyGrammar())
		b.StartTimer()
		if got := len(r.Check(file, source, nil)); got != 12 {
			b.Fatalf("%d unused imports, want 12", got)
		}
	}
}
