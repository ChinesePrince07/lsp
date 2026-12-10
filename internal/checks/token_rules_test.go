package checks

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func findingLines(findings []Finding) string {
	lines := make([]int, 0, len(findings))
	for _, f := range findings {
		lines = append(lines, f.StartLine)
	}
	return fmt.Sprint(lines)
}

// Unreachable code is looked for in functions and in the methods of named
// class-likes, not at the top level or in what is declared there without a
// name.
func TestUnreachableCodeRuleBodies(t *testing.T) {
	source := `<?php
trait T { function a() { return;
    echo 'trait'; } }
enum E { case A; function b() { return;
    echo 'enum'; } }
interface I { function c(); }
function d() { return;
    echo 'function'; }
abstract class C { abstract function e(); }
$top = function () { return;
    echo 'top-level closure'; };
$anonymous = new class { function f() { return;
    echo 'top-level anonymous class'; } };
return;
echo 'top level';
`
	got := (&UnreachableCodeRule{}).Check(parser.ParseFile(source, token.Latest), source, nil)
	if lines := findingLines(got); lines != "[2 4 7]" {
		t.Errorf("findings on lines %s, want [2 4 7]: the trait's, the enum's and the function's", lines)
	}
}

func TestDeprecatedSyntaxArgumentsItCannotRead(t *testing.T) {
	src := `<?php
define();
define(constant_name: 'let', value: 1);
define(...$args);
class_alias(A::class, ...$aliases);
define(...);
class A { function __construct() { return (1) /* one */ ; } }
`
	expectFindings(t, deprecatedSyntax(t, "8.6", src), []string{
		"7: return (1) | Returning a value from a constructor is deprecated since PHP 8.6",
	})
}

func TestUndefinedVariableExistenceChecksItCannotFollow(t *testing.T) {
	source := `<?php
function f() {
    $a = $dynamic->{'name'} ?? 1;
    $b = $unclosed[ ?? 1;
    $c = $static::$property ?? 1;
    return [$a, $b, $c];
}
`
	got := map[string]bool{}
	for _, f := range (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil) {
		got[strings.TrimPrefix(f.Message, "Undefined variable ")] = true
	}
	if !got["$dynamic"] || !got["$unclosed"] || got["$static"] {
		t.Errorf("got %v, want $dynamic and $unclosed, not $static", got)
	}
}

func TestUndefinedVariableInASnippetWithoutAnOpenTag(t *testing.T) {
	source := "function f() { return $missing; }\n"
	if got := undefinedIn(source); strings.Join(got, "|") != "Undefined variable $missing" {
		t.Errorf("a snippet is PHP throughout: got %q", got)
	}
}

func TestPlainViewStopsAtHaltCompiler(t *testing.T) {
	source := "<?php\necho $missing;\n__halt_compiler();\n<p>data, not output</p>"
	file := parser.ParseFile(source, token.Latest)
	if isPlainView(file, source, lexer.Lex(source, token.Latest)) {
		t.Error("the data after __halt_compiler() doesn't make a view")
	}
}
