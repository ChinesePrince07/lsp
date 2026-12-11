package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
)

func (ws *Bootstrapped) rootComposerMissing() bool {
	_, err := os.Stat(filepath.Join(ws.RootPath, composerManifest))
	return errors.Is(err, fs.ErrNotExist)
}

func (ws *Bootstrapped) wordpressVendorManifests() []string {
	if !ws.rootComposerMissing() {
		return nil
	}
	var manifests []string
	for _, kind := range []string{"plugins", "themes"} {
		dir := filepath.Join(ws.RootPath, "wp-content", kind)
		extensions, _ := os.ReadDir(dir)
		for _, extension := range extensions {
			if extension.IsDir() {
				manifests = append(manifests, composer.InstalledJSONPath(filepath.Join(dir, extension.Name())))
			}
		}
	}
	return manifests
}

func (ws *Bootstrapped) appendWordPressAutoload(entries []composer.AutoloadEntry) []composer.AutoloadEntry {
	for _, manifest := range ws.wordpressVendorManifests() {
		if _, err := os.Stat(manifest); err != nil {
			continue
		}
		vendor := filepath.Dir(filepath.Dir(manifest))
		prefix := vendor + string(filepath.Separator)
		for _, entry := range composer.GetAutoloadPaths(filepath.Dir(vendor)) {
			if entry.IsVendor && strings.HasPrefix(entry.Path, prefix) {
				entries = append(entries, entry)
			}
		}
	}
	return entries
}

// Match the path without reading the extension directory so that removing an
// extension and its manifest invalidates the index too.
func (ws *Bootstrapped) isWordPressVendorManifest(path string) bool {
	if filepath.Base(path) != "installed.json" {
		return false
	}
	rel, err := filepath.Rel(ws.RootPath, path)
	if err != nil {
		return false
	}
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 4)
	return len(parts) == 4 && parts[0] == "wp-content" &&
		(parts[1] == "plugins" || parts[1] == "themes") &&
		parts[3] == "vendor/composer/installed.json" && ws.rootComposerMissing()
}
