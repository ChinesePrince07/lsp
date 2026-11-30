package symbols

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

const reparseBatch = 256

type reparseCandidate struct {
	uri     string
	indexed indexedText
	disk    diskSource
}

type reparsedFile struct {
	reparseCandidate
	source   string
	file     *parser.FileNode
	next     indexedText
	nextDisk diskSource
	decls    []*Symbol
}

func mayRegrammar(grammar token.Version, clean bool, grammars phpparser.GrammarRange) bool {
	return !grammars.Admits(grammar) || !clean && grammar != grammars.Newest()
}

func (c reparseCandidate) grammar() token.Version {
	if c.indexed.from == SourceVendor {
		return c.disk.grammar
	}
	return c.indexed.grammar
}

// ReparseForGrammars parses again, under the index's current grammars, every
// file whose chosen grammar they change, and swaps the new declarations in.
// reparsed is called for each swapped project or IDE helper file; vendor files
// are swapped without it. It returns how many files were swapped, and false
// when newer grammars replaced the ones the run started under.
func (idx *Index) ReparseForGrammars(reparsed func(uri, source string)) (int, bool) {
	epoch, grammars, candidates := idx.reparseCandidates()
	total := 0
	for start := 0; start < len(candidates); start += reparseBatch {
		batch := idx.reparse(candidates[start:min(start+reparseBatch, len(candidates))], grammars)
		swapped, current := idx.swapReparsed(epoch, batch)
		if !current {
			return total, false
		}
		total += len(swapped)
		for _, f := range swapped {
			if f.indexed.from != SourceVendor {
				reparsed(f.uri, f.source)
			}
		}
	}
	return total, true
}

func (idx *Index) reparseCandidates() (uint64, phpparser.GrammarRange, []reparseCandidate) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var candidates []reparseCandidate
	for uri, indexed := range idx.fileSource {
		if indexed.from != SourceBuiltin && mayRegrammar(indexed.grammar, indexed.clean, idx.grammars) {
			candidates = append(candidates, reparseCandidate{uri: uri, indexed: indexed})
		}
	}
	for uri, disk := range idx.diskSources {
		if mayRegrammar(disk.grammar, disk.clean, idx.grammars) {
			candidates = append(candidates, reparseCandidate{uri: uri, indexed: indexedText{from: SourceVendor}, disk: disk})
		}
	}
	slices.SortFunc(candidates, func(a, b reparseCandidate) int { return strings.Compare(a.uri, b.uri) })
	return idx.grammarEpoch, idx.grammars, candidates
}

func (idx *Index) reparse(candidates []reparseCandidate, grammars phpparser.GrammarRange) []reparsedFile {
	out := make([]reparsedFile, 0, len(candidates))
	for _, c := range candidates {
		source, ok := idx.reparseSource(c)
		if !ok {
			continue
		}
		file := parser.ParseFileIn(source, grammars.After(c.grammar()))
		if file.Grammar == c.grammar() {
			continue
		}
		f := reparsedFile{reparseCandidate: c, source: source, file: file}
		f.next, f.nextDisk = idx.entryFor(source, c.indexed.from)
		f.next.ideHelper = c.indexed.ideHelper
		if !c.indexed.ideHelper {
			f.decls = declarationsOf(c.uri, source, file, &f.next, &f.nextDisk)
		}
		out = append(out, f)
	}
	return out
}

func (idx *Index) reparseSource(c reparseCandidate) (string, bool) {
	if c.indexed.from != SourceVendor {
		return c.indexed.text, true
	}
	source, err := ReadURIText(c.uri)
	if err != nil {
		return "", false
	}
	_, disk := idx.entryFor(source, SourceVendor)
	return source, disk.sameText(c.disk)
}

func (idx *Index) swapReparsed(epoch uint64, batch []reparsedFile) ([]reparsedFile, bool) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.grammarEpoch != epoch {
		return nil, false
	}
	swapped := batch[:0]
	for _, f := range batch {
		if !idx.unchangedSinceLocked(f.reparseCandidate) {
			continue
		}
		if f.indexed.ideHelper {
			idx.indexIDEHelperParsedLocked(f.uri, f.source, f.file)
		} else {
			idx.replaceFileLocked(f.uri, f.next, f.nextDisk, f.decls)
		}
		swapped = append(swapped, f)
	}
	return swapped, true
}

func (idx *Index) unchangedSinceLocked(c reparseCandidate) bool {
	if c.indexed.from == SourceVendor {
		disk, ok := idx.diskSources[c.uri]
		return ok && disk == c.disk
	}
	indexed, ok := idx.fileSource[c.uri]
	return ok && indexed == c.indexed
}
