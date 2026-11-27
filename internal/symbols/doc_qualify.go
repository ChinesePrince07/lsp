package symbols

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

// qualifyDocTypes rewrites the class names a member's PHPDoc types take from
// the file's `use` imports to fully qualified names, in every type position of
// every tag the PHPDoc reader knows (parser.ForEachDocTagType), in their
// plain, @phpstan- and @psalm- forms.
//
// A PHPDoc type means what the imports of the file that declares it say, but
// it is read where the member is used, where another class may have the same
// short name. Qualifying it once, while the declaring file's imports are at
// hand, keeps `@return Product` pointing at the declaring file's Product.
//
// Only imported names are rewritten. Other unqualified names may be template
// parameters or type aliases declared elsewhere, so they stay as written. The
// doc comment is returned unchanged, without allocating, when nothing in it is
// imported.
func qualifyDocTypes(doc string, uses []parser.UseNode) string {
	if doc == "" || len(uses) == 0 {
		return doc
	}
	var b strings.Builder
	last := 0
	forEachDocClassName(doc, func(value string) bool { return namesImport(value, uses) }, func(start, end int, name string) {
		if name[0] == '\\' || start < last {
			return
		}
		fqn, ok := importedName(name, uses)
		if !ok {
			return
		}
		if b.Len() == 0 {
			b.Grow(len(doc) + 64)
		}
		b.WriteString(doc[last:start])
		b.WriteByte('\\')
		b.WriteString(fqn)
		last = end
	})
	if last == 0 {
		return doc
	}
	b.WriteString(doc[last:])
	return b.String()
}

// ForEachDocClassName calls fn with each class name the type tags of a PHPDoc
// comment use, as written (a fully qualified one with its leading backslash),
// and its byte offsets in doc. Variables, literals and shape keys are not
// names; template parameters and type keywords are, since only the file's
// imports can tell them apart.
func ForEachDocClassName(doc string, fn func(start, end int, name string)) {
	forEachDocClassName(doc, nil, fn)
}

// forEachDocClassName is ForEachDocClassName, skipping the tags whose value
// keep, when set, turns down.
func forEachDocClassName(doc string, keep func(value string) bool, fn func(start, end int, name string)) {
	for tag := range parser.DocTags(doc) {
		if keep != nil && !keep(tag.Value) {
			continue
		}
		parser.ForEachDocTagType(tag.Name, tag.Value, func(ts int, typ string) {
			forEachClassName(typ, func(start, end int) {
				at := tag.Offset(ts + start)
				fn(at, at+end-start, typ[start:end])
			})
		})
	}
}

// forEachImportedName calls fn for each class name in a PHPDoc type whose first
// segment is a `use` import, with its position and fully qualified name.
func forEachImportedName(t string, uses []parser.UseNode, fn func(start, end int, fqn string)) {
	forEachClassName(t, func(start, end int) {
		if t[start] == '\\' {
			return
		}
		if fqn, ok := importedName(t[start:end], uses); ok {
			fn(start, end, fqn)
		}
	})
}

// forEachClassName calls fn with the position of each class name in a PHPDoc
// type, fully qualified ones included. Variables, quoted literals, numbers and
// shape keys are skipped.
func forEachClassName(t string, fn func(start, end int)) {
	braces := 0
	for i := 0; i < len(t); {
		c := t[i]
		switch {
		case c == '\'' || c == '"':
			k := strings.IndexByte(t[i+1:], c)
			if k < 0 {
				return
			}
			i += k + 2
			continue
		case c == '{':
			braces++
		case c == '}':
			braces--
		case c == '$' || (c >= '0' && c <= '9'):
			i++
			for i < len(t) && (isDocNameByte(t[i]) || t[i] == '\\') {
				i++
			}
			continue
		case c == '\\' || isDocNameByte(c):
			start := i
			for i < len(t) && (isDocNameByte(t[i]) || t[i] == '\\') {
				i++
			}
			if braces > 0 {
				k := i
				if k < len(t) && t[k] == '?' {
					k++
				}
				if k < len(t) && t[k] == ':' && (k+1 >= len(t) || t[k+1] != ':') {
					continue
				}
			}
			fn(start, i)
			continue
		}
		i++
	}
}

func namesImport(t string, uses []parser.UseNode) bool {
	found := false
	forEachImportedName(t, uses, func(int, int, string) { found = true })
	return found
}

// importedName returns the fully qualified name of name when its first segment
// is a class import.
func importedName(name string, uses []parser.UseNode) (string, bool) {
	first, rest, nested := strings.Cut(name, "\\")
	for _, u := range uses {
		if u.Alias != first || (u.Kind != "" && u.Kind != "class") {
			continue
		}
		full := strings.TrimPrefix(u.FullName, "\\")
		if nested {
			return full + "\\" + rest, true
		}
		return full, true
	}
	return "", false
}

func isDocNameByte(c byte) bool {
	return c == '_' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') || c >= 0x80
}
