package diagnostics

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/checks"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
)

func TestEveryRuleCodeIsEmittedByARule(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{
		TypeResolver:           func(expr, source string, line, col int, file *parser.FileNode) string { return "" },
		BuiltinUnavailableRule: &checks.BuiltinUnavailableRule{},
		BuilderModelResolver: func(prefix, method, source string, line int, file *parser.FileNode) frameworklaravel.QueriedModel {
			return frameworklaravel.QueriedModel{}
		},
		BuilderMemberChecker: &stubMemberChecker{},
	}, &checks.Shared{})
	emitted := map[rule.Code]bool{}
	for _, r := range rules {
		for _, code := range r.Codes() {
			emitted[code] = true
		}
	}
	for _, code := range blade.Codes {
		emitted[code] = true
	}
	for _, code := range rule.All {
		if !emitted[code] {
			t.Errorf("%q is declared in rule.All but no rule emits it", code)
		}
	}
	if len(emitted) != len(rule.All) {
		t.Errorf("rules emit %d codes, rule.All declares %d", len(emitted), len(rule.All))
	}
}

func TestEveryRuleAcceptsAFileThatDidNotParse(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{
		TypeResolver:           func(expr, source string, line, col int, file *parser.FileNode) string { return "" },
		BuiltinUnavailableRule: &checks.BuiltinUnavailableRule{PHPVersion: "8.4"},
		BuilderModelResolver: func(prefix, method, source string, line int, file *parser.FileNode) frameworklaravel.QueriedModel {
			return frameworklaravel.QueriedModel{}
		},
		BuilderMemberChecker: &stubMemberChecker{},
	}, &checks.Shared{})
	for _, r := range rules {
		if got := r.Check(nil, "<?php $a?->b; missing();", nil); len(got) != 0 {
			t.Errorf("%v reported %+v for a file that didn't parse", r.Codes(), got)
		}
	}
}

// TestNativeRulesWithoutDepsOmitsDependentRules ensures that rules requiring
// optional deps are silently omitted when those deps are nil.
func TestNativeRulesWithoutDepsOmitsDependentRules(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{}, &checks.Shared{}) // no deps
	for _, r := range rules {
		switch r.Codes()[0] {
		case rule.UnknownMember, rule.RedundantNullsafe, rule.BuiltinUnavailable, rule.UnknownColumn:
			t.Errorf("rule %v should be omitted when no deps provided, but was included", r.Codes())
		}
	}
}

// TestNativeRulesDeterministicOrder ensures the parameterless rules always
// appear before the dep-requiring ones, in a stable order.
func TestNativeRulesDeterministicOrder(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{}, &checks.Shared{})

	wantOrder := []rule.Code{
		rule.SyntaxError,
		rule.AbstractInConcrete,
		rule.UnknownClass,
		rule.UnknownFunction,
		rule.UnusedImport,
		rule.UnusedPrivateMethod,
		rule.UnreachableCode,
		rule.RedundantUnionMember,
		rule.UndefinedVariable,
		rule.UnusedVariable,
		rule.CompileError,
		rule.Deprecated,
		rule.Deprecated,
		rule.Deprecated,
		rule.UnusedResult,
		rule.InvalidOverride,
		rule.ArgumentCountMismatch,
		rule.UnknownNamedArgument,
	}
	if len(rules) != len(wantOrder) {
		t.Fatalf("expected %d parameterless rules, got %d", len(wantOrder), len(rules))
	}
	for i, want := range wantOrder {
		if got := rules[i].Codes()[0]; got != want {
			t.Errorf("rules[%d]: expected %q, got %q", i, want, got)
		}
	}
}

func TestBladeViewsSkipTheCompileErrorRule(t *testing.T) {
	for _, r := range EditRules(NativeRulesOptions{BladePHP: true}, &checks.Shared{}) {
		if r.Codes()[0] == rule.CompileError {
			t.Error("compile-error runs on the PHP compiled from a Blade view")
		}
	}
}

// stubMemberChecker is a no-op MemberChecker for test use.
type stubMemberChecker struct{}

func (s *stubMemberChecker) IsColumn(modelFQN, name string) bool          { return false }
func (s *stubMemberChecker) IsDBColumn(modelFQN, name string) bool        { return false }
func (s *stubMemberChecker) IsRelation(modelFQN, name string) bool        { return false }
func (s *stubMemberChecker) RelatedModelFQN(modelFQN, name string) string { return "" }
func (s *stubMemberChecker) KnowsColumns(modelFQN string) bool            { return true }
func (s *stubMemberChecker) KnowsRelations(modelFQN string) bool          { return true }
