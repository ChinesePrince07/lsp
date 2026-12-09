package analyzer

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const keywordNamedMembers = `<?php
namespace Factory\Models;
class Factory {
    public $class;
    public static function new(): static { return new static; }
    public function array() { return []; }
    public function run(): void {
        $f = static::new() ?? (array) $this->class;
        $x = new Factory;
        echo $this->class, $this->array(), \Factory\Models\Factory::class;
        echo ` + "`new array Factory`" + `;
    }
}
`

func keywordNamedMembersAnalyzer() *Analyzer {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Factory.php", keywordNamedMembers)
	return NewAnalyzer(idx, nil)
}

// The lexer's tokens give keywords written as names their place: a method
// named `new` or `array`, a property named `class`. A cast, the `new` that
// constructs, a namespace segment spelled like the class and the text of a
// backtick string are not references.
func TestHighlightsReadKeywordNamesAndSkipKeywordsThatArentNames(t *testing.T) {
	a := keywordNamedMembersAnalyzer()
	for _, tc := range []struct {
		name, line, word string
		want             []int
	}{
		{"a method named new, not the new that constructs", "$f = static::new()", "new", []int{4, 7}},
		{"a method named array, not the cast", "$this->array()", "array", []int{5, 9}},
		{"a property named class", "echo $this->class", "class,", []int{3, 7, 9}},
		{"the class, once in a qualified name, not in backticks", "class Factory", "Factory", []int{2, 8, 9}},
	} {
		got := highlightLines(a, "file:///app/Factory.php", keywordNamedMembers, charPosOf(t, keywordNamedMembers, tc.word, tc.line))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: lines %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHighlightOfAQualifiedNameCoversItsLastSegment(t *testing.T) {
	a := keywordNamedMembersAnalyzer()
	line := strings.Split(keywordNamedMembers, "\n")[9]
	start := strings.Index(line, `Factory::class`)
	var got []protocol.Range
	for _, h := range a.GetDocumentHighlights("file:///app/Factory.php", keywordNamedMembers, charPosOf(t, keywordNamedMembers, "Factory", "class Factory")) {
		if h.Range.Start.Line == 9 {
			got = append(got, h.Range)
		}
	}
	want := []protocol.Range{{Start: protocol.Position{Line: 9, Character: start}, End: protocol.Position{Line: 9, Character: start + len("Factory")}}}
	if !slices.Equal(got, want) {
		t.Errorf("highlights in `\\Factory\\Models\\Factory::class` = %v, want %v", got, want)
	}
}
