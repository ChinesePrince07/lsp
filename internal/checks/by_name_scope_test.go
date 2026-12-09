package checks

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// Code that reaches a scope's variables by name can read or set any of them,
// so neither variable rule reports in that scope.
func TestVariableRulesStayQuietWhereVariablesAreReachedByName(t *testing.T) {
	for name, statement := range map[string]string{
		"extract":                "extract($data);",
		"compact":                "return compact('local');",
		"get_defined_vars":       "return get_defined_vars();",
		"parse_str":              "parse_str($data);",
		"variable variable":      "echo $$data;",
		"dynamic name":           "echo ${'local'};",
		"eval":                   "eval($data);",
		"include":                "include 'view.php';",
		"fully qualified":        `\compact('local');`,
		"computed name in text":  `echo "${$data}";`,
		"variable property name": "echo $data->$$data;",
	} {
		t.Run(name, func(t *testing.T) {
			source := "<?php\nfunction run($data) {\n    $local = 1;\n    " + statement + "\n    echo $missing;\n}\n"
			if findings := checkUnusedVariables(source, nil); len(findings) != 0 {
				t.Errorf("unused-variable findings: %+v", findings)
			}
			file := parser.ParseFile(source, token.Latest)
			if findings := (&UndefinedVariableRule{}).Check(file, source, nil); len(findings) != 0 {
				t.Errorf("undefined-variable findings: %+v", findings)
			}
		})
	}
}

// Names that only look like those constructs leave the scope checked.
func TestVariableRulesStillReportBesideLookalikeNames(t *testing.T) {
	for name, statement := range map[string]string{
		"a method named extract":     "$data->extract($data);",
		"a static method named":      "Loader::compact($data);",
		"parse_str with a result":    "parse_str($data, $parsed);",
		"a static variable property": "echo Loader::$$data;",
		"in a string":                "echo 'extract($data) $$data';",
		"in a comment":               "// extract($data); include 'x';",
		"in another function":        "return function () use ($data) { extract($data); };",
	} {
		t.Run(name, func(t *testing.T) {
			source := "<?php\nfunction run($data) {\n    $local = 1;\n    " + statement + "\n}\n"
			if findings := checkUnusedVariables(source, nil); len(findings) != 1 {
				t.Errorf("unused-variable findings = %+v, want $local", findings)
			}
		})
	}
}
