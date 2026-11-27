package symbols

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
)

const keptParses = 4

type indexedParse struct {
	uri  string
	text string
	tree *ast.File
	file *parser.FileNode
}

type indexedParses struct {
	entries [keptParses]indexedParse
	next    int
}

func (p *indexedParses) put(entry indexedParse) {
	p.entries[p.next] = entry
	p.next = (p.next + 1) % keptParses
}

func (p *indexedParses) remove(uri string) {
	for i := range p.entries {
		if p.entries[i].uri == uri {
			p.entries[i] = indexedParse{}
		}
	}
}

// IndexedParse returns the syntax tree and declarations the index read from
// uri when its indexed text is source, so a request on the text just indexed
// doesn't parse it again. The index keeps the last few files it parsed; both
// results are shared and read-only.
func (idx *Index) IndexedParse(uri, source string) (*ast.File, *parser.FileNode, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if indexed, ok := idx.fileSource[uri]; !ok || indexed.text != source {
		return nil, nil, false
	}
	for _, entry := range idx.parses.entries {
		if entry.uri == uri && entry.text == source {
			return entry.tree, entry.file, true
		}
	}
	return nil, nil, false
}
