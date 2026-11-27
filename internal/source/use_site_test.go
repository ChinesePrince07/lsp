package sourcectx

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

var useSiteCases = []struct {
	name, source, marker string
	line                 int
	separate             bool
}{
	{"after the block's namespace", "<?php\nnamespace A;\nuse X\\Dep;\nclass Foo {}\n\nnamespace B;\n\nclass Bar { function g() { new Ot", "new Ot", 6, false},
	{"after the block's last use", "<?php\nnamespace A;\nuse X\\Dep;\n\nnamespace B;\nuse Y\\Thing;\nclass Bar { function g() { new Ot", "new Ot", 6, false},
	{"after a group use spanning lines", "<?php\nnamespace B;\nuse Y\\{\n    Thing,\n    Other2\n};\nclass Bar { function g() { new Ot", "new Ot", 6, false},
	{"inside the brace, before code", "<?php\nnamespace A {\nuse X\\Dep;\n}\nnamespace B {\nclass Bar { function g() { new Ot", "new Ot", 5, true},
	{"inside a brace on its own line", "<?php\nnamespace A {\nuse X\\Dep;\n}\nnamespace B /* b */\n{\n\nclass Bar { function g() { new Ot", "new Ot", 6, false},
	{"inside an empty braced block", "<?php\nnamespace B {}\n", "{}", 2, false},
	{"after a declare", "<?php\ndeclare(strict_types=1);\n\nclass Baz { function h() { new Ot", "new Ot", 2, false},
	{"after the open tag behind HTML", "<p>\n<?php\nclass Baz { function h() { new Ot", "new Ot", 2, true},
	{"after a shebang's open tag", "#!/usr/bin/env php\n<?php\nfoo();\n", "foo", 2, true},
	{"after the namespace on the last line", "<?php\nnamespace B;", "B;", 2, false},
}

func TestNewUseGoesIntoTheNamespaceBlockAroundTheCursor(t *testing.T) {
	for _, tc := range useSiteCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := analyzeText("file:///u.php", tc.source, positionOf(t, tc.source, tc.marker), phpparser.OnlyGrammar(token.Latest))
			if ctx.NewUse.Line != tc.line || ctx.NewUse.separate != tc.separate {
				t.Errorf("NewUse = %+v, want line %d, separate %v", ctx.NewUse, tc.line, tc.separate)
			}
		})
	}
}

func TestUseSiteInsertSeparatesTheImportFromCodeBelow(t *testing.T) {
	at := protocol.Position{Line: 3}
	for _, tc := range []struct {
		site UseSite
		want string
	}{
		{UseSite{Line: 3}, "use X;\n"},
		{UseSite{Line: 3, separate: true}, "use X;\n\n"},
	} {
		edit := tc.site.Insert("use X;\n")
		if edit.NewText != tc.want || edit.Range.Start != at || edit.Range.End != at {
			t.Errorf("Insert = %+v, want %q at line 3", edit, tc.want)
		}
	}
}

func TestImportsAnswerTheBlockAndItsUseSiteAtAPosition(t *testing.T) {
	src := "<?php\nnamespace A;\nuse X\\Dep;\nnew Dep();\nnamespace B;\nuse Y\\Other;\nnew Other();\n"
	tree := parser.ParseTreeIn(src, phpparser.OnlyGrammar(token.Latest))
	imports := ImportsOf(src, tree, parser.FileNodeOf(src, tree))
	for _, tc := range []struct {
		marker, namespace, use string
		line                   int
	}{
		{"new Dep", "A", `X\Dep`, 3},
		{"new Other", "B", `Y\Other`, 6},
	} {
		view, site := imports.At(positionOf(t, src, tc.marker))
		if view.Namespace != tc.namespace || len(view.Uses) != 1 || view.Uses[0].FullName != tc.use || site.Line != tc.line {
			t.Errorf("at %q: namespace %q, uses %+v, site %+v; want %q, %s, line %d", tc.marker, view.Namespace, view.Uses, site, tc.namespace, tc.use, tc.line)
		}
	}
	if view, _ := ImportsOf(src, tree, nil).At(protocol.Position{Line: 3}); view != nil {
		t.Errorf("a file that didn't parse has no view, got %+v", view)
	}
}
