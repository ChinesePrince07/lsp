package analyzer

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type referenceTarget struct {
	sym    *symbols.Symbol
	family []*symbols.Symbol
}

func (a *Analyzer) referenceTargetOf(sym *symbols.Symbol) referenceTarget {
	return referenceTarget{sym: sym, family: a.index.MemberFamily(sym)}
}

func (t referenceTarget) is(sym *symbols.Symbol) bool {
	return sym != nil && sym.Kind == t.sym.Kind && slices.ContainsFunc(t.family, func(member *symbols.Symbol) bool {
		return member.FQN == sym.FQN
	})
}

func (t referenceTarget) renamable() bool {
	return !slices.ContainsFunc(t.family, func(member *symbols.Symbol) bool {
		return symbols.IsBuiltin(member) || member.Source == symbols.SourceVendor || member.Source == symbols.SourceGenerated || member.AliasOf != nil
	})
}

func (t referenceTarget) declarationsIn(uri string) []protocol.Range {
	var decls []protocol.Range
	for _, member := range t.family {
		if member.URI == uri {
			decls = append(decls, member.Range)
		}
	}
	return decls
}

func (t referenceTarget) declarations() []protocol.Location {
	var locs []protocol.Location
	for _, member := range t.family {
		if member.URI != "" && !symbols.IsBuiltin(member) && member.AliasOf == nil {
			locs = append(locs, protocol.Location{URI: member.URI, Range: member.Range})
		}
	}
	return locs
}

func (a *Analyzer) occurrencesIn(r *resolve.Resolver, target referenceTarget, uri, source string) []protocol.Range {
	if !mentions(source, target.sym) {
		return nil
	}
	return a.occurrencesInDocument(r, target, sourcectx.NewDocument(uri, source, a.index.GrammarOf(uri)), source)
}

func mentions(source string, target *symbols.Symbol) bool {
	found := false
	parser.ScanTokens(source, func(tok parser.Token) bool {
		found = mentionedBy(tok, target)
		return !found
	})
	return found
}

func mentionedBy(tok parser.Token, target *symbols.Symbol) bool {
	switch {
	case spelledLike(tok, target):
		return true
	case tok.Kind == parser.TokenDocComment && target.Kind.IsClassLike():
		found := false
		docNamesSpelledLike(tok, target.Name, func(string, protocol.Range) { found = true })
		return found
	case tok.Kind == parser.TokenStringLiteral && mayMention(tok.Value, target):
		return slices.ContainsFunc(parser.InterpolatedTokens(tok), func(inner parser.Token) bool { return mentionedBy(inner, target) })
	}
	return false
}

func docNamesSpelledLike(tok parser.Token, name string, fn func(written string, last protocol.Range)) {
	symbols.ForEachDocClassName(tok.Value, func(start, end int, written string) {
		lastStart := start + strings.LastIndexByte(written, '\\') + 1
		if !symbols.EqualFold(tok.Value[lastStart:end], name) {
			return
		}
		fn(written, protocol.Range{Start: offsetIn(tok, lastStart), End: offsetIn(tok, end)})
	})
}

func offsetIn(tok parser.Token, offset int) protocol.Position {
	before := tok.Value[:offset]
	nl := strings.LastIndexByte(before, '\n')
	if nl < 0 {
		return protocol.Position{Line: tok.Line, Character: tok.Column + offset}
	}
	return protocol.Position{Line: tok.Line + strings.Count(before, "\n"), Character: offset - nl - 1}
}

func (a *Analyzer) occurrencesInDocument(r *resolve.Resolver, target referenceTarget, doc *sourcectx.Document, source string) []protocol.Range {
	decls := target.declarationsIn(doc.URI())
	var ranges []protocol.Range
	var bindings *scope.Document
	var scan func(tokens []parser.Token)
	scan = func(tokens []parser.Token) {
		for i, tok := range tokens {
			switch {
			case tok.Kind == parser.TokenDocComment && target.sym.Kind.IsClassLike():
				docNamesSpelledLike(tok, target.sym.Name, func(written string, last protocol.Range) {
					if symbols.EqualFold(r.ResolveClassName(written, doc.File()), target.sym.FQN) {
						ranges = append(ranges, last)
					}
				})
				continue
			case tok.Kind == parser.TokenStringLiteral:
				if spelledLike(tok, target.sym) {
					rng := protocol.Range{Start: protocol.Position{Line: tok.Line, Character: tok.Column + 1}, End: protocol.Position{Line: tok.Line, Character: tok.Column + len(tok.Value) - 1}}
					if ctx := doc.NameAt(rng.Start); ctx.Callback != nil && target.is(a.resolveSymbolAt(r, ctx, source)) {
						ranges = append(ranges, rng)
					}
				} else if mayMention(tok.Value, target.sym) {
					scan(parser.InterpolatedTokens(tok))
				}
				continue
			}
			if !mayName(tokens, i, target.sym) {
				continue
			}
			rng := tokenRange(tok)
			if tok.Kind == parser.TokenVariable && !follows(tokens, i, parser.TokenDoubleColon) {
				if !slices.Contains(decls, rng) {
					continue
				}
				if bindings == nil {
					bindings = scope.Collect(source)
				}
				if param := bindings.BindingAt(rng.Start); param != nil && param.Kind == scope.BindingParameter {
					for _, occurrence := range bindings.Occurrences(param) {
						ranges = append(ranges, occurrence.Range)
					}
					continue
				}
			} else if !target.is(a.resolveSymbolAt(r, doc.NameAt(rng.Start), source)) {
				continue
			}
			ranges = append(ranges, rng)
		}
	}
	scan(doc.Tokens())
	return ranges
}
