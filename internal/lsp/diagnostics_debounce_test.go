package lsp

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/diagnostics"
	"github.com/Tusk-PHP/lsp/internal/session"
)

// lockedBuffer collects the server's output from several goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *lockedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *lockedBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// slowDiagnosticsServer returns a server whose diagnostics pass blocks until
// release is closed, and records each source it analyzed.
func slowDiagnosticsServer(t testing.TB) (s *Server, out *lockedBuffer, release chan struct{}, analyzed func() []string) {
	t.Helper()
	out = &lockedBuffer{}
	s = newServerWithWorkspace(t, out)
	s.diagDebounce.delay = 20 * time.Millisecond
	slow := &slowAnalysis{Session: session.New(s.workspace, session.Options{}), release: make(chan struct{}), seen: map[string]bool{}}
	s.analysis = slow
	return s, out, slow.release, slow.analyzed
}

// boundedSlowDiagnosticsServer is slowDiagnosticsServer with room for slots
// background diagnostics passes at a time.
func boundedSlowDiagnosticsServer(t testing.TB, slots int) (s *Server, out *lockedBuffer, release chan struct{}, slow *slowAnalysis) {
	t.Helper()
	s, out, release, _ = slowDiagnosticsServer(t)
	s.diagSlots = make(chan struct{}, slots)
	return s, out, release, s.analysis.(*slowAnalysis)
}

// slowAnalysis is a session whose passes each block until release is
// closed, and which counts how many passes ran at once.
type slowAnalysis struct {
	*session.Session
	release chan struct{}
	mu      sync.Mutex
	seen    map[string]bool
	order   []string
	running int
	peak    int
}

func (a *slowAnalysis) Analyze(uri, source string) []diagnostics.Diagnostic {
	a.mu.Lock()
	if !a.seen[source] {
		a.seen[source] = true
		a.order = append(a.order, source)
	}
	a.running++
	a.peak = max(a.peak, a.running)
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.running--
		a.mu.Unlock()
	}()
	<-a.release
	return a.Session.Analyze(uri, source)
}

func (a *slowAnalysis) peakRunning() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.peak
}

func (a *slowAnalysis) analyzed() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.order...)
}

func didChangeMessage(t *testing.T, uri string, version int, text string) *jsonRPCMessage {
	t.Helper()
	return changeMessage(t, uri, version, map[string]any{"text": text})
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// A didChange returns without waiting for the diagnostics pass, so the
// request queued behind the keystroke is answered straight away.
func TestDidChangeDoesNotWaitForDiagnostics(t *testing.T) {
	s, out, release, analyzed := slowDiagnosticsServer(t)
	defer close(release)
	uri := "file:///a.php"
	s.openDocument(uri, 1, "<?php\n")

	done := make(chan struct{})
	go func() {
		s.handleMessage(didChangeMessage(t, uri, 2, "<?php\n$a = new Foo();\n$a->bar();\n"))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("didChange waited for the diagnostics pass")
	}
	// The pass still runs, in the background, and is still in progress.
	waitFor(t, "the diagnostics pass to start", func() bool { return len(analyzed()) == 1 })
	if strings.Contains(out.String(), "publishDiagnostics") {
		t.Fatal("published diagnostics before the pass finished")
	}
}

// A burst of edits is analyzed once, for its last version, and a pass that
// was overtaken by a newer edit publishes nothing.
func TestDebouncedDiagnosticsPublishOnlyTheLatestVersion(t *testing.T) {
	s, out, release, analyzed := slowDiagnosticsServer(t)
	uri := "file:///a.php"
	s.openDocument(uri, 1, "<?php\n")
	version := func(n int) string {
		return "<?php\n$a = new Foo();\n$a->bar();\n" + strings.Repeat("// edit\n", n)
	}

	// A burst of keystrokes inside the debounce window: one pass.
	burst := make(chan struct{})
	go func() {
		for v := 1; v <= 5; v++ {
			s.handleMessage(didChangeMessage(t, uri, v, version(v)))
		}
		close(burst)
	}()
	select {
	case <-burst:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("didChange waited for the diagnostics pass")
	}
	waitFor(t, "the first pass", func() bool { return len(analyzed()) == 1 })
	if got := analyzed()[0]; got != version(5) {
		t.Fatalf("analyzed %q, want the last version of the burst", got)
	}

	// Another edit while that pass is still running: its result is stale.
	latest := version(6) + "function broken($name {\n    return $name;\n}\n"
	s.handleMessage(didChangeMessage(t, uri, 6, latest))
	waitFor(t, "the second pass", func() bool { return len(analyzed()) == 2 })
	close(release)

	waitFor(t, "diagnostics to be published", func() bool { return strings.Contains(out.String(), "publishDiagnostics") })
	time.Sleep(50 * time.Millisecond) // the stale pass, if it were published, lands by now
	if n := strings.Count(out.String(), "publishDiagnostics"); n != 1 {
		t.Fatalf("published %d times, want once for the latest version:\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "syntax-error") {
		t.Fatalf("published diagnostics aren't the latest version's:\n%s", out.String())
	}
}

// Closing a document drops its pending diagnostics run.
func TestDidCloseCancelsPendingDiagnostics(t *testing.T) {
	s, out, release, analyzed := slowDiagnosticsServer(t)
	defer close(release)
	s.diagDebounce.delay = 50 * time.Millisecond
	uri := "file:///a.php"
	s.openDocument(uri, 1, "<?php\n")
	s.handleMessage(didChangeMessage(t, uri, 2, "<?php\n$a = new Foo();\n$a->bar();\n"))
	params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}})
	s.handleMessage(&jsonRPCMessage{JSONRPC: "2.0", Method: "textDocument/didClose", Params: params})

	time.Sleep(150 * time.Millisecond)
	if len(analyzed()) != 0 || out.String() != "" {
		t.Fatalf("a closed document was analyzed or published: %v %s", analyzed(), out.String())
	}
	s.diagDebounce.mu.Lock()
	pending := len(s.diagDebounce.timers)
	s.diagDebounce.mu.Unlock()
	if pending != 0 {
		t.Fatalf("%d diagnostics timers left after didClose", pending)
	}
}

func didOpenMessage(t testing.TB, uri string, version int, text string) *jsonRPCMessage {
	t.Helper()
	params, err := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": "php", "version": version, "text": text},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &jsonRPCMessage{JSONRPC: "2.0", Method: "textDocument/didOpen", Params: params}
}

// handleWithoutWaiting handles msg and fails the test if that waits for the
// blocked diagnostics pass, releasing it so the handler can finish.
func handleWithoutWaiting(t *testing.T, s *Server, release chan struct{}, msg *jsonRPCMessage) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		s.handleMessage(msg)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		<-done
		t.Fatalf("%s waited for the diagnostics pass", msg.Method)
	}
}

// A didOpen returns before its file is analyzed, so the requests queued
// behind it are answered straight away, and the analysis is published once
// it is done.
func TestDidOpenDoesNotWaitForDiagnostics(t *testing.T) {
	s, out, release, analyzed := slowDiagnosticsServer(t)
	uri := "file:///a.php"
	text := "<?php\n$a = new Foo();\n$a->bar();\n"

	handleWithoutWaiting(t, s, release, didOpenMessage(t, uri, 1, text))
	waitFor(t, "the diagnostics pass to start", func() bool { return len(analyzed()) == 1 })
	if got := analyzed()[0]; got != text {
		t.Fatalf("analyzed %q, want the opened text", got)
	}
	if strings.Contains(out.String(), "publishDiagnostics") {
		close(release)
		t.Fatal("published diagnostics before the pass finished")
	}
	close(release)
	waitFor(t, "diagnostics to be published", func() bool { return strings.Contains(out.String(), "publishDiagnostics") })
}

// An edit that arrives while the opened file is still being analyzed makes
// that analysis stale: only the edited version's diagnostics are published.
func TestDidOpenDiagnosticsOvertakenByAnEditAreDropped(t *testing.T) {
	s, out, release, analyzed := slowDiagnosticsServer(t)
	uri := "file:///a.php"
	opened := "<?php\n$a = new Foo();\n$a->bar();\n"
	handleWithoutWaiting(t, s, release, didOpenMessage(t, uri, 1, opened))
	waitFor(t, "the didOpen pass to start", func() bool { return len(analyzed()) == 1 })

	edited := opened + "function broken($name {\n    return $name;\n}\n"
	s.handleMessage(didChangeMessage(t, uri, 2, edited))
	waitFor(t, "the didChange pass to start", func() bool { return len(analyzed()) == 2 })
	close(release)

	waitFor(t, "diagnostics to be published", func() bool { return strings.Contains(out.String(), "publishDiagnostics") })
	time.Sleep(50 * time.Millisecond) // the stale pass, if it were published, lands by now
	if n := strings.Count(out.String(), "publishDiagnostics"); n != 1 {
		t.Fatalf("published %d times, want once for the edited version:\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "syntax-error") {
		t.Fatalf("published diagnostics aren't the edited version's:\n%s", out.String())
	}
}

// Opening a few dozen documents at once, as an editor restoring a session
// does, analyzes no more of them at a time than there are diagnostics slots,
// and still publishes every one of them.
func TestDidOpenOfManyDocumentsAnalyzesABoundedNumberAtOnce(t *testing.T) {
	const slots, documents = 4, 36
	s, out, release, slow := boundedSlowDiagnosticsServer(t, slots)

	for i := range documents {
		uri := fmt.Sprintf("file:///doc%d.php", i)
		handleWithoutWaiting(t, s, release, didOpenMessage(t, uri, 1, fmt.Sprintf("<?php\n$doc%d = 1;\n", i)))
	}
	waitFor(t, "the slots to fill", func() bool { return len(slow.analyzed()) == slots })
	time.Sleep(50 * time.Millisecond) // a pass past the bound, if one could start, starts by now
	if got := len(slow.analyzed()); got != slots {
		close(release)
		t.Fatalf("%d passes started while %d slots were busy", got, slots)
	}
	close(release)

	waitFor(t, "every document to be published", func() bool {
		return strings.Count(out.String(), "publishDiagnostics") == documents
	})
	if peak := slow.peakRunning(); peak > slots {
		t.Fatalf("%d passes ran at once, want at most %d", peak, slots)
	}
	if got := len(slow.analyzed()); got != documents {
		t.Fatalf("analyzed %d documents, want %d", got, documents)
	}
}

// A snapshot that an edit replaced while it waited for a slot is never
// analyzed: only the current text is.
func TestDiagnosticsSkipASnapshotReplacedWhileWaitingForASlot(t *testing.T) {
	s, out, release, slow := boundedSlowDiagnosticsServer(t, 1)
	busy := "<?php\n$busy = 1;\n"
	handleWithoutWaiting(t, s, release, didOpenMessage(t, "file:///busy.php", 1, busy))
	waitFor(t, "the only slot to be taken", func() bool { return len(slow.analyzed()) == 1 })

	uri := "file:///waiting.php"
	opened := "<?php\n$opened = 1;\n"
	edited := "<?php\n$edited = 1;\n"
	handleWithoutWaiting(t, s, release, didOpenMessage(t, uri, 1, opened))
	s.handleMessage(didChangeMessage(t, uri, 2, edited))
	time.Sleep(4 * s.diagDebounce.delay) // the edit's debounced run is queued for the slot by now
	close(release)

	waitFor(t, "both documents to be published", func() bool {
		return strings.Count(out.String(), "publishDiagnostics") == 2
	})
	for _, source := range slow.analyzed() {
		if source == opened {
			t.Fatalf("analyzed the replaced snapshot; analyzed %q", slow.analyzed())
		}
	}
	if got := slow.analyzed(); len(got) != 2 || got[1] != edited {
		t.Fatalf("analyzed %q, want the busy document then the edited text", got)
	}
}

// firstPassBlocksAnalysis is a session whose first pass blocks until release
// is closed and then finds nothing, as a pass that read the index before it
// was ready does; every later pass is the session's own.
type firstPassBlocksAnalysis struct {
	*session.Session
	release chan struct{}
	started chan struct{}
	passes  atomic.Int32
}

func (a *firstPassBlocksAnalysis) Analyze(uri, source string) []diagnostics.Diagnostic {
	if a.passes.Add(1) == 1 {
		close(a.started)
		<-a.release
		return nil
	}
	return a.Session.Analyze(uri, source)
}

// A pass that started before another one of the same version, such as the
// didOpen pass that read the index while it was still filling, never
// replaces the diagnostics the later pass, here the republish once the index
// is ready, has published.
func TestAnEarlierPassOfTheSameVersionNeverReplacesALaterOne(t *testing.T) {
	out := &lockedBuffer{}
	s := newServerWithWorkspace(t, out)
	first := &firstPassBlocksAnalysis{Session: session.New(s.workspace, session.Options{}), release: make(chan struct{}), started: make(chan struct{})}
	s.analysis = first
	doc := s.openDocument("file:///a.php", 1, "<?php\nfunction broken($name {\n    return $name;\n}\n")

	earlier := make(chan struct{})
	go func() {
		s.publishDiagnostics(doc)
		close(earlier)
	}()
	<-first.started
	s.publishDiagnostics(doc)
	close(first.release)
	<-earlier

	if n := strings.Count(out.String(), "publishDiagnostics"); n != 1 {
		t.Fatalf("published %d times, want once, for the later pass:\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "syntax-error") {
		t.Fatalf("the published diagnostics aren't the later pass's:\n%s", out.String())
	}
}
