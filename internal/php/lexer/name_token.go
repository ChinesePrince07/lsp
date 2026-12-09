package lexer

import "github.com/Tusk-PHP/lsp/internal/php/token"

// IsName reports whether a token of kind, written after a token of kind
// prev (the code token before it, trivia skipped), is a name: an identifier,
// a qualified name, or a keyword PHP reads as a name there. Most keywords
// can name a function, method or constant (`isset`, `list`, `print`), so
// they count; one that opens a declaration or an expression (`function`,
// `class`, `new`, `static`, a modifier…) counts only as a method's name,
// after `::` or `function`. After `->` the lexer already makes any keyword
// an identifier.
func IsName(kind, prev token.Kind) bool {
	switch {
	case kind == token.Identifier, IsQualifiedName(kind):
		return true
	case kind.IsSemiReserved():
		return prev == token.DoubleColon || prev == token.Function || !opensDeclaration(kind)
	}
	return false
}

// IsQualifiedName reports whether kind is a name with a namespace:
// `A\b`, `\A\b` or `namespace\b`.
func IsQualifiedName(kind token.Kind) bool {
	return kind == token.NameQualified || kind == token.NameFullyQualified || kind == token.NameRelative
}

// IsAmpersand reports whether kind is an `&`, which PHP 8.1 and later lex
// by what follows it.
func IsAmpersand(kind token.Kind) bool {
	return kind == token.Ampersand || kind == token.AmpersandFollowedByVarOrVararg || kind == token.AmpersandNotFollowedByVarOrVararg
}

func opensDeclaration(kind token.Kind) bool {
	switch kind {
	case token.Namespace, token.Use, token.Class, token.Interface, token.Trait, token.Enum, token.Function, token.Fn, token.Const, token.Var,
		token.Public, token.Protected, token.Private, token.Static, token.Abstract, token.Final, token.Readonly,
		token.Extends, token.Implements, token.Return, token.New:
		return true
	}
	return false
}
