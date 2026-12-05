package laravel

import (
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestARouteFileWithLoneCRsGivesItsRoutesOnTheirLines(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"routes/web.php": "<?php\ruse Illuminate\\Support\\Facades\\Route;\rRoute::get('/', fn () => 'home')->name('home');\r",
	})
	idx := NewRouteIndex(root, func(string) phpparser.GrammarRange { return phpparser.OnlyGrammar(token.Latest) })
	if err := idx.ScanWorkspace(); err != nil {
		t.Fatal(err)
	}
	if home := idx.Find("home"); home == nil || home.Range.Start.Line != 2 {
		t.Fatalf("the home route is named on the file's third line: %+v", home)
	}
}

func TestTranslationsWithLoneCRsAreFoundOnTheirLines(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"config/app.php":       "<?php\rreturn [\r    'locale' => 'es',\r];\r",
		"lang/es/messages.php": "<?php\rreturn [\r    'welcome' => 'Bienvenido',\r];\r",
		"lang/en/messages.php": "<?php\rreturn [\r    'welcome' => 'Welcome',\r];\r",
	})
	entry := NewTranslationResolver(root).Definition("messages.welcome")
	if entry == nil || entry.Locale != "es" || entry.Range.Start.Line != 2 {
		t.Fatalf("the configured locale's welcome is on its file's third line: %+v", entry)
	}
}
