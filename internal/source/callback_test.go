package sourcectx

import (
	"strings"
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func callbackOf(t *testing.T, source string) *Callback {
	t.Helper()
	i := strings.Index(source, "'go")
	if i < 0 {
		t.Fatalf("no 'go in %q", source)
	}
	line := strings.Count(source[:i], "\n")
	pos := protocol.Position{Line: line, Character: i - strings.LastIndex(source[:i], "\n") + 1}
	ctx := NewDocument("file:///c.php", source, phpparser.OnlyGrammar(token.Latest)).NameAt(pos)
	if ctx == nil || ctx.SymbolText != "go" {
		t.Fatalf("NameAt(%v) = %+v, want the word go", pos, ctx)
	}
	return ctx.Callback
}

func TestNameAtGivesTheReceiverOfACallableArray(t *testing.T) {
	for _, tt := range []struct {
		source string
		want   Callback
	}{
		{"<?php add_action('init', array( $this, 'go' ));", Callback{Object: "$this"}},
		{"<?php add_action('init', [$this->runner(), 'go']);", Callback{Object: "$this->runner()"}},
		{"<?php add_action('init', [$runner, 'go', ]);", Callback{Object: "$runner"}},
		{"<?php usort($a, [Runner::class, 'go']);", Callback{Class: "Runner"}},
		{"<?php usort($a, [self :: class, 'go']);", Callback{Class: "self"}},
		{"<?php usort($a, [\\App\\Runner::CLASS, 'go']);", Callback{Class: `\App\Runner`}},
		{"<?php usort($a, ['App\\Runner', 'go']);", Callback{Class: `\App\Runner`}},
		{"<?php usort($a, ['\\App\\Runner', 'go']);", Callback{Class: `\App\Runner`}},
	} {
		got := callbackOf(t, tt.source)
		if got == nil || *got != tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.source, got, tt.want)
		}
	}
}

func TestNameAtGivesNoCallbackForAStringThatIsntACallableArraysMethod(t *testing.T) {
	for _, source := range []string{
		"<?php $x = $data['go'];",
		"<?php $x = ['go' => 1];",
		"<?php $x = ['go'];",
		"<?php $x = [, 'go'];",
		"<?php $x = ['go now', 1];",
		"<?php $x = [$a, $b, 'go'];",
		"<?php $x = ['k' => $a, 'go'];",
		"<?php $x = [fn($a, $b) => $a, 'go'];",
		"<?php run($this, 'go');",
		"<?php $x = ($this, 'go');",
		"<?php $x = $this, 'go'];",
		"<?php $x = [$this, 'go' . 'ing'];",
		"<?php add_action('init', [$this, 'go'",
		"<?php $x = [$this\n    ->runner(), 'go'];",
		"<?php $x = [App\n    \\Runner::class, 'go'];",
	} {
		if got := callbackOf(t, source); got != nil {
			t.Errorf("%q: got %+v, want none", source, got)
		}
	}
}
