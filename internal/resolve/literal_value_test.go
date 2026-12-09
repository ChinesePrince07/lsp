package resolve

import "testing"

func TestIntegerLiteralsTakeTheValuePHPReads(t *testing.T) {
	r := NewResolver(nil)
	for expr, want := range map[string]string{
		"0755":  "493",
		"0o755": "493",
		"0x1F":  "31",
		"0b11":  "3",
		"1_000": "1000",
		"-0x1F": "-31",
		"-0":    "0",
	} {
		if got := r.exprType(expr, ExprContext{}); got.FQN != "int" || got.Literal != want {
			t.Errorf("%s = %s (literal %q), want int %s", expr, got.FullString(), got.Literal, want)
		}
	}
	if eq, known := literalsEqual(r.exprType("0755", ExprContext{}), r.exprType("493", ExprContext{})); !eq || !known {
		t.Errorf("0755 and 493 compare as (%v, %v), want equal and known", eq, known)
	}
}

func TestLiteralsEqualReadsALoneQuote(t *testing.T) {
	// A PHPDoc union like 'asc'|' leaves a one-byte literal.
	if eq, known := literalsEqual(ResolvedType{FQN: "string", Literal: "'"}, ResolvedType{FQN: "string", Literal: "'asc'"}); eq || known {
		t.Errorf("lone quote compares as (%v, %v), want unequal and unknown", eq, known)
	}
}
