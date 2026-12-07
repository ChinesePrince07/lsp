package lsp

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func wordRangeIn(source string, pos protocol.Position) protocol.Range {
	return findWordRange(source, ast.NewLines(source), lexer.Lex(source, token.Latest), pos)
}

func TestWordRangeCoversNonASCIINames(t *testing.T) {
	source := "<?php\necho PRIX_€ + $größe;\n"
	for _, c := range []struct {
		at, start, end int
	}{{6, 5, 13}, {17, 16, 24}} {
		rng := wordRangeIn(source, protocol.Position{Line: 1, Character: c.at})
		if rng.Start.Character != c.start || rng.End.Character != c.end {
			t.Errorf("word at %d: got %+v, want %d-%d", c.at, rng, c.start, c.end)
		}
	}
}

func TestWordRangeInTextFollowsLetters(t *testing.T) {
	src := "<?php\n// prix€total 😀emoji naïve—word\n/** prix€total naïve—word */\n$s = 'prix€total naïve—word';\n$h = <<<TXT\nprix€total naïve—word\nTXT;\necho prix€total;\n"
	lines := strings.Split(src, "\n")
	for _, c := range []struct {
		line          int
		cursor, label string
	}{
		{1, "total", "total"},
		{1, "word", "word"},
		{1, "emoji", "emoji"},
		{1, "ïve", "naïve"},
		{2, "total", "total"},
		{2, "word", "word"},
		{3, "total", "total"},
		{3, "word", "word"},
		{5, "total", "total"},
		{5, "word", "word"},
		{7, "total", "prix€total"},
	} {
		at := strings.Index(lines[c.line], c.cursor)
		start := strings.Index(lines[c.line], c.label)
		want := protocol.Range{
			Start: protocol.Position{Line: c.line, Character: start},
			End:   protocol.Position{Line: c.line, Character: start + len(c.label)},
		}
		for _, ch := range []int{at, at + len(c.cursor)} {
			if rng := wordRangeIn(src, protocol.Position{Line: c.line, Character: ch}); rng != want {
				t.Errorf("line %d at %d (%q): got %+v, want %q %+v", c.line, ch, c.cursor, rng, c.label, want)
			}
		}
	}
}

func TestWordRangeOutsideTokensIsEmpty(t *testing.T) {
	for _, pos := range []protocol.Position{{Line: 0, Character: 0}, {Line: 2, Character: 3}, {Line: 2, Character: 11}} {
		if rng := wordRangeIn("<b>\n<?php\n$a  =  'x'  ;\n", pos); rng.Start != pos || rng.End != pos {
			t.Errorf("at %+v: got %+v, want an empty range", pos, rng)
		}
	}
}
