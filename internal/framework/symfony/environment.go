package symfony

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	dotenvFile         = ".env"
	environmentKey     = "APP_ENV"
	defaultEnvironment = "dev"
	testEnvironment    = "test"
	localEnvironment   = "local"
)

// DotenvGlobs returns the file watcher globs for the dotenv files
// Environment reads.
func DotenvGlobs() []string {
	return []string{"**/" + dotenvFile, "**/" + dotenvFile + ".*"}
}

// IsDotenvFile reports whether a file named name in the project root is one
// Environment may read.
func IsDotenvFile(name string) bool {
	return name == dotenvFile || strings.HasPrefix(name, dotenvFile+".")
}

// Environment returns the kernel environment of the Symfony project at root,
// read from its dotenv files as Dotenv::bootEnv reads them: .env.local.php
// when it returns an array, otherwise .env (or .env.dist), then .env.local
// unless the environment is test, then .env.<env> and .env.<env>.local. The
// process environment is the server's, not the application's, so it is not
// consulted. The result is empty when the value can't be told, such as one
// that refers to another variable.
func Environment(root string, grammarOf func(uri string) phpparser.GrammarRange) (string, error) {
	base := filepath.Join(root, dotenvFile)
	dumped, err := os.ReadFile(base + ".local.php")
	switch {
	case err == nil:
		if env, ok := dumpedEnvironment(string(dumped), grammarOf(symbols.PathToURI(base+".local.php"))); ok {
			return env, nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("read the Symfony environment from %s.local.php: %w", base, err)
	}
	return loadedEnvironment(base)
}

func dumpedEnvironment(source string, grammars phpparser.GrammarRange) (string, bool) {
	for _, stmt := range parser.ParseTreeIn(source, grammars).Stmts {
		ret, ok := stmt.(*ast.Return)
		if !ok {
			continue
		}
		array, ok := ret.Value.(*ast.Array)
		if !ok {
			return "", false
		}
		for _, item := range array.Items {
			if item == nil || item.Key == nil {
				continue
			}
			if key, ok := ast.StringValue(item.Key, source); !ok || key != environmentKey {
				continue
			}
			env, _ := ast.StringValue(item.Value, source)
			return told(env), true
		}
		return defaultEnvironment, true
	}
	return "", false
}

func loadedEnvironment(base string) (string, error) {
	env, set := "", false
	load := func(path string) (bool, error) {
		vars, err := config.ParseEnvFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("read the Symfony environment from %s: %w", path, err)
		}
		if value, ok := vars[environmentKey]; ok {
			env, set = value, true
		}
		return true, nil
	}
	found, err := load(base)
	if err != nil {
		return "", err
	}
	if !found {
		if _, err := load(base + ".dist"); err != nil {
			return "", err
		}
	}
	if !set {
		env = defaultEnvironment
	}
	if env != testEnvironment {
		if _, err := load(base + ".local"); err != nil {
			return "", err
		}
	}
	if told(env) == "" || env == localEnvironment {
		return told(env), nil
	}
	for _, path := range []string{base + "." + env, base + "." + env + ".local"} {
		if _, err := load(path); err != nil {
			return "", err
		}
	}
	return told(env), nil
}

func told(env string) string {
	if strings.ContainsAny(env, "$\\\x00/") {
		return ""
	}
	return env
}
