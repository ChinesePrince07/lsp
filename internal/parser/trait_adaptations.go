package parser

type TraitAdaptations struct {
	Precedences []TraitPrecedence
	Aliases     []TraitAlias
}

type TraitPrecedence struct {
	Trait      string
	Method     string
	InsteadOf  []string
	MethodLine int
	MethodCol  int
}

type TraitAlias struct {
	Trait      string
	Method     string
	Alias      string
	Visibility string
	Final      bool
	MethodLine int
	MethodCol  int
}

// MethodAt returns the trait and method named by the rule whose method name
// covers line and col. The trait is empty when the rule names none.
func (t TraitAdaptations) MethodAt(line, col int) (trait, method string, ok bool) {
	covers := func(methodLine, methodCol int, method string) bool {
		return methodLine == line && methodCol <= col && col <= methodCol+len(method)
	}
	for _, p := range t.Precedences {
		if covers(p.MethodLine, p.MethodCol, p.Method) {
			return p.Trait, p.Method, true
		}
	}
	for _, a := range t.Aliases {
		if covers(a.MethodLine, a.MethodCol, a.Method) {
			return a.Trait, a.Method, true
		}
	}
	return "", "", false
}

// TraitRuleMethodAt returns the class-like whose trait rule has its method
// name at line and col, with the trait and method that rule names.
func (f *FileNode) TraitRuleMethodAt(line, col int) (owner, trait, method string, ok bool) {
	at := func(name string, rules TraitAdaptations) bool {
		trait, method, ok = rules.MethodAt(line, col)
		owner = name
		return ok
	}
	for _, c := range f.AnonymousClasses {
		if at(c.FullName, c.TraitRules) {
			return
		}
	}
	for _, c := range f.Classes {
		if at(c.FullName, c.TraitRules) {
			return
		}
	}
	for _, t := range f.Traits {
		if at(t.FullName, t.TraitRules) {
			return
		}
	}
	for _, e := range f.Enums {
		if at(e.FullName, e.TraitRules) {
			return
		}
	}
	return "", "", "", false
}
