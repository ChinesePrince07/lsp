package checks

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestExtensionGuardsCover(t *testing.T) {
	g := newFileSyntax(`<?php
if ( ! extension_loaded( 'imagick' ) || ! class_exists( 'ImagickPixel', false ) ) { return; }
if ( EXTENSION_LOADED( "ssh2" ) ) {}
if ( function_exists( 'apcu_fetch' ) && class_exists( '\Redis' ) ) {}
if ( extension_loaded( 'gd' ) ) {}
`, token.Latest).extensionGuards()
	for _, name := range []string{"Imagick", "ImagickPixel", "ImagickDraw", "\\Imagick", "ssh2_connect", "SSH2_exec", "apcu_fetch", "Redis", "redis", "gd_info", "gdImage"} {
		if !g.covers(name) {
			t.Errorf("%s should be covered", name)
		}
	}
	for _, name := range []string{"Gdpr", "Imagickish", "apcu_store", "RedisArray", "ssh2connect", "Missing"} {
		if g.covers(name) {
			t.Errorf("%s should not be covered", name)
		}
	}
}

// WordPress: the Imagick editor checks extension_loaded('imagick') in one
// method and uses Imagick everywhere else.
const guardedImagickSource = `<?php
class WP_Image_Editor_Imagick {
    public static function test( $args = array() ) {
        if ( ! extension_loaded( 'imagick' ) || ! class_exists( 'Imagick', false ) ) {
            return false;
        }
        return true;
    }
    public function load() {
        $this->image = new Imagick();
        $pixel = new ImagickPixel( '#fff' );
        $formats = Imagick::queryFormats( 'WEBP' );
        if ( $e instanceof ImagickException ) {}
        $link = ssh2_connect( 'host' );
        $other = new NotAnExtensionClass();
    }
}
`

func TestUnknownSymbolsSkipGuardedExtensionNames(t *testing.T) {
	file := parser.ParseFile(guardedImagickSource, token.Latest)
	idx := symbols.NewIndex()
	idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: "7.4"})
	var got []string
	for _, f := range (&UnknownClassRule{}).Check(file, guardedImagickSource, idx) {
		got = append(got, f.Message)
	}
	for _, f := range (&UnknownFunctionRule{}).Check(file, guardedImagickSource, idx) {
		got = append(got, f.Message)
	}
	// ssh2_connect() isn't guarded in this file, but it's a PHP builtin from
	// an extension the project doesn't have: builtin-unavailable reports it,
	// once, rather than unknown-function.
	for _, f := range (&BuiltinUnavailableRule{PHPVersion: "7.4"}).Check(file, guardedImagickSource, idx) {
		got = append(got, f.Message)
	}
	want := []string{"Unknown class 'NotAnExtensionClass'", "Function 'ssh2_connect' requires ext-ssh2"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtensionGuardsComeFromCalls(t *testing.T) {
	g := newFileSyntax(`<?php
namespace App;
if (!\function_exists(u::class) && class_exists(\Vendor\Thing::class) && Foo::class_exists('Method')) {}
// extension_loaded('commented');
$s = "class_exists('Quoted')";
interface_exists($dynamic); trait_exists(Other::CONSTANT); enum_exists($x::class); class_exists('');
`, token.Latest).extensionGuards()
	for _, name := range []string{"u", "Vendor\\Thing"} {
		if !g.covers(name) {
			t.Errorf("%s should be covered", name)
		}
	}
	for _, name := range []string{"Method", "commented", "Quoted", "Other", "x"} {
		if g.covers(name) {
			t.Errorf("%s should not be covered", name)
		}
	}
}

func TestExtensionGuardsAreReadOncePerFile(t *testing.T) {
	syntax := newFileSyntax("<?php\nif (extension_loaded('gd')) {}\n", token.Latest)
	syntax.extensionGuards()
	kept := syntax.guards
	if g := syntax.extensionGuards(); kept == nil || syntax.guards != kept || !g.covers("gd_info") {
		t.Errorf("the guards were read again or lost: %+v", g)
	}
}
