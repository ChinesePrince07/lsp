package parser

import (
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"testing"
)

func TestResolveImportedName(t *testing.T) {
	file := ParseFile(`<?php
namespace App;
use Vendor\Lib\Thing, Vendor\Lib as L;
use function Vendor\helper as Thingy;
`, token.Latest)
	for name, want := range map[string]string{
		"Thing":    `Vendor\Lib\Thing`,
		"L\\Sub":   `Vendor\Lib\Sub`,
		"\\Global": "Global",
		"Local":    `App\Local`,
		"Thingy":   `App\Thingy`,
		"":         "",
	} {
		if got := file.NamespaceAt(3, 0).ResolveClassName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := ResolveImportedName("Thingy", "", file.Uses, "function"); got != `Vendor\helper` {
		t.Errorf("function import: %q", got)
	}
	if got := (*NamespaceNode)(nil).ResolveClassName("Plain"); got != "Plain" {
		t.Errorf("no namespace block: %q", got)
	}
	if got := ResolveImportedName("Plain", "", nil, "class"); got != "Plain" {
		t.Errorf("global code: %q", got)
	}
}

func TestResolveImportedNameMatchesAliasesIgnoringCase(t *testing.T) {
	uses := []UseNode{{FullName: `Lib\Helpers`, Alias: "Helpers", Kind: "class"}, {FullName: `Lib\run`, Alias: "run", Kind: "function"}}
	for _, c := range []struct{ name, kind, want string }{
		{`helpers\go`, "class", `Lib\Helpers\go`},
		{"HELPERS", "class", `Lib\Helpers`},
		{"RUN", "function", `Lib\run`},
		{"run", "class", `App\run`},
	} {
		if got := ResolveImportedName(c.name, "App", uses, c.kind); got != c.want {
			t.Errorf("ResolveImportedName(%q, %q) = %q, want %q", c.name, c.kind, got, c.want)
		}
	}
}

func TestResolveImportedNameReadsNamespaceRelativeNames(t *testing.T) {
	for _, c := range []struct{ name, namespace, want string }{
		{`namespace\Sub\X`, "App", `App\Sub\X`},
		{`namespacefoo\X`, "App", `App\namespacefoo\X`},
		{`namespace\run`, "", "run"},
	} {
		if got := ResolveImportedName(c.name, c.namespace, nil, "class"); got != c.want {
			t.Errorf("ResolveImportedName(%q) in %q = %q, want %q", c.name, c.namespace, got, c.want)
		}
	}
}

func TestStringLiteral(t *testing.T) {
	for in, want := range map[string]string{`'a'`: "a", `"b"`: "b", `''`: ""} {
		if got, ok := StringLiteral(in); !ok || got != want {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "'", `'a"`, "abc", "1"} {
		if _, ok := StringLiteral(in); ok {
			t.Errorf("%q is not a string literal", in)
		}
	}
}

func TestStringLiteralEscapes(t *testing.T) {
	for in, want := range map[string]string{
		`'App\\Foo'`:                         `App\Foo`,
		`'it\'s \n'`:                         `it's \n`,
		`"App\\Foo"`:                         `App\Foo`,
		`"a\tb\$c\"d\e\f\v"`:                 "a\tb$c\"d\x1b\f\v",
		`"\101\x41\x4\u{1F600}\q\u{zz}\u{1"`: "AA\x04😀\\q\\u{zz}\\u{1",
		`"end\"`:                             `end\`,
	} {
		if got, ok := StringLiteral(in); !ok || got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestFileNodeWithClassDecls(t *testing.T) {
	src := "<?php\nnamespace A;\nclass One {}\nif (true) { class Two {} }\nfunction f() { class InFunction {} }\ninterface I {}\nnew class {};\n"
	file, decls := FileNodeWithClassDecls(src, ParseTree(src, token.Latest))
	want := []string{"One", "Two"}
	if len(file.Classes) != len(want) || len(decls) != len(want) {
		t.Fatalf("%d declarations for %d classes, want %d", len(decls), len(file.Classes), len(want))
	}
	for i, want := range want {
		if file.Classes[i].Name != want || decls[i].Name == nil || decls[i].Name.Bounds().Text(src) != want {
			t.Errorf("class %d: %s, declaration %+v", i, file.Classes[i].Name, decls[i])
		}
	}
}

func TestResolveImportedNameReadsTheNamespaceOperatorAsTheCurrentNamespace(t *testing.T) {
	uses := []UseNode{{FullName: `Lib\Helpers`, Alias: "Helpers", Kind: "class"}}
	for _, c := range []struct{ name, namespace, want string }{
		{`namespace\foo`, "App", `App\foo`},
		{`NAMESPACE\Helpers\go`, "App", `App\Helpers\go`},
		{`namespace\foo`, "", "foo"},
	} {
		if got := ResolveImportedName(c.name, c.namespace, uses, "class"); got != c.want {
			t.Errorf("ResolveImportedName(%q) in %q = %q, want %q", c.name, c.namespace, got, c.want)
		}
	}
}
