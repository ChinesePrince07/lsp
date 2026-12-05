package symfony

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func loneCRProject(t *testing.T) *symbols.Index {
	t.Helper()
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "composer.json"), "{}\n")
	mustWriteFile(t, filepath.Join(root, "config", "routes.yaml"), "admin:\r  resource: ../src/Admin/DashboardController.php\r  type: attribute\r\rhome:\r  path: /\r")
	mustWriteFile(t, filepath.Join(root, "src", "Admin", "DashboardController.php"), "<?php\rnamespace App\\Admin;\ruse Symfony\\Component\\Routing\\Attribute\\Route;\rclass DashboardController\r{\r    #[Route('/dashboard', name: 'dashboard')]\r    public function index(): void {}\r}\r")
	mustWriteFile(t, filepath.Join(root, "src", "Command", "SyncCommand.php"), "<?php\rnamespace App\\Command;\ruse Symfony\\Component\\Console\\Attribute\\AsCommand;\r#[AsCommand(name: 'app:sync')]\rclass SyncCommand {}\r")
	kernel := filepath.Join(root, "src", "Kernel.php")
	mustWriteFile(t, kernel, "<?php\nnamespace App;\nclass Kernel {}\n")
	idx := symbols.NewIndex()
	idx.IndexFileWithSource(symbols.PathToURI(kernel), "<?php\nnamespace App;\nclass Kernel {}\n", symbols.SourceProject)
	return idx
}

func TestRoutesFromFilesWithLoneCRsAreOnTheirLines(t *testing.T) {
	lines := map[string]int{}
	for _, route := range DiscoverRoutes(loneCRProject(t)) {
		lines[route.Name] = route.NameRange.Start.Line
	}
	if lines["dashboard"] != 5 || lines["home"] != 4 {
		t.Fatalf("the controller's route is named on its sixth line and the config's home on its fifth: %v", lines)
	}
}

func TestACommandInAFileWithLoneCRsIsOnItsLine(t *testing.T) {
	cmd := DiscoverCommands(loneCRProject(t)).Find("app:sync")
	if cmd == nil || cmd.Range.Start.Line != 4 {
		t.Fatalf("app:sync points at its class, on its file's fifth line: %+v", cmd)
	}
}

func TestTranslationsInFilesWithLoneCRsAreOnTheirLines(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "translations", "messages.en.yaml"), "nav:\r    home: Home\r")
	mustWriteFile(t, filepath.Join(root, "translations", "forms.en.php"), "<?php\rreturn [\r    'save' => 'Save',\r];\r")
	mustWriteFile(t, filepath.Join(root, "translations", "mail.en.xlf"), "<?xml version=\"1.0\"?>\r<xliff version=\"1.2\">\r<file source-language=\"en\" datatype=\"plaintext\" original=\"file.ext\">\r<body>\r<trans-unit id=\"greeting\">\r<source>greeting</source>\r<target>Hello</target>\r</trans-unit>\r</body>\r</file>\r</xliff>\r")
	r := NewTranslationResolver(root)
	for key, line := range map[string]int{"nav.home": 1, "save": 2, "greeting": 4} {
		if entry := r.Definition(key); entry == nil || entry.Range.Start.Line != line {
			t.Errorf("%s is on line %d of its file: %+v", key, line, entry)
		}
	}
}
