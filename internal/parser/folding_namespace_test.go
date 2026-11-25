package parser

import (
	"slices"
	"testing"
)

func TestFoldingNamespaceOperatorIsNotADeclaration(t *testing.T) {
	source := "<?php\nnamespace App;\n\nnamespace\\foo();\nfunction bar()\n{\n    return 1;\n}\n"
	want := []FoldingRange{{StartLine: 1, EndLine: 7}, {StartLine: 4, EndLine: 6}}
	if got := ExtractFoldingRanges(source); !slices.Equal(got, want) {
		t.Errorf("ExtractFoldingRanges = %+v, want %+v", got, want)
	}
}

func TestFoldingAdjacentClasses(t *testing.T) {
	source := "<?php\nclass A\n{\n    public $a;\n}\nclass B\n{\n    public $b;\n}\n"
	want := []FoldingRange{{StartLine: 1, EndLine: 3}, {StartLine: 5, EndLine: 7}}
	if got := ExtractFoldingRanges(source); !slices.Equal(got, want) {
		t.Errorf("ExtractFoldingRanges = %+v, want %+v", got, want)
	}
}

func TestFoldingKeywordThatDeclaresNothing(t *testing.T) {
	for _, statement := range []string{
		"$name = Foo::class;",
		"$name = $foo::class;",
		"$name = $foo->class;",
		"$name = $foo?->class;",
		"$value = Foo::INTERFACE;",
		"$value = Foo::TRAIT;",
		"$value = Foo::ENUM;",
		"$value = Foo::FUNCTION;",
		"$value = $foo->function;",
		"use function App\\helper;",
		"use function App\\helper as other;",
	} {
		source := "<?php\n" + statement + "\nif ($value)\n{\n    echo 1;\n}\n"
		want := []FoldingRange{{StartLine: 3, EndLine: 4, Kind: FoldingRangeKindRegion}}
		if got := ExtractFoldingRanges(source); !slices.Equal(got, want) {
			t.Errorf("after %q: ExtractFoldingRanges = %+v, want %+v", statement, got, want)
		}
	}
}
