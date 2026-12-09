package main

import (
	"encoding/json"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestParseOutputIsTheDeclarationsWithoutSourceOrTree(t *testing.T) {
	src := "<?php\nnamespace App;\nuse A\\B;\nclass C extends B {}\n"
	data, err := json.Marshal(parseOutput{FileNode: parser.ParseFile(src, token.Latest)})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Source", "Tree"} {
		if _, ok := out[key]; ok {
			t.Errorf("-parse prints %s", key)
		}
	}
	var classes []struct{ FullName, Extends string }
	if err := json.Unmarshal(out["Classes"], &classes); err != nil || len(classes) != 1 || classes[0].FullName != `App\C` || classes[0].Extends != "B" {
		t.Errorf("Classes = %s", out["Classes"])
	}
}
