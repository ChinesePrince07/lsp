package models

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func writeProjectFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAMigrationWithLoneCRsEndsItsCommentsAtTheLineBreak(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, filepath.Join(root, "database", "migrations", "2024_01_01_000000_create_users_table.php"),
		"<?php\r// the users\rSchema::create('users', function (Blueprint $table) {\r    $table->string('email');\r});\r")
	if cols := ScanMigrationColumns(root)["users"]; cols["email"] == nil {
		t.Fatalf("the column after the comment is read: %+v", cols)
	}
}

func TestAConfigFileWithLoneCRsGivesItsKeys(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, filepath.Join(root, "config", "app.php"), "<?php\rreturn [\r    'name' => 'Shop',\r];\r")
	fields := NewFrameworkArrayResolver(symbols.NewIndex(), root, "laravel").ResolveCallReturnKeys("config('app')", "")
	if len(fields) != 1 || fields[0].Key != "name" {
		t.Fatalf("config('app') has the key name: %+v", fields)
	}
}
