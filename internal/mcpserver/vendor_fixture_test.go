package mcpserver

import (
	"os"
	"path/filepath"
	"testing"
)

// requireSymfonyVendor skips a test that needs testdata/symfony's Composer
// dependencies when they aren't installed; only its installed.json is in git.
func requireSymfonyVendor(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "testdata", "symfony", "vendor", "symfony", "framework-bundle")); err != nil {
		t.Skip("testdata/symfony/vendor is missing: run `composer install --working-dir testdata/symfony`")
	}
}
