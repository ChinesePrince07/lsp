package parser

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestDeclarationsEndOnTheirClosingLine(t *testing.T) {
	source := `<?php
namespace App;

class Example {
    public function greet(): void {
    }
    abstract public function shape();
}

interface Shape
{
    public function area(): float;
}

trait Named
{
    public function name(): string { return ''; }
}

enum Suit
{
    case Hearts;
}

function helper(): void
{
}
$x = new class {
};
`
	file := ParseFile(source, token.Latest)
	if len(file.Classes) != 1 || len(file.Interfaces) != 1 || len(file.Traits) != 1 || len(file.Enums) != 1 || len(file.Functions) != 1 || len(file.AnonymousClasses) != 1 {
		t.Fatalf("want one of each declaration, got %+v", file)
	}
	checks := []struct {
		name       string
		start, end int
		want       [2]int
	}{
		{"class", file.Classes[0].StartLine, file.Classes[0].EndLine, [2]int{3, 7}},
		{"method", file.Classes[0].Methods[0].StartLine, file.Classes[0].Methods[0].EndLine, [2]int{4, 5}},
		{"abstract method", file.Classes[0].Methods[1].StartLine, file.Classes[0].Methods[1].EndLine, [2]int{6, 6}},
		{"interface", file.Interfaces[0].StartLine, file.Interfaces[0].EndLine, [2]int{9, 12}},
		{"trait", file.Traits[0].StartLine, file.Traits[0].EndLine, [2]int{14, 17}},
		{"enum", file.Enums[0].StartLine, file.Enums[0].EndLine, [2]int{19, 22}},
		{"function", file.Functions[0].StartLine, file.Functions[0].EndLine, [2]int{24, 26}},
		{"anonymous class", file.AnonymousClasses[0].StartLine, file.AnonymousClasses[0].EndLine, [2]int{27, 28}},
	}
	for _, c := range checks {
		if got := [2]int{c.start, c.end}; got != c.want {
			t.Errorf("%s: lines %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEndLineIsTheLineOfTheClosingBrace(t *testing.T) {
	src := "<?php\nclass A {\n    public function f() {\n    }\n    abstract function g();\n}\n\ninterface I {}\ntrait T {\n}\nenum E {\n}\nfunction h() {\n}\n"
	r := ParseFile(src, token.Latest)
	got := map[string]int{}
	for _, c := range r.Classes {
		got[c.Name] = c.EndLine
		for _, m := range c.Methods {
			got[m.Name] = m.EndLine
		}
	}
	for _, c := range r.Interfaces {
		got[c.Name] = c.EndLine
	}
	for _, c := range r.Traits {
		got[c.Name] = c.EndLine
	}
	for _, c := range r.Enums {
		got[c.Name] = c.EndLine
	}
	for _, f := range r.Functions {
		got[f.Name] = f.EndLine
	}
	want := map[string]int{"A": 5, "f": 3, "g": 4, "I": 7, "T": 9, "E": 11, "h": 13}
	for name, line := range want {
		if got[name] != line {
			t.Errorf("%s ends on line %d, want %d", name, got[name], line)
		}
	}
}
