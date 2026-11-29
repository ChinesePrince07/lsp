package container

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	generatedSymfonyClasses = 3000
	generatedClassesPerDir  = 100
	branchSwitchFiles       = 500
)

func fixtureRoot(b *testing.B, framework string) string {
	b.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", framework))
	if err != nil {
		b.Fatal(err)
	}
	return root
}

func generatedSymfonyProject(b *testing.B) (string, []string) {
	b.Helper()
	root := b.TempDir()
	write := func(rel, content string) string {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
		return path
	}
	write("config/services.yaml", "services:\n    _defaults:\n        autowire: true\n    App\\:\n        resource: '../src/'\n    app.mailer:\n        class: App\\Module0\\Service0\n")
	classes := make([]string, generatedSymfonyClasses)
	for i := range classes {
		module := i / generatedClassesPerDir
		classes[i] = write(
			fmt.Sprintf("src/Module%d/Service%d.php", module, i),
			fmt.Sprintf("<?php\nnamespace App\\Module%d;\n\ninterface Service%dInterface {}\n\nfinal class Service%d implements Service%dInterface\n{\n    public function __construct(private \\Psr\\Log\\LoggerInterface $logger) {}\n\n    public function handle(): void {}\n}\n", module, i, i, i),
		)
	}
	return root, classes
}

func BenchmarkSave(b *testing.B) {
	for _, project := range []struct{ name, framework, file string }{
		{"laravel/unrelated", "laravel", "app/Models/User.php"},
		{"laravel/provider", "laravel", "app/Providers/AppServiceProvider.php"},
		{"symfony/unrelated", "symfony", "translations/security.en.php"},
		{"symfony/service", "symfony", "src/Service/NotificationService.php"},
	} {
		b.Run(project.name, func(b *testing.B) {
			root := fixtureRoot(b, project.framework)
			ca := NewContainerAnalyzer(symbols.NewIndex(), root, project.framework)
			ca.Analyze()
			b.ReportAllocs()
			path := filepath.Join(root, filepath.FromSlash(project.file))
			for b.Loop() {
				if err := ca.Update(path); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run(fmt.Sprintf("symfony-%d/service", generatedSymfonyClasses), func(b *testing.B) {
		root, classes := generatedSymfonyProject(b)
		ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
		ca.Analyze()
		b.ReportAllocs()
		for b.Loop() {
			if err := ca.Update(classes[0]); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkRefresh(b *testing.B) {
	root, classes := generatedSymfonyProject(b)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	ca.Analyze()
	changed := classes[:branchSwitchFiles]
	b.ReportAllocs()
	for b.Loop() {
		if err := ca.Update(changed...); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAnalyze(b *testing.B) {
	for _, framework := range []string{"laravel", "symfony"} {
		b.Run(framework, func(b *testing.B) {
			ca := NewContainerAnalyzer(symbols.NewIndex(), fixtureRoot(b, framework), framework)
			b.ReportAllocs()
			for b.Loop() {
				ca.Analyze()
			}
		})
	}
	b.Run(fmt.Sprintf("symfony-%d", generatedSymfonyClasses), func(b *testing.B) {
		root, _ := generatedSymfonyProject(b)
		ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
		b.ReportAllocs()
		for b.Loop() {
			ca.Analyze()
		}
	})
}
