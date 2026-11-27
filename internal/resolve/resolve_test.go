package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func setupResolver() *Resolver {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Logger.php", `<?php
namespace Monolog;
class Logger {
    public function info(string $message): void {}
    public function error(string $message): void {}
}
`)
	idx.IndexFile("file:///app/Service.php", `<?php
namespace App;
use Monolog\Logger;
class Service {
    private Logger $logger;
    public function run(): string { return ""; }
    /** @return static */
    public function fluent() {}
    /** @return $this */
    public function chain() {}
    /** @var string */
    public $name;
    /** @return \Monolog\Logger|null */
    public function getLogger() {}
    /** @return Builder<static> */
    public function query() {}
}
`)
	return NewResolver(idx)
}

func TestNewResolver(t *testing.T) {
	idx := symbols.NewIndex()
	r := NewResolver(idx)
	if r == nil || r.Index != idx {
		t.Fatal("NewResolver should create resolver with index")
	}
}

func TestResolveClassName(t *testing.T) {
	r := setupResolver()
	file := parser.ParseFile(`<?php
namespace App;
use Monolog\Logger;
class Foo {}
`, token.Latest)

	tests := []struct {
		name, input, want string
	}{
		{"empty", "", ""},
		{"via use statement", "Logger", "Monolog\\Logger"},
		{"FQN with backslash", "\\Monolog\\Logger", "Monolog\\Logger"},
		{"nullable stripped", "?Logger", "Monolog\\Logger"},
		{"in current namespace", "Service", "App\\Service"},
		{"unknown stays as-is", "Unknown", "Unknown"},
		{"nil file returns name", "Foo", "Foo"},
		{"union", "Logger|Service|null", "Monolog\\Logger|App\\Service|null"},
		{"DNF", "(Logger&\\Countable)|null", "(Monolog\\Logger&Countable)|null"},
		{"shape key that looks like a class", "array{Logger: Logger}|null", "array{Logger: Monolog\\Logger}|null"},
		{"literal string", "'Logger'|Logger", "'Logger'|Monolog\\Logger"},
		{"generic", "Collection<int, Logger|Service>", "Collection<int, Monolog\\Logger|App\\Service>"},
		{"callable", "callable(Logger): Service", "callable(Monolog\\Logger): App\\Service"},
		{"unclosed generic", "Logger<", "Logger<"},
		{"unclosed shape", "array{a", "array{a"},
		{"qualified union", "\\Monolog\\Logger|null", "Monolog\\Logger|null"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := file
			if tt.name == "nil file returns name" {
				f = nil
			}
			got := r.ResolveClassName(tt.input, f)
			if got != tt.want {
				t.Errorf("ResolveClassName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestFindEnclosingClass(t *testing.T) {
	file := parser.ParseFile(`<?php
namespace App;
class Foo {
    public function bar() {}
}
class Baz {}
`, token.Latest)

	t.Run("inside class", func(t *testing.T) {
		fqn := FindEnclosingClass(file, textpos.Position{Line: 3})
		if fqn != "App\\Foo" {
			t.Errorf("got %q, want App\\Foo", fqn)
		}
	})

	t.Run("nil file", func(t *testing.T) {
		if FindEnclosingClass(nil, textpos.Position{Line: 0}) != "" {
			t.Error("nil file should return empty")
		}
	})

	t.Run("before any class", func(t *testing.T) {
		fqn := FindEnclosingClass(file, textpos.Position{Line: 0})
		if fqn != "" {
			t.Errorf("before class should be empty, got %q", fqn)
		}
	})
}

func TestFindEnclosingMethod(t *testing.T) {
	file := parser.ParseFile(`<?php
class Foo {
    public function bar() {
        echo "hello";
    }
    public function baz() {}
}
`, token.Latest)

	t.Run("inside method", func(t *testing.T) {
		m := FindEnclosingMethod(file, textpos.Position{Line: 3})
		if m == nil || m.Name != "bar" {
			t.Errorf("expected bar, got %v", m)
		}
	})

	t.Run("nil file", func(t *testing.T) {
		if FindEnclosingMethod(nil, textpos.Position{Line: 0}) != nil {
			t.Error("nil file should return nil")
		}
	})
}

func TestFindMember(t *testing.T) {
	r := setupResolver()

	t.Run("method lookup", func(t *testing.T) {
		m := r.FindMember("App\\Service", "run")
		if m == nil || m.Name != "run" {
			t.Errorf("expected run, got %v", m)
		}
	})

	t.Run("property lookup with $", func(t *testing.T) {
		m := r.FindMember("App\\Service", "$logger")
		if m == nil {
			t.Error("expected $logger member")
		}
	})

	t.Run("property lookup without $", func(t *testing.T) {
		m := r.FindMember("App\\Service", "logger")
		if m == nil {
			t.Error("expected logger member (without $)")
		}
	})

	t.Run("missing member", func(t *testing.T) {
		if r.FindMember("App\\Service", "nonexistent") != nil {
			t.Error("expected nil for missing member")
		}
	})

	t.Run("inherited member", func(t *testing.T) {
		m := r.FindMember("Monolog\\Logger", "info")
		if m == nil {
			t.Error("expected info method")
		}
	})
}

func TestMemberType(t *testing.T) {
	r := setupResolver()
	file := parser.ParseFile(`<?php
namespace App;
use Monolog\Logger;
`, token.Latest)

	t.Run("return type from hint", func(t *testing.T) {
		m := r.FindMember("App\\Service", "run")
		typ := r.MemberType(m, file)
		if typ != "string" {
			t.Errorf("expected string, got %q", typ)
		}
	})

	t.Run("static resolves to parent", func(t *testing.T) {
		m := r.FindMember("App\\Service", "fluent")
		typ := r.MemberType(m, file)
		if typ != "App\\Service" {
			t.Errorf("expected App\\Service, got %q", typ)
		}
	})

	t.Run("$this resolves to parent", func(t *testing.T) {
		m := r.FindMember("App\\Service", "chain")
		typ := r.MemberType(m, file)
		if typ != "App\\Service" {
			t.Errorf("expected App\\Service, got %q", typ)
		}
	})

	t.Run("property type from @var docblock", func(t *testing.T) {
		m := r.FindMember("App\\Service", "name")
		typ := r.MemberType(m, file)
		if typ != "string" {
			t.Errorf("expected string, got %q", typ)
		}
	})

	t.Run("union type takes first non-null", func(t *testing.T) {
		m := r.FindMember("App\\Service", "getLogger")
		typ := r.MemberType(m, file)
		if typ != "Monolog\\Logger" {
			t.Errorf("expected Monolog\\Logger, got %q", typ)
		}
	})

	t.Run("generic stripped", func(t *testing.T) {
		m := r.FindMember("App\\Service", "query")
		typ := r.MemberType(m, file)
		if typ != "Builder" {
			t.Errorf("expected Builder (generic stripped), got %q", typ)
		}
	})

	t.Run("void returns empty", func(t *testing.T) {
		m := r.FindMember("Monolog\\Logger", "info")
		typ := r.MemberType(m, file)
		if typ != "" {
			t.Errorf("expected empty for void, got %q", typ)
		}
	})

	t.Run("constant kind returns empty", func(t *testing.T) {
		typ := r.MemberType(&symbols.Symbol{Kind: symbols.KindConstant}, file)
		if typ != "" {
			t.Errorf("expected empty for constant, got %q", typ)
		}
	})
}

func TestResolveVariableType(t *testing.T) {
	r := setupResolver()

	t.Run("$this resolves to enclosing class", func(t *testing.T) {
		file := parser.ParseFile(`<?php
namespace App;
class Service {
    public function foo() { $this->bar(); }
}
`, token.Latest)
		lines := SplitLines(`<?php
namespace App;
class Service {
    public function foo() { $this->bar(); }
}
`)
		typ := r.ResolveVariableType("$this", lines, textpos.Position{Line: 3}, file)
		if typ != "App\\Service" {
			t.Errorf("expected App\\Service, got %q", typ)
		}
	})

	t.Run("parameter type", func(t *testing.T) {
		source := `<?php
namespace App;
use Monolog\Logger;
class Foo {
    public function bar(Logger $log) {
        $log->info("x");
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		lines := SplitLines(source)
		typ := r.ResolveVariableType("$log", lines, textpos.Position{Line: 5}, file)
		if typ != "Monolog\\Logger" {
			t.Errorf("expected Monolog\\Logger, got %q", typ)
		}
	})

	t.Run("$var = new ClassName()", func(t *testing.T) {
		source := `<?php
use Monolog\Logger;
$x = new Logger();
$x->info("test");
`
		file := parser.ParseFile(source, token.Latest)
		lines := SplitLines(source)
		typ := r.ResolveVariableType("$x", lines, textpos.Position{Line: 3}, file)
		if typ != "Monolog\\Logger" {
			t.Errorf("expected Monolog\\Logger, got %q", typ)
		}
	})

	t.Run("nil file", func(t *testing.T) {
		if r.ResolveVariableType("$x", nil, textpos.Position{}, nil) != "" {
			t.Error("nil file should return empty")
		}
	})

	t.Run("$var = get_class($obj) resolves to string", func(t *testing.T) {
		idx := symbols.NewIndex()
		idx.RegisterBuiltins()
		r2 := NewResolver(idx)
		source := `<?php
$provider = new stdClass();
$providerClass = get_class($provider);
echo $providerClass;
`
		file := parser.ParseFile(source, token.Latest)
		lines := SplitLines(source)
		typ := r2.ResolveVariableType("$providerClass", lines, textpos.Position{Line: 3}, file)
		if typ != "string" {
			t.Errorf("expected string, got %q", typ)
		}
	})

	t.Run("ResolveVariableTypeTyped: $var = get_class($obj) resolves to string", func(t *testing.T) {
		idx := symbols.NewIndex()
		idx.RegisterBuiltins()
		r2 := NewResolver(idx)
		source := `<?php
$provider = new stdClass();
$providerClass = get_class($provider);
echo $providerClass;
`
		file := parser.ParseFile(source, token.Latest)
		lines := SplitLines(source)
		rt := r2.ResolveVariableTypeTyped("$providerClass", lines, textpos.Position{Line: 3}, file)
		if rt.FQN != "string" {
			t.Errorf("expected string, got %q", rt.FQN)
		}
	})
}

func TestInferLiteralType(t *testing.T) {
	tests := []struct {
		expr, want string
	}{
		{"'hello'", "string"},
		{`"hello"`, "string"},
		{"true", "bool"},
		{"false", "bool"},
		{"null", "null"},
		{"[1, 2]", "array"},
		{"array(1)", "array"},
		{"42", "int"},
		{"-5", "int"},
		{"3.14", "float"},
		{"1e10", "float"},
		{"", ""},
		{"$var", ""},
	}

	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			if got := InferLiteralType(tt.expr); got != tt.want {
				t.Errorf("InferLiteralType(%q) = %q, want %q", tt.expr, got, tt.want)
			}
		})
	}
}

func TestJoinChainLines(t *testing.T) {
	t.Run("single line no-op", func(t *testing.T) {
		lines := []string{"Category::query()->get()"}
		joined, offset := JoinChainLines(lines, 0, 24)
		if joined != "Category::query()->get()" || offset != 24 {
			t.Errorf("got %q offset %d", joined, offset)
		}
	})

	t.Run("two-line chain", func(t *testing.T) {
		lines := []string{"Category::query()", "    ->get()"}
		joined, _ := JoinChainLines(lines, 1, 6)
		if joined != "Category::query()    ->get()" {
			t.Errorf("got %q", joined)
		}
	})

	t.Run("three-line chain", func(t *testing.T) {
		lines := []string{"Category::query()", "    ->with('rel')", "    ->get()"}
		joined, _ := JoinChainLines(lines, 2, 6)
		if joined != "Category::query()    ->with('rel')    ->get()" {
			t.Errorf("got %q", joined)
		}
	})

	t.Run("argument list of hundreds of lines with brackets in strings", func(t *testing.T) {
		lines := []string{"$x = 1;", "Collection::make(["}
		for i := 0; i < 400; i++ {
			lines = append(lines, `    ['form' => '[{"a":[1]}]'],`)
		}
		lines = append(lines, "])->each(fn ($i) => $i);")
		last := len(lines) - 1
		joined, offset := JoinChainLines(lines, last, 4)
		if !strings.HasPrefix(joined, "Collection::make([") || !strings.HasPrefix(joined[offset:], "each(") {
			t.Errorf("joined starts %q, at offset %q", joined[:min(30, len(joined))], joined[offset:min(offset+10, len(joined))])
		}
	})

	t.Run("non-chain line not joined", func(t *testing.T) {
		lines := []string{"$x = 1;", "$y = 2;"}
		joined, offset := JoinChainLines(lines, 1, 3)
		if joined != "$y = 2;" || offset != 3 {
			t.Errorf("got %q offset %d", joined, offset)
		}
	})

	t.Run("out of bounds", func(t *testing.T) {
		lines := []string{"hello"}
		joined, offset := JoinChainLines(lines, 5, 0)
		if joined != "" || offset != 0 {
			t.Errorf("got %q offset %d", joined, offset)
		}
	})

	t.Run("nullsafe chain", func(t *testing.T) {
		lines := []string{"$user", "    ?->getName()"}
		joined, _ := JoinChainLines(lines, 1, 6)
		if joined != "$user    ?->getName()" {
			t.Errorf("got %q", joined)
		}
	})
}

func TestBuildFQN(t *testing.T) {
	if got := BuildFQN("App", "Service"); got != "App\\Service" {
		t.Errorf("got %q", got)
	}
	if got := BuildFQN("", "Service"); got != "Service" {
		t.Errorf("got %q", got)
	}
}

func TestWordAt(t *testing.T) {
	lines := []string{"$user->getName()"}

	t.Run("variable", func(t *testing.T) {
		w := WordAt(lines, textpos.Position{Line: 0, Character: 0})
		if w != "$user" {
			t.Errorf("got %q", w)
		}
	})

	t.Run("method name", func(t *testing.T) {
		w := WordAt(lines, textpos.Position{Line: 0, Character: 7})
		if w != "getName" {
			t.Errorf("got %q", w)
		}
	})

	t.Run("out of bounds line", func(t *testing.T) {
		if WordAt(lines, textpos.Position{Line: 5, Character: 0}) != "" {
			t.Error("expected empty for OOB line")
		}
	})

	t.Run("out of bounds character", func(t *testing.T) {
		if WordAt(lines, textpos.Position{Line: 0, Character: 100}) != "" {
			t.Error("expected empty for OOB character")
		}
	})
}

func TestIsWordChar(t *testing.T) {
	for _, ch := range "abcABC019_\\" {
		if !IsWordChar(byte(ch)) {
			t.Errorf("expected true for %c", ch)
		}
	}
	for _, ch := range " ->:()'" {
		if IsWordChar(byte(ch)) {
			t.Errorf("expected false for %c", ch)
		}
	}
	for _, b := range []byte("größe€") {
		if !IsWordChar(b) {
			t.Errorf("expected true for byte %#x: PHP names take any byte from 0x80", b)
		}
	}
}

func TestExtractContainerCallArg(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"app('request')", "request"},
		{`app("cache")`, "cache"},
		{"resolve('log')", "log"},
		{"$container->get('mailer')", "mailer"},
		{"$this->app->make('auth')", "auth"},
		{"app('request', 'extra')", "request"},
		{"someFunc('x')", ""},
		{"no parens", ""},
		{"app(Request::class)", "Request::class"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := ExtractContainerCallArg(tt.input); got != tt.want {
				t.Errorf("ExtractContainerCallArg(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestGetLineAt(t *testing.T) {
	source := "line0\nline1\nline2"
	if got := GetLineAt(source, 1); got != "line1" {
		t.Errorf("got %q", got)
	}
	if got := GetLineAt(source, 5); got != "" {
		t.Errorf("expected empty for OOB, got %q", got)
	}
}

func TestGetWordAt(t *testing.T) {
	source := "$user->getName()"
	w := GetWordAt(source, textpos.Position{Line: 0, Character: 0})
	if w != "$user" {
		t.Errorf("got %q", w)
	}
}

func TestInferLiteralTypeClassConstant(t *testing.T) {
	for expr, want := range map[string]string{
		"self::class": "string", "static::class": "string", "parent::class": "string",
		"Foo::class": "string", "\\App\\Foo::class": "string", "Foo::CLASS_NAME": "",
	} {
		if got := InferLiteralType(expr); got != want {
			t.Errorf("InferLiteralType(%q) = %q, want %q", expr, got, want)
		}
	}
}

// TestFindAccessedMemberByUse checks that a call finds the method and a plain
// access the property when a class has both under one name, as Laravel's
// scheduled Event has a $timezone property and a timezone() method from a trait.
func TestFindAccessedMemberByUse(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///e.php", `<?php
trait Frequencies { /** @return $this */ public function timezone($tz) { return $this; } }
class Event { use Frequencies; /** @var \DateTimeZone|string */ public $timezone; }
`)
	r := NewResolver(idx)
	if m := r.FindAccessedMember("Event", "timezone", CallAccess); m == nil || m.Kind != symbols.KindMethod {
		t.Errorf("call: got %#v, want the method", m)
	}
	if m := r.FindAccessedMember("Event", "timezone", PropertyAccess); m == nil || m.Kind != symbols.KindProperty {
		t.Errorf("access: got %#v, want the property", m)
	}
}

// A PHPDoc type means what the declaring file's imports say, even where the
// caller imports another class with the same short name.
func TestMemberTypeUsesDeclaringFileImports(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model/Product.php", `<?php
namespace Magento\Catalog\Model;
class Product { public function getSku() {} }
`)
	idx.IndexFile("file:///vendor/Helper.php", `<?php
namespace Magento\Catalog\Helper;
use Magento\Catalog\Model\Product;
class Helper {
    /** @return Product */
    public function initialize($id) {}
    /** @var Product */
    public $current;
}
`)
	idx.IndexFile("file:///app/Product.php", `<?php
namespace App;
class Product {}
`)
	r := NewResolver(idx)
	caller := parser.ParseFile(`<?php
namespace App\Http;
use App\Product;
`, token.Latest)
	for _, name := range []string{"initialize", "$current"} {
		m := r.FindMember("Magento\\Catalog\\Helper\\Helper", name)
		if m == nil {
			t.Fatalf("%s not found", name)
		}
		if got := r.MemberType(m, caller); got != "Magento\\Catalog\\Model\\Product" {
			t.Errorf("MemberType(%s) = %q, want Magento\\Catalog\\Model\\Product", name, got)
		}
		if got := r.MemberTypeResolved(m, caller, "", nil).FQN; got != "Magento\\Catalog\\Model\\Product" {
			t.Errorf("MemberTypeResolved(%s) = %q, want Magento\\Catalog\\Model\\Product", name, got)
		}
	}
}

// A variable's remembered type ends with the write that gave it, and a call
// that may narrow it keeps it from being remembered at all.
func TestVariableTypeMemoFollowsWrites(t *testing.T) {
	src := `<?php
namespace App;
class A { public function a(): void {} }
class B { public function b(): void {} }
class Check {
    /** @phpstan-assert B $x */
    public static function isB($x): void {}
}
function run(): void {
    $x = new A();
    echo $x;
    echo $x;
    $x = new B();
    echo $x;
    $y = new A();
    Check::isB($y);
    echo $y;
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	r := NewResolver(idx)
	file := parser.ParseFile(src, token.Latest)
	lines := SplitLines(src)
	at := func(v string, line int) string {
		return r.ResolveVariableTypeTyped(v, lines, textpos.Position{Line: line, Character: 9}, file).String()
	}
	for _, c := range []struct {
		v    string
		line int
		want string
	}{{"$x", 10, "App\\A"}, {"$x", 11, "App\\A"}, {"$x", 13, "App\\B"}, {"$x", 11, "App\\A"}, {"$y", 16, "App\\B"}} {
		if got := at(c.v, c.line); got != c.want {
			t.Errorf("%s at %d = %q, want %q", c.v, c.line, got, c.want)
		}
	}
}

func TestAccessedMemberOn(t *testing.T) {
	idx := symbols.NewIndex()
	idx.SetScopeConventions(map[string]symbols.ScopeConvention{"Builder": {Prefix: "scope"}})
	idx.IndexFile("file:///a.php", `<?php
class Builder { public function where() { return $this; } }
/** @mixin Builder */
class Category { public $status; public function status() {} public function scopeActive($query) {} }
`)
	r := NewResolver(idx)
	category := ResolvedType{FQN: "Category"}
	builder := ResolvedType{FQN: "Builder", Params: []ResolvedType{category}}
	for _, tc := range []struct {
		name   string
		owner  ResolvedType
		member string
		access MemberAccess
		want   string
		kind   symbols.SymbolKind
	}{
		{"a call finds the method", category, "status", CallAccess, "Category::status", symbols.KindMethod},
		{"an access finds the property", category, "status", PropertyAccess, "Category::$status", symbols.KindProperty},
		{"a member of a @mixin", category, "where", CallAccess, "Builder::where", symbols.KindMethod},
		{"a scope through the builder's type argument", builder, "active", CallAccess, "Category::scopeActive", symbols.KindMethod},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := r.AccessedMemberOn(tc.owner, tc.member, tc.access)
			if m == nil || m.FQN != tc.want || m.Kind != tc.kind {
				t.Errorf("AccessedMemberOn(%s, %q, %v) = %#v, want %s (%v)", tc.owner.FQN, tc.member, tc.access, m, tc.want, tc.kind)
			}
		})
	}
	if m := r.AccessedMemberOn(builder, "missing", CallAccess); m != nil {
		t.Errorf("AccessedMemberOn(Builder, missing) = %s, want nil", m.FQN)
	}
}

func TestMemberTypeReadsUnionPartsWhole(t *testing.T) {
	idx := symbols.NewIndex()
	src := `<?php
namespace App;
use Monolog\Logger;
class Logs {
    public function pair(): (Logger&\Countable)|null {}
    /** @return array{a: int|string}|Logger */
    public function shaped() {}
    /** @return callable(int|string): void|Logger */
    public function handler() {}
    /** @return self|null */
    public function maybeSelf() {}
}
`
	idx.IndexFile("file:///app/Logs.php", src)
	idx.IndexFile("file:///vendor/Logger.php", `<?php
namespace Monolog;
class Logger {}
`)
	r := NewResolver(idx)
	file := parser.ParseFile(src, token.Latest)
	for member, want := range map[string]string{
		"pair":      `Monolog\Logger`,
		"shaped":    "array",
		"handler":   "callable",
		"maybeSelf": `App\Logs`,
	} {
		if got := r.MemberType(r.FindMember(`App\Logs`, member), file); got != want {
			t.Errorf("MemberType(%s) = %q, want %q", member, got, want)
		}
	}
}

func BenchmarkMemberTypeOfAUnion(b *testing.B) {
	r := setupResolver()
	file := parser.ParseFile(`<?php
namespace App;
use Monolog\Logger;
`, token.Latest)
	m := r.FindMember(`App\Service`, "getLogger")
	b.ReportAllocs()
	for b.Loop() {
		if r.MemberType(m, file) != `Monolog\Logger` {
			b.Fatal("wrong type")
		}
	}
}

func TestMemberTypeReadsTheWholeVarType(t *testing.T) {
	src := `<?php
namespace App;
use Monolog\Logger;
use Illuminate\Support\Collection;
class Holder {
    /** @var array{a: int, b: string} */
    public $row;
    /** @var callable(int, string): void */
    public $handler;
    /** @var Collection<int, Logger> the loggers */
    public $loggers;
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Holder.php", src)
	r := NewResolver(idx)
	file := parser.ParseFile(src, token.Latest)
	for member, want := range map[string]string{
		"row":     "array",
		"handler": "callable",
		"loggers": `Illuminate\Support\Collection`,
	} {
		if got := r.MemberType(r.FindMember(`App\Holder`, member), file); got != want {
			t.Errorf("MemberType($%s) = %q, want %q", member, got, want)
		}
	}
}

func BenchmarkResolveClassName(b *testing.B) {
	r := setupResolver()
	file := parser.ParseFile(`<?php
namespace App;
use Monolog\Logger;
`, token.Latest)
	b.ReportAllocs()
	for b.Loop() {
		r.ResolveClassName("Logger", file)
		r.ResolveClassName("Logger|Service|null", file)
		r.ResolveClassName("(Logger&\\Countable)|null", file)
	}
}

func TestNativeParameterTypesAreReadAsTypes(t *testing.T) {
	src := `<?php
namespace App;
class User {}
class Repo {
    public function find(?User $u, int|string $s, User|int $m): void {
        echo $u, $s, $m;
    }
}
function run(?User $u, int|string $s): void {
    echo $u, $s;
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	r := NewResolver(idx)
	file := parser.ParseFile(src, token.Latest)
	lines := SplitLines(src)
	for _, c := range []struct {
		line int
		v    string
		want string
	}{
		{5, "$u", `?App\User`},
		{5, "$s", `int|string`},
		{5, "$m", `App\User|int`},
		{9, "$u", `?App\User`},
		{9, "$s", `int|string`},
	} {
		col := strings.Index(lines[c.line], c.v) + 1
		if got := r.ResolveVariableTypeTyped(c.v, lines, textpos.Position{Line: c.line, Character: col}, file).FullString(); got != c.want {
			t.Errorf("%s on line %d: got %q, want %q", c.v, c.line, got, c.want)
		}
	}
}
