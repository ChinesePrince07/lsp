package diagnostics

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/checks"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestAnalyzeOnSave(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	cfg := config.DefaultConfig()
	p := NewProvider(idx, "none", "/tmp", nil, cfg)

	// With no resolvers set, should still not panic
	p.AnalyzeOnSave("file:///test.php", `<?php class Foo {}`)

	// Results should be cached
	diags := p.Analyze("file:///test.php", `<?php class Foo {}`)
	_ = diags // may be empty, just verifying no panic
}

func TestAnalyzeOnSaveWithTypeResolver(t *testing.T) {
	idx := symbols.NewIndex()
	cfg := config.DefaultConfig()
	p := NewProvider(idx, "none", "/tmp", nil, cfg)
	p.TypeResolver = func(*parser.FileNode, ast.Expr) string {
		return "SomeClass" // non-nullable
	}

	source := `<?php
class Foo {
    public function bar(SomeClass $x): void {
        $x?->method();
    }
}
`
	p.AnalyzeOnSave("file:///test.php", source)
	diags := p.Analyze("file:///test.php", source)

	// Should have redundant-nullsafe finding
	found := false
	for _, d := range diags {
		if d.Code == "redundant-nullsafe" {
			found = true
		}
	}
	if !found {
		t.Error("expected redundant-nullsafe diagnostic from AnalyzeOnSave")
	}
}

func TestFilterByConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	// Use JSON round-trip to build the rules map (backward compatible with legacy bool values).
	_ = cfg.SetDiagnosticRulesJSON(`{"unused-import":true,"unreachable-code":false}`)
	p := NewProvider(symbols.NewIndex(), "none", "/tmp", nil, cfg)

	source := `<?php
use App\Models\User;
class Foo {
    public function bar(): string {
        return "x";
        echo "dead";
    }
}
`
	diags := p.Analyze("file:///test.php", source)

	for _, d := range diags {
		if d.Code == "unreachable-code" {
			t.Error("unreachable-code should be filtered out by config")
		}
	}
}

func TestNewIndexMemberChecker(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", `<?php
namespace Illuminate\Database\Eloquent;
abstract class Model {}
`)
	idx.IndexFile("file:///vendor/HasMany.php", `<?php
namespace Illuminate\Database\Eloquent\Relations;
class HasMany {}
`)
	idx.IndexFile("file:///app/Category.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;
class Category extends Model {
    public string $name;
    public function products(): HasMany {
        return $this->hasMany(Product::class);
    }
}
`)

	// Run Eloquent analysis to inject virtual members
	idx.IndexFile("file:///app/Product.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
class Product extends Model {}
`)

	// Manually add a migration-derived virtual property
	idx.AddVirtualMember("App\\Models\\Category", &symbols.Symbol{
		Name:       "$slug",
		FQN:        "App\\Models\\Category::$slug",
		Kind:       symbols.KindProperty,
		IsVirtual:  true,
		Type:       "string",
		DocComment: "From migration",
	})

	live := false
	checker := NewIndexMemberChecker(idx, func() bool { return live })

	t.Run("IsColumn finds declared property", func(t *testing.T) {
		if !checker.IsColumn("App\\Models\\Category", "name") {
			t.Error("expected name to be a column")
		}
	})

	t.Run("IsColumn finds migration property", func(t *testing.T) {
		if !checker.IsColumn("App\\Models\\Category", "slug") {
			t.Error("expected slug to be a column")
		}
	})

	t.Run("IsColumn returns false for unknown", func(t *testing.T) {
		if checker.IsColumn("App\\Models\\Category", "nonexistent") {
			t.Error("should not find nonexistent column")
		}
	})

	t.Run("IsDBColumn finds migration property", func(t *testing.T) {
		if !checker.IsDBColumn("App\\Models\\Category", "slug") {
			t.Error("expected slug from migration to be DB column")
		}
	})

	t.Run("IsDBColumn excludes declared property", func(t *testing.T) {
		// Declared properties are not virtual, so IsDBColumn should reject them
		if checker.IsDBColumn("App\\Models\\Category", "name") {
			t.Error("declared PHP property should not be a DB column")
		}
	})

	t.Run("IsRelation finds relation method", func(t *testing.T) {
		if !checker.IsRelation("App\\Models\\Category", "products") {
			t.Error("expected products to be a relation")
		}
	})

	t.Run("IsRelation returns false for non-relation", func(t *testing.T) {
		if checker.IsRelation("App\\Models\\Category", "name") {
			t.Error("name is not a relation")
		}
	})

	t.Run("RelatedModelFQN for singular relation", func(t *testing.T) {
		// Add a BelongsTo relation property manually
		idx.AddVirtualMember("App\\Models\\Category", &symbols.Symbol{
			Name:       "$parent",
			FQN:        "App\\Models\\Category::$parent",
			Kind:       symbols.KindProperty,
			IsVirtual:  true,
			Type:       "?App\\Models\\Category",
			DocComment: "BelongsTo relation",
		})
		fqn := checker.RelatedModelFQN("App\\Models\\Category", "parent")
		if fqn != "App\\Models\\Category" {
			t.Errorf("expected App\\Models\\Category, got %q", fqn)
		}
	})

	t.Run("RelatedModelFQN returns empty for unknown", func(t *testing.T) {
		if checker.RelatedModelFQN("App\\Models\\Category", "unknown") != "" {
			t.Error("expected empty for unknown relation")
		}
	})

	t.Run("KnowsColumns needs a live database schema", func(t *testing.T) {
		live = false
		if checker.KnowsColumns("App\\Models\\Category") {
			t.Error("columns from migrations are not a complete list")
		}
		live = true
		if checker.KnowsColumns("App\\Models\\Category") {
			t.Error("a model with no column read from the database has no known list")
		}
		idx.AddVirtualMember("App\\Models\\Category", &symbols.Symbol{
			Name: "$id", FQN: "App\\Models\\Category::$id", Kind: symbols.KindProperty,
			IsVirtual: true, Type: "int", DocComment: "(database column) bigint — bigint(20)",
		})
		if !checker.KnowsColumns("App\\Models\\Category") {
			t.Error("a model whose table was read from a live database has a known list")
		}
		live = false
	})
}

func TestIndexMemberCheckerRelations(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", `<?php
namespace Illuminate\Database\Eloquent;
abstract class Model { public function __call($m, $a) {} }
`)
	idx.IndexFile("file:///app/Models.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
trait HasTags { public function tags() { return $this->morphToMany(Tag::class, 'taggable'); } }
class Post extends Model {
    use HasTags;
    public function comments() { return $this->hasMany(Comment::class); }
}
class Draft extends Model { use MissingTrait; }
class Magic extends Model { public function __call($m, $a) {} }
class Orphan extends MissingBase {}
`)
	checker := NewIndexMemberChecker(idx, nil)
	for _, tc := range []struct {
		model, name string
		want        bool
	}{
		{`App\Models\Post`, "comments", true}, // no return type
		{`App\Models\Post`, "Comments", true}, // method names ignore case
		{`App\Models\Post`, "tags", true},     // from a trait
		{`App\Models\Post`, "missing", false},
	} {
		if got := checker.IsRelation(tc.model, tc.name); got != tc.want {
			t.Errorf("IsRelation(%s, %s) = %v, want %v", tc.model, tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		model string
		want  bool
	}{
		{`App\Models\Post`, true},
		{`App\Models\Draft`, false},  // uses a trait that isn't indexed
		{`App\Models\Magic`, false},  // handles undeclared methods itself
		{`App\Models\Orphan`, false}, // its parent isn't indexed
	} {
		if got := checker.KnowsRelations(tc.model); got != tc.want {
			t.Errorf("KnowsRelations(%s) = %v, want %v", tc.model, got, tc.want)
		}
	}
	if checker.KnowsColumns(`App\Models\Post`) {
		t.Error("KnowsColumns without a live schema should be false")
	}
}

func TestClearCache(t *testing.T) {
	cfg := config.DefaultConfig()
	p := NewProvider(symbols.NewIndex(), "none", "/tmp", nil, cfg)

	p.mu.Lock()
	p.toolResults["file:///a.php"] = nil
	p.saveResults["file:///a.php"] = savedFindings{}
	p.mu.Unlock()

	p.ClearCache("file:///a.php")

	p.mu.RLock()
	_, hasTools := p.toolResults["file:///a.php"]
	_, hasSave := p.saveResults["file:///a.php"]
	p.mu.RUnlock()

	if hasTools || hasSave {
		t.Error("ClearCache should remove both tool and save results")
	}
}

func TestFindingToDiagnosticWithTags(t *testing.T) {
	findings := []checks.Finding{
		{
			StartLine: 1,
			Severity:  rule.SeverityHint,
			Code:      "unused-import",
			Message:   "test",
			Tags:      []checks.Tag{checks.TagUnnecessary},
		},
	}
	d := findingToDiagnostic(findings[0])
	if len(d.Tags) != 1 || d.Severity != rule.SeverityHint || d.Code != "unused-import" {
		t.Errorf("got %+v", d)
	}
}
