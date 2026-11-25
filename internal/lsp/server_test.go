package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/stubs"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

func testdataPath() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "project")
}

type lspHarness struct {
	t         *testing.T
	server    *Server
	in        *io.PipeWriter
	out       *io.PipeReader
	nextID    int
	responses chan map[string]interface{}
	notes     chan map[string]interface{}
}

func newHarness(t *testing.T) *lspHarness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	logger := log.New(io.Discard, "", 0)
	server := NewServer(inR, outW, logger)
	go func() {
		if err := server.Run(); err != nil {
			// Server stopped
		}
	}()
	h := &lspHarness{
		t:         t,
		server:    server,
		in:        inW,
		out:       outR,
		nextID:    1,
		responses: make(chan map[string]interface{}, 100),
		notes:     make(chan map[string]interface{}, 100),
	}
	// Background reader: parses all LSP messages from the server and routes
	// responses (messages with an "id") to the responses channel.
	// Notifications are silently discarded.
	go func() {
		reader := bufio.NewReader(outR)
		for {
			var contentLength int
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimSpace(line)
				if line == "" {
					break
				}
				if strings.HasPrefix(line, "Content-Length:") {
					fmt.Sscanf(strings.TrimPrefix(line, "Content-Length:"), "%d", &contentLength)
				}
			}
			if contentLength == 0 {
				continue
			}
			body := make([]byte, contentLength)
			if _, err := io.ReadFull(reader, body); err != nil {
				return
			}
			var msg map[string]interface{}
			if json.Unmarshal(body, &msg) != nil {
				continue
			}
			if _, hasID := msg["id"]; hasID {
				h.responses <- msg
				continue
			}
			h.notes <- msg
		}
	}()
	return h
}

func (h *lspHarness) send(method string, params interface{}) int {
	h.t.Helper()
	id := h.nextID
	h.nextID++
	msg := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	body, _ := json.Marshal(msg)
	fmt.Fprintf(h.in, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return id
}

func (h *lspHarness) notify(method string, params interface{}) {
	h.t.Helper()
	msg := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	}
	body, _ := json.Marshal(msg)
	fmt.Fprintf(h.in, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

func (h *lspHarness) readResponse(id int) map[string]interface{} {
	h.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case msg := <-h.responses:
			if respID, ok := msg["id"]; ok {
				var respIDInt int
				switch v := respID.(type) {
				case float64:
					respIDInt = int(v)
				case int:
					respIDInt = v
				}
				if respIDInt == id {
					return msg
				}
			}
		case <-timeout:
			h.t.Fatalf("timeout waiting for response id=%d", id)
			return nil
		}
	}
}

func (h *lspHarness) readNotification(method string, timeout time.Duration) map[string]interface{} {
	h.t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case msg := <-h.notes:
			if gotMethod, _ := msg["method"].(string); gotMethod == method {
				return msg
			}
		case <-deadline:
			h.t.Fatalf("timeout waiting for notification %q", method)
			return nil
		}
	}
}

// serverTimeout bounds every wait on the server's own signals: generous, as a
// loaded machine is slow, but a server that hangs still fails the test.
const serverTimeout = 2 * time.Minute

func (h *lspHarness) initialize(root string) {
	h.t.Helper()
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": map[string]interface{}{}}))
	h.notify("initialized", map[string]interface{}{})
}

// await waits until the server closes ready, such as server.indexed.
func (h *lspHarness) await(what string, ready <-chan struct{}) {
	h.t.Helper()
	select {
	case <-ready:
	case <-time.After(serverTimeout):
		h.t.Fatalf("%s never finished", what)
	}
}

// awaitDiagnostics returns the diagnostics of the first publish on uri that
// matches want.
func (h *lspHarness) awaitDiagnostics(uri string, want func([]map[string]interface{}) bool) []map[string]interface{} {
	h.t.Helper()
	deadline := time.After(serverTimeout)
	for {
		select {
		case msg := <-h.notes:
			if msg["method"] != "textDocument/publishDiagnostics" {
				continue
			}
			params, _ := msg["params"].(map[string]interface{})
			if params["uri"] != uri {
				continue
			}
			items, _ := params["diagnostics"].([]interface{})
			diags := make([]map[string]interface{}, len(items))
			for i, item := range items {
				diags[i], _ = item.(map[string]interface{})
			}
			if want(diags) {
				return diags
			}
		case <-deadline:
			h.t.Fatalf("no diagnostics published for %s as the test waits for", uri)
			return nil
		}
	}
}

func anyDiagnostics([]map[string]interface{}) bool { return true }

func (h *lspHarness) close() {
	h.in.Close()
}

func TestServerInitialize(t *testing.T) {
	h := newHarness(t)
	defer h.close()

	root := testdataPath()
	id := h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})

	resp := h.readResponse(id)
	result, ok := resp["result"].(map[string]interface{})
	if !ok {
		t.Fatal("expected result in initialize response")
	}
	caps, ok := result["capabilities"].(map[string]interface{})
	if !ok {
		t.Fatal("expected capabilities")
	}
	if caps["hoverProvider"] != true {
		t.Error("expected hoverProvider to be true")
	}
	if sync, _ := caps["textDocumentSync"].(map[string]interface{}); sync["change"] != float64(2) {
		t.Errorf("expected incremental document sync, got %v", caps["textDocumentSync"])
	}
	if caps["completionProvider"] == nil {
		t.Error("expected completionProvider")
	}
	if caps["definitionProvider"] != true {
		t.Error("expected definitionProvider to be true")
	}
	if caps["documentHighlightProvider"] != true {
		t.Error("expected documentHighlightProvider to be true")
	}
	if caps["workspaceSymbolProvider"] != true {
		t.Error("expected workspaceSymbolProvider to be true")
	}
	if caps["typeDefinitionProvider"] != true {
		t.Error("expected typeDefinitionProvider to be true")
	}
	if caps["implementationProvider"] != true {
		t.Error("expected implementationProvider to be true")
	}
	if caps["foldingRangeProvider"] != true {
		t.Error("expected foldingRangeProvider to be true")
	}
	codeActionProvider, ok := caps["codeActionProvider"].(map[string]interface{})
	if !ok {
		t.Fatal("expected codeActionProvider")
	}
	rawKinds, ok := codeActionProvider["codeActionKinds"].([]interface{})
	if !ok {
		t.Fatalf("expected codeActionKinds array, got %T", codeActionProvider["codeActionKinds"])
	}
	wantKinds := map[string]bool{
		"quickfix":               false,
		"refactor":               false,
		"refactor.extract":       false,
		"refactor.move":          false,
		"source":                 false,
		"source.organizeImports": false,
	}
	for _, raw := range rawKinds {
		kind, _ := raw.(string)
		if _, ok := wantKinds[kind]; ok {
			wantKinds[kind] = true
		}
	}
	for kind, found := range wantKinds {
		if !found {
			t.Errorf("expected advertised code action kind %q, got %v", kind, rawKinds)
		}
	}
	serverInfo, ok := result["serverInfo"].(map[string]interface{})
	if !ok {
		t.Fatal("expected serverInfo")
	}
	if serverInfo["name"] != "tusk-php" {
		t.Errorf("expected server name 'tusk-php', got %v", serverInfo["name"])
	}
}

func TestServerHoverIntegration(t *testing.T) {
	h := newHarness(t)
	defer h.close()

	root := testdataPath()
	initID := h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})
	h.readResponse(initID)

	h.notify("initialized", map[string]interface{}{})

	// Wait for async indexing to complete
	time.Sleep(2 * time.Second)

	// Open the Service.php file
	source, err := os.ReadFile(filepath.Join(root, "src", "Service.php"))
	if err != nil {
		t.Fatalf("failed to read test file: %v", err)
	}
	serviceURI := symbols.PathToURI(filepath.Join(root, "src", "Service.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri":        serviceURI,
			"languageId": "php",
			"version":    1,
			"text":       string(source),
		},
	})

	// Find the position of "info" in "$this->logger->info"
	lines := strings.Split(string(source), "\n")
	var hoverLine, hoverChar int
	for i, line := range lines {
		if strings.Contains(line, "$this->logger->info") {
			hoverLine = i
			hoverChar = strings.Index(line, "info")
			break
		}
	}

	hoverID := h.send("textDocument/hover", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": serviceURI},
		"position":     map[string]interface{}{"line": hoverLine, "character": hoverChar},
	})

	resp := h.readResponse(hoverID)
	result, ok := resp["result"].(map[string]interface{})
	if !ok || result == nil {
		t.Fatal("expected hover result")
	}
	contents, ok := result["contents"].(map[string]interface{})
	if !ok {
		t.Fatal("expected contents in hover result")
	}
	value, ok := contents["value"].(string)
	if !ok {
		t.Fatal("expected value in hover contents")
	}
	if !strings.Contains(value, "function info") {
		t.Errorf("expected method signature in hover, got:\n%s", value)
	}
}

func TestServerShutdown(t *testing.T) {
	h := newHarness(t)
	defer h.close()

	root := testdataPath()
	initID := h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})
	h.readResponse(initID)

	shutdownID := h.send("shutdown", nil)
	resp := h.readResponse(shutdownID)
	if resp["error"] != nil {
		t.Errorf("expected no error on shutdown, got: %v", resp["error"])
	}
}

// TestExitLifecycle drives a full initialize → shutdown → exit notification
// sequence and asserts that the injected exitFunc is invoked with code 0.
// This test exercises M4: exitFunc replaces os.Exit so the lifecycle is
// testable without terminating the test binary.
func TestExitLifecycle(t *testing.T) {
	// Build a server with an injected exitFunc so we can observe the call.
	var exitCalled atomic.Bool
	var exitCode atomic.Int32

	logger := log.New(io.Discard, "", 0)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	server := NewServer(inR, outW, logger)
	server.exitFunc = func(code int) {
		exitCalled.Store(true)
		exitCode.Store(int32(code))
	}

	// Drain server output so writeMessage never blocks.
	go io.Copy(io.Discard, outR)

	// Run the server in the background.
	go func() { _ = server.Run() }()

	sendMsg := func(method string, id interface{}, params interface{}) {
		t.Helper()
		msg := map[string]interface{}{"jsonrpc": "2.0", "method": method, "params": params}
		if id != nil {
			msg["id"] = id
		}
		body, _ := json.Marshal(msg)
		fmt.Fprintf(inW, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}

	root := testdataPath()

	// 1. initialize
	sendMsg("initialize", 1, map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})
	time.Sleep(100 * time.Millisecond)

	// 2. shutdown
	sendMsg("shutdown", 2, nil)
	time.Sleep(50 * time.Millisecond)

	// 3. exit — notification (no id)
	sendMsg("exit", nil, nil)
	time.Sleep(100 * time.Millisecond)

	if !exitCalled.Load() {
		t.Error("expected exitFunc to be called by the 'exit' notification handler")
	}
	if got := int(exitCode.Load()); got != 0 {
		t.Errorf("expected exitFunc called with code 0, got %d", got)
	}

	inW.Close()
}

func TestResolveBuiltinProfilePrefersComposer(t *testing.T) {
	dir := t.TempDir()
	composerJSON := `{
		"require": {
			"php": "^8.2"
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "composer.json"), []byte(composerJSON), 0644); err != nil {
		t.Fatalf("failed to write composer.json: %v", err)
	}

	profile, source := workspace.ResolveBuiltinProfileWithConfig(dir, "", 500*time.Millisecond, nil, nil)
	if source != "composer" {
		t.Errorf("expected source 'composer', got %q", source)
	}
	if profile.PHPVersion != "8.2" {
		t.Errorf("expected PHPVersion '8.2', got %q", profile.PHPVersion)
	}
}

func TestResolveBuiltinProfileFallsBackToLocalPHP(t *testing.T) {
	dir := t.TempDir()
	// No composer.json — fallback to local PHP binary.

	// Create a fake php script that outputs a version string.
	scriptPath := filepath.Join(dir, "fake-php")
	script := "#!/bin/sh\necho 8.1\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0755); err != nil {
		t.Fatalf("failed to write fake php script: %v", err)
	}

	profile, source := workspace.ResolveBuiltinProfileWithConfig(dir, scriptPath, 500*time.Millisecond, nil, nil)
	if source != "local" {
		t.Errorf("expected source 'local', got %q", source)
	}
	if profile.PHPVersion != "8.1" {
		t.Errorf("expected PHPVersion '8.1', got %q", profile.PHPVersion)
	}
}

func TestResolveBuiltinProfileUsesBundledDefault(t *testing.T) {
	dir := t.TempDir()
	// No composer.json and a non-existent PHP binary path.
	nonExistent := filepath.Join(dir, "nonexistent-php")

	profile, source := workspace.ResolveBuiltinProfileWithConfig(dir, nonExistent, 500*time.Millisecond, nil, nil)
	if source != "fallback" {
		t.Errorf("expected source 'fallback', got %q", source)
	}
	wantVersion := stubs.DefaultProfile().PHPVersion
	if profile.PHPVersion != wantVersion {
		t.Errorf("expected PHPVersion %q, got %q", wantVersion, profile.PHPVersion)
	}
}

// TestComposerJSONHoverIntegration drives the full LSP round-trip for a
// hover on a require-block package key inside composer.json. It verifies
// the dispatch routes to the cardhover provider rather than the PHP hover
// provider, and that the lockfile-derived card content is rendered.
func TestComposerJSONHoverIntegration(t *testing.T) {
	root := t.TempDir()
	composer := `{
  "name": "acme/widgets",
  "require": {
    "php": "^8.1",
    "laravel/framework": "^10.0"
  }
}`
	lock := `{
  "packages": [
    {
      "name": "laravel/framework",
      "version": "v10.48.4",
      "description": "The Laravel Framework.",
      "license": ["MIT"],
      "require": {"php": "^8.1"},
      "source": {"url": "https://github.com/laravel/framework.git", "type": "git"}
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte(composer), 0644); err != nil {
		t.Fatalf("write composer.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "composer.lock"), []byte(lock), 0644); err != nil {
		t.Fatalf("write composer.lock: %v", err)
	}

	h := newHarness(t)
	defer h.close()

	initID := h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})
	h.readResponse(initID)
	h.notify("initialized", map[string]interface{}{})

	composerURI := symbols.PathToURI(filepath.Join(root, "composer.json"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri":        composerURI,
			"languageId": "json",
			"version":    1,
			"text":       composer,
		},
	})

	// Find the "laravel/framework" key — line 4, after the indent + quote.
	lines := strings.Split(composer, "\n")
	var hoverLine, hoverChar int
	for i, ln := range lines {
		if strings.Contains(ln, "laravel/framework") {
			hoverLine = i
			hoverChar = strings.Index(ln, "laravel/framework") + 3
			break
		}
	}

	hoverID := h.send("textDocument/hover", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": composerURI},
		"position":     map[string]interface{}{"line": hoverLine, "character": hoverChar},
	})
	resp := h.readResponse(hoverID)
	result, ok := resp["result"].(map[string]interface{})
	if !ok || result == nil {
		t.Fatalf("expected hover result, got %+v", resp)
	}
	contents, _ := result["contents"].(map[string]interface{})
	value, _ := contents["value"].(string)
	for _, want := range []string{
		"[laravel/framework](https://packagist.org/packages/laravel/framework) — ^10.0 (installed: v10.48.4)",
		"The Laravel Framework.",
		"Requires PHP ^8.1",
		"License: MIT",
	} {
		if !strings.Contains(value, want) {
			t.Errorf("hover missing %q in:\n%s", want, value)
		}
	}
}

// TestComposerJSONHoverOnNameKeyReturnsNil verifies that hovering on
// non-require keys (here: "name") does not produce a card.
func TestComposerJSONHoverOnNameKeyReturnsNil(t *testing.T) {
	root := t.TempDir()
	composer := `{
  "name": "acme/widgets",
  "require": {"laravel/framework": "^10.0"}
}`
	if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte(composer), 0644); err != nil {
		t.Fatalf("write composer.json: %v", err)
	}

	h := newHarness(t)
	defer h.close()
	initID := h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{},
		"processId":    nil,
	})
	h.readResponse(initID)
	h.notify("initialized", map[string]interface{}{})

	composerURI := symbols.PathToURI(filepath.Join(root, "composer.json"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri":        composerURI,
			"languageId": "json",
			"version":    1,
			"text":       composer,
		},
	})

	// Cursor on "acme/widgets" (the project name).
	line := 1 // 0-indexed
	col := strings.Index(strings.Split(composer, "\n")[1], "acme/widgets") + 1
	hoverID := h.send("textDocument/hover", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": composerURI},
		"position":     map[string]interface{}{"line": line, "character": col},
	})
	resp := h.readResponse(hoverID)
	if result, ok := resp["result"].(map[string]interface{}); ok && result != nil {
		t.Errorf("expected nil hover on project name, got %+v", result)
	}
}
