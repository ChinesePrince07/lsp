package checks

import (
	"os"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// tokenRulesBenchSource is the file the rules below run over: a long class
// with closures, try/finally, calls and variables, or the file named by
// TUSK_BENCH_FILE.
func tokenRulesBenchSource(b *testing.B) string {
	path := os.Getenv("TUSK_BENCH_FILE")
	if path == "" {
		return deprecatedSyntaxBenchSource()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	return string(data)
}

// BenchmarkTokenRules runs, each on a fresh Shared as the diagnostics
// provider does per file, the edit rules that read the file's tokens or
// structure beyond the declarations, after the provider's own parse. The
// ParseFile row is that parse alone, which every other row includes.
func BenchmarkTokenRules(b *testing.B) {
	source := tokenRulesBenchSource(b)
	grammars := parser.OnlyGrammar(token.Latest)
	rules := map[string]func(*Shared) Rule{
		"UndefinedVariable": func(s *Shared) Rule { return &UndefinedVariableRule{Shared: s} },
		"UnusedVariable":    func(s *Shared) Rule { return &UnusedVariableRule{Shared: s} },
		"Unreachable":       func(s *Shared) Rule { return &UnreachableCodeRule{Shared: s} },
		"DeprecatedSyntax":  func(s *Shared) Rule { return &DeprecatedSyntaxRule{PHPVersion: "8.6", Shared: s} },
	}
	b.Run("ParseFile", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			(&Shared{}).ParseFile(source, grammars)
		}
	})
	for _, name := range []string{"UndefinedVariable", "UnusedVariable", "Unreachable", "DeprecatedSyntax"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				shared := &Shared{}
				rules[name](shared).Check(shared.ParseFile(source, grammars), source, nil)
			}
		})
	}
	b.Run("All", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			shared := &Shared{}
			file := shared.ParseFile(source, grammars)
			for _, name := range []string{"UndefinedVariable", "UnusedVariable", "Unreachable", "DeprecatedSyntax"} {
				rules[name](shared).Check(file, source, nil)
			}
		}
	})
}

// BenchmarkInvalidBuilderArgsOnJoinedChains reaches the join check: every
// call names a column the model doesn't have, on a chain that joins.
func BenchmarkInvalidBuilderArgsOnJoinedChains(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nuse App\\Models\\Category;\nfunction f() {\n")
	for range 100 {
		src.WriteString("    Category::query()->join('users', 'a', '=', 'b')->where('email', 1)->get();\n")
		src.WriteString("    $q = Category::query();\n    $q->leftJoin('users', 'a', '=', 'b');\n    $q->where('email', 1);\n")
	}
	src.WriteString("}\n")
	source := src.String()
	grammars := parser.OnlyGrammar(token.Latest)
	rule := setupBuilderArgRule()
	b.ReportAllocs()
	for b.Loop() {
		rule.Shared = &Shared{}
		if findings := rule.Check(rule.Shared.ParseFile(source, grammars), source, nil); len(findings) != 0 {
			b.Fatalf("unexpected findings %v", findings)
		}
	}
}
