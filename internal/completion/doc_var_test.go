package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDocblockVarTypeReadsTheWholeType(t *testing.T) {
	for doc, want := range map[string]string{
		"/** @var array{a: int, b: string} */":    "array{a: int, b: string}",
		"/** @var callable(int, string): void */": "callable(int, string): void",
		"/** @var Collection<int, User> items */": "Collection<int, User>",
		"/** no var here */":                      "",
	} {
		if got := docblockVarType(&symbols.Symbol{DocComment: doc}); got != want {
			t.Errorf("docblockVarType(%s) = %q, want %q", doc, got, want)
		}
	}
}
