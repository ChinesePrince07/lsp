package lsp

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type endedToolRuns struct {
	fileAnalysis
	latest bool
	ran    chan struct{}
	mu     sync.Mutex
	saved  []string
}

func (a *endedToolRuns) RunTools(uri, filePath string) bool {
	a.ran <- struct{}{}
	return a.latest
}

func (a *endedToolRuns) Saved(uri, source string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.saved = append(a.saved, uri)
}

func (a *endedToolRuns) savedURIs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.saved)
}

func saveOpenOrder(t *testing.T, latest bool) (*endedToolRuns, string) {
	t.Helper()
	text := "<?php\nclass Order {}\n"
	h, root := startWatchedProject(t, map[string]string{"composer.json": `{"require": {"php": "^8.1"}}`, "app/Order.php": text}, map[string]interface{}{}, nil)
	<-h.server.indexed
	analysis := &endedToolRuns{fileAnalysis: h.server.analysis, latest: latest, ran: make(chan struct{}, 1)}
	h.server.analysis = analysis
	uri := symbols.PathToURI(filepath.Join(root, "app/Order.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text}})
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}})
	select {
	case <-analysis.ran:
	case <-time.After(5 * time.Second):
		t.Fatal("a save runs the external tools")
	}
	return analysis, uri
}

func TestASaveWhoseToolRunANewerSaveReplacedLeavesTheOnSaveRulesToIt(t *testing.T) {
	analysis, _ := saveOpenOrder(t, false)
	time.Sleep(200 * time.Millisecond)
	if got := analysis.savedURIs(); len(got) != 0 {
		t.Errorf("a save whose tool run a newer save replaced leaves the on-save rules to that save, got %v", got)
	}
}

func TestASaveWhoseToolRunNewSettingsStoppedStillRunsTheOnSaveRules(t *testing.T) {
	analysis, uri := saveOpenOrder(t, true)
	waitFor(t, "the on-save rules to run", func() bool { return slices.Contains(analysis.savedURIs(), uri) })
}
