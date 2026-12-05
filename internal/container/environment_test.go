package container

import (
	"maps"
	"testing"
)

const sendmailMailer = "<?php\nnamespace App\\Mail;\nuse App\\Contract\\MailerInterface;\nclass ASendmailMailer implements MailerInterface {}\n"

func withEnvironment(dotenv string, files map[string]string) map[string]string {
	files = maps.Clone(files)
	if dotenv != "" {
		files[".env"] = dotenv
	}
	return files
}

func TestAsAliasWhenFollowsTheEnvironment(t *testing.T) {
	for name, tc := range map[string]struct {
		dotenv string
		attr   string
		bound  bool
	}{
		"named when, default dev":         {"", "#[AsAlias(MailerInterface::class, when: 'dev')]", true},
		"named when, another env":         {"", "#[AsAlias(MailerInterface::class, when: 'test')]", false},
		"positional when":                 {"", "#[AsAlias(MailerInterface::class, false, 'dev')]", true},
		"a list including the env":        {"", "#[AsAlias(MailerInterface::class, when: ['dev', 'prod'])]", true},
		"a list from .env":                {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: ['dev', 'test'])]", false},
		"the env from .env":               {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: ['dev', 'prod'])]", true},
		"an empty list":                   {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: [])]", true},
		"a when that isn't a literal":     {"", "#[AsAlias(MailerInterface::class, when: self::ENVS)]", false},
		"an env that can't be told":       {"APP_ENV=${DEPLOY_ENV}\n", "#[AsAlias(MailerInterface::class, when: 'dev')]", false},
		"no when, env that can't be told": {"APP_ENV=${DEPLOY_ENV}\n", "#[AsAlias(MailerInterface::class)]", true},
	} {
		t.Run(name, func(t *testing.T) {
			ca, _ := symfonyProject(t, withEnvironment(tc.dotenv, map[string]string{
				"src/Mail/ASendmailMailer.php": sendmailMailer,
				"src/Mail/SmtpMailer.php":      smtpMailerWith + tc.attr + "\nclass SmtpMailer implements MailerInterface {}\n",
			}))
			want := `App\Mail\ASendmailMailer`
			if tc.bound {
				want = `App\Mail\SmtpMailer`
			}
			if got := resolvedConcrete(ca, `App\Contract\MailerInterface`); got != want {
				t.Errorf("MailerInterface resolves to %q, want %q", got, want)
			}
		})
	}
}

func TestWhenAttributesRegisterAClassOnlyInTheirEnvironments(t *testing.T) {
	const header = "<?php\nnamespace App\\Mail;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\When;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\WhenNot;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\AsAlias;\nuse App\\Contract\\MailerInterface;\n"
	for name, tc := range map[string]struct {
		dotenv string
		attrs  string
		bound  bool
	}{
		"no attribute":                {"", "", true},
		"When another env":            {"", "#[When('prod')]", false},
		"When the env":                {"APP_ENV=prod\n", "#[When(env: 'prod')]", true},
		"one of several When":         {"", "#[When('prod')]\n#[When('dev')]", true},
		"WhenNot the env":             {"", "#[WhenNot('dev')]", false},
		"WhenNot another env":         {"APP_ENV=prod\n", "#[WhenNot('dev')]", true},
		"When and WhenNot":            {"", "#[When('dev')]\n#[WhenNot('prod')]", false},
		"a When that isn't a literal": {"", "#[When(self::ENV)]", false},
		"another library's When":      {"", "#[\\App\\Attribute\\When('prod')]", true},
		"fully qualified When":        {"", "#[\\Symfony\\Component\\DependencyInjection\\Attribute\\When('prod')]", false},
		"an env that can't be told":   {"APP_ENV=${DEPLOY_ENV}\n", "#[When('dev')]", false},
	} {
		t.Run(name, func(t *testing.T) {
			ca, _ := symfonyProject(t, withEnvironment(tc.dotenv, map[string]string{
				"src/Mail/SmtpMailer.php": header + tc.attrs + "\n#[AsAlias(id: 'app.mailer')]\nclass SmtpMailer implements MailerInterface {}\nclass Unconditional {}\n",
			}))
			if ca.LookupBinding(`App\Mail\Unconditional`) == nil {
				t.Error("a class without attributes in the same file is bound")
			}
			if got := ca.LookupBinding(`App\Mail\SmtpMailer`) != nil; got != tc.bound {
				t.Errorf("SmtpMailer bound = %v, want %v", got, tc.bound)
			}
			if got := ca.LookupBinding("app.mailer") != nil; got != tc.bound {
				t.Errorf("its #[AsAlias] bound = %v, want %v", got, tc.bound)
			}
			want := ""
			if tc.bound {
				want = `App\Mail\SmtpMailer`
			}
			if got := resolvedConcrete(ca, `App\Contract\MailerInterface`); got != want {
				t.Errorf("MailerInterface resolves to %q, want %q", got, want)
			}
		})
	}
}

func TestServicesYAMLWhenBlocksApplyInTheirEnvironment(t *testing.T) {
	const services = `parameters:
    locale: en
services:
    app.mailer:
        class: App\Mail\SmtpMailer
when@dev:
    parameters:
        debug: true
    services:
        app.mailer:
            class: App\Mail\DebugMailer
        app.profiler:
            class: App\Profiler
when@prod:
    services:
        app.cache:
            class: App\Cache
"when@test":
    services:
        app.mailer: '@app.null_mailer'
`
	for env, want := range map[string]map[string]string{
		"":     {"app.mailer": `App\Mail\DebugMailer`, "app.profiler": `App\Profiler`, "app.cache": ""},
		"prod": {"app.mailer": `App\Mail\SmtpMailer`, "app.profiler": "", "app.cache": `App\Cache`},
		"test": {"app.mailer": "app.null_mailer", "app.profiler": "", "app.cache": ""},
	} {
		t.Run(env, func(t *testing.T) {
			dotenv := ""
			if env != "" {
				dotenv = "APP_ENV=" + env + "\n"
			}
			ca, _ := symfonyProject(t, withEnvironment(dotenv, map[string]string{"config/services.yaml": services}))
			for id, concrete := range want {
				if got := resolvedConcrete(ca, id); got != concrete {
					t.Errorf("%s resolves to %q, want %q", id, got, concrete)
				}
			}
		})
	}
}

func TestPHPConfigOfAnotherEnvironmentIsNotRead(t *testing.T) {
	const preamble = "<?php\nnamespace Symfony\\Component\\DependencyInjection\\Loader\\Configurator;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\When;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\WhenNot;\n"
	set := func(id string) string {
		return "    $c->services()->set('" + id + "', 'App\\\\Service');\n"
	}
	ca, _ := symfonyProject(t, map[string]string{
		"config/services.php":           preamble + "return function (ContainerConfigurator $c) {\n" + set("app.always") + "};\n",
		"config/services_dev.php":       preamble + "return function (ContainerConfigurator $c) {\n" + set("app.services_dev") + "};\n",
		"config/services_prod.php":      preamble + "return function (ContainerConfigurator $c) {\n" + set("app.services_prod") + "};\n",
		"config/packages/mail.php":      preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages") + "};\n",
		"config/packages/dev/mail.php":  preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages_dev") + "};\n",
		"config/packages/prod/mail.php": preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages_prod") + "};\n",
		"config/packages/when_prod.php": preamble + "return #[When('prod')] function (ContainerConfigurator $c) {\n" + set("app.when_prod") + "};\n",
		"config/packages/when_dev.php":  preamble + "return #[When(env: 'dev')] static fn (ContainerConfigurator $c) =>\n" + set("app.when_dev") + ";\n",
		"config/packages/not_dev.php":   preamble + "return #[WhenNot('dev')] function (ContainerConfigurator $c) {\n" + set("app.not_dev") + "};\n",
		"config/packages/dev/prod.php":  preamble + "return #[When('prod')] function (ContainerConfigurator $c) {\n" + set("app.dev_and_prod") + "};\n",
	})
	for id, bound := range map[string]bool{
		"app.always":        true,
		"app.services_dev":  true,
		"app.services_prod": false,
		"app.packages":      true,
		"app.packages_dev":  true,
		"app.packages_prod": false,
		"app.when_prod":     false,
		"app.when_dev":      true,
		"app.not_dev":       false,
		"app.dev_and_prod":  false,
	} {
		if got := ca.LookupBinding(id) != nil; got != bound {
			t.Errorf("%s bound = %v, want %v", id, got, bound)
		}
	}
}

func TestChangingADotenvFileRebuildsForTheNewEnvironment(t *testing.T) {
	ca, root := symfonyProject(t, map[string]string{
		".env":                    "APP_ENV=dev\n",
		"src/Mail/SmtpMailer.php": smtpMailerWith + "#[AsAlias(id: 'app.mailer', when: 'prod')]\nclass SmtpMailer {}\n",
	})
	if ca.LookupBinding("app.mailer") != nil {
		t.Fatal("the prod alias is not bound in dev")
	}
	nested := writeProjectFile(t, root, "src/.env.local", "APP_ENV=prod\n")
	if err := ca.Update(nested); err != nil {
		t.Fatal(err)
	}
	if ca.LookupBinding("app.mailer") != nil {
		t.Error("a .env.local outside the project root changes nothing")
	}
	local := writeProjectFile(t, root, ".env.local", "APP_ENV=prod\n")
	if err := ca.Update(local); err != nil {
		t.Fatal(err)
	}
	if ca.LookupBinding("app.mailer") == nil {
		t.Error("the prod alias is bound once .env.local selects prod")
	}
}
