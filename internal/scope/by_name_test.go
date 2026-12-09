package scope

import "testing"

func TestCodeThatReachesVariablesByNameMarksItsScope(t *testing.T) {
	for statement, want := range map[string]bool{
		"$plain = 1;":                        false,
		"echo $$name;":                       true,
		"echo ${'name'};":                    true,
		"echo $obj->$$name;":                 true,
		"echo Loader::$$name;":               false,
		"include 'view.php';":                true,
		"require_once __DIR__ . '/x.php';":   true,
		"$view->include('x');":               false,
		"Loader::require('x');":              false,
		"render(include: 1);":                false,
		"eval('$a = 1;');":                   true,
		"$x->eval('1');":                     false,
		"extract($data);":                    true,
		`\compact('name');`:                  true,
		"get_defined_vars();":                true,
		"new compact($data);":                false,
		"extract;":                           false,
		"Other\\extract($data);":             false,
		"parse_str($query);":                 true,
		"parse_str($query, $out);":           false,
		"parse_str(trim($q, 'x'), $out[0]);": false,
		"parse_str([$a, $b][0]);":            true,
		"parse_str(...$args);":               true,
		"parse_str(":                         true,
		"function extract($data) {}":         false,
	} {
		t.Run(statement, func(t *testing.T) {
			doc := Collect("<?php\nfunction run($data, $query, $name, $obj, $view, $x, $args, $q) {\n    " + statement + "\n}\n")
			var run *Scope
			for _, s := range doc.Scopes {
				if s.Name == "run" {
					run = s
				}
			}
			if run == nil {
				t.Fatal("no scope for run()")
			}
			if run.AccessesVariablesByName != want {
				t.Errorf("run() reads its variables by name = %v, want %v", run.AccessesVariablesByName, want)
			}
		})
	}
}
