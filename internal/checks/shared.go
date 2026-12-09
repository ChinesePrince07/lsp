package checks

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Shared holds what several rules run over the same file would each work
// out again: the file's tokens and structure. Make one per run over one
// version of a file and give it to each rule; a rule without one parses the
// file itself.
type Shared struct {
	source      string
	result      *parser.ParseResult
	parsed      bool
	significant []parser.Token
	syntax      *fileSyntax
	file        *parser.FileNode

	lexedSource string
	lexed       []lexer.Token
	code        *fileCodeTokens
}

// parse returns the parse of source, done once per Shared and source. The
// result is shared between rules: read it, don't change it.
func (s *Shared) parse(source string) *parser.ParseResult {
	if s == nil {
		return parser.New().Parse(source)
	}
	if !s.parsed || s.source != source {
		s.source, s.result, s.parsed = source, parser.New().Parse(source), true
		s.significant = nil
	}
	return s.result
}

func (s *Shared) lex(source string) []lexer.Token {
	if s == nil {
		return lexer.Lex(source, token.Latest)
	}
	if s.lexed == nil || s.lexedSource != source {
		s.lexedSource, s.lexed = source, lexer.Lex(source, token.Latest)
	}
	return s.lexed
}

// fileCodeTokens are a file's tokens as the variable rules read them, with
// the positions they are reported at.
type fileCodeTokens struct {
	codeTokens
	lines ast.Lines
}

func (c *fileCodeTokens) position(i int) textpos.Position {
	line, col := c.lines.Position(c.at(i).Start)
	return textpos.Position{Line: line, Character: col}
}

// codeTokens returns the code tokens of source, worked out once per Shared
// and source: no comments or whitespace, a string or heredoc as one token,
// and a source without an open tag read as PHP throughout, as the scope
// collector reads it. Read them, don't change them.
func (s *Shared) codeTokens(source string) *fileCodeTokens {
	if s != nil && s.code != nil && s.code.src == source {
		return s.code
	}
	all := s.lex(source)
	if len(all) == 1 && all[0].Kind == token.InlineHTML {
		all = lexer.LexCode(source, token.Latest)
	}
	code := &fileCodeTokens{codeTokens: codeTokens{source, lexer.WholeLiterals(lexer.Significant(all))}}
	if s == nil {
		code.lines = ast.NewLines(source)
		return code
	}
	if s.syntax != nil && s.syntax.src == source {
		code.lines = s.syntax.lines
	} else {
		code.lines = ast.NewLines(source)
	}
	s.code = code
	return code
}

// significantTokens returns the tokens of source without comments, worked out
// once per Shared and source. Read them, don't change them.
func (s *Shared) significantTokens(source string) []parser.Token {
	if s == nil {
		return parser.SignificantTokens(s.parse(source).Tokens)
	}
	result := s.parse(source)
	if s.significant == nil {
		s.significant = parser.SignificantTokens(result.Tokens)
	}
	return s.significant
}

// ParseFile parses source within grammars into the declarations the rules
// take, and keeps the syntax tree they came from for the rules that read it,
// so the file is parsed once. Asked again for the same source, it returns
// the declarations it built.
func (s *Shared) ParseFile(source string, grammars phpparser.GrammarRange) *parser.FileNode {
	if s == nil {
		return parser.ParseFileIn(source, grammars)
	}
	if s.file != nil && s.syntax != nil && s.syntax.src == source {
		return s.file
	}
	tree := parser.ParseTreeIn(source, grammars)
	s.syntax = &fileSyntax{src: source, tree: tree, lines: ast.NewLines(source)}
	s.file = parser.FileNodeOf(source, tree)
	return s.file
}

func (s *Shared) tree(source string, grammar token.Version) *fileSyntax {
	if s == nil {
		return newFileSyntax(source, grammar)
	}
	if s.syntax == nil || s.syntax.src != source || s.syntax.tree.Version != grammar {
		s.syntax = newFileSyntax(source, grammar)
	}
	return s.syntax
}

type fileSyntax struct {
	src    string
	tree   *ast.File
	lines  ast.Lines
	refs   *references
	guards *extensionGuards
}

func (f *fileSyntax) references() *references {
	if f.refs == nil {
		f.refs = collectReferences(f.tree)
	}
	return f.refs
}

func (f *fileSyntax) position(n ast.Node) (line, col int) {
	return f.lines.Position(n.Bounds().Start)
}

func (f *fileSyntax) line(n ast.Node) int {
	line, _ := f.position(n)
	return line
}

func newFileSyntax(source string, grammar token.Version) *fileSyntax {
	return &fileSyntax{src: source, tree: parser.ParseTree(source, grammar), lines: ast.NewLines(source)}
}

func (f *fileSyntax) text(n ast.Node) string {
	return n.Bounds().Text(f.src)
}

func (f *fileSyntax) at(n ast.Node, finding Finding) Finding {
	span := n.Bounds()
	finding.StartLine, finding.StartCol = f.lines.Position(span.Start)
	finding.EndLine, finding.EndCol = f.lines.Position(span.End)
	return finding
}

func (f *fileSyntax) stringLiteral(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.Literal)
	if !ok || lit.Kind != token.ConstantString {
		return "", false
	}
	text := f.text(lit)
	return text[1 : len(text)-1], true
}

func (f *fileSyntax) stringContent(e ast.Expr) (startCol, endCol int) {
	span := e.Bounds()
	_, startCol = f.lines.Position(span.Start + 1)
	_, endCol = f.lines.Position(span.End - 1)
	return startCol, endCol
}

func (f *fileSyntax) memberOperator(owner, name ast.Node) uint32 {
	i, end := owner.Bounds().End, name.Bounds().Start
	for i < end {
		rest := f.src[i:end]
		switch {
		case strings.IndexByte(" \t\r\n", rest[0]) >= 0:
			i++
		case strings.HasPrefix(rest, "/*"):
			_, after, _ := strings.Cut(rest[2:], "*/")
			i = end - uint32(len(after))
		case strings.HasPrefix(rest, "//") || rest[0] == '#':
			_, after, _ := strings.Cut(rest, "\n")
			i = end - uint32(len(after))
		case rest[0] == ')':
			i++
		case rest[0] == '?':
			return i + 1
		default:
			return i
		}
	}
	return i
}

func (f *fileSyntax) argument(args []*ast.Arg, position int, parameter string) ast.Expr {
	for i, arg := range args {
		switch {
		case arg.Unpack || arg.Placeholder:
			return nil
		case arg.Name == nil:
			if i == position {
				return arg.Value
			}
		case f.text(arg.Name) == parameter:
			return arg.Value
		}
	}
	return nil
}
