package parser

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestParseFileSkipsConstantsAndKeepsWhatFollows(t *testing.T) {
	result := ParseFile(`<?php
const LIMIT = 10;
const BARE;
class Colors {
    const string RED = 'red', BLUE = Colors::{$name};
    const GREEN = ['a' => 1];
    public function after(): void {}
}
function helper() {}
`, token.Latest)
	if len(result.Classes) != 1 || len(result.Classes[0].Methods) != 1 || result.Classes[0].Methods[0].Name != "after" {
		t.Fatalf("classes = %+v", result.Classes)
	}
	if len(result.Functions) != 1 || result.Functions[0].Name != "helper" {
		t.Errorf("functions = %+v", result.Functions)
	}
}
