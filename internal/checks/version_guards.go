package checks

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
)

// Code behind a version check is written for several versions of PHP or of a
// library, and only one of them is installed. Laravel, for example, calls
// PHPUnit's ErrorHandler::enable() with an argument on PHPUnit 12.3.4 and
// later and without one before. Rules that compare code against the installed
// signatures can't tell which branch runs, so they stay quiet in all of them.

// versionGatedSpans returns the if/elseif/else chains in which any condition
// checks a version: version_compare(), the PHP_VERSION constants, a class's
// VERSION or *_VERSION constant (Symfony's Kernel::VERSION_ID), or Composer's
// InstalledVersions. Each span covers the whole chain, every branch of it.
func versionGatedSpans(f *fileSyntax) []ast.Span {
	var spans []ast.Span
	ast.Walk(f.tree, func(n ast.Node) bool {
		s, ok := n.(*ast.If)
		if !ok || !f.chainChecksVersion(s) {
			return true
		}
		spans = append(spans, s.Bounds())
		return false
	})
	return spans
}

func inSpans(spans []ast.Span, offset uint32) bool {
	for _, s := range spans {
		if s.Start <= offset && offset < s.End {
			return true
		}
	}
	return false
}

// chainChecksVersion reports whether a condition of the chain the `if` s
// starts checks a version: its own, an `elseif`'s or an `else if`'s.
func (f *fileSyntax) chainChecksVersion(s *ast.If) bool {
	for s != nil {
		if f.checksVersion(s.Cond) {
			return true
		}
		for _, elseIf := range s.ElseIfs {
			if f.checksVersion(elseIf.Cond) {
				return true
			}
		}
		s, _ = s.Else.(*ast.If)
	}
	return false
}

// phpVersionConstants are the predefined constants that hold PHP's version.
var phpVersionConstants = map[string]bool{
	"PHP_VERSION": true, "PHP_VERSION_ID": true, "PHP_MAJOR_VERSION": true,
	"PHP_MINOR_VERSION": true, "PHP_RELEASE_VERSION": true,
}

// checksVersion reports whether a name in cond checks a version.
func (f *fileSyntax) checksVersion(cond ast.Expr) bool {
	if cond == nil {
		return false
	}
	found := false
	ast.Walk(cond, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ClassConstFetch:
			// A class constant such as Kernel::VERSION_ID or Foo::MAJOR_VERSION.
			if n.Name != nil {
				name := f.text(n.Name)
				found = found || name == "VERSION" || name == "VERSION_ID" || strings.HasSuffix(name, "_VERSION") || strings.HasSuffix(name, "_VERSION_ID")
			}
		case *ast.Name, *ast.Identifier, *ast.IdentifierExpr:
			name := f.text(n)
			if i := strings.LastIndexByte(name, '\\'); i >= 0 {
				name = name[i+1:]
			}
			found = found || strings.EqualFold(name, "version_compare") || name == "InstalledVersions" || phpVersionConstants[name]
		}
		return !found
	})
	return found
}
