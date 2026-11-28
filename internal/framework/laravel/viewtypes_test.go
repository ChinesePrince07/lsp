package laravel

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func typeOf(in TypedInputs, name string) string {
	for _, v := range in.Vars {
		if v.Name == name {
			return v.Type
		}
	}
	return ""
}

func TestViewVariablesPassedFromPHPAreTypedWhereTheyArePassed(t *testing.T) {
	controller := "file:///app/app/Http/Controllers/UserController.php"
	idx := symbols.NewIndex()
	idx.IndexFile(controller, controllerSrc)
	data := NewViewData("/app")
	data.IndexFile(controller, controllerSrc)
	types := &ViewTypes{
		Index:    idx,
		Data:     data,
		Resolver: resolve.NewEngine(idx).Resolver,
	}

	in := types.For("file:///app/resources/views/users/show.blade.php")
	if got := typeOf(in, "user"); got != `App\Models\User` {
		t.Errorf("$user is typed in the controller that passes it: got %q", got)
	}
	if got := typeOf(in, "count"); got != "int" {
		t.Errorf("a literal is typed without resolving: got %q", got)
	}
	if got := typeOf(types.For("file:///app/resources/views/users/index.blade.php"), "filter"); got != "string" {
		t.Errorf("a variable passed with compact() is typed where it is passed: got %q", got)
	}
}

func TestComponentPropertiesAreTypedAgainstTheirFilesImports(t *testing.T) {
	component := "file:///app/app/View/Components/Receipt.php"
	src := `<?php
namespace App\View\Components;

use App\Models\Order;
use Illuminate\View\Component;

class Receipt extends Component
{
    public Order $order;

    public function render()
    {
        return view('components.receipt');
    }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/Component.php", "<?php\nnamespace Illuminate\\View;\nabstract class Component {}\n")
	idx.IndexFile(component, src)
	data := NewViewData("/app")
	data.IndexFile(component, src)
	types := &ViewTypes{Index: idx, Data: data}

	if got := typeOf(types.For("file:///app/resources/views/components/receipt.blade.php"), "order"); got != `App\Models\Order` {
		t.Errorf("the component's $order is the imported Order: got %q", got)
	}
}

func TestLiteralType(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"  ":                  "",
		"42":                  "int",
		"-42":                 "int",
		"+42":                 "int",
		"1_000":               "int",
		"0x1F":                "int",
		"0b101":               "int",
		"0o17":                "int",
		"017":                 "int",
		"9223372036854775808": "float",
		"1.5":                 "float",
		".5":                  "float",
		"-.5":                 "float",
		"1e3":                 "float",
		"1_000.5":             "float",
		"'a'":                 "string",
		`"a"`:                 "string",
		`"a $b"`:              "string",
		"<<<EOT\nx\nEOT":      "string",
		"'a' . $b":            "string",
		"$b . 'a'":            "string",
		"true":                "bool",
		"FALSE":               "bool",
		`\true`:               "bool",
		"null":                "null",
		"[1, 2]":              "array",
		"array(1)":            "array",
		"-'a'":                "",
		"!1":                  "",
		"$x":                  "",
		"FOO":                 "",
		"1 +":                 "",
		"1; 2":                "",
		"foo()":               "",
		"echo 1":              "",
		"1 + 2":               "",
	}
	for expr, want := range cases {
		if got := literalType(expr); got != want {
			t.Errorf("literalType(%q) = %q, want %q", expr, got, want)
		}
	}
}

func TestViewVarTypesKeepUnionPartsWhole(t *testing.T) {
	c := newVarCollector()
	c.add(ViewVar{Name: "items"}, "Collection<int, int|string>|null")
	c.add(ViewVar{Name: "items"}, "?App\\Order")
	c.add(ViewVar{Name: "row"}, "array{id: int|string}")
	got := map[string]string{}
	for _, v := range c.vars() {
		got[v.Name] = v.Type
	}
	want := map[string]string{
		"items": "App\\Order|Collection<int, int | string>|null",
		"row":   "array{id: int | string}",
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("$%s: %q, want %q", name, got[name], w)
		}
	}
}

func TestQualifyKeepsUnionPartsWhole(t *testing.T) {
	src := `<?php
namespace App\View;
use App\Models\Order;
use App\Support as Help;
`
	uri := "file:///app/View/Card.php"
	st := &typingState{files: map[string]siteFile{uri: {source: src, file: parser.ParseFile(src, token.Latest)}}}
	vt := &ViewTypes{}
	for typ, want := range map[string]string{
		"?Order":                        "App\\Models\\Order|null",
		"?Order|Item":                   "App\\Models\\Order|App\\View\\Item|null",
		"Order|null":                    "App\\Models\\Order|null",
		"(Order&\\Countable)|Item":      "(App\\Models\\Order&Countable)|App\\View\\Item",
		"array{a: int|string}|Order":    "array{a: int | string}|App\\Models\\Order",
		"\\Illuminate\\Support\\Fluent": "Illuminate\\Support\\Fluent",
		"int":                           "int",
		"Help\\Money|null":              "App\\Support\\Money|null",
		"Vendor\\Thing":                 "Vendor\\Thing",
	} {
		if got := vt.qualify(typ, uri, st); got != want {
			t.Errorf("qualify(%s) = %q, want %q", typ, got, want)
		}
	}
}

func TestAnonymousComponentPropsAreTypedFromTheirView(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my app")
	writeFiles(t, root, map[string]string{
		"resources/views/components/alert.blade.php": "@props(['type' => 'info'])",
	})
	uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "components", "alert.blade.php"))
	types := &ViewTypes{
		Data: NewViewData(root),
		Read: func(uri string) string {
			data, _ := symbols.ReadURI(uri)
			return string(data)
		},
	}

	in := types.For(uri)
	if len(in.Vars) != 1 {
		t.Fatalf("the component receives its one prop, got %+v", in.Vars)
	}
	v := in.Vars[0]
	if v.Name != "type" || v.Type != "string" {
		t.Errorf("prop = %s %s, want string type", v.Type, v.Name)
	}
	if len(v.Sites) != 1 || v.Sites[0].URI != uri {
		t.Errorf("the prop is declared in the component's view %q, got %+v", uri, v.Sites)
	}
}

func TestViewVariablesPassedWithCompactAreTypedAsTheVariable(t *testing.T) {
	controller := "file:///app/app/Http/Controllers/ProfileController.php"
	src := `<?php
namespace App\Http\Controllers;

use App\Models\User;

class ProfileController
{
    public function show(User $user)
    {
        return view('profile.show', compact('user'));
    }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile(controller, src)
	data := NewViewData("/app")
	data.IndexFile(controller, src)
	types := &ViewTypes{Index: idx, Data: data, Resolver: resolve.NewEngine(idx).Resolver}
	if got := typeOf(types.For("file:///app/resources/views/profile/show.blade.php"), "user"); got != `App\Models\User` {
		t.Errorf("compact('user') passes the $user parameter: got %q", got)
	}
	st := &typingState{visiting: map[string]bool{}, files: map[string]siteFile{}}
	if got := types.siteType(ViewVar{URI: controller, Expr: "$user", ExprLine: 99}, st); got != "" {
		t.Errorf("a site past the end of its file: got %q", got)
	}
	if got := types.siteType(ViewVar{URI: controller, Expr: "App\\Http", ExprLine: 1, ExprCol: len("namespace ")}, st); got != "" {
		t.Errorf("a site that is no expression: got %q", got)
	}
}
