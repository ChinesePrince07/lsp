package inlayhint

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestParameterHintsStopAtASpreadArgument(t *testing.T) {
	src := `<?php
function send(string $to, string $subject, string $body) {}
function run(array $xs, array $rest) {
    send(...$xs);
    send(...$xs, 'tail');
    send('a', ...$rest);
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	hints := NewProvider(idx, nil).GetInlayHints("file:///a.php", src, allCfg())
	for anchor, want := range map[string][]string{
		"send(...$xs);":         nil,
		"send(...$xs, 'tail');": nil,
		"send('a', ...$rest);":  {"to:"},
	} {
		var got []string
		for _, h := range hintsOnLine(hints, lineOf(src, anchor)) {
			got = append(got, h.Label)
		}
		if len(got) != len(want) || len(want) > 0 && got[0] != want[0] {
			t.Errorf("%s: hints %v, want %v", anchor, got, want)
		}
	}
}
