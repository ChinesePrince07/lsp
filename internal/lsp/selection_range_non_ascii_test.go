package lsp

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func innermostSelection(source string, pos protocol.Position) protocol.Range {
	return buildSelectionChains(source, parser.ParseTree(source, token.Latest), []protocol.Position{pos})[0].Range
}

func TestWordRangeCoversNonASCIINames(t *testing.T) {
	source := "<?php\necho PRIX_€ + $größe;\n"
	for _, c := range []struct {
		at, start, end int
	}{{6, 5, 13}, {17, 16, 24}} {
		if got, want := innermostSelection(source, protocol.Position{Line: 1, Character: c.at}), selectionRng(1, c.start, 1, c.end); got != want {
			t.Errorf("word at %d: got %+v, want %+v", c.at, got, want)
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
		want := selectionRng(c.line, start, c.line, start+len(c.label))
		for _, ch := range []int{at, at + len(c.cursor)} {
			if got := innermostSelection(src, protocol.Position{Line: c.line, Character: ch}); got != want {
				t.Errorf("line %d at %d (%q): got %+v, want %q %+v", c.line, ch, c.cursor, got, c.label, want)
			}
		}
	}
}

func TestWordRangeOutsideTokensIsEmpty(t *testing.T) {
	for _, pos := range []protocol.Position{{Line: 0, Character: 0}, {Line: 2, Character: 3}, {Line: 2, Character: 11}} {
		if got := innermostSelection("<b>\n<?php\n$a  =  'x'  ;\n", pos); got.Start != pos || got.End != pos {
			t.Errorf("at %+v: got %+v, want an empty range", pos, got)
		}
	}
}
