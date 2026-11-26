package parser

import "strings"

func ResolveImportedName(name, namespace string, uses []UseNode, kind string) string {
	if name == "" {
		return ""
	}
	if fqn, ok := strings.CutPrefix(name, "\\"); ok {
		return fqn
	}
	if fqn, ok := namespaceRelative(name, namespace); ok {
		return fqn
	}
	first, rest, qualified := strings.Cut(name, "\\")
	for _, u := range uses {
		if u.Kind != kind || !strings.EqualFold(u.Alias, first) {
			continue
		}
		if qualified {
			return u.FullName + "\\" + rest
		}
		return u.FullName
	}
	if namespace != "" {
		return namespace + "\\" + name
	}
	return name
}

func (f *FileNode) ResolveClassName(name string) string {
	return ResolveImportedName(name, f.Namespace, f.Uses, "class")
}

func namespaceRelative(name, namespace string) (string, bool) {
	const keyword = "namespace"
	if len(name) <= len(keyword) || !strings.EqualFold(name[:len(keyword)], keyword) {
		return "", false
	}
	rest, ok := strings.CutPrefix(strings.TrimLeft(name[len(keyword):], " \t\r\n"), "\\")
	if !ok {
		return "", false
	}
	rest = strings.TrimLeft(rest, " \t\r\n")
	if namespace == "" {
		return rest, true
	}
	return namespace + "\\" + rest, true
}
