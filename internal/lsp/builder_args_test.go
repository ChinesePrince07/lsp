package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// TestUnknownRelationOnSave saves a file that eager-loads relations of a
// model on the Laravel fixture and checks the server reports the relation
// the model doesn't have, and nothing about columns: the fixture's columns
// come from migrations, which may not list every column.
func TestUnknownRelationOnSave(t *testing.T) {
	requireLaravelVendor(t)
	root, err := filepath.Abs("../../testdata/laravel")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	defer h.close()
	h.initialize(root)
	h.await("model analysis", h.server.modelsAnalyzed)
	if h.server.index.Lookup(`App\Models\Product::$title`) == nil {
		t.Fatal("model analysis didn't add Product's title column")
	}

	uri := symbols.PathToURI(filepath.Join(root, "app/Http/Controllers/RelationProbeController.php"))
	src := `<?php
namespace App\Http\Controllers;

use App\Models\Product;

class RelationProbeController
{
    public function index()
    {
        // Product::with('inAComment')
        Product::with('category')->get();
        Product::with(['category', 'missingRelation'])->get();
        Product::where('missing_column', 1)->get();
    }
}
`
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": src},
	})
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}})

	var got []string
	h.awaitDiagnostics(uri, func(diags []map[string]interface{}) bool {
		got = got[:0]
		for _, d := range diags {
			code, _ := d["code"].(string)
			message, _ := d["message"].(string)
			if strings.HasPrefix(code, "unknown-") {
				got = append(got, code+": "+message)
			}
		}
		return len(got) > 0
	})
	want := "unknown-relation: Unknown relation 'missingRelation' on model 'Product'"
	if strings.Join(got, "\n") != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
