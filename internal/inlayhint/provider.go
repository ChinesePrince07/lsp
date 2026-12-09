// Package inlayhint implements the textDocument/inlayHint LSP request handler.
// It provides five categories of inline type and parameter-name annotations for
// PHP source files: variable type hints, foreach variable types, closure return
// types, method return types, and call-site parameter name labels.
package inlayhint

import (
	"sort"

	"github.com/Tusk-PHP/lsp/internal/container"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Provider produces inlay hints for a PHP source file.
// It is designed to be constructed once and reused across requests.
type Provider struct {
	index  *symbols.Index
	engine *resolve.Engine
}

// NewProvider creates a Provider backed by the shared symbol index, typing
// container calls through ca when it is set.
func NewProvider(index *symbols.Index, ca *container.ContainerAnalyzer) *Provider {
	return &Provider{index: index, engine: container.NewEngine(index, ca)}
}

// GetInlayHints returns all inlay hints for the given source file, filtered by
// the configuration flags.  The returned slice is sorted by line then character
// for deterministic output.  Range filtering (to params.Range) is performed by
// the LSP handler, not here.
func (p *Provider) GetInlayHints(uri, source string, cfg *config.InlayHintsConfig) []protocol.InlayHint {
	if !cfg.Enabled {
		return nil
	}

	tree, file := sourcectx.IndexedTree(p.index, uri, source)
	r := p.engine.Resolver()
	offsets := ast.NewLines(source)
	h := &hinter{
		index:   p.index,
		r:       r,
		file:    file,
		blocks:  sourcectx.BlocksOf(offsets, file),
		lines:   r.Lines(source),
		offsets: offsets,
		cfg:     cfg,
	}
	ast.Walk(tree, h.visit)

	sort.SliceStable(h.hints, func(i, j int) bool {
		a, b := h.hints[i].Position, h.hints[j].Position
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Character < b.Character
	})
	return h.hints
}
