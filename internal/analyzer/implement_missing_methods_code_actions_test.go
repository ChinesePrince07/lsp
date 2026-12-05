package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/parser"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/symbols/symboltest"
)

func TestGetCodeActionsImplementMissingMethodsFromInterface(t *testing.T) {
	source := `<?php
namespace App;

class UserRepository implements RepositoryInterface {
}
`

	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///test.php": source,
		"file:///repo.php": `<?php
namespace App;

interface RepositoryInterface {
    public function find(string $id = 'root'): ?User;
    public function save(User $user): void;
}
`,
		"file:///user.php": `<?php
namespace App;

class User {}
`,
	})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 0},
			End:   protocol.Position{Line: 3, Character: 52},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	var action *protocol.CodeAction
	for i := range actions {
		if actions[i].Title == "Implement missing methods" {
			action = &actions[i]
			break
		}
	}
	if action == nil || action.Edit == nil {
		t.Fatalf("expected implement missing methods action, got %#v", actions)
	}

	edits := action.Edit.Changes["file:///test.php"]
	if len(edits) != 1 {
		t.Fatalf("expected one edit, got %#v", edits)
	}
	text := edits[0].NewText
	if !strings.Contains(text, "public function find(string $id = 'root'): ?User") {
		t.Fatalf("missing copied interface signature:\n%s", text)
	}
	if !strings.Contains(text, "public function save(User $user): void") {
		t.Fatalf("missing second interface method:\n%s", text)
	}
	if !strings.Contains(text, "throw new \\BadMethodCallException(__METHOD__ . ' is not implemented.');") {
		t.Fatalf("missing placeholder body:\n%s", text)
	}
}

func TestGetCodeActionsImplementMissingMethodsFromAbstractParent(t *testing.T) {
	source := `<?php
namespace App;

class ConcreteHandler extends BaseHandler {
}
`

	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///test.php": source,
		"file:///base.php": `<?php
namespace App;

abstract class BaseHandler {
    abstract protected function handle(array $payload): int;
}
`,
	})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 0},
			End:   protocol.Position{Line: 3, Character: 39},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	if len(actions) == 0 {
		t.Fatal("expected refactor action")
	}
	text := actions[0].Edit.Changes["file:///test.php"][0].NewText
	if strings.Contains(text, "abstract protected function") {
		t.Fatalf("generated method should not stay abstract:\n%s", text)
	}
	if !strings.Contains(text, "protected function handle(array $payload): int") {
		t.Fatalf("missing abstract parent signature:\n%s", text)
	}
}

func TestGetCodeActionsImplementMissingMethodsSkipsNonDeclarationLine(t *testing.T) {
	source := `<?php
namespace App;

class UserRepository implements RepositoryInterface {
    private string $name;
}
`

	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///test.php": source,
		"file:///repo.php": `<?php
namespace App;

interface RepositoryInterface {
    public function save(string $id): void;
}
`,
	})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 4, Character: 4},
			End:   protocol.Position{Line: 4, Character: 24},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	for _, action := range actions {
		if action.Title == "Implement missing methods" {
			t.Fatalf("did not expect action away from declaration line: %#v", actions)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsFromExtendedInterfaces(t *testing.T) {
	source := `<?php
namespace App;

class FileStore implements Store {
}
`

	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///test.php": source,
		"file:///store.php": `<?php
namespace App;

use App\Contracts\Readable;

interface Store extends Readable, Writable {
    public function flush(): void;
}

interface Writable {
    public function write(string $key): void;
}
`,
		"file:///readable.php": `<?php
namespace App\Contracts;

interface Readable {
    public function read(string $key): string;
}
`,
	})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 0},
			End:   protocol.Position{Line: 3, Character: 36},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	var text string
	for _, action := range actions {
		if action.Title == "Implement missing methods" && action.Edit != nil {
			for _, edit := range action.Edit.Changes["file:///test.php"] {
				text += edit.NewText
			}
		}
	}
	for _, want := range []string{
		"public function flush(): void",
		"public function read(string $key): string",
		"public function write(string $key): void",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the stub implements %q from the interface or one it extends:\n%s", want, text)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsOnEnum(t *testing.T) {
	source := `<?php
namespace App;

enum Status: string implements HasLabel {
    case Active = 'active';
}
`

	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///test.php": source,
		"file:///label.php": `<?php
namespace App;

interface HasLabel {
    public function label(): string;
}
`,
	})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 0},
			End:   protocol.Position{Line: 3, Character: 5},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	var action *protocol.CodeAction
	for i := range actions {
		if actions[i].Title == "Implement missing methods" {
			action = &actions[i]
			break
		}
	}
	if action == nil || action.Edit == nil {
		t.Fatalf("expected implement missing methods action on the enum, got %#v", actions)
	}
	edits := action.Edit.Changes["file:///test.php"]
	if len(edits) != 1 {
		t.Fatalf("expected one edit, got %#v", edits)
	}
	if edits[0].Range.Start.Line != 5 {
		t.Fatalf("expected the methods before the enum's closing brace on line 5, got line %d", edits[0].Range.Start.Line)
	}
	if !strings.Contains(edits[0].NewText, "public function label(): string") {
		t.Fatalf("missing interface method:\n%s", edits[0].NewText)
	}
}

func implementMissingMethodsText(t *testing.T, sources map[string]string, uri string, line int) string {
	t.Helper()
	return implementMissingMethodsTextOn(t, token.Latest, sources, uri, line)
}

func implementMissingMethodsTextOn(t *testing.T, php token.Version, sources map[string]string, uri string, line int) string {
	t.Helper()
	idx := symbols.NewIndex()
	idx.ReplaceBuiltins(symbols.BuiltinProfile{PHPVersion: php.String(), Grammars: phpparser.OnlyGrammar(php)})
	for uri, src := range sources {
		idx.IndexFileWithSource(uri, src, symbols.SourceProject)
	}
	return implementMissingMethodsTextIn(t, idx, uri, sources[uri], line)
}

func implementMissingMethodsTextIn(t *testing.T, idx *symbols.Index, uri, source string, line int) string {
	t.Helper()
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	actions := a.GetCodeActions(uri, source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		Range:        protocol.Range{Start: protocol.Position{Line: line, Character: 0}, End: protocol.Position{Line: line, Character: 1}},
		Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})
	for _, action := range actions {
		if action.Title != "Implement missing methods" || action.Edit == nil {
			continue
		}
		edits := action.Edit.Changes[uri]
		if len(edits) != 1 {
			t.Fatalf("expected one edit, got %#v", edits)
		}
		return edits[0].NewText
	}
	t.Fatalf("expected implement missing methods action, got %#v", actions)
	return ""
}

func TestGetCodeActionsImplementMissingMethodsKeepsAByReferenceReturn(t *testing.T) {
	source := "<?php\nnamespace App;\n\nclass Box implements Reads {\n}\n"
	text := implementMissingMethodsText(t, map[string]string{
		"file:///test.php":  source,
		"file:///reads.php": "<?php\nnamespace App;\ninterface Reads { public function &ref(): array; public static function &all(); }\n",
	}, "file:///test.php", 3)
	for _, want := range []string{
		"public function &ref(): array",
		"public static function &all()",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsDropsTypesTheProjectPHPCannotDeclare(t *testing.T) {
	source := "<?php\nnamespace App;\n\nclass Bag implements \\JsonSerializable, \\Countable, \\ArrayAccess {\n}\n"
	text := implementMissingMethodsTextOn(t, token.PHP74, map[string]string{"file:///test.php": source}, "file:///test.php", 3)
	for _, want := range []string{"public function jsonSerialize()\n", "public function count(): int\n", "public function offsetGet($offset)\n", "public function offsetSet($offset, $value): void\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsWritesASourceInterfaceAsDeclaredOnAnOlderPHP(t *testing.T) {
	source := "<?php\nnamespace App;\n\nclass Users implements \\Lib\\Repo {\n}\n"
	idx := symbols.NewIndex()
	idx.ReplaceBuiltins(symbols.BuiltinProfile{PHPVersion: token.PHP74.String(), Grammars: phpparser.OnlyGrammar(token.PHP74)})
	idx.IndexFileWithSource("file:///test.php", source, symbols.SourceProject)
	idx.IndexFileWithSource("file:///vendor/lib/Repo.php", `<?php
namespace Lib;

interface Repo {
    public function find(int|string $id): static;
    public function value(): mixed;
}
`, symbols.SourceVendor)
	text := implementMissingMethodsTextIn(t, idx, "file:///test.php", source, 3)
	for _, want := range []string{
		"public function find(int|string $id): static\n",
		"public function value(): mixed\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestRenderImplementMissingMethodWritesOnlyTypesTheVersionCanDeclare(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		since token.Version
	}{
		{"int", token.PHP74},
		{"?Countable", token.PHP74},
		{"iterable", token.PHP74},
		{"self", token.PHP74},
		{"int|string", token.PHP80},
		{"mixed", token.PHP80},
		{"static", token.PHP80},
		{"string|false", token.PHP80},
		{"Countable|null", token.PHP80},
		{"never", token.PHP81},
		{"Countable&Traversable", token.PHP81},
		{"(Countable&Traversable)|array", token.PHP82},
		{"(Countable&Traversable)|null", token.PHP82},
		{"null", token.PHP82},
		{"false", token.PHP82},
		{"?false", token.PHP82},
		{"false|null", token.PHP82},
		{"true", token.PHP82},
		{"int|true", token.PHP82},
	} {
		member := &symbols.Symbol{Name: "run", ReturnType: tc.typ, Source: symbols.SourceBuiltin}
		for php := token.PHP74; php <= token.Latest; php++ {
			text, ok := renderImplementMissingMethod(member, "", &parser.FileNode{}, php)
			if !ok {
				t.Fatalf("%s on PHP %s: not rendered", tc.typ, php)
			}
			signature, _, _ := strings.Cut(text, "\n")
			want := "public function run()"
			if php >= tc.since {
				want += ": " + tc.typ
			}
			if signature != want {
				t.Errorf("%s on PHP %s: got %q, want %q", tc.typ, php, signature, want)
			}
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsFromBuiltinInterfaces(t *testing.T) {
	source := `<?php
namespace App;

class Bag implements \Countable, \ArrayAccess, \JsonSerializable, \Iterator {
}
`
	text := implementMissingMethodsText(t, map[string]string{"file:///test.php": source}, "file:///test.php", 3)
	for _, want := range []string{
		"    public function count(): int\n    {\n        throw new \\BadMethodCallException(__METHOD__ . ' is not implemented.');\n    }",
		"public function jsonSerialize(): mixed\n",
		"public function offsetExists(mixed $offset): bool\n",
		"public function offsetGet(mixed $offset): mixed\n",
		"public function offsetSet(mixed $offset, mixed $value): void\n",
		"public function offsetUnset(mixed $offset): void\n",
		"public function current(): mixed\n",
		"public function key(): mixed\n",
		"public function next(): void\n",
		"public function rewind(): void\n",
		"public function valid(): bool\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsRendersTheSignatureForTheTargetFile(t *testing.T) {
	source := `<?php
namespace App\Http;

use Lib\Contracts\Store as StoreContract;
use Lib\Models\Item;

class Shop implements StoreContract {
}
`
	text := implementMissingMethodsText(t, map[string]string{
		"file:///test.php": source,
		"file:///contracts.php": `<?php
namespace Lib\Contracts;

use Lib\Models\Item;
use Lib\Models\Cart;

interface Reads { public static function find(int|string $id, ?Cart $cart = null): ?Item; }
interface Store extends Reads {
    abstract public function put(Item &$item, string ...$tags): void;
    public function fill(\Traversable&\Countable $items, array $options = []): static;
}
`,
		"file:///models.php": "<?php\nnamespace Lib\\Models;\nclass Item {}\nclass Cart {}\n",
	}, "file:///test.php", 6)
	for _, want := range []string{
		"public static function find(int|string $id, ?\\Lib\\Models\\Cart $cart = null): ?Item",
		"public function put(Item &$item, string ...$tags): void",
		"public function fill(\\Traversable&\\Countable $items, array $options = []): static",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "abstract") {
		t.Errorf("an implementation isn't abstract:\n%s", text)
	}
}

func TestGetCodeActionsImplementMissingMethodsRendersEveryNativeType(t *testing.T) {
	source := "<?php\nnamespace App;\n\nclass Box implements Holds {\n}\n"
	text := implementMissingMethodsText(t, map[string]string{
		"file:///test.php": source,
		"file:///holds.php": `<?php
namespace App;
interface Holds {
    function area(): float;
    public function each(callable $fn, ?callable $fallback = null): iterable;
    public function read(string $id): string|false;
    public function pick((\Countable&\Traversable)|null $items): true;
}
`,
	}, "file:///test.php", 3)
	for _, want := range []string{
		"public function area(): float",
		"public function each(callable $fn, ?callable $fallback = null): iterable",
		"public function read(string $id): string|false",
		"public function pick((\\Countable&\\Traversable)|null $items): true",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestRenderImplementMissingMethodRefusesTypesPHPCannotDeclare(t *testing.T) {
	for _, member := range []*symbols.Symbol{
		{Name: "load", Params: []symbols.ParamInfo{{Name: "$ids", Type: "list<int>"}}},
		{Name: "rows", ReturnType: "array<string, int>"},
		{Name: "map", Params: []symbols.ParamInfo{{Name: "$fn", Type: "callable(int): string"}}},
		{Name: "mode", ReturnType: "'fast'|'slow'"},
		{Name: "loose", Params: []symbols.ParamInfo{{Name: "$x", Type: "int|"}}},
	} {
		if text, ok := renderImplementMissingMethod(member, "    ", nil, token.Latest); ok {
			t.Errorf("%s has a type only PHPDoc can spell and is not rendered as code:\n%s", member.Name, text)
		}
	}
}

func TestGetCodeActionsImplementMissingMethodsWritesASelfParameterAsItsDeclaringType(t *testing.T) {
	source := "<?php\nnamespace App;\n\nclass Money extends \\Lib\\Value implements \\Lib\\Comparable {\n}\n"
	text := implementMissingMethodsText(t, map[string]string{
		"file:///test.php": source,
		"file:///lib.php": `<?php
namespace Lib;

interface Comparable {
    public function compare(self $other, ?self $fallback = null): self;
}
abstract class Value {
    abstract public function equals(self|int $other): bool;
}
`,
	}, "file:///test.php", 3)
	for _, want := range []string{
		"public function compare(\\Lib\\Comparable $other, ?\\Lib\\Comparable $fallback = null): self\n",
		"public function equals(\\Lib\\Value|int $other): bool\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestImplementMissingMethodsResolvesNamesWithTheIndexsGrammar(t *testing.T) {
	const uri = "file:///test.php"
	source := `<?php
namespace App;

#[Pinned] function pinned() {} use Other\RepositoryInterface;

class UserRepository implements RepositoryInterface {
}
`
	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///repo.php": `<?php
namespace App;

interface RepositoryInterface {
    public function find(string $id): void;
}
`,
		"file:///other.php": `<?php
namespace Other;

interface RepositoryInterface {
    public function purge(): void;
}
`,
	})
	symboltest.PinToPHP74(t, a.index, uri, source)

	actions := a.GetCodeActions(uri, source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		Range: protocol.Range{
			Start: protocol.Position{Line: 5, Character: 0},
			End:   protocol.Position{Line: 5, Character: 52},
		},
		Context: protocol.CodeActionContext{Only: []protocol.CodeActionKind{"refactor"}},
	})

	for _, action := range actions {
		if action.Title != "Implement missing methods" || action.Edit == nil {
			continue
		}
		text := action.Edit.Changes[uri][0].NewText
		if !strings.Contains(text, "public function find(string $id): void") || strings.Contains(text, "purge") {
			t.Errorf("the methods come from the interface PHP 7.4 reads, where the import is a comment:\n%s", text)
		}
		return
	}
	t.Fatalf("expected implement missing methods action, got %#v", actions)
}
