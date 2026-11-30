package lsp

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const watchedFilesDelay = 200 * time.Millisecond

type watchedFiles struct {
	mu      sync.Mutex
	paths   map[string]struct{}
	config  bool
	timer   *time.Timer
	refresh sync.Mutex
}

func (s *Server) watchFiles() {
	if !s.clientWatchesFiles || s.rootPath == "" {
		return
	}
	globs := s.workspace.WatchGlobs()
	watchers := make([]protocol.FileSystemWatcher, len(globs), len(globs)+1)
	for i, glob := range globs {
		watchers[i] = protocol.FileSystemWatcher{GlobPattern: glob}
	}
	watchers = append(watchers, protocol.FileSystemWatcher{GlobPattern: "**/*", Kind: protocol.WatchCreate | protocol.WatchDelete})
	s.sendServerRequest("client/registerCapability", protocol.RegistrationParams{
		Registrations: []protocol.Registration{{
			ID:              "tusk-php/watched-files",
			Method:          "workspace/didChangeWatchedFiles",
			RegisterOptions: protocol.DidChangeWatchedFilesRegistrationOptions{Watchers: watchers},
		}},
	})
}

func (s *Server) handleDidChangeWatchedFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeWatchedFilesParams](msg)
	if !ok {
		return
	}
	configPath := s.workspace.ConfigPath()
	paths := make([]string, 0, len(params.Changes))
	configChanged := false
	for _, change := range params.Changes {
		path, err := symbols.URIToPath(change.URI)
		if err != nil {
			continue
		}
		if filepath.Clean(path) == configPath {
			configChanged = true
			continue
		}
		paths = append(paths, path)
	}
	s.queueRefresh(paths, configChanged)
}

func (s *Server) handleDidChangeConfiguration(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeConfigurationParams](msg)
	if !ok {
		return
	}
	settings, err := tuskSettings(params.Settings)
	if err != nil {
		s.logger.Printf("workspace/didChangeConfiguration: %v", err)
		s.sendNotification("window/showMessage", map[string]interface{}{
			"type":    protocol.MessageTypeError,
			"message": "Tusk PHP ignored the new settings: " + err.Error(),
		})
		return
	}
	if settings == nil {
		return
	}
	s.clientSettings.Store(settings)
	s.queueRefresh(nil, true)
}

func (s *Server) queueRefresh(paths []string, configChanged bool) {
	w := &s.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paths == nil {
		w.paths = make(map[string]struct{})
	}
	for _, path := range paths {
		w.paths[path] = struct{}{}
	}
	w.config = w.config || configChanged
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(watchedFilesDelay, func() {
		s.goSafe("workspace.Refresh", s.refreshWorkspace)
	})
}

func (s *Server) takeRefresh() ([]string, bool) {
	w := &s.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	paths := make([]string, 0, len(w.paths))
	for path := range w.paths {
		paths = append(paths, path)
	}
	configChanged := w.config
	w.paths, w.config = nil, false
	return paths, configChanged
}

func (s *Server) refreshWorkspace() {
	<-s.indexed
	s.watch.refresh.Lock()
	defer s.watch.refresh.Unlock()
	paths, configChanged := s.takeRefresh()
	if len(paths) == 0 && !configChanged {
		return
	}
	cfg := s.config()
	if configChanged {
		cfg = s.loadConfig()
		s.applyConfig(cfg)
	}
	result, err := s.workspace.Refresh(workspace.Refresh{
		Paths:      paths,
		Profile:    configChanged,
		Config:     func() (*config.Config, error) { return cfg, nil },
		EditorOwns: s.isOpenAt,
	})
	if err != nil {
		s.logger.Printf("workspace refresh: %v", err)
		s.sendNotification("window/logMessage", map[string]interface{}{
			"type":    protocol.MessageTypeWarning,
			"message": "PHP LSP: some changed files could not be re-indexed: " + err.Error(),
		})
	}
	if result.ProfileChange != workspace.ProfileKept {
		s.logInfo(fmt.Sprintf("PHP LSP: PHP %s (source: %s)", result.Profile.PHPVersion, result.ProfileSource))
	}
	if result.Vendor {
		s.logInfo(fmt.Sprintf("PHP LSP: Re-indexed %d vendor files after a Composer change", result.VendorFiles))
	}
	if result.ProfileChange == workspace.GrammarsChanged {
		s.goSafe("workspace.ReparseForGrammars", s.reparseForGrammars)
	}
	s.handBackToEditor(result.EditorOpened)
	for _, uri := range result.Files {
		if affectsComponents(s.rootPath, uri) {
			s.session.Components().Invalidate()
			break
		}
	}
	if configChanged {
		s.session.ReanalyzeSaved()
	}
	if len(result.Files) > 0 || result.Composer || result.ProfileChange != workspace.ProfileKept || configChanged {
		s.republishOpenDocuments()
	}
}

func (s *Server) reparseForGrammars() {
	if s.workspace.ReparseForGrammars() > 0 {
		s.republishOpenDocuments()
	}
}

func (s *Server) handBackToEditor(uris []string) {
	for _, uri := range uris {
		if _, open := s.docs.Get(uri); open {
			s.reindexOpenDocument(uri)
		}
	}
}

func (s *Server) isOpenAt(path string) bool {
	_, open := s.docs.Get(symbols.PathToURI(path))
	return open
}
