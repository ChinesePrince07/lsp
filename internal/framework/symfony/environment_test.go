package symfony

import (
	"os"
	"path/filepath"
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
)

func noGrammar(string) phpparser.GrammarRange { return phpparser.GrammarRange{} }

func TestEnvironmentFollowsDotenvPrecedence(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no dotenv file":                 {nil, "dev"},
		".env without APP_ENV":           {map[string]string{".env": "APP_SECRET=x\n"}, "dev"},
		".env":                           {map[string]string{".env": "APP_ENV=prod\n"}, "prod"},
		".env.dist without .env":         {map[string]string{".env.dist": "APP_ENV=staging\n"}, "staging"},
		".env wins over .env.dist":       {map[string]string{".env": "APP_ENV=prod\n", ".env.dist": "APP_ENV=staging\n"}, "prod"},
		".env.local overrides .env":      {map[string]string{".env": "APP_ENV=dev\n", ".env.local": "APP_ENV=prod # deployed\n"}, "prod"},
		".env.local is skipped for test": {map[string]string{".env": "APP_ENV=test\n", ".env.local": "APP_ENV=prod\n"}, "test"},
		".env.<env> may change it":       {map[string]string{".env": "APP_ENV=dev\n", ".env.dev": "APP_ENV=qa\n"}, "qa"},
		".env.<env>.local comes last":    {map[string]string{".env": "APP_ENV=dev\n", ".env.dev": "APP_ENV=qa\n", ".env.dev.local": "APP_ENV=prod\n"}, "prod"},
		"another env's file is not read": {map[string]string{".env": "APP_ENV=dev\n", ".env.prod": "APP_ENV=qa\n"}, "dev"},
		"local reads no env file":        {map[string]string{".env": "APP_ENV=local\n", ".env.local": "APP_ENV=qa\n"}, "qa"},
		"a variable reference":           {map[string]string{".env": "APP_ENV=${DEPLOY_ENV}\n"}, ""},
		".env.local.php wins":            {map[string]string{".env": "APP_ENV=dev\n", ".env.local.php": "<?php\nreturn array (\n  'APP_ENV' => 'prod',\n  'APP_SECRET' => 'x',\n);\n"}, "prod"},
		".env.local.php without APP_ENV": {map[string]string{".env": "APP_ENV=qa\n", ".env.local.php": "<?php\nreturn ['APP_SECRET' => 'x'];\n"}, "dev"},
		".env.local.php not an array":    {map[string]string{".env": "APP_ENV=qa\n", ".env.local.php": "<?php\nreturn null;\n"}, "qa"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, content := range tc.files {
				if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Environment(root, noGrammar)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Environment = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnvironmentReportsAnUnreadableDotenvFile(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".env"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Environment(root, noGrammar); err == nil {
		t.Error("a .env that can't be read is reported")
	}
}

func TestIsDotenvFile(t *testing.T) {
	for name, want := range map[string]bool{".env": true, ".env.local": true, ".env.prod.local": true, ".env.local.php": true, ".envrc": false, "env": false} {
		if got := IsDotenvFile(name); got != want {
			t.Errorf("IsDotenvFile(%q) = %v, want %v", name, got, want)
		}
	}
}
