package composer

import (
	"os"
	"path/filepath"
	"testing"
)

// A package with a legacy target-dir (Payum's, in Sylius) is installed into
// a directory that ends in the target-dir, but its autoload paths resolve
// from the directory above it, as Composer's own autoload_namespaces.php does.
func TestGetAutoloadPathsStripsTargetDir(t *testing.T) {
	root := t.TempDir()
	composerDir := filepath.Join(root, "vendor", "composer")
	pkgRoot := filepath.Join(root, "vendor", "payum", "core")
	installed := filepath.Join(pkgRoot, "Payum", "Core")
	for _, dir := range []string{composerDir, installed, filepath.Join(installed, "Resources")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(installed, "functions.php"), filepath.Join(pkgRoot, "root.php")} {
		if err := os.WriteFile(f, []byte("<?php"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	json := `{"packages":[
		{"name":"payum/core","target-dir":"Payum/Core","install-path":"../payum/core/Payum/Core",
		 "autoload":{"psr-0":{"Payum\\Core\\":""},"files":["functions.php","root.php"],"classmap":["Resources/"]}},
		{"name":"acme/psr4","target-dir":"Acme/Lib","install-path":"../acme/psr4/Acme/Lib",
		 "autoload":{"psr-4":{"Acme\\Lib\\":"src/"}}},
		{"name":"acme/elsewhere","target-dir":"Acme/Other","install-path":"../acme/elsewhere",
		 "autoload":{"psr-0":{"Acme\\Other\\":""}}}]}`
	if err := os.WriteFile(filepath.Join(composerDir, "installed.json"), []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := map[string]bool{}
	for _, e := range GetAutoloadPaths(root) {
		paths[e.Path] = true
	}
	want := []string{
		installed, // psr-0 Payum\Core\ from vendor/payum/core
		filepath.Join(installed, "functions.php"), // files: only found under the target-dir
		filepath.Join(pkgRoot, "root.php"),        // files: found without it
		filepath.Join(installed, "Resources"),     // classmap
		filepath.Join(root, "vendor", "acme", "psr4", "src"),
		// install path that doesn't end in the target-dir is used as it is
		filepath.Join(root, "vendor", "acme", "elsewhere", "Acme", "Other"),
	}
	for _, w := range want {
		if !paths[w] {
			t.Errorf("missing autoload path %s", w)
		}
	}
	if bad := filepath.Join(installed, "Payum", "Core"); paths[bad] {
		t.Errorf("target-dir joined twice: %s", bad)
	}
}

func TestAutoloadBase(t *testing.T) {
	base := filepath.Join("vendor", "payum", "core")
	for _, tc := range []struct{ install, target, wantBase, wantTarget string }{
		{filepath.Join(base, "Payum", "Core"), "Payum/Core", base, filepath.Join("Payum", "Core")},
		{filepath.Join(base, "Payum", "Core"), "/Payum/Core/", base, filepath.Join("Payum", "Core")},
		{filepath.Join(base, "Payum", "Core"), `Payum\Core`, base, filepath.Join("Payum", "Core")},
		{base, "Payum/Core", base, ""},
		{base, "", base, ""},
		{filepath.Join("vendor", "x", "NotCore"), "Core", filepath.Join("vendor", "x", "NotCore"), ""},
	} {
		gotBase, gotTarget := autoloadBase(tc.install, tc.target)
		if gotBase != tc.wantBase || gotTarget != tc.wantTarget {
			t.Errorf("autoloadBase(%q, %q) = %q, %q; want %q, %q", tc.install, tc.target, gotBase, gotTarget, tc.wantBase, tc.wantTarget)
		}
	}
}
