package parser

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestParseIncompleteClass(t *testing.T) {
	// Missing closing brace: the class still reads, with what it declares
	// before the error, and the error is reported.
	source := `<?php
namespace App;

class Foo {
    public string $name;
    public function bar(): void {}

class Baz {
    public function qux(): int {}
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result for incomplete class")
	}
	if len(result.Classes) == 0 || result.Classes[0].Name != "Foo" {
		t.Fatalf("expected class 'Foo', got %+v", result.Classes)
	}
	if methods := result.Classes[0].Methods; len(methods) == 0 || methods[0].Name != "bar" {
		t.Errorf("expected Foo to keep method 'bar', got %+v", methods)
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse errors for missing brace")
	}
}

func TestParseIncompleteParams(t *testing.T) {
	// Missing closing paren — should recover and parse the rest
	source := `<?php
class Foo {
    public function bar(int $x, string $y {
        return $x;
    }
    public function baz(): void {}
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Classes) == 0 {
		t.Fatal("expected at least 1 class")
	}
	cls := result.Classes[0]
	if len(cls.Methods) < 1 {
		t.Fatal("expected at least 1 method")
	}
	// The first method should still have the params that were parsed before the bail
	m := cls.Methods[0]
	if m.Name != "bar" {
		t.Errorf("expected method 'bar', got %q", m.Name)
	}
	if len(m.Params) < 2 {
		t.Errorf("expected at least 2 params, got %d", len(m.Params))
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse errors for missing paren")
	}
}

func TestParseUnterminatedString(t *testing.T) {
	source := `<?php
$x = "hello world
class Foo {
    public function bar(): void {}
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse error for unterminated string")
	}
}

func TestParseUnterminatedComment(t *testing.T) {
	source := `<?php
/* this comment is never closed
class Foo {
    public function bar(): void {}
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse error for unterminated comment")
	}
	if result.Errors[0].Line != 1 || result.Errors[0].Column != 0 {
		t.Fatalf("expected unterminated comment at 1:0, got %d:%d", result.Errors[0].Line, result.Errors[0].Column)
	}
}

func TestParseUnterminatedDocComment(t *testing.T) {
	source := `<?php
/** this doc comment is never closed
class Foo {}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse error for unterminated doc comment")
	}
}

func TestParseEmptySource(t *testing.T) {
	result := ParseFile("", token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result for empty source")
	}
}

func TestParseValidCodeNoErrors(t *testing.T) {
	source := `<?php
namespace App;

use Monolog\Logger;

class Service {
    private Logger $logger;

    public function __construct(Logger $logger) {
        $this->logger = $logger;
    }

    public function run(): void {
        $this->logger->info("running");
    }
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Errors) != 0 {
		t.Errorf("expected no errors for valid code, got %d: %v", len(result.Errors), result.Errors)
	}
	if result.Namespace != "App" {
		t.Errorf("expected namespace 'App', got %q", result.Namespace)
	}
	if len(result.Classes) != 1 || result.Classes[0].Name != "Service" {
		t.Errorf("expected class 'Service'")
	}
}

func TestMethodDocCommentPreservedAcrossAttributes(t *testing.T) {
	source := `<?php
class CategoryController {
    /**
     * @param JsonApiResponse<Category> $response
     */
    #[Route('/categories')]
    public function index(JsonApiResponse $response): mixed {
        return $response;
    }
}
`

	file := ParseFile(source, token.Latest)
	if file == nil {
		t.Fatal("expected parsed file")
	}
	if len(file.Classes) != 1 || len(file.Classes[0].Methods) != 1 {
		t.Fatal("expected one parsed method")
	}
	got := file.Classes[0].Methods[0].DocComment
	if got == "" {
		t.Fatal("expected method doc comment to survive attributes")
	}
	if doc := ParseDocBlock(got); doc == nil || len(doc.Params) != 1 || doc.Params[0].Type != "JsonApiResponse<Category>" {
		t.Fatalf("unexpected parsed docblock: %#v", doc)
	}
}

func TestParseFilePartialResultOnPanic(t *testing.T) {
	// Valid code should always return a non-nil FileNode
	source := `<?php
namespace App;

class Foo {
    public string $name;
}
`
	file := ParseFile(source, token.Latest)
	if file == nil {
		t.Fatal("expected non-nil FileNode")
	}
	if file.Namespace != "App" {
		t.Errorf("expected namespace 'App', got %q", file.Namespace)
	}
	if len(file.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(file.Classes))
	}
	if len(file.Errors) != 0 {
		t.Fatalf("expected no file errors, got %v", file.Errors)
	}
}

func TestParseFilePropagatesTokenizerErrors(t *testing.T) {
	source := `<?php
$x = "hello world
class Foo {}
`

	file := ParseFile(source, token.Latest)
	if file == nil {
		t.Fatal("expected non-nil FileNode")
	}
	if len(file.Errors) == 0 {
		t.Fatal("expected ParseFile to expose tokenizer errors")
	}
	if want := (ParseError{Message: "unterminated string", Line: 1, Column: 5}); file.Errors[0] != want {
		t.Fatalf("expected %#v, got %#v", want, file.Errors[0])
	}
}

func TestParseFilePropagatesStructuralErrors(t *testing.T) {
	source := `<?php
class Foo {
    public function bar(string $name {
        return $name;
    }
}
`

	file := ParseFile(source, token.Latest)
	if file == nil {
		t.Fatal("expected non-nil FileNode")
	}
	if len(file.Errors) == 0 {
		t.Fatal("expected ParseFile to expose structural errors")
	}
	if want := (ParseError{Message: "syntax error, unexpected 'return', expected an identifier", Line: 3, Column: 8}); file.Errors[0] != want {
		t.Fatalf("expected %#v, got %#v", want, file.Errors[0])
	}
}

func TestParseMissingBraceBeforeInterface(t *testing.T) {
	// Missing closing brace before an interface: the class keeps its
	// members and the error is reported where the interface starts.
	source := `<?php
class Foo {
    public function bar(): void {}

interface Bar {
    public function baz(): string;
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Classes) != 1 || len(result.Classes[0].Methods) == 0 || result.Classes[0].Methods[0].Name != "bar" {
		t.Fatalf("expected class Foo with method bar, got %+v", result.Classes)
	}
	if len(result.Errors) == 0 || result.Errors[0].Line != 4 {
		t.Errorf("expected the first error on the interface's line, got %+v", result.Errors)
	}
}

func TestParseAnonymousClassNotFalseRecovery(t *testing.T) {
	// 'new class' inside a method body should NOT trigger recovery
	source := `<?php
class Foo {
    public function bar(): object {
        return new class {
            public function inner(): void {}
        };
    }
    public function baz(): void {}
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Classes) != 1 {
		t.Errorf("expected 1 top-level class, got %d", len(result.Classes))
	}
}

func TestParseProgressGuardPreventsHang(t *testing.T) {
	// Garbage input should not cause infinite loop — parser should terminate
	source := `<?php @@@ $$$ %%% ^^^ &&& *** ))) ((( !!! ~~~`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result for garbage input")
	}
}

func TestParseDocBlockStructuredParams(t *testing.T) {
	raw := `/**
	 * Process the input data.
	 *
	 * @param string $name The user name
	 * @param int $age The user age
	 * @return bool Whether processing succeeded
	 * @throws ValidationException When input is invalid
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if doc.Summary != "Process the input data." {
		t.Errorf("unexpected summary: %q", doc.Summary)
	}
	if len(doc.Params) != 2 {
		t.Fatalf("expected 2 params, got %d", len(doc.Params))
	}
	if doc.Params[0].Type != "string" || doc.Params[0].Name != "$name" {
		t.Errorf("unexpected param 0: %+v", doc.Params[0])
	}
	if doc.Params[0].Description != "The user name" {
		t.Errorf("unexpected param 0 desc: %q", doc.Params[0].Description)
	}
	if doc.Params[1].Type != "int" || doc.Params[1].Name != "$age" {
		t.Errorf("unexpected param 1: %+v", doc.Params[1])
	}
	if doc.Return.Type != "bool" {
		t.Errorf("unexpected return type: %q", doc.Return.Type)
	}
	if doc.Return.Description != "Whether processing succeeded" {
		t.Errorf("unexpected return desc: %q", doc.Return.Description)
	}
	if len(doc.Throws) != 1 {
		t.Fatalf("expected 1 throw, got %d", len(doc.Throws))
	}
	if doc.Throws[0].Type != "ValidationException" {
		t.Errorf("unexpected throw type: %q", doc.Throws[0].Type)
	}
}

func TestParseDocBlockConditionalReturnType(t *testing.T) {
	raw := `/**
	 * @return ($name is class-string<T> ? T : object) The resolved service
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if doc.Return.Type != "($name is class-string<T> ? T : object)" {
		t.Fatalf("unexpected return type: %q", doc.Return.Type)
	}
	if doc.Return.Description != "The resolved service" {
		t.Fatalf("unexpected return description: %q", doc.Return.Description)
	}
}

func TestParseDocBlockDeprecated(t *testing.T) {
	raw := `/**
	 * Old method.
	 * @deprecated Use newMethod() instead.
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if !doc.Deprecated {
		t.Error("expected Deprecated to be true")
	}
	if doc.DeprecatedMsg != "Use newMethod() instead." {
		t.Errorf("unexpected deprecated msg: %q", doc.DeprecatedMsg)
	}
}

func TestParseDocBlockTemplateMixinSee(t *testing.T) {
	raw := `/**
	 * A generic collection.
	 * @template T
	 * @mixin \Illuminate\Support\Collection
	 * @see https://example.com/docs
	 * @property-read int $count
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if vals, ok := doc.Tags["template"]; !ok || len(vals) == 0 || vals[0] != "T" {
		t.Errorf("unexpected template tag: %v", doc.Tags["template"])
	}
	if vals, ok := doc.Tags["mixin"]; !ok || len(vals) == 0 {
		t.Errorf("unexpected mixin tag: %v", doc.Tags["mixin"])
	}
	if vals, ok := doc.Tags["see"]; !ok || len(vals) == 0 {
		t.Errorf("unexpected see tag: %v", doc.Tags["see"])
	}
	if vals, ok := doc.Tags["property-read"]; !ok || len(vals) == 0 {
		t.Errorf("unexpected property-read tag: %v", doc.Tags["property-read"])
	}
}

func TestParseDocBlockEmptyDeprecated(t *testing.T) {
	raw := `/**
	 * @deprecated
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if !doc.Deprecated {
		t.Error("expected Deprecated to be true")
	}
	if doc.DeprecatedMsg != "" {
		t.Errorf("expected empty deprecated msg, got: %q", doc.DeprecatedMsg)
	}
}

func TestParseVariadicParams(t *testing.T) {
	tests := []struct {
		name         string
		source       string
		paramIndex   int
		wantName     string
		wantType     string
		wantVariadic bool
	}{
		{
			name: "variadic_no_type",
			source: `<?php
function f(...$args) {}
`,
			paramIndex:   0,
			wantName:     "$args",
			wantType:     "",
			wantVariadic: true,
		},
		{
			name: "variadic_with_type",
			source: `<?php
function f(int ...$nums) {}
`,
			paramIndex:   0,
			wantName:     "$nums",
			wantType:     "int",
			wantVariadic: true,
		},
		{
			name: "non_variadic_plain",
			source: `<?php
function f(string $name) {}
`,
			paramIndex:   0,
			wantName:     "$name",
			wantType:     "string",
			wantVariadic: false,
		},
		{
			name: "mixed_regular_then_variadic",
			source: `<?php
function f(string $prefix, int ...$nums) {}
`,
			paramIndex:   1,
			wantName:     "$nums",
			wantType:     "int",
			wantVariadic: true,
		},
		{
			name: "mixed_regular_is_not_variadic",
			source: `<?php
function f(string $prefix, int ...$nums) {}
`,
			paramIndex:   0,
			wantName:     "$prefix",
			wantType:     "string",
			wantVariadic: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := ParseFile(tc.source, token.Latest)
			if result == nil {
				t.Fatal("expected non-nil parse result")
			}
			if len(result.Functions) == 0 {
				t.Fatal("expected at least one function")
			}
			fn := result.Functions[0]
			if tc.paramIndex >= len(fn.Params) {
				t.Fatalf("expected at least %d params, got %d", tc.paramIndex+1, len(fn.Params))
			}
			param := fn.Params[tc.paramIndex]
			if param.Name != tc.wantName {
				t.Errorf("param name: got %q, want %q", param.Name, tc.wantName)
			}
			if param.Type.Name != tc.wantType {
				t.Errorf("param type: got %q, want %q", param.Type, tc.wantType)
			}
			if param.IsVariadic != tc.wantVariadic {
				t.Errorf("IsVariadic: got %v, want %v", param.IsVariadic, tc.wantVariadic)
			}
		})
	}
}

func TestParseReservedWordMethodNames(t *testing.T) {
	source := `<?php
namespace App;

class Foo {
    public function class(): string { return ''; }
    public function match(): bool { return true; }
    public function new(): self { return new self(); }
    public function return(): void {}
    public function normal(): int { return 0; }
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(result.Classes))
	}
	cls := result.Classes[0]
	if len(cls.Methods) != 5 {
		t.Fatalf("expected 5 methods, got %d", len(cls.Methods))
	}
	expected := []string{"class", "match", "new", "return", "normal"}
	for i, name := range expected {
		if cls.Methods[i].Name != name {
			t.Errorf("method %d: expected %q, got %q", i, name, cls.Methods[i].Name)
		}
	}
	// No methods should leak as top-level functions
	if len(result.Functions) != 0 {
		t.Errorf("expected 0 top-level functions, got %d", len(result.Functions))
	}
}

func TestParseTraitUseWithConflictResolution(t *testing.T) {
	source := `<?php
namespace Illuminate\Database\Eloquent;

class Builder {
    use BuildsQueries, ForwardsCalls, QueriesRelationships {
        BuildsQueries::sole as baseSole;
    }

    protected $query;
    protected $model;

    public function with($relations, $callback = null) {
        return $this;
    }

    public function where($column, $operator = null, $value = null) {
        return $this;
    }

    public function first($columns = ['*']) {
        return null;
    }
}
`
	result := ParseFile(source, token.Latest)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(result.Classes))
	}
	cls := result.Classes[0]
	if cls.Name != "Builder" {
		t.Errorf("expected class 'Builder', got %q", cls.Name)
	}
	if len(cls.Methods) < 3 {
		t.Errorf("expected at least 3 methods (with, where, first), got %d", len(cls.Methods))
		for _, m := range cls.Methods {
			t.Logf("  method: %s", m.Name)
		}
	}
}

func TestParseDocBlockPropertyAndMethod(t *testing.T) {
	raw := `/**
	 * User model.
	 *
	 * @property string $name The user name
	 * @property-read int $id
	 * @property-write string $password
	 * @method static Collection all()
	 * @method bool save(array $options) Save the model
	 * @method void setName(string $name, bool $force = false)
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}

	// Properties
	if len(doc.Properties) != 3 {
		t.Fatalf("expected 3 properties, got %d", len(doc.Properties))
	}

	p0 := doc.Properties[0]
	if p0.Type != "string" || p0.Name != "name" || p0.Description != "The user name" {
		t.Errorf("unexpected property 0: %+v", p0)
	}
	if p0.ReadOnly || p0.WriteOnly {
		t.Errorf("property 0 should not be read/write only: %+v", p0)
	}

	p1 := doc.Properties[1]
	if p1.Type != "int" || p1.Name != "id" {
		t.Errorf("unexpected property 1: %+v", p1)
	}
	if !p1.ReadOnly {
		t.Error("property 1 should be read-only")
	}

	p2 := doc.Properties[2]
	if p2.Type != "string" || p2.Name != "password" {
		t.Errorf("unexpected property 2: %+v", p2)
	}
	if !p2.WriteOnly {
		t.Error("property 2 should be write-only")
	}

	// Methods
	if len(doc.Methods) != 3 {
		t.Fatalf("expected 3 methods, got %d", len(doc.Methods))
	}

	m0 := doc.Methods[0]
	if m0.ReturnType != "Collection" || m0.Name != "all" || len(m0.Params) != 0 {
		t.Errorf("unexpected method 0: %+v", m0)
	}

	m1 := doc.Methods[1]
	if m1.ReturnType != "bool" || m1.Name != "save" || !slices.Equal(m1.Params, []DocMethodParam{{Type: "array", Name: "$options"}}) {
		t.Errorf("unexpected method 1: %+v", m1)
	}
	if m1.Description != "Save the model" {
		t.Errorf("unexpected method 1 desc: %q", m1.Description)
	}

	m2 := doc.Methods[2]
	if m2.ReturnType != "void" || m2.Name != "setName" {
		t.Errorf("unexpected method 2: %+v", m2)
	}
	if want := []DocMethodParam{{Type: "string", Name: "$name"}, {Type: "bool", Name: "$force", Default: "false"}}; !slices.Equal(m2.Params, want) {
		t.Errorf("unexpected method 2 params: %+v", m2.Params)
	}
}

func TestParseDocBlockMethodWithoutParentheses(t *testing.T) {
	doc := ParseDocBlock("/**\n * @method Collection getCollection the items\n * @method getName\n */")
	if len(doc.Methods) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(doc.Methods))
	}
	if m := doc.Methods[0]; m.ReturnType != "Collection" || m.Name != "getCollection" || m.Description != "the items" || m.ParsedType == nil {
		t.Errorf("unexpected method 0: %+v", m)
	}
	if m := doc.Methods[1]; m.ReturnType != "" || m.Name != "getName" {
		t.Errorf("unexpected method 1: %+v", m)
	}
}

func TestParseDocBlockMethodNeedsAnIdentifier(t *testing.T) {
	for _, tag := range []string{"?", "-x", "()", "int -x", "int -x()", "1abc()", "int foo-bar()", "static ?"} {
		if doc := ParseDocBlock("/**\n * @method " + tag + "\n */"); len(doc.Methods) != 0 {
			t.Errorf("@method %s: got methods %+v, want none", tag, doc.Methods)
		}
	}
	doc := ParseDocBlock("/**\n * @method ?\n * @method int _ok()\n * @method \u00e9t\u00e9\n */")
	var names []string
	for _, m := range doc.Methods {
		names = append(names, m.Name)
	}
	if want := []string{"_ok", "\u00e9t\u00e9"}; !slices.Equal(names, want) {
		t.Errorf("method names = %q, want %q", names, want)
	}
}

func TestIsIdentifier(t *testing.T) {
	for s, want := range map[string]bool{"": false, "a": true, "_": true, "a1": true, "1a": false, "foo-bar": false, "?": false, "\u00e9": true, "a b": false} {
		if got := IsIdentifier(s); got != want {
			t.Errorf("IsIdentifier(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestParseDocBlockStructuredTypeAliases(t *testing.T) {
	raw := `/**
	 * @phpstan-type Payload array{id: int, name: string}
	 * @phpstan-import-type SharedPayload from External\Message as ImportedPayload
	 * @param Payload $payload
	 * @return ($payload is array{id: int} ? Payload : ImportedPayload)
	 */`
	doc := ParseDocBlock(raw)
	if doc == nil {
		t.Fatal("expected non-nil docblock")
	}
	if len(doc.TypeAliases) != 1 {
		t.Fatalf("expected 1 type alias, got %d", len(doc.TypeAliases))
	}
	if doc.TypeAliases[0].Name != "Payload" {
		t.Fatalf("unexpected alias name %q", doc.TypeAliases[0].Name)
	}
	if doc.TypeAliases[0].ParsedType == nil || doc.TypeAliases[0].ParsedType.String() != "array{id: int, name: string}" {
		t.Fatalf("unexpected alias type %+v", doc.TypeAliases[0].ParsedType)
	}
	if len(doc.ImportedTypes) != 1 {
		t.Fatalf("expected 1 imported alias, got %d", len(doc.ImportedTypes))
	}
	if doc.ImportedTypes[0].Alias != "ImportedPayload" || doc.ImportedTypes[0].From != "External\\Message" {
		t.Fatalf("unexpected imported alias %+v", doc.ImportedTypes[0])
	}
	if doc.Params[0].ParsedType == nil || doc.Params[0].ParsedType.String() != "Payload" {
		t.Fatalf("unexpected parsed param %+v", doc.Params[0].ParsedType)
	}
	if doc.Return.ParsedType == nil || doc.Return.ParsedType.String() != "($payload is array{id: int} ? Payload : ImportedPayload)" {
		t.Fatalf("unexpected parsed return %+v", doc.Return.ParsedType)
	}
}

func TestParseReferenceParameters(t *testing.T) {
	file := ParseFile(`<?php
function f(&$a, array &$b, ?array &$c, A&B &$d, A&B $e, int &...$f, $g) {}
`, token.Latest)
	if len(file.Functions) != 1 {
		t.Fatalf("want one function, got %d", len(file.Functions))
	}
	want := []struct {
		name, typ string
		reference bool
	}{
		{"$a", "", true}, {"$b", "array", true}, {"$c", "?array", true},
		{"$d", "A&B", true}, {"$e", "A&B", false}, {"$f", "int", true}, {"$g", "", false},
	}
	params := file.Functions[0].Params
	if len(params) != len(want) {
		t.Fatalf("want %d params, got %+v", len(want), params)
	}
	for i, w := range want {
		if params[i].Name != w.name || params[i].Type.Name != w.typ || params[i].IsReference != w.reference {
			t.Errorf("param %d: want %+v, got %+v", i, w, params[i])
		}
	}
}

// A comment in a parameter list, as libraries write for a parameter read with
// func_get_args(), isn't a parameter.
func TestCommentInParameterListIsNotAParameter(t *testing.T) {
	file := ParseFile(`<?php
class A {
    public function getValues(/* bool $raw = false */): array { return []; }
    public static function isValid(string $ulid/* , int $format = 1 */): bool { return true; }
}
`, token.Latest)
	if len(file.Classes) != 1 || len(file.Classes[0].Methods) != 2 {
		t.Fatalf("parse: %+v", file.Classes)
	}
	if n := len(file.Classes[0].Methods[0].Params); n != 0 {
		t.Errorf("getValues: %d params, want 0", n)
	}
	if n := len(file.Classes[0].Methods[1].Params); n != 1 {
		t.Errorf("isValid: %d params, want 1", n)
	}
}
