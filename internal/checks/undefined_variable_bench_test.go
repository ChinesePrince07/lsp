package checks

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// BenchmarkUndefinedVariableInATemplate runs undefined-variable over a
// template that is PHP throughout, like WooCommerce's plain-text emails: its
// top-level variables come from the code that includes it.
func BenchmarkUndefinedVariableInATemplate(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\ndefined( 'ABSPATH' ) || exit;\n")
	for i := 0; i < 200; i++ {
		src.WriteString("echo esc_html( $order->get_order_number() ) . ' ' . $email->get_heading();\n")
		src.WriteString("$total = $order->get_total();\nif ( $sent_to_admin ) { echo wp_kses_post( $additional_content . $total ); }\n")
		src.WriteString("foreach ( $order->get_items() as $item_id => $item ) { echo esc_html( $item->get_name() ) . \"\\n\"; }\n")
	}
	source := src.String()
	file := parser.ParseFile(source, token.Latest)
	r := &UndefinedVariableRule{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Check(file, source, nil)
	}
}
