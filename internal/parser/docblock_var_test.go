package parser

import "testing"

// @var takes its type before or after the name. After it, as Magento templates
// and PhpStorm write it, the word is the type only when it can be nothing else,
// so a description after the name types nothing.
func TestDocVarNameFirst(t *testing.T) {
	cases := []struct{ value, name, typ, description string }{
		// Type first, as before.
		{`\App\Block $block`, "$block", `\App\Block`, ""},
		{`int $count how many`, "$count", "int", "how many"},
		// Name first.
		{`$block \Magento\Catalog\Block\Product\ListProduct`, "$block", `\Magento\Catalog\Block\Product\ListProduct`, ""},
		{`$block Magento\Framework\View\Element\Template the renderer`, "$block", `Magento\Framework\View\Element\Template`, "the renderer"},
		{`$escaper Escaper`, "$escaper", "Escaper", ""},
		{`$count int`, "$count", "int", ""},
		{`$rows array<int, Row> the rows`, "$rows", "array<int, Row>", "the rows"},
		{`$row ?Row`, "$row", "?Row", ""},
		{`$row Row|null`, "$row", "Row|null", ""},
		// A description after the name.
		{`$row the current row`, "$row", "", "the current row"},
		{`$row Row the current row`, "$row", "", "Row the current row"},
		{`$row (optional) the current row`, "$row", "", "(optional) the current row"},
		{`$row 42`, "$row", "", "42"},
		{`$row`, "$row", "", ""},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			doc := ParseDocBlock("/** @var " + c.value + " */")
			if len(doc.Vars) != 1 {
				t.Fatalf("got %d @var tags, want 1", len(doc.Vars))
			}
			v := doc.Vars[0]
			if v.Name != c.name || v.Type != c.typ || v.Description != c.description {
				t.Errorf("got name %q type %q description %q, want %q %q %q", v.Name, v.Type, v.Description, c.name, c.typ, c.description)
			}
			if (v.ParsedType != nil) != (c.typ != "") {
				t.Errorf("parsed type %v for type %q", v.ParsedType, c.typ)
			}
		})
	}
}

// @param keeps reading a leading $name as a parameter with no type.
func TestDocParamNameFirstStaysUntyped(t *testing.T) {
	doc := ParseDocBlock("/** @param $row \\App\\Row */")
	if len(doc.Params) != 1 || doc.Params[0].Name != "$row" || doc.Params[0].Type != "" {
		t.Errorf("got %+v, want $row with no type", doc.Params)
	}
}
