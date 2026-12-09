package parser

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// ImportReferencesOf finds which of uses, the imports of src, src refers to:
// by the names in its syntax tree, each read in its role (a class, a called
// function, a constant), and by the types and code in its doc comments and
// in `/* @var … */` comments. lexed returns src's tokens from php/lexer. It is
// called only when the tree can't answer alone: for those comments, which
// the tree doesn't keep, or for every name when the tree may have left out
// code that names an import. A broken file's tree may, and so does one read
// with PHP 7.4's grammar, where an attribute (`#[Route('/')]`, which PHP 8
// reads) is a comment.
func ImportReferencesOf(src string, tree *ast.File, uses []UseNode, lexed func() []lexer.Token) ImportReferences {
	c := newImportCollector(uses)
	c.phpLexer = true
	if c.pending == 0 || tree == nil {
		return ImportReferences{used: c.used}
	}
	if len(tree.Errors) > 0 || tree.Version < token.PHP80 && strings.Contains(src, "#[") {
		c.collectLexed(src, lexed(), useStatementSpans(tree.Stmts, nil))
		return ImportReferences{used: c.used}
	}
	w := importWalker{c: c, src: src}
	for _, stmt := range tree.Stmts {
		w.node(stmt)
	}
	for _, doc := range tree.Docs {
		if c.pending == 0 {
			break
		}
		c.markDocComment(doc.Doc.Text(src))
	}
	if c.pending > 0 && hasAnnotationBlockComment(src) {
		for _, tok := range lexed() {
			if c.pending == 0 {
				break
			}
			if tok.Kind == token.Comment {
				if text := tok.Text(src); isAnnotationComment(text) {
					c.markDocComment(text)
				}
			}
		}
	}
	return ImportReferences{used: c.used}
}

func newImportCollector(uses []UseNode) *importCollector {
	c := &importCollector{
		imported: make(map[string]importKinds, len(uses)),
		used:     make(map[string]importKinds, len(uses)),
	}
	var buf [64]byte
	for _, u := range uses {
		kind := importKindOf(u.Kind)
		key := appendImportKey(buf[:0], u.Alias, kind)
		if c.imported[string(key)]&kind == 0 {
			c.imported[string(key)] |= kind
			c.pending++
		}
	}
	return c
}

// importWalker marks the imports the names of a syntax tree use. A name is a
// class where PHP reads one (types, `new`, `::`, `instanceof`, `catch`,
// `extends`, `implements`, trait `use`, attributes), a function where it is
// called and a constant elsewhere; a qualified name uses the class import of
// its first segment.
type importWalker struct {
	c   *importCollector
	src string
}

func (w *importWalker) node(n ast.Node) {
	if w.c.pending == 0 {
		return
	}
	switch n := n.(type) {
	case *ast.Use:
		return
	case *ast.ConstFetch:
		w.name(n.Name, constImport)
		return
	case *ast.Call:
		if callee, ok := n.Callee.(*ast.ConstFetch); ok {
			w.name(callee.Name, functionImport)
		} else {
			w.expr(n.Callee)
		}
		w.args(n.Args)
		return
	case *ast.New:
		w.class(n.Class)
		if n.Anonymous != nil {
			w.node(n.Anonymous)
		}
		w.args(n.Args)
		return
	case *ast.StaticCall:
		w.class(n.Class)
		w.expr(n.Name)
		w.args(n.Args)
		return
	case *ast.ClassConstFetch:
		w.class(n.Class)
		w.expr(n.Name)
		return
	case *ast.StaticPropertyFetch:
		w.class(n.Class)
		w.expr(n.Name)
		return
	case *ast.InstanceOf:
		w.expr(n.Operand)
		w.class(n.Class)
		return
	case *ast.NamedType:
		w.name(n.Name, classImport)
		return
	case *ast.Attribute:
		w.name(n.Name, classImport)
	case *ast.Catch:
		w.names(n.Types)
	case *ast.ClassDecl:
		w.name(n.Extends, classImport)
		w.names(n.Implements)
	case *ast.InterfaceDecl:
		w.names(n.Extends)
	case *ast.EnumDecl:
		w.names(n.Implements)
	case *ast.TraitUse:
		w.names(n.Traits)
	case *ast.TraitAdaptation:
		w.name(n.Trait, classImport)
		w.names(n.InsteadOf)
	}
	ast.Children(n, w.node)
}

func (w *importWalker) expr(e ast.Expr) {
	if e != nil {
		w.node(e)
	}
}

func (w *importWalker) args(args *ast.ArgList) {
	if args != nil {
		w.node(args)
	}
}

// class reads e where PHP expects a class: a bare name there is a class
// name, and anything else (`$class::X`, `new ($factory())`) is an
// expression of its own.
func (w *importWalker) class(e ast.Expr) {
	if name, ok := e.(*ast.ConstFetch); ok {
		w.name(name.Name, classImport)
		return
	}
	w.expr(e)
}

func (w *importWalker) names(names []*ast.Name) {
	for _, n := range names {
		w.name(n, classImport)
	}
}

func (w *importWalker) name(n *ast.Name, kinds importKinds) {
	if n == nil {
		return
	}
	head, qualified, ok := nameHead(n.Text(w.src))
	if !ok {
		return
	}
	if qualified {
		kinds = classImport
	}
	w.c.mark(head, kinds)
}

// nameHead is the first segment of a name as written, and whether more
// segments follow it. A fully qualified or namespace-relative name uses no
// import, so it has none. Older grammars allow spaces around a backslash.
func nameHead(name string) (head string, qualified, ok bool) {
	end := 0
	for end < len(name) && IsIdentByte(name[end]) {
		end++
	}
	if end == 0 {
		return "", false, false
	}
	head = name[:end]
	rest := strings.TrimLeft(name[end:], " \t\r\n")
	if rest == "" || rest[0] != '\\' {
		return head, false, true
	}
	if strings.EqualFold(head, "namespace") {
		return "", false, false
	}
	return head, true, true
}

// useStatementSpans are the import statements among stmts, in order: the
// names written in them are what the file imports, not uses of it.
func useStatementSpans(stmts []ast.Stmt, spans []ast.Span) []ast.Span {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Use:
			spans = append(spans, stmt.Span)
		case *ast.Namespace:
			spans = useStatementSpans(stmt.Stmts, spans)
		}
	}
	return spans
}

// collectLexed marks the imports toks, the tokens of src, use, reading each
// name from the tokens around it, as doc comments need and as a broken file
// does when its tree can't be trusted. It skips the tokens inside skip.
func (c *importCollector) collectLexed(src string, toks []lexer.Token, skip []ast.Span) {
	for i := 0; i < len(toks) && c.pending > 0; i++ {
		tok := toks[i]
		for len(skip) > 0 && skip[0].End <= tok.Start {
			skip = skip[1:]
		}
		if len(skip) > 0 && skip[0].Start <= tok.Start {
			continue
		}
		switch tok.Kind {
		case token.Identifier:
			c.mark(tok.Text(src), lexedNameImportKinds(toks, i))
		case token.NameQualified:
			if head, qualified, ok := nameHead(tok.Text(src)); ok && qualified {
				c.mark(head, classImport)
			}
		case token.DocComment:
			c.markDocComment(tok.Text(src))
		case token.Comment:
			switch text := tok.Text(src); {
			case isAnnotationComment(text):
				c.markDocComment(text)
			case strings.HasPrefix(text, "#["):
				// An attribute, as PHP 7.4's lexer reads it.
				c.markDocCode(text[1:])
			}
		}
	}
}

// lexedNameImportKinds is what the name toks[i] may use, judged from the
// tokens next to it: nothing after `->`, `::` or a declaring keyword, a class
// after `new` or before `::` or `\`, a class or function before `(`, and a
// class or constant otherwise.
func lexedNameImportKinds(toks []lexer.Token, i int) importKinds {
	switch lexedSignificantKind(toks, i, -1) {
	case token.NamespaceSeparator, token.ObjectOperator, token.NullsafeObjectOperator, token.DoubleColon,
		token.Namespace, token.Function, token.Class, token.Interface, token.Trait, token.Enum:
		return 0
	case token.New:
		return classImport
	}
	switch lexedSignificantKind(toks, i, 1) {
	case token.NamespaceSeparator, token.DoubleColon:
		return classImport
	case token.LeftParen:
		return classImport | functionImport
	}
	return classImport | constImport
}

func lexedSignificantKind(toks []lexer.Token, i, step int) token.Kind {
	for i += step; i >= 0 && i < len(toks); i += step {
		if !toks[i].Kind.IsTrivia() {
			return toks[i].Kind
		}
	}
	return token.Invalid
}

// hasAnnotationBlockComment reports whether src may hold a block comment that
// isn't a doc comment and starts with a tag, such as `/* @var Post $p */`.
// Doc comments are in the tree; only these need src's tokens.
func hasAnnotationBlockComment(src string) bool {
	for rest := src; ; {
		i := strings.Index(rest, "/*")
		if i < 0 {
			return false
		}
		rest = rest[i:]
		if !isDocCommentOpening(rest) && isAnnotationComment(rest) {
			return true
		}
		rest = rest[2:]
	}
}

// isDocCommentOpening reports whether s starts with what PHP lexes as a doc
// comment: `/**` and then whitespace.
func isDocCommentOpening(s string) bool {
	return len(s) > 3 && s[2] == '*' && (s[3] == ' ' || s[3] == '\t' || s[3] == '\n' || s[3] == '\r')
}
