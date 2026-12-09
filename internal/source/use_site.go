package sourcectx

import (
	"slices"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

type UseSite struct {
	Line     int
	separate bool
}

// Imports answers, for positions in one file, the file as the namespace
// block there sees it and where a new import goes in that block.
type Imports struct {
	src   string
	lines ast.Lines
	views blockViews
	sites *useSites
}

func ImportsOf(src string, tree *ast.File, file *parser.FileNode) *Imports {
	lines := ast.NewLines(src)
	return &Imports{src: src, lines: lines, views: blockViews{file: file}, sites: useSitesOf(src, lines, tree)}
}

func (im *Imports) At(pos protocol.Position) (*parser.FileNode, UseSite) {
	view := im.views.at(im.views.file.NamespaceAt(pos.Line, pos.Character), pos)
	return view, im.sites.at(offsetOf(im.src, im.lines, pos))
}

// Blocks answers, for positions in one file, the file as the namespace block
// there sees it: that block's namespace and the imports above the position.
type Blocks struct {
	lines ast.Lines
	views blockViews
}

func BlocksOf(lines ast.Lines, file *parser.FileNode) *Blocks {
	return &Blocks{lines: lines, views: blockViews{file: file}}
}

// At is the file as the block around offset sees it.
func (b *Blocks) At(offset uint32) *parser.FileNode {
	line, col := b.lines.Position(offset)
	pos := protocol.Position{Line: line, Character: col}
	return b.views.at(b.views.file.NamespaceAt(line, col), pos)
}

type blockViews struct {
	file  *parser.FileNode
	views map[blockImports]*parser.FileNode
}

type blockImports struct {
	ns   *parser.NamespaceNode
	uses int
}

func (v *blockViews) at(ns *parser.NamespaceNode, pos protocol.Position) *parser.FileNode {
	if ns == nil {
		return v.file
	}
	uses := importsBefore(ns.Uses, pos.Line, pos.Character)
	key := blockImports{ns: ns, uses: len(uses)}
	if view, ok := v.views[key]; ok {
		return view
	}
	view := *v.file
	view.Namespace, view.Uses = ns.Name, uses
	if v.views == nil {
		v.views = make(map[blockImports]*parser.FileNode)
	}
	v.views[key] = &view
	return &view
}

type useSites struct {
	src     string
	lines   ast.Lines
	version token.Version
	blocks  []useBlock
}

type useBlock struct {
	start   uint32
	braced  *ast.Namespace
	header  uint32
	lastUse uint32
}

func useSitesOf(src string, lines ast.Lines, tree *ast.File) *useSites {
	sites := &useSites{src: src, lines: lines, version: tree.Version}
	cur := useBlock{header: openTagOf(tree)}
	leading := true
	for _, stmt := range tree.Stmts {
		switch s := stmt.(type) {
		case *ast.Namespace:
			sites.blocks = append(sites.blocks, cur)
			leading = false
			if !s.Braced {
				cur = useBlock{start: s.Start, header: s.End - 1}
				continue
			}
			block := useBlock{start: s.Start, braced: s}
			for _, inner := range s.Stmts {
				if use, ok := inner.(*ast.Use); ok {
					block.lastUse = use.End
				}
			}
			sites.blocks = append(sites.blocks, block)
			cur = useBlock{start: s.End + 1, header: s.End - 1}
		case *ast.Use:
			cur.lastUse = s.End
			leading = false
		case *ast.Declare:
			if leading && s.Body == nil {
				cur.header = s.End - 1
			}
		case *ast.InlineHTML:
		default:
			leading = false
		}
	}
	sites.blocks = append(sites.blocks, cur)
	return sites
}

func openTagOf(tree *ast.File) uint32 {
	if len(tree.Stmts) > 0 {
		if html, ok := tree.Stmts[0].(*ast.InlineHTML); ok {
			return html.End
		}
	}
	return tree.Shebang.End
}

func (s *useSites) at(offset uint32) UseSite {
	i := sort.Search(len(s.blocks), func(i int) bool { return s.blocks[i].start > offset })
	b := s.blocks[max(i-1, 0)]
	if b.lastUse > 0 {
		return UseSite{Line: s.line(b.lastUse-1) + 1}
	}
	anchor := b.header
	if b.braced != nil {
		anchor = s.openBrace(b.braced)
	}
	line := s.line(anchor) + 1
	return UseSite{Line: line, separate: line < len(s.lines) && !s.blank(line)}
}

func (s *useSites) openBrace(ns *ast.Namespace) uint32 {
	end := ns.End
	if len(ns.Stmts) > 0 {
		end = ns.Stmts[0].Bounds().Start
	}
	tokens := lexer.LexCode(s.src[ns.Start:end], s.version)
	brace := slices.IndexFunc(tokens, func(tok lexer.Token) bool { return tok.Kind == token.LeftBrace })
	return ns.Start + tokens[brace].Start
}

func (s *useSites) line(offset uint32) int {
	line, _ := s.lines.Position(offset)
	return line
}

func (s *useSites) blank(line int) bool {
	end := uint32(len(s.src))
	if line+1 < len(s.lines) {
		end = s.lines[line+1]
	}
	return strings.TrimSpace(s.src[s.lines[line]:end]) == ""
}

func (u UseSite) Insert(line string) protocol.TextEdit {
	text := line
	if u.separate {
		text += "\n"
	}
	at := protocol.Position{Line: u.Line}
	return protocol.TextEdit{Range: protocol.Range{Start: at, End: at}, NewText: text}
}
