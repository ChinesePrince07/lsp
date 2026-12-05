package container

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/symbols/symboltest"
)

func TestNewContainerAnalyzer(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "laravel")
	if ca == nil {
		t.Fatal("expected non-nil")
	}
	if ca.framework != "laravel" {
		t.Errorf("framework = %q", ca.framework)
	}
	if ca.GetBindings() == nil {
		t.Error("bindings should be initialized")
	}
}

func TestResolveDependency(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "none")
	ca.view.Store(applied(
		providerBindings{{Abstract: "cache", Concrete: "Illuminate\\Cache\\CacheManager", Singleton: true}},
		serviceDefinitions{{id: "my-cache", alias: "cache"}},
	))

	t.Run("direct binding", func(t *testing.T) {
		b := ca.ResolveDependency("cache")
		if b == nil || b.Concrete != "Illuminate\\Cache\\CacheManager" {
			t.Errorf("got %v", b)
		}
	})

	t.Run("via alias", func(t *testing.T) {
		b := ca.ResolveDependency("my-cache")
		if b == nil || b.Concrete != "Illuminate\\Cache\\CacheManager" {
			t.Errorf("got %v", b)
		}
	})

	t.Run("unknown returns nil", func(t *testing.T) {
		if ca.ResolveDependency("unknown") != nil {
			t.Error("expected nil")
		}
	})
}

func TestGetBindings(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "none")
	seed(ca, ServiceBinding{Abstract: "x", Concrete: "X"})

	bindings := ca.GetBindings()
	if len(bindings) != 1 {
		t.Fatalf("expected 1 binding, got %d", len(bindings))
	}
	if bindings["x"].Concrete != "X" {
		t.Error("binding content mismatch")
	}

	// Verify it's a copy
	bindings["y"] = &ServiceBinding{}
	if len(ca.GetBindings()) != 1 {
		t.Error("GetBindings should return a copy")
	}
}

func TestLaravelDefaults(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "laravel")
	ca.Analyze()

	for _, abstract := range []string{"cache", "config", "request", "db", "log", "router"} {
		if b := ca.ResolveDependency(abstract); b == nil {
			t.Errorf("expected default binding for %q", abstract)
		}
	}
}

func TestSymfonyDefaults(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "symfony")
	ca.Analyze()

	for _, abstract := range []string{
		"Psr\\Log\\LoggerInterface",
		"Doctrine\\ORM\\EntityManagerInterface",
		"Twig\\Environment",
	} {
		if b := ca.ResolveDependency(abstract); b == nil {
			t.Errorf("expected default binding for %q", abstract)
		}
	}
}

func TestParseLaravelProvider(t *testing.T) {
	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, "/tmp", "none")

	content := `<?php
namespace App\Providers;
class AppServiceProvider {
    public function register() {
        $this->app->bind('payment', 'App\Services\StripePayment');
        $this->app->singleton('mailer', 'App\Services\MailgunMailer');
    }
}
`
	set := applied(ca.parseLaravelProvider("AppServiceProvider.php", content))

	if b := set.resolve("payment", map[string]bool{}); b == nil {
		t.Error("expected payment binding")
	} else if b.Singleton {
		t.Error("payment should not be singleton")
	}

	if b := set.resolve("mailer", map[string]bool{}); b == nil {
		t.Error("expected mailer binding")
	} else if !b.Singleton {
		t.Error("mailer should be singleton")
	}
}

func TestParseSymfonyServicesYAML(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, "config")
	os.MkdirAll(configDir, 0755)

	yaml := `services:
    app.payment:
        class: App\Service\StripePaymentService
    app.mailer:
        alias: App\Service\MailService
    App\Service\MailService:
`
	os.WriteFile(filepath.Join(configDir, "services.yaml"), []byte(yaml), 0644)

	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, dir, "symfony")
	ca.Analyze()

	if b := ca.LookupBinding("app.payment"); b == nil {
		t.Error("expected app.payment binding")
	} else if b.Concrete != "App\\Service\\StripePaymentService" {
		t.Errorf("concrete = %q", b.Concrete)
	} else if b.DefinitionURI == "" {
		t.Error("expected definition metadata for app.payment")
	}

	if b := ca.ResolveDependency("app.mailer"); b == nil {
		t.Error("expected app.mailer alias binding")
	} else if b.Concrete != "App\\Service\\MailService" {
		t.Errorf("alias concrete = %q", b.Concrete)
	}

	if b := ca.LookupBinding("app.mailer"); b == nil {
		t.Error("expected raw alias binding")
	} else if b.DefinitionURI == "" {
		t.Error("expected definition metadata for alias")
	}
}

func TestParseSymfonyServicesPHP(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, "config")
	packageDir := filepath.Join(configDir, "packages")
	if err := os.MkdirAll(packageDir, 0755); err != nil {
		t.Fatalf("failed to create config dirs: %v", err)
	}

	servicesPHP := `<?php

use App\Service\NotificationService;
use Symfony\Component\DependencyInjection\Loader\Configurator\ContainerConfigurator;

return static function (ContainerConfigurator $container): void {
    $services = $container->services();
    $services->alias('app.php_notifier', NotificationService::class);
};
`
	packagePHP := `<?php

use App\Service\PaymentProcessor;
use Symfony\Component\DependencyInjection\Loader\Configurator\ContainerConfigurator;

return static function (ContainerConfigurator $container): void {
    $container->services()->set('app.package_payment_processor', PaymentProcessor::class);
};
`
	if err := os.WriteFile(filepath.Join(configDir, "services.php"), []byte(servicesPHP), 0644); err != nil {
		t.Fatalf("failed to write services.php: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "payments.php"), []byte(packagePHP), 0644); err != nil {
		t.Fatalf("failed to write package config: %v", err)
	}

	idx := symbols.NewIndex()
	ca := NewContainerAnalyzer(idx, dir, "symfony")
	ca.Analyze()

	if b := ca.ResolveDependency("app.php_notifier"); b == nil {
		t.Fatal("expected app.php_notifier alias binding")
	} else if b.Concrete != "App\\Service\\NotificationService" {
		t.Fatalf("alias concrete = %q", b.Concrete)
	}

	if b := ca.LookupBinding("app.php_notifier"); b == nil {
		t.Fatal("expected raw alias binding")
	} else if b.DefinitionURI == "" {
		t.Fatal("expected definition metadata for php alias")
	}

	if b := ca.LookupBinding("app.package_payment_processor"); b == nil {
		t.Fatal("expected package php binding")
	} else if b.Concrete != "App\\Service\\PaymentProcessor" {
		t.Fatalf("package concrete = %q", b.Concrete)
	}
}

func TestAnalyzeConstructorInjection(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Controller.php", `<?php
namespace App;
class Controller {
    public function __construct(
        private \Psr\Log\LoggerInterface $logger,
        private string $name
    ) {}
}
`)
	ca := NewContainerAnalyzer(idx, "/tmp", "symfony")
	ca.Analyze()

	deps := ca.AnalyzeConstructorInjection("App\\Controller")
	if len(deps) != 2 {
		t.Fatalf("expected 2 deps, got %d", len(deps))
	}

	// LoggerInterface should resolve to a concrete via Symfony defaults
	logDep := deps[0]
	if logDep.TypeHint != "Psr\\Log\\LoggerInterface" {
		t.Errorf("type hint = %q", logDep.TypeHint)
	}
	if logDep.ResolvedConcrete == "" {
		t.Error("expected resolved concrete for LoggerInterface")
	}
}

func TestSymfonyClassesInSrcAreBoundWithTheirInterfaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "src", "Service", "Mailer.php")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<?php\nnamespace App\\Service;\nuse App\\Contract\\SendsMail;\nclass Mailer implements SendsMail {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ca := NewContainerAnalyzer(symbols.NewIndex(), dir, "symfony")
	ca.Analyze()

	for _, service := range []string{`App\Service\Mailer`, `App\Contract\SendsMail`} {
		if b := ca.LookupBinding(service); b == nil || b.Concrete != `App\Service\Mailer` {
			t.Errorf("%s is bound to the class in src/: %+v", service, b)
		}
	}
}

func TestSymfonyClassesBindTheirImportedInterfaces(t *testing.T) {
	ca := NewContainerAnalyzer(symbols.NewIndex(), "/tmp", "symfony")
	set := appliedIn("dev", ca.parseSymfonyClasses("/app/src/Mailer.php", "<?php\nnamespace App;\nuse Vendor\\Contracts\\MailerInterface;\nclass Mailer implements MailerInterface, Local {}\n"))
	for abstract, concrete := range map[string]string{`Vendor\Contracts\MailerInterface`: `App\Mailer`, `App\Local`: `App\Mailer`} {
		if b := set.bindings[abstract]; b == nil || b.Concrete != concrete {
			t.Errorf("%s: %+v", abstract, b)
		}
	}
}

func TestLaravelProviderBindingsFromTheTree(t *testing.T) {
	ca := NewContainerAnalyzer(symbols.NewIndex(), "/tmp", "laravel")
	set := applied(ca.parseLaravelProvider("/app/Providers/AppServiceProvider.php", `<?php
namespace App\Providers;
use App\Contracts\Mailer;
use App\Services\SmtpMailer;
class AppServiceProvider {
    public function register(): void {
        $this->app->bind(Mailer::class, SmtpMailer::class);
        $this->app
            ->singleton('payments', \App\Services\Stripe::class);
        $this->app->bind("reports", function ($app) { return new Reports(); });
        $other->bind('ignored', Foo::class);
        $this->app->bind($dynamic, Foo::class);
        $this->app->bind('lonely');
        $this -> app -> bind('spaced', SmtpMailer::class);
        $this->app->{$method}('dynamic', SmtpMailer::class);
        $this->app->bind(?, SmtpMailer::class);
        $this->app->bind($thing::class, SmtpMailer::class);
        $this->app->singleton(SmtpMailer::class);
        $this->app->bind('app.' . 'concat', SmtpMailer::class);
        $this->app->bind("app.$env", SmtpMailer::class);
    }
}
`))
	want := map[string]ServiceBinding{
		`App\Contracts\Mailer`:    {Abstract: `App\Contracts\Mailer`, Concrete: `App\Services\SmtpMailer`},
		"payments":                {Abstract: "payments", Concrete: `App\Services\Stripe`, Singleton: true},
		"reports":                 {Abstract: "reports", Concrete: "reports"},
		"spaced":                  {Abstract: "spaced", Concrete: `App\Services\SmtpMailer`},
		"lonely":                  {Abstract: "lonely", Concrete: "lonely"},
		`App\Services\SmtpMailer`: {Abstract: `App\Services\SmtpMailer`, Concrete: `App\Services\SmtpMailer`, Singleton: true},
	}
	for abstract, w := range want {
		b := set.bindings[abstract]
		if b == nil || b.Concrete != w.Concrete || b.Singleton != w.Singleton {
			t.Errorf("%s: %+v", abstract, b)
		}
	}
	if len(set.bindings) != len(want) {
		t.Errorf("only plain strings and class names are bound: %+v", set.bindings)
	}
	for _, abstract := range []string{"ignored", "dynamic"} {
		if set.bindings[abstract] != nil {
			t.Errorf("%s should not be bound", abstract)
		}
	}
}

func TestSymfonyPHPConfigFromTheTree(t *testing.T) {
	ca := NewContainerAnalyzer(symbols.NewIndex(), "/tmp", "symfony")
	set := appliedIn("dev", ca.parseSymfonyPHPConfigFile("/app/config/services.php", `<?php
use App\Mailer;
return static function ($c) {
    $s = $c->services();
    $s->set('app.mailer', Mailer::class);
    $s->set(Mailer::class);
    $s->alias('mailer', 'app.mailer');
    $s->alias('broken', $dynamic);
    $s->set($dynamic);
    $s->set();
    $s->set('app.' . 'concat', Mailer::class);
    $s->set("app.$env", Mailer::class);
    $c->parameters()->set('app.admin_email', 'a@b.c');
    $p = $c->parameters();
    $p->set('app.locale', 'en');
    $p->alias('app.alias', 'app.locale');
    $c->parameters()->set('app.one', 'a')->set('app.two', 'b');
    $p->set('app.three', 'c')->set('app.four', 'd');
    $s->set('app.first', Mailer::class)->set('app.second', Mailer::class);
    $c->$configurator()->set('app.dynamic', Mailer::class);
};
`))
	if b := set.bindings["app.mailer"]; b == nil || b.Concrete != `App\Mailer` || b.Definition.Start.Line != 4 {
		t.Errorf("app.mailer: %+v", b)
	}
	if b := set.bindings[`App\Mailer`]; b == nil || b.Concrete != `App\Mailer` {
		t.Errorf("Mailer: %+v", b)
	}
	if b := set.bindings["mailer"]; b == nil || b.Alias != "app.mailer" {
		t.Errorf("mailer: %+v", b)
	}
	if set.bindings["broken"] != nil {
		t.Error("an alias with no readable target is skipped")
	}
	for _, id := range []string{"app.first", "app.second"} {
		if b := set.bindings[id]; b == nil || b.Concrete != `App\Mailer` {
			t.Errorf("%s, set in a chain of services: %+v", id, b)
		}
	}
	if b := set.bindings["app.dynamic"]; b == nil {
		t.Error("a set() on a configurator named at run time isn't taken for the parameter bag")
	}
	if len(set.bindings) != 6 {
		t.Errorf("only plain-string services are registered, never parameters, chained or not: %+v", set.bindings)
	}
}

func TestSymfonyBindingsPointAtTheFileThatDefinesThem(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my app")
	yamlPath := filepath.Join(dir, "config", "services.yaml")
	classPath := filepath.Join(dir, "src", "Service", "Mailer.php")
	for path, content := range map[string]string{
		yamlPath:  "services:\n    Psr\\Log\\LoggerInterface:\n        class: App\\Log\\Logger\n",
		classPath: "<?php\nnamespace App\\Service;\nuse App\\Contract\\SendsMail;\nclass Mailer implements SendsMail {}\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ca := NewContainerAnalyzer(symbols.NewIndex(), dir, "symfony")
	ca.Analyze()

	for _, tc := range []struct{ service, file string }{
		{`Psr\Log\LoggerInterface`, yamlPath},
		{`App\Service\Mailer`, classPath},
		{`App\Contract\SendsMail`, classPath},
	} {
		b := ca.LookupBinding(tc.service)
		if b == nil {
			t.Errorf("no binding for %s", tc.service)
			continue
		}
		if want := symbols.PathToURI(tc.file); b.DefinitionURI != want {
			t.Errorf("%s is defined at %q, want %q", tc.service, b.DefinitionURI, want)
		}
	}
}

func TestSymfonyFilesAreReadWithTheIndexsGrammar(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		filepath.Join(dir, "config", "services.php"): `<?php
namespace App\Config;

#[Pinned] function pinned() {} use App\Billing\Notifier;

return static function ($container): void {
    $container->services()->set('app.notifier', Notifier::class);
};
`,
		filepath.Join(dir, "src", "Service", "Mailer.php"): `<?php
namespace App\Service;

#[Pinned] function pinned() {} use App\Contract\SendsMail;

class Mailer implements SendsMail {}
`,
	}
	idx := symbols.NewIndex()
	for path, source := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		symboltest.PinToPHP74(t, idx, symbols.PathToURI(path), source)
	}
	ca := NewContainerAnalyzer(idx, dir, "symfony")
	ca.Analyze()

	if b := ca.LookupBinding("app.notifier"); b == nil || b.Concrete != `App\Config\Notifier` {
		t.Errorf("app.notifier is bound to %+v, want the class PHP 7.4 reads, where the import is a comment", b)
	}
	if b := ca.LookupBinding(`App\Service\SendsMail`); b == nil || b.Concrete != `App\Service\Mailer` {
		t.Errorf("Mailer's interface is bound as %+v, want the name PHP 7.4 reads, where the import is a comment", b)
	}
}

func TestLaravelProvidersAreReadWithTheIndexsGrammar(t *testing.T) {
	const path = "/app/Providers/AppServiceProvider.php"
	const source = `<?php
namespace App\Providers;

#[Pinned] function pinned() {} use App\Billing\Notifier;

class AppServiceProvider {
    public function register(): void {
        $this->app->bind('notifier', Notifier::class);
    }
}
`
	idx := symbols.NewIndex()
	symboltest.PinToPHP74(t, idx, symbols.PathToURI(path), source)
	set := applied(NewContainerAnalyzer(idx, "/app", "laravel").parseLaravelProvider(path, source))
	if b := set.bindings["notifier"]; b == nil || b.Concrete != `App\Providers\Notifier` {
		t.Errorf("notifier is bound to %+v, want the class PHP 7.4 reads, where the import is a comment", b)
	}
}
