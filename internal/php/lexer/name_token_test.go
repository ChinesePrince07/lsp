package lexer

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestIsNameReadsKeywordsWhereANameGoes(t *testing.T) {
	for _, tc := range []struct {
		src, word string
		want      bool
	}{
		{"<?php area();", "area", true},
		{"<?php \\App\\area();", "\\App\\area", true},
		{"<?php App\\area();", "App\\area", true},
		{"<?php namespace\\area();", "namespace\\area", true},
		{"<?php isset($a);", "isset", true},
		{"<?php Room::list();", "list", true},
		{"<?php Room::new();", "new", true},
		{"<?php function new() {}", "new", true},
		{"<?php $room->class;", "class", true},
		{"<?php new Room;", "new", false},
		{"<?php static::area();", "static", false},
		{"<?php function area() {}", "function", false},
		{"<?php $area;", "$area", false},
		{"<?php 'area';", "'area'", false},
	} {
		tokens := Significant(Lex(tc.src, token.Latest))
		found := false
		for i, tok := range tokens {
			if tok.Text(tc.src) != tc.word {
				continue
			}
			found = true
			if got := IsName(tok.Kind, tokens[i-1].Kind); got != tc.want {
				t.Errorf("%s: IsName(%s) = %v, want %v", tc.src, tc.word, got, tc.want)
			}
		}
		if !found {
			t.Errorf("%s: no token %s", tc.src, tc.word)
		}
	}
}
