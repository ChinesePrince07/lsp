package analyzer

import (
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// findSymbolOccurrences finds the references to sym, and to the members of
// its family (symbols.MemberFamily), in every indexed file and in the PHP of
// templates, their declarations included.
//
// uri and source are the document the request came from. When it's a template,
// source is its virtual PHP and its locations are positions in that PHP, which
// the caller maps back; locations in other templates are mapped here.
func (a *Analyzer) findSymbolOccurrences(r *resolve.Resolver, sym *symbols.Symbol, readDocument func(string) string, uri, source string) References {
	target := a.referenceTargetOf(sym)
	locs := target.declarations()
	sources := make(map[string]string)
	uris := slices.DeleteFunc(a.index.GetAllFileURIs(), func(u string) bool { return strings.HasPrefix(u, "builtin://") })
	for i, src := range a.mentioningSources(uris, sym, readDocument) {
		if src == "" {
			continue
		}
		if found := locationsIn(uris[i], a.occurrencesInDocument(r, target, sourcectx.NewDocument(uris[i], src, a.index.GrammarOf(uris[i])), src)); len(found) > 0 {
			locs = append(locs, found...)
			sources[uris[i]] = src
		}
	}
	locs = append(locs, a.templateOccurrences(r, target, readDocument, uri, source)...)
	return References{Locations: deduplicateLocations(locs), Sources: sources}
}

// References are the locations found for a symbol, with the source each
// file's locations were found in, so a caller can convert their columns
// without reading the files again.
type References struct {
	Locations []protocol.Location
	Sources   map[string]string
}

// mentioningSources reads each file of uris and keeps its source when a token
// in it may name sym, "" otherwise. Reading and lexing are independent per
// file, so they run on one worker per CPU, each lexing into one buffer: most
// files the word filter lets through don't mention sym, and their tokens
// aren't kept.
func (a *Analyzer) mentioningSources(uris []string, sym *symbols.Symbol, readDocument func(string) string) []string {
	sources := make([]string, len(uris))
	next := atomic.Int64{}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(uris)) {
		wg.Go(func() {
			var buf []lexer.Token
			for i := int(next.Add(1) - 1); i < len(uris); i = int(next.Add(1) - 1) {
				src := a.sourceOf(uris[i], sym, readDocument)
				if !mayMention(src, sym) {
					continue
				}
				if buf = lexer.AppendLexSource(buf[:0], src, token.Latest); mentionedIn(src, buf, sym) {
					sources[i] = src
				}
			}
		})
	}
	wg.Wait()
	return sources
}

// sourceOf is the open document's text, else the index's source unless the
// word filter rules the file out.
func (a *Analyzer) sourceOf(uri string, sym *symbols.Symbol, readDocument func(string) string) string {
	if readDocument != nil {
		if src := readDocument(uri); src != "" {
			return src
		}
	}
	// The index keeps every file's source but a vendor file's, which it
	// reads from disk: only when the file's word filter may hold the name.
	if !a.index.MayMention(uri, strings.TrimPrefix(sym.Name, "$")) {
		return ""
	}
	return a.index.GetFileSource(uri)
}

func mayMention(src string, sym *symbols.Symbol) bool {
	name := strings.TrimPrefix(sym.Name, "$")
	if name == "" {
		return false
	}
	fold := foldsCase(sym.Kind)
	first := name[:1]
	if fold {
		first = firstByteCases(name)
	}
	for offset := 0; ; {
		i := strings.IndexAny(src[offset:], first)
		if i < 0 {
			return false
		}
		start, end := offset+i, offset+i+len(name)
		offset = start + 1
		if end > len(src) {
			return false
		}
		if word := src[start:end]; word != name && (!fold || !strings.EqualFold(word, name)) {
			continue
		}
		if (start == 0 || !continuesName(src[start-1]) && (src[start-1] != '$' || sym.Kind == symbols.KindProperty)) &&
			(end == len(src) || !continuesName(src[end])) {
			return true
		}
	}
}

const asciiLetterCases = "aAbBcCdDeEfFgGhHiIjJkKlLmMnNoOpPqQrRsStTuUvVwWxXyYzZ"

func firstByteCases(name string) string {
	lower := name[0] | 0x20
	if lower < 'a' || lower > 'z' {
		return name[:1]
	}
	i := int(lower-'a') * 2
	return asciiLetterCases[i : i+2]
}

func continuesName(ch byte) bool {
	return ch != '\\' && resolve.IsWordChar(ch)
}

func foldsCase(kind symbols.SymbolKind) bool {
	switch kind {
	case symbols.KindFunction, symbols.KindMethod, symbols.KindClass, symbols.KindInterface, symbols.KindTrait, symbols.KindEnum:
		return true
	}
	return false
}

func locationsIn(uri string, ranges []protocol.Range) []protocol.Location {
	locs := make([]protocol.Location, len(ranges))
	for i, r := range ranges {
		locs[i] = protocol.Location{URI: uri, Range: r}
	}
	return locs
}

func (a *Analyzer) templateOccurrences(r *resolve.Resolver, target referenceTarget, readDocument func(string) string, uri, source string) []protocol.Location {
	templates := a.index.TemplateFileURIs()
	if workspace.IsBlade(uri) {
		locs := locationsIn(uri, a.occurrencesIn(r, target, uri, source))
		templates = slices.DeleteFunc(templates, func(t string) bool { return t == uri })
		return append(locs, a.otherTemplateOccurrences(r, target, readDocument, templates)...)
	}
	return a.otherTemplateOccurrences(r, target, readDocument, templates)
}

func (a *Analyzer) otherTemplateOccurrences(r *resolve.Resolver, target referenceTarget, readDocument func(string) string, templates []string) []protocol.Location {
	var locs []protocol.Location
	for _, t := range templates {
		var src string
		if readDocument != nil {
			src = readDocument(t)
		}
		if src == "" {
			src = a.readFileFromDisk(t)
		}
		if !mayMention(src, target.sym) {
			continue
		}
		doc := blade.Compile(src)
		for _, rng := range a.occurrencesIn(r, target, t, doc.PHP) {
			sl, sc, el, ec, ok := doc.TemplateRange(rng.Start.Line, rng.Start.Character, rng.End.Line, rng.End.Character)
			if !ok || sl != el || ec-sc != rng.End.Character-rng.Start.Character {
				continue
			}
			locs = append(locs, protocol.Location{URI: t, Range: protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}}})
		}
	}
	return locs
}
