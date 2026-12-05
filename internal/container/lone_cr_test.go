package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestAPHPServicesConfigWithLoneCRsDefinesItsServicesOnTheirLines(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.php", "<?php\rreturn static function ($c) {\r    $c->services()->set('app.mailer', 'App\\Mailer');\r};\r")
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	ca.Analyze()
	if b := ca.LookupBinding("app.mailer"); b == nil || b.Definition.Start.Line != 2 {
		t.Fatalf("app.mailer is defined on the config's third line: %+v", b)
	}
}

func TestAYAMLServicesConfigWithLoneCRsDefinesItsServicesOnTheirLines(t *testing.T) {
	root := t.TempDir()
	yaml := writeProjectFile(t, root, "config/services.yaml", "services:\r    app.smtp:\r        class: App\\Smtp\r")
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	ca.Analyze()
	if b := ca.LookupBinding("app.smtp"); b == nil || b.Definition.Start.Line != 1 {
		t.Fatalf("app.smtp is defined on the config's second line: %+v", b)
	}
	writeProjectFile(t, root, "config/services.yaml", "services:\r\r    app.smtp:\r        class: App\\Smtp\r")
	if err := ca.Update(yaml); err != nil {
		t.Fatal(err)
	}
	if b := ca.LookupBinding("app.smtp"); b == nil || b.Definition.Start.Line != 2 {
		t.Fatalf("app.smtp is defined on the re-read config's third line: %+v", b)
	}
}
