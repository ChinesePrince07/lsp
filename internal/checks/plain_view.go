package checks

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// isPlainView reports whether a .php file is a view: it writes HTML or other
// text outside <?php … ?> and declares no class, interface, trait or enum.
// Such a file is rendered by other code (Laravel's console components,
// Symfony's .html.php templates, WordPress themes) through include, often
// after extract(), so the variables its top level reads come from there.
//
// It reads the file's tokens: the text outside PHP is inline HTML. A source
// with no open tag is a snippet, PHP throughout, and the data after
// __halt_compiler() is never written.
func isPlainView(file *parser.FileNode, source string, tokens []lexer.Token) bool {
	if !declaresNoTypes(file) {
		return false
	}
	opened, html := false, false
	for _, tok := range tokens {
		switch tok.Kind {
		case token.OpenTag, token.OpenTagWithEcho:
			opened = true
		case token.InlineHTML:
			html = html || hasText(tok.Text(source))
		case token.HaltCompiler:
			return opened && html
		}
		if opened && html {
			return true
		}
	}
	return false
}

// hasText reports whether s has anything but whitespace. PHP drops a single
// newline right after `?>`, and whitespace alone is usually a file's
// trailing newline, so neither makes a file a view.
func hasText(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
		default:
			return true
		}
	}
	return false
}

// declaresNoTypes reports whether a file declares no class, interface, trait
// or enum, as a template, a view or a script does.
func declaresNoTypes(file *parser.FileNode) bool {
	return file == nil || len(file.Classes)+len(file.Interfaces)+len(file.Traits)+len(file.Enums) == 0
}
