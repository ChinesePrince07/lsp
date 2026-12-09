package analyzer

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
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

// mentions reports whether a token of source may name target: a name,
// variable or method-name string spelled like it, in code or in the code an
// interpolated string holds, or for a class-like a type in a doc comment.
func mentions(source string, target *symbols.Symbol) bool {
	return mentionedIn(source, lexer.LexSource(source, token.Latest), target)
}

// mentionedIn is mentions of source lexed as tokens.
func mentionedIn(source string, tokens []lexer.Token, target *symbols.Symbol) bool {
	found := false
	eachCodeToken(tokens, func(i int) bool {
		tok := tokens[i]
		switch {
		case spelledLike(source, tok, target):
			found = true
		case tok.Kind == token.DocComment && target.Kind.IsClassLike():
			symbols.ForEachDocClassName(tok.Text(source), func(start, end int, written string) {
				found = found || docNameSpelledLike(tok.Text(source), start, end, written, target.Name)
			})
		}
		return !found
	})
	return found
}

// eachCodeToken calls visit with the index of each token of tokens that is
// code or a doc comment, until visit returns false. Of an interpolated
// string it visits the code inside `{$…}` and `${…}`, and of a variable
// written in the string itself only the variable and a property after `->`
// (`"$a->b"`), not the key of an offset (`"$a[b]"`) or the text.
func eachCodeToken(tokens []lexer.Token, visit func(i int) bool) {
	// literals holds, innermost last, whether each string or `{$` the
	// tokens are in is a string's text (true) or code inside it (false).
	var literals []bool
	inText := func() bool { return len(literals) > 0 && literals[len(literals)-1] }
	for i, tok := range tokens {
		switch kind := tok.Kind; {
		case inText():
			switch kind {
			case token.DoubleQuote, token.Backtick, token.EndHeredoc:
				literals = literals[:len(literals)-1]
				continue
			case token.CurlyOpen, token.DollarOpenCurlyBraces:
				literals = append(literals, false)
				continue
			case token.Identifier:
				if prev := i - 1; prev < 0 || tokens[prev].Kind != token.ObjectOperator && tokens[prev].Kind != token.NullsafeObjectOperator {
					continue
				}
			case token.Variable:
			default:
				continue
			}
		case kind == token.DoubleQuote, kind == token.Backtick, kind == token.StartHeredoc:
			literals = append(literals, true)
			continue
		case len(literals) > 0 && kind == token.LeftBrace:
			literals = append(literals, false)
		case len(literals) > 0 && kind == token.RightBrace:
			literals = literals[:len(literals)-1]
			continue
		case kind == token.Whitespace, kind == token.Comment:
			continue
		}
		if !visit(i) {
			return
		}
	}
}

// docNameSpelledLike reports whether the class name written from start to
// end of a doc comment's text ends in a segment spelled like name.
func docNameSpelledLike(doc string, start, end int, written, name string) bool {
	return symbols.EqualFold(doc[docNameStart(start, written):end], name)
}

func docNameStart(start int, written string) int {
	return start + strings.LastIndexByte(written, '\\') + 1
}

func (a *Analyzer) occurrencesInDocument(r *resolve.Resolver, target referenceTarget, doc *sourcectx.Document, source string) []protocol.Range {
	decls := target.declarationsIn(doc.URI())
	var ranges []protocol.Range
	var bindings *scope.Document
	tokens := doc.Tokens()
	rangeOf := func(start, end uint32) protocol.Range {
		return protocol.Range{Start: doc.Position(start), End: doc.Position(end)}
	}
	eachCodeToken(tokens, func(i int) bool {
		tok := tokens[i]
		switch {
		case tok.Kind == token.DocComment:
			if target.sym.Kind.IsClassLike() {
				text := tok.Text(source)
				symbols.ForEachDocClassName(text, func(start, end int, written string) {
					if docNameSpelledLike(text, start, end, written, target.sym.Name) && symbols.EqualFold(r.ResolveClassName(written, doc.File()), target.sym.FQN) {
						ranges = append(ranges, rangeOf(tok.Start+uint32(docNameStart(start, written)), tok.Start+uint32(end)))
					}
				})
			}
			return true
		case tok.Kind == token.ConstantString:
			if spelledLike(source, tok, target.sym) {
				rng := rangeOf(tok.Start+1, tok.End-1)
				if ctx := doc.NameAt(rng.Start); ctx.Callback != nil && target.is(a.resolveSymbolAt(r, ctx, source)) {
					ranges = append(ranges, rng)
				}
			}
			return true
		}
		if !mayName(source, tokens, i, target.sym) {
			return true
		}
		start := tok.Start
		if tok.Kind != token.Variable {
			start = nameStart(source, tok)
		}
		rng := rangeOf(start, tok.End)
		if tok.Kind == token.Variable && !follows(tokens, i, token.DoubleColon) {
			if !slices.Contains(decls, rng) {
				return true
			}
			if bindings == nil {
				bindings = scope.Collect(source)
			}
			if param := bindings.BindingAt(rng.Start); param != nil && param.Kind == scope.BindingParameter {
				for _, occurrence := range bindings.Occurrences(param) {
					ranges = append(ranges, occurrence.Range)
				}
				return true
			}
		} else if !target.is(a.resolveSymbolAt(r, doc.NameAt(rng.Start), source)) {
			return true
		}
		ranges = append(ranges, rng)
		return true
	})
	return ranges
}
