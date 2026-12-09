package parser

import (
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestFileWithoutOpenTagIsInlineHTML(t *testing.T) {
	for _, src := range []string{"<div></div>\n", "class Foo { function bar() {} }"} {
		got := ParseFile(src, token.Latest)
		if got == nil || len(got.Classes) != 0 || len(got.Errors) != 0 {
			t.Errorf("%q: PHP reads a file without <?php as inline HTML, got %+v", src, got)
		}
	}
}

func TestFileWithoutOpenTagIsParsedOnceInARange(t *testing.T) {
	if got := ParseFileIn("<div></div>\n", phpparser.AnyGrammar()); got == nil || got.Grammar != token.Latest {
		t.Errorf("inline HTML parses cleanly with the newest grammar, got %+v", got)
	}
}

func TestParseIndexesFunctionsDeclaredInsideFunctions(t *testing.T) {
	src := `<?php
function export_wp() {
	/** Escapes CDATA. */
	function wxr_cdata( $str ) { return $str; }
	if ( ! function_exists( 'wxr_site_url' ) ) {
		function wxr_site_url() {}
	}
	$cb = function () {};
	$obj = new class { function method_of_anon() {} };
	?>
	<channel><?php echo wxr_cdata( 'x' ); ?></channel>
	<?php
}
`
	got := map[string]FunctionNode{}
	for _, fn := range ParseFile(src, token.Latest).Functions {
		got[fn.Name] = fn
	}
	for _, name := range []string{"export_wp", "wxr_cdata", "wxr_site_url"} {
		if _, ok := got[name]; !ok {
			t.Errorf("function %s not found; got %v", name, got)
		}
	}
	if _, ok := got["method_of_anon"]; ok {
		t.Errorf("anonymous class method indexed as a function")
	}
	if len(got) != 3 {
		t.Errorf("got %d functions, want 3: %v", len(got), got)
	}
	if got["wxr_cdata"].DocComment == "" || got["export_wp"].EndLine < 12 {
		t.Errorf("nested function lost its doc comment or outer end line: %+v / %+v", got["wxr_cdata"], got["export_wp"])
	}
}
