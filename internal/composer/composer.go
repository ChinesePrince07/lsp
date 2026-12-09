package composer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// AutoloadEntry represents a single autoload entry (PSR-4 directory or file).
type AutoloadEntry struct {
	Namespace string
	Path      string // Absolute path to the directory or file
	IsVendor  bool
	IsFile    bool
}

type composerJSON struct {
	Autoload    autoloadBlock     `json:"autoload"`
	AutoloadDev autoloadBlock     `json:"autoload-dev"`
	Require     map[string]string `json:"require"`
	RequireDev  map[string]string `json:"require-dev"`
	Suggest     map[string]string `json:"suggest"`
	Config      composerConfig    `json:"config"`
	Extra       composerExtra     `json:"extra"`
}

type composerExtra struct {
	Laravel struct {
		Providers []string          `json:"providers"`
		Aliases   map[string]string `json:"aliases"`
	} `json:"laravel"`
}

type composerConfig struct {
	Platform map[string]interface{} `json:"platform"`
}

type autoloadBlock struct {
	PSR4     map[string]interface{} `json:"psr-4"`
	PSR0     map[string]interface{} `json:"psr-0"`
	Files    []string               `json:"files"`
	Classmap []string               `json:"classmap"`
}

type installedJSON struct {
	Packages []installedPackage `json:"packages"`
}

type installedPackage struct {
	Name        string        `json:"name"`
	InstallPath string        `json:"install-path"`
	TargetDir   string        `json:"target-dir"`
	Version     string        `json:"version"`
	Autoload    autoloadBlock `json:"autoload"`
}

// Platform describes the PHP platform constraints declared by composer.json.
type Platform struct {
	PHP         *PHPRange
	Extensions  []string
	HasComposer bool
}

// GetPlatform reads composer.json from rootPath and returns the effective PHP
// platform target together with required, suggested and config.platform extensions.
func GetPlatform(rootPath string) Platform {
	composerPath := filepath.Join(rootPath, "composer.json")
	data, err := os.ReadFile(composerPath)
	if err != nil {
		return Platform{}
	}

	platform := Platform{HasComposer: true}

	var cj composerJSON
	if err := json.Unmarshal(data, &cj); err != nil {
		return platform
	}

	constraint, ok := cj.Config.Platform["php"].(string)
	if !ok || constraint == "" {
		constraint = cj.Require["php"]
	}
	if php, ok := ParsePHPConstraint(constraint); ok {
		platform.PHP = &php
	}

	extensions := make(map[string]struct{})
	for pkg := range cj.Require {
		addExtension(extensions, pkg)
	}
	for pkg := range cj.Suggest {
		addExtension(extensions, pkg)
	}
	for pkg := range cj.Config.Platform {
		addExtension(extensions, pkg)
	}

	if len(extensions) > 0 {
		platform.Extensions = make([]string, 0, len(extensions))
		for ext := range extensions {
			platform.Extensions = append(platform.Extensions, ext)
		}
		sort.Strings(platform.Extensions)
	}

	return platform
}

// GetAutoloadPaths returns all PSR-4 namespace-to-directory mappings from the
// project's own composer.json (autoload + autoload-dev) and from every
// installed vendor package listed in vendor/composer/installed.json.
func GetAutoloadPaths(rootPath string) []AutoloadEntry {
	var entries []AutoloadEntry

	// 1. Project's own autoload mappings
	projectComposer := filepath.Join(rootPath, "composer.json")
	if data, err := os.ReadFile(projectComposer); err == nil {
		var cj composerJSON
		if json.Unmarshal(data, &cj) == nil {
			entries = append(entries, parsePSR4(cj.Autoload.PSR4, rootPath, false)...)
			entries = append(entries, parsePSR4(cj.AutoloadDev.PSR4, rootPath, false)...)
			entries = append(entries, parseFiles(cj.Autoload.Files, rootPath, false)...)
			entries = append(entries, parseFiles(cj.AutoloadDev.Files, rootPath, false)...)
		}
	}

	// 2. Vendor package autoload mappings from installed.json
	composerDir := vendorComposerDir(rootPath)
	data, err := os.ReadFile(InstalledJSONPath(rootPath))
	if err != nil {
		return appendComposerAutoloadFiles(entries, rootPath)
	}

	// Composer v2 format: {"packages": [...]}
	// Composer v1 format: [...]
	var packages []installedPackage
	var v2 installedJSON
	if json.Unmarshal(data, &v2) == nil && v2.Packages != nil {
		packages = v2.Packages
	} else {
		json.Unmarshal(data, &packages)
	}

	for _, pkg := range packages {
		// install-path is relative to vendor/composer/
		pkgDir := filepath.Join(composerDir, pkg.InstallPath)
		pkgDir = filepath.Clean(pkgDir)
		pkgDir, targetDir := autoloadBase(pkgDir, pkg.TargetDir)
		if len(pkg.Autoload.PSR4) > 0 {
			entries = append(entries, parsePSR4(pkg.Autoload.PSR4, pkgDir, true)...)
		}
		if len(pkg.Autoload.PSR0) > 0 {
			entries = append(entries, parsePSR0(pkg.Autoload.PSR0, pkgDir)...)
		}
		if len(pkg.Autoload.Files) > 0 {
			entries = append(entries, parseFiles(withTargetDir(pkg.Autoload.Files, pkgDir, targetDir), pkgDir, true)...)
		}
		if len(pkg.Autoload.Classmap) > 0 {
			entries = append(entries, parseClassmap(withTargetDir(pkg.Autoload.Classmap, pkgDir, targetDir), pkgDir)...)
		}
	}

	entries = appendComposerRuntime(entries, composerDir)
	return appendComposerAutoloadFiles(entries, rootPath)
}

// autoloadBase returns the directory a package's autoload paths are relative
// to, and the legacy `target-dir` it was installed under. Composer installs a
// package with a target-dir (Payum's, for one) into install-path, which ends
// in that target-dir, but resolves its autoload paths from the directory
// above it, as its own AutoloadGenerator does: `"Payum\\Core\\": ""` with
// target-dir `Payum/Core` is vendor/payum/core, not
// vendor/payum/core/Payum/Core. targetDir is empty when the install path
// doesn't end in the package's target-dir.
func autoloadBase(installPath, targetDir string) (base, trimmed string) {
	trimmed = strings.Trim(filepath.FromSlash(strings.ReplaceAll(targetDir, "\\", "/")), string(filepath.Separator))
	if trimmed == "" {
		return installPath, ""
	}
	suffix := string(filepath.Separator) + trimmed
	if !strings.HasSuffix(installPath, suffix) {
		return installPath, ""
	}
	return strings.TrimSuffix(installPath, suffix), trimmed
}

// withTargetDir puts a package's target-dir in front of the `files` and
// `classmap` paths that aren't found without it, as Composer does: those
// paths are usually written relative to the package's own root, which is
// the target-dir once installed.
func withTargetDir(paths []string, base, targetDir string) []string {
	if targetDir == "" {
		return paths
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p
		if _, err := os.Stat(filepath.Join(base, p)); err != nil {
			out[i] = filepath.Join(targetDir, p)
		}
	}
	return out
}

func vendorComposerDir(rootPath string) string {
	return filepath.Join(rootPath, "vendor", "composer")
}

func InstalledJSONPath(rootPath string) string {
	return filepath.Join(vendorComposerDir(rootPath), "installed.json")
}

// composerRuntimeClasses are the classes Composer installs into
// vendor/composer itself, which no package's autoload lists.
var composerRuntimeClasses = []string{"InstalledVersions.php", "ClassLoader.php"}

func appendComposerRuntime(entries []AutoloadEntry, composerDir string) []AutoloadEntry {
	for _, name := range composerRuntimeClasses {
		path := filepath.Join(composerDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			entries = append(entries, AutoloadEntry{Path: path, IsVendor: true, IsFile: true})
		}
	}
	return entries
}

// parsePSR0 turns a vendor package's PSR-0 prefixes into the directory and
// file each one covers: `"Zend_Db": "library/"` is library/Zend/Db/ and
// library/Zend/Db.php, since PSR-0 maps both namespace separators and
// underscores in class names to directories.
func parsePSR0(psr0 map[string]interface{}, basePath string) []AutoloadEntry {
	var entries []AutoloadEntry
	seen := map[string]bool{}
	add := func(e AutoloadEntry) {
		if !seen[e.Path] {
			seen[e.Path] = true
			entries = append(entries, e)
		}
	}
	for prefix, paths := range psr0 {
		var dirs []string
		switch v := paths.(type) {
		case string:
			dirs = []string{v}
		case []interface{}:
			for _, p := range v {
				if s, ok := p.(string); ok {
					dirs = append(dirs, s)
				}
			}
		}
		rel := strings.TrimRight(prefix, "\\_")
		rel = strings.NewReplacer("\\", "/", "_", "/").Replace(rel)
		for _, dir := range dirs {
			base := filepath.Join(basePath, dir, filepath.FromSlash(rel))
			add(AutoloadEntry{Path: base, IsVendor: true})
			if rel != "" {
				add(AutoloadEntry{Path: base + ".php", IsVendor: true, IsFile: true})
			}
		}
	}
	return entries
}

func appendComposerAutoloadFiles(entries []AutoloadEntry, rootPath string) []AutoloadEntry {
	data, err := os.ReadFile(filepath.Join(rootPath, "vendor", "composer", "autoload_files.php"))
	if err != nil {
		return entries
	}
	src := string(data)
	files := phpparser.Parse(src, token.Latest).ReturnedArray()
	if files == nil {
		return entries
	}

	seen := make(map[string]bool, len(entries)+len(files.Items))
	for _, entry := range entries {
		if entry.IsFile {
			seen[filepath.Clean(entry.Path)] = true
		}
	}

	vendorDir := filepath.Join(rootPath, "vendor")
	dirs := map[string]string{"$vendorDir": vendorDir, "$baseDir": rootPath}
	for _, item := range files.Items {
		if item == nil {
			continue
		}
		concat, ok := item.Value.(*ast.Binary)
		if !ok || concat.Op != token.Dot {
			continue
		}
		dirVar, ok := concat.Left.(*ast.Variable)
		if !ok {
			continue
		}
		base, ok := dirs[dirVar.Text(src)]
		if !ok {
			continue
		}
		rel, ok := ast.StringValue(concat.Right, src)
		if !ok || !strings.HasSuffix(rel, ".php") {
			continue
		}
		path := filepath.Clean(filepath.Join(base, rel))
		if seen[path] {
			continue
		}
		seen[path] = true
		entries = append(entries, AutoloadEntry{
			Path:     path,
			IsVendor: strings.HasPrefix(path, vendorDir+string(filepath.Separator)),
			IsFile:   true,
		})
	}
	return entries
}

// parseClassmap turns a vendor package's `classmap` paths (PHPUnit uses one,
// for example) into entries without a namespace: directories are walked and
// files indexed as they are. Namespace-based lookups skip these entries.
func parseClassmap(paths []string, basePath string) []AutoloadEntry {
	var entries []AutoloadEntry
	for _, p := range paths {
		abs := filepath.Join(basePath, p)
		entries = append(entries, AutoloadEntry{
			Path:     abs,
			IsVendor: true,
			IsFile:   strings.HasSuffix(strings.ToLower(p), ".php"),
		})
	}
	return entries
}

func parseFiles(files []string, basePath string, isVendor bool) []AutoloadEntry {
	var entries []AutoloadEntry
	for _, f := range files {
		entries = append(entries, AutoloadEntry{
			Path:     filepath.Join(basePath, f),
			IsVendor: isVendor,
			IsFile:   true,
		})
	}
	return entries
}

// FQNToPath returns the expected file path for a given FQN based on PSR-4 mappings.
// Only considers non-vendor entries. Returns empty string if no mapping matches.
func FQNToPath(fqn string, entries []AutoloadEntry) string {
	var bestNs string
	var bestPath string
	for _, entry := range entries {
		if entry.IsVendor || entry.IsFile || entry.Namespace == "" {
			continue
		}
		prefix := entry.Namespace
		if fqn == prefix || strings.HasPrefix(fqn, prefix+"\\") {
			// Longest prefix match wins
			if len(prefix) > len(bestNs) {
				bestNs = prefix
				bestPath = entry.Path
			}
		}
	}
	if bestNs == "" {
		return ""
	}
	// Strip the namespace prefix from the FQN to get the relative path
	relative := strings.TrimPrefix(fqn, bestNs)
	relative = strings.TrimPrefix(relative, "\\")
	// Convert namespace separators to directory separators
	relative = strings.ReplaceAll(relative, "\\", string(filepath.Separator))
	return filepath.Join(bestPath, relative+".php")
}

// PathToNamespace returns the expected namespace for a file path based on PSR-4 mappings.
// Only considers non-vendor entries. Returns empty string if no mapping matches.
func PathToNamespace(filePath string, entries []AutoloadEntry) string {
	absPath, _ := filepath.Abs(filePath)
	var bestNs string
	var bestLen int
	for _, entry := range entries {
		if entry.IsVendor || entry.IsFile || entry.Namespace == "" {
			continue
		}
		entryAbs, _ := filepath.Abs(entry.Path)
		if strings.HasPrefix(absPath, entryAbs+string(filepath.Separator)) {
			if len(entryAbs) > bestLen {
				bestLen = len(entryAbs)
				bestNs = entry.Namespace
				// Compute relative path and convert to namespace
				rel, _ := filepath.Rel(entryAbs, absPath)
				rel = strings.TrimSuffix(rel, ".php")
				// Get the directory portion (without the class name file)
				dir := filepath.Dir(rel)
				if dir == "." {
					bestNs = entry.Namespace
				} else {
					bestNs = entry.Namespace + "\\" + strings.ReplaceAll(dir, string(filepath.Separator), "\\")
				}
			}
		}
	}
	return bestNs
}

func parsePSR4(psr4 map[string]interface{}, basePath string, isVendor bool) []AutoloadEntry {
	var entries []AutoloadEntry
	for ns, paths := range psr4 {
		ns = strings.TrimRight(ns, "\\")
		var dirs []string
		switch v := paths.(type) {
		case string:
			dirs = []string{v}
		case []interface{}:
			for _, p := range v {
				if s, ok := p.(string); ok {
					dirs = append(dirs, s)
				}
			}
		}
		for _, dir := range dirs {
			absDir := filepath.Join(basePath, dir)
			entries = append(entries, AutoloadEntry{
				Namespace: ns,
				Path:      absDir,
				IsVendor:  isVendor,
			})
		}
	}
	return entries
}

func minimumPHPVersion(constraint string) string {
	php, ok := ParsePHPConstraint(constraint)
	if !ok {
		return ""
	}
	return php.Oldest.String()
}

func parseMajorMinor(version string) (int, int, bool) {
	parts := strings.Split(version, ".")
	if len(parts) == 0 {
		return 0, 0, false
	}

	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}

	minor := 0
	if len(parts) > 1 {
		minor, err = strconv.Atoi(parts[1])
		if err != nil {
			return 0, 0, false
		}
	}

	return major, minor, true
}

func addExtension(extensions map[string]struct{}, pkg string) {
	if !strings.HasPrefix(strings.ToLower(pkg), "ext-") {
		return
	}

	name := strings.TrimPrefix(strings.ToLower(pkg), "ext-")
	if name == "" {
		return
	}

	extensions[name] = struct{}{}
}
