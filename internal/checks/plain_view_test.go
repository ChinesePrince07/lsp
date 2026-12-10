package checks

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func undefinedIn(src string) []string {
	var got []string
	for _, f := range (&UndefinedVariableRule{}).Check(parser.ParseFile(src, token.Latest), src, nil) {
		got = append(got, f.Message)
	}
	return got
}

func TestPlainViewTopLevelVariablesComeFromTheIncluder(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string
	}{
		// Laravel's console components: the file starts as HTML.
		{"starts with html", `<div class="mt-<?php echo $marginTop ?>"><?php echo $title ?></div>`, nil},
		// WordPress themes: PHP first, then HTML after a close tag.
		{"html after close tag", "<?php\nget_header(); ?>\n<p><?php echo $post->ID; ?></p>\n", nil},
		// Functions and closures in a view are still checked.
		{"function in a view", "<?php function f() { return $missing; } ?>\n<p><?php echo $title ?></p>", []string{"Undefined variable $missing"}},
		// A template that is PHP throughout (WooCommerce's plain-text emails,
		// rendered by wc_get_template() after extract()) gets them the same way.
		{"php only", "<?php\necho $order->get_id();\n", nil},
		{"close tag then only whitespace", "<?php\necho $missing;\n?>\n", nil},
		// Inside its functions and closures, a variable is still the file's own.
		{"php only, function", "<?php\necho $title;\nfunction f() { return $missing; }\n", []string{"Undefined variable $missing"}},
		{"php only, closure", "<?php\n$f = function () { return $missing; };\n", []string{"Undefined variable $missing"}},
		// A variable the file assigns at the top level is its own: reading it
		// before the assignment is still reported.
		{"php only, read before its assignment", "<?php\necho $total;\n$total = 1;\necho $total;\n", []string{"Undefined variable $total"}},
		// Passing it to a call that may write to it, or appending to it,
		// doesn't make it the file's own: the includer may have set it.
		{"php only, read before an unknown call", "<?php\necho $item->id;\nrender_item($item);\n", nil},
		{"php only, read before an append", "<?php\necho $rows[0];\n$rows[] = 1;\n", nil},
		// A class file's top level is still checked, with or without output.
		{"php only class file", "<?php\nclass A {}\necho $missing;\n", []string{"Undefined variable $missing"}},
		// A class file that ends with some HTML isn't a view either.
		{"class with html", "<?php\nclass A {}\necho $missing;\n?>\n<p>x</p>", []string{"Undefined variable $missing"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := undefinedIn(c.src); strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// The PHP compiled from a Blade view isn't taken for a template that is PHP
// throughout: which variables it receives is known from its renders.
func TestBladeViewIsNotTakenForAPHPTemplate(t *testing.T) {
	src := "<?php global $user; ?>\n<?php echo $usr; ?>"
	var got []string
	for _, f := range (&UndefinedVariableRule{BladeView: true}).Check(parser.ParseFile(src, token.Latest), src, nil) {
		got = append(got, f.Message)
	}
	if strings.Join(got, "|") != "Undefined variable $usr" {
		t.Errorf("got %q, want $usr reported", got)
	}
}
