package parser

import "strings"

// AnonymousClassName is the name PHP gives every anonymous class, and the Name
// of each one the parser reads.
const AnonymousClassName = "class@anonymous"

// IsAnonymousClass reports whether fqn names an anonymous class read by the
// parser.
func IsAnonymousClass(fqn string) bool {
	return strings.Contains(fqn, AnonymousClassName+"@")
}

// AnonymousClassAt returns the innermost anonymous class (`new class { ... }`)
// whose body holds the position, or nil. Inside it, `$this`, `self` and
// `static` mean it, not the class around it.
//
// The body runs from just after its `{` to the line before its `}`, so code on
// the closing line, as in `}, $this->x);`, and before the `{` on the opening
// line, as in `$this->bind(new class {`, stays with the class around it. A
// body written on one line is never matched.
func (f *FileNode) AnonymousClassAt(line, character int) *ClassNode {
	if f == nil {
		return nil
	}
	var best *ClassNode
	for i := range f.AnonymousClasses {
		c := &f.AnonymousClasses[i]
		afterOpen := line > c.BodyLine || (line == c.BodyLine && character > c.BodyCol)
		if afterOpen && line < c.EndLine && (best == nil || c.BodyLine > best.BodyLine || (c.BodyLine == best.BodyLine && c.BodyCol > best.BodyCol)) {
			best = c
		}
	}
	return best
}

// AnonymousClassNameAt returns the full name of the anonymous class whose
// `class` keyword is at the position, or "" when none is.
func (f *FileNode) AnonymousClassNameAt(line, character int) string {
	if f == nil {
		return ""
	}
	for _, c := range f.AnonymousClasses {
		if c.StartLine == line && c.StartCol == character {
			return c.FullName
		}
	}
	return ""
}
