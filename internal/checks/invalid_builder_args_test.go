package checks

import (
	"fmt"
	"strings"
	"testing"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/rule"
)

// mockMemberChecker implements MemberChecker for testing.
type mockMemberChecker struct {
	columns      map[string]map[string]bool // modelFQN → set of column names
	dbColumns    map[string]map[string]bool
	relations    map[string]map[string]bool
	relatedModel map[string]map[string]string // modelFQN → relationName → relatedModelFQN
	partial      map[string]bool              // models whose members aren't all known
}

func (m *mockMemberChecker) IsColumn(modelFQN, name string) bool {
	if cols, ok := m.columns[modelFQN]; ok {
		return cols[name]
	}
	return false
}

func (m *mockMemberChecker) IsDBColumn(modelFQN, name string) bool {
	if cols, ok := m.dbColumns[modelFQN]; ok {
		return cols[name]
	}
	return false
}

func (m *mockMemberChecker) IsRelation(modelFQN, name string) bool {
	if rels, ok := m.relations[modelFQN]; ok {
		return rels[name]
	}
	return false
}

func (m *mockMemberChecker) RelatedModelFQN(modelFQN, relationName string) string {
	if rels, ok := m.relatedModel[modelFQN]; ok {
		return rels[relationName]
	}
	return ""
}

// KnowsColumns and KnowsRelations treat a model listed in columns as fully
// known, unless it is listed in partial.
func (m *mockMemberChecker) KnowsColumns(modelFQN string) bool {
	_, ok := m.columns[modelFQN]
	return ok && !m.partial[modelFQN]
}

func (m *mockMemberChecker) KnowsRelations(modelFQN string) bool {
	return m.KnowsColumns(modelFQN)
}

func setupBuilderArgRule() *InvalidBuilderArgRule {
	members := &mockMemberChecker{
		columns: map[string]map[string]bool{
			"App\\Models\\Category": {"id": true, "name": true, "slug": true, "created_at": true},
			"App\\Models\\Product":  {"id": true, "category_id": true, "title": true, "price": true},
		},
		dbColumns: map[string]map[string]bool{
			"App\\Models\\Category": {"id": true, "name": true, "slug": true, "created_at": true},
			"App\\Models\\Product":  {"id": true, "category_id": true, "title": true, "price": true},
		},
		relations: map[string]map[string]bool{
			"App\\Models\\Category": {"products": true},
			"App\\Models\\Product":  {"category": true},
		},
		relatedModel: map[string]map[string]string{
			"App\\Models\\Category": {"products": "App\\Models\\Product"},
			"App\\Models\\Product":  {"category": "App\\Models\\Category"},
		},
	}

	resolver := func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel {
		prefix := receiver.Bounds().Text(file.Source)
		if strings.Contains(prefix, "Category") {
			return frameworklaravel.QueriedModel{FQN: "App\\Models\\Category"}
		}
		if strings.Contains(prefix, "Product") {
			return frameworklaravel.QueriedModel{FQN: "App\\Models\\Product"}
		}
		return frameworklaravel.QueriedModel{}
	}

	return &InvalidBuilderArgRule{
		ModelResolver: resolver,
		Members:       members,
	}
}

func TestInvalidBuilderArgRule(t *testing.T) {
	checker := setupBuilderArgRule()

	t.Run("unknown column in where flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::where('nonexistent', 'value');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-column"})
		if !strings.Contains(findings[0].Message, "nonexistent") {
			t.Errorf("expected message to contain 'nonexistent', got: %s", findings[0].Message)
		}
	})

	t.Run("known column in where not flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::where('name', 'value');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("unknown relation in with flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::with('nonexistent');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-relation"})
	})

	t.Run("known relation in with not flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::with('products');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("unknown DB column in get flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::get(['nonexistent']);
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-column"})
	})

	t.Run("known columns in get not flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::get(['id', 'name']);
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("array with one bad relation flags only bad one", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::with(['products', 'bad']);
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-relation"})
		if !strings.Contains(findings[0].Message, "bad") {
			t.Errorf("expected message about 'bad', got: %s", findings[0].Message)
		}
	})

	t.Run("withCount with alias strips alias", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::withCount(['products as cnt']);
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("incomplete string no closing quote not flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::where('na
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("non-model receiver not flagged", func(t *testing.T) {
		source := `<?php
$container->get('service');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("Product orderBy known column not flagged", func(t *testing.T) {
		source := `<?php
use App\Models\Product;
Product::orderBy('title');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("Product orderBy unknown name not flagged: it may be a select alias", func(t *testing.T) {
		source := `<?php
use App\Models\Product;
Product::selectRaw('count(*) as total')->orderBy('total');
Product::withCount('category')->having('category_count', '>', 1);
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("severity is warning", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::where('bad_col', 'x');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		if len(findings) != 1 {
			t.Fatalf("expected 1 finding, got %d", len(findings))
		}
		if findings[0].Severity != rule.SeverityWarning {
			t.Errorf("expected rule.SeverityWarning, got %d", findings[0].Severity)
		}
	})

	t.Run("dot notation validates first segment", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::with('products.tags');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		// 'products' exists as relation, so first segment is valid
		assertNoFindings(t, findings)
	})

	t.Run("dot notation flags bad first segment", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::with('nonexistent.tags');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-relation"})
	})

	t.Run("withSum second arg validates column on related model", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::withSum('products', 'price');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("withSum second arg flags unknown column on related model", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::withSum('products', 'nonexistent');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-column"})
		if !strings.Contains(findings[0].Message, "Product") {
			t.Errorf("expected message to reference related model 'Product', got: %s", findings[0].Message)
		}
	})

	t.Run("withAvg second arg validates column on related model", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::withAvg('products', 'price');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("the second column of whereColumn and pluck", func(t *testing.T) {
		source := `<?php
use App\Models\Product;
Product::whereColumn('price', 'missing_a');
Product::orWhereColumn('price', '>', 'missing_b');
Product::whereColumn($first, 'missing_c');
Product::pluck('title', 'missing_d');
Product::whereColumn('price', '=', 'category_id')->pluck('title', 'id');
Product::whereColumn('price', 'missing_e', 'id');
Product::whereColumn('price', '>=');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unknown-column", "unknown-column", "unknown-column", "unknown-column"})
		for i, want := range []string{"missing_a", "missing_b", "missing_c", "missing_d"} {
			if !strings.Contains(findings[i].Message, want) {
				t.Errorf("finding %d = %q, want %s", i, findings[i].Message, want)
			}
		}
	})

	t.Run("orderBy with dot notation skipped", func(t *testing.T) {
		source := `<?php
use App\Models\Category;
Category::orderBy('relation.column');
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		// Dot-notation in column methods is join-qualified — skip validation
		assertNoFindings(t, findings)
	})
}

// TestInvalidBuilderArgRuleStaysQuietWhenUnsure covers code the rule can't
// judge: calls in comments and strings, arguments that are not plain names,
// and models whose columns or relations aren't all known.
func TestInvalidBuilderArgRuleStaysQuietWhenUnsure(t *testing.T) {
	checker := setupBuilderArgRule()
	checker.Members.(*mockMemberChecker).columns["App\\Models\\Draft"] = map[string]bool{"id": true}
	checker.Members.(*mockMemberChecker).partial = map[string]bool{"App\\Models\\Draft": true}
	checker.ModelResolver = func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel {
		prefix := receiver.Bounds().Text(file.Source)
		switch {
		case strings.Contains(prefix, "Draft"):
			return frameworklaravel.QueriedModel{FQN: "App\\Models\\Draft"}
		case strings.Contains(prefix, "Category"):
			return frameworklaravel.QueriedModel{FQN: "App\\Models\\Category"}
		}
		return frameworklaravel.QueriedModel{}
	}
	source := `<?php
use App\Models\Category;
use App\Models\Draft;

/**
 * Not Category::where('reportable_type', ...) but the relation.
 */
// Category::with('commented_out');
$sql = "Category::where('in_a_string', 1)";
Category::where('options->locale', 'en');
Category::select('*');
Category::select('categories.*');
Category::with('products:id,title');
Draft::where('not_in_migrations', 1);
Draft::with('fromAnUnindexedTrait');
`
	file := parser.ParseFile(source, token.Latest)
	assertNoFindings(t, checker.Check(file, source, nil))
}

// TestInvalidBuilderArgRulePassesCallReceiver checks that the model resolver
// gets each builder call's receiver node, even when the call starts on an
// earlier line.
func TestInvalidBuilderArgRulePassesCallReceiver(t *testing.T) {
	checker := setupBuilderArgRule()
	var receivers []string
	checker.ModelResolver = func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel {
		receivers = append(receivers, receiver.Bounds().Text(file.Source))
		return frameworklaravel.QueriedModel{}
	}
	source := `<?php
Category::query()->where('name', 1)->with('products');
Category::query()
    ->with('products');
`
	file := parser.ParseFile(source, token.Latest)
	checker.Check(file, source, nil)
	want := []string{
		"Category::query()",
		"Category::query()->where('name', 1)",
		"Category::query()",
	}
	if strings.Join(receivers, "|") != strings.Join(want, "|") {
		t.Errorf("receivers: want %q, got %q", want, receivers)
	}
}

func TestInvalidBuilderArgReadsArgumentsFromTheTree(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::query()->select(['name', 'nope', 'name' => 'alias'])->with(['products' => fn ($q) => $q, 'gone']);
Category::with(
    'missingOnNextLine');
Category::withSum('products', 'cost')->get("absent")->where($column)->select();
// Category::where('commented');
$s = "Category::where('quoted')";
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d:%d-%d %s", f.StartLine, f.StartCol, f.EndCol, f.Message))
	}
	want := []string{
		"2:36-40 Unknown column 'nope' on model 'Category'",
		"2:100-104 Unknown relation 'gone' on model 'Category'",
		"5:31-35 Unknown column 'cost' on related model 'Product'",
		"5:44-50 Unknown column 'absent' on model 'Category'",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgFindsTheOperatorBeforeSpacedName(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::join('products', 'products.category_id', '=', 'categories.id')->  where('title', 1);
Category::query()->  where('missing', 1);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d:%d-%d %s", f.StartLine, f.StartCol, f.EndCol, f.Message))
	}
	want := []string{"3:28-35 Unknown column 'missing' on model 'Category'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgFindsTheOperatorAcrossComments(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::join('products', 'products.category_id', '=', 'categories.id')->/* c */where('title', 1);
Category::join('products', 'products.category_id', '=', 'categories.id') // c
    ->where('title', 1);
Category::query()?->/* c */where('missing', 1);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d:%d-%d %s", f.StartLine, f.StartCol, f.EndCol, f.Message))
	}
	want := []string{"5:34-41 Unknown column 'missing' on model 'Category'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgSeesAJoinBeforeANullsafeCall(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::query()->join('users', 'a', '=', 'b')?->where('missing', 1);
Category::query()->where('name', 1)?->where('missing', 2);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d %s", f.StartLine, f.Message))
	}
	want := []string{"3 Unknown column 'missing' on model 'Category'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgLooksNamedArgumentsUpByParameter(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::withSum(column: 'price', relation: 'products');
Category::query()->whereIn(values: ['a', 'b'], column: 'name');
Category::where(column: 'nope');
Category::withSum(relation: 'products', column: 'cost');
Category::where(...$args);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d %s", f.StartLine, f.Message))
	}
	want := []string{
		"4 Unknown column 'nope' on model 'Category'",
		"5 Unknown column 'cost' on related model 'Product'",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgStaysQuietAfterAParenthesizedReceiver(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
(Category::join('products', 'products.category_id', '=', 'categories.id'))->where('title', 1);
(clone $query)->where('title', 1);
(Category::query())->where('missing', 1);
`
	assertNoFindings(t, checker.Check(parser.ParseFile(source, token.Latest), source, nil))
}

func TestInvalidBuilderArgSkipsArrayItemsThatNameNoColumn(t *testing.T) {
	checker := setupBuilderArgRule()
	source := `<?php
use App\Models\Category;
Category::select([, 'missing_after_a_comma']);
Category::select([...$columns, 'name']);
Category::addSelect(['latest_post' => Post::select('name')]);
Category::select(['alias' => Category::query()]);
Category::query()->get(['alias' => 'x']);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d:%d-%d %s", f.StartLine, f.StartCol, f.EndCol, f.Message))
	}
	want := []string{"2:21-42 Unknown column 'missing_after_a_comma' on model 'Category'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestInvalidBuilderArgFindsTheOperatorAfterCommentsBeforeIt(t *testing.T) {
	checker := setupBuilderArgRule()
	checker.ModelResolver = func(*parser.FileNode, ast.Expr) frameworklaravel.QueriedModel {
		return frameworklaravel.QueriedModel{FQN: "App\\Models\\Category"}
	}
	source := `<?php
use App\Models\Category;
Category::query() /* c */ ->where('missing', 1);
Category::query() // c
    ->where('missing', 2);
Category::query() # c
    ?->where('missing', 3);
`
	var got []string
	for _, f := range checker.Check(parser.ParseFile(source, token.Latest), source, nil) {
		got = append(got, fmt.Sprintf("%d:%d-%d", f.StartLine, f.StartCol, f.EndCol))
	}
	want := []string{"2:35-42", "4:13-20", "6:14-21"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %s, want %s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

func TestSharedParseFileWithoutSharedParses(t *testing.T) {
	file := (*Shared)(nil).ParseFile("<?php\nclass A {}\n", phpparser.OnlyGrammar(token.Latest))
	if file == nil || len(file.Classes) != 1 || file.Classes[0].Name != "A" {
		t.Errorf("file = %+v, want class A", file)
	}
}

func TestMemberOperatorWithNothingBeforeTheName(t *testing.T) {
	syntax := newFileSyntax("<?php $a  b", token.Latest)
	owner, name := &ast.Identifier{Span: ast.Span{Start: 6, End: 8}}, &ast.Identifier{Span: ast.Span{Start: 10, End: 11}}
	if got := syntax.memberOperator(owner, name); got != 10 {
		t.Errorf("operator at %d, want the name's start, 10", got)
	}
}

func TestInvalidBuilderArgReadsArraysAsLaravelDoes(t *testing.T) {
	checker := setupBuilderArgRule()
	tests := []struct {
		name string
		code string
		want []string
	}{
		{name: "where keys are columns", code: "Category::where(['nonexistent' => 1, 'name' => 2]);", want: []string{"unknown-column"}},
		{name: "where values are not columns", code: "Category::where(['nonexistent']);"},
		{name: "select values are columns", code: "Category::select(['name', 'nonexistent']);", want: []string{"unknown-column"}},
		{name: "select keys are subquery aliases", code: "Category::select(['latest_price' => Product::select('price')]);"},
		{name: "with keys and values are relations", code: "Category::with(['nonexistent' => fn ($q) => $q, 'missing']);", want: []string{"unknown-relation", "unknown-relation"}},
		{name: "without values are relations", code: "Category::without(['nonexistent']);", want: []string{"unknown-relation"}},
		{name: "without keys are not", code: "Category::without(['nonexistent' => 1]);"},
		{name: "an empty slot", code: "Category::select(['name', , 'nonexistent']);", want: []string{"unknown-column"}},
		{name: "pluck takes no array of columns", code: "Category::pluck(['nonexistent']);"},
		{name: "whereIn takes its values in the array", code: "Category::whereIn(['nonexistent']);"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := "<?php\nuse App\\Models\\Category;\n" + tt.code + "\n"
			findings := checker.Check(parser.ParseFile(source, token.Latest), source, nil)
			if tt.want == nil {
				assertNoFindings(t, findings)
				return
			}
			assertFindingCodes(t, findings, tt.want)
		})
	}
}
