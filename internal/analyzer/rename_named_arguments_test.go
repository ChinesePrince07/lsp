package analyzer

import (
	"sort"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// renamed applies the rename at marker in uri to every file of sources and
// returns the files it changed.
func renamed(t *testing.T, sources map[string]string, uri, marker, newName string) map[string]string {
	t.Helper()
	a, read := setupRenameAnalyzer(sources)
	edit := a.Rename(uri, sources[uri], positionOf(t, sources[uri], marker), newName, read)
	if edit == nil {
		t.Fatalf("no rename at %q", marker)
	}
	out := map[string]string{}
	for u, edits := range edit.Changes {
		out[u] = applyEdits(sources[u], edits)
	}
	return out
}

func applyEdits(src string, edits []protocol.TextEdit) string {
	lines := ast.NewLines(src)
	offset := func(p protocol.Position) int {
		off, _ := lines.Offset(p.Line, p.Character, len(src))
		return int(off)
	}
	type span struct {
		start, end int
		text       string
	}
	spans := make([]span, 0, len(edits))
	for _, e := range edits {
		spans = append(spans, span{offset(e.Range.Start), offset(e.Range.End), e.NewText})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start > spans[j].start })
	for _, s := range spans {
		src = src[:s.start] + s.text + src[s.end:]
	}
	return src
}

const namedPlot = `<?php
namespace App;

class Plot {
    public function __construct(public float $area) {}

    public static function make(float $area): static { return new static(area: $area); }

    public function copy(): self { return new self(area: $this->area); }

    public function scale(int $factor): void {}

    public function times(int ...$factor): void {}
}

class Field extends Plot {
    public function __construct(float $area) { parent::__construct(area: $area); }
}

class Lot extends Plot {}

class Other {
    public function __construct(public float $area) {}

    public function scale(int $factor): void {}
}
`

const namedCalls = `<?php
namespace App;

function run(Plot $plot, Other $other, $unknown) {
    new Plot(area: 2.0);
    new Lot(area: 3.0);
    new Field(area: 4.0);
    new Other(area: 5.0);
    $unknown->build(area: 6.0);
    $plot->scale(factor: 2);
    $other->scale(factor: 2);
    $plot->times(factor: 2);
    $area = 1.0;
    echo compact('area');
}
`

func TestRenamingAPromotedPropertyRenamesTheNamedArgumentsThatPassIt(t *testing.T) {
	got := renamed(t, map[string]string{"file:///Plot.php": namedPlot, "file:///run.php": namedCalls}, "file:///Plot.php", "$area) {}\n\n    public static", "$size")

	wantCalls := strings.NewReplacer(
		"new Plot(area:", "new Plot(size:",
		"new Lot(area:", "new Lot(size:",
	).Replace(namedCalls)
	if got["file:///run.php"] != wantCalls {
		t.Errorf("calls:\n got %s\nwant %s", got["file:///run.php"], wantCalls)
	}
	plot := got["file:///Plot.php"]
	for _, want := range []string{
		"__construct(public float $size) {}\n\n    public static",
		"new static(size: $area)",
		"new self(size: $this->size)",
		"parent::__construct(size: $area)",
		"class Other {\n    public function __construct(public float $area) {}",
	} {
		if !strings.Contains(plot, want) {
			t.Errorf("Plot.php lacks %q:\n%s", want, plot)
		}
	}
}

func TestRenamingAMethodParameterRenamesTheNamedArgumentsThatPassIt(t *testing.T) {
	got := renamed(t, map[string]string{"file:///Plot.php": namedPlot, "file:///run.php": namedCalls}, "file:///Plot.php", "$factor): void {}\n\n    public function times", "$by")

	if want := "    public function scale(int $by): void {}\n\n    public function times"; !strings.Contains(got["file:///Plot.php"], want) {
		t.Errorf("the parameter is renamed:\n%s", got["file:///Plot.php"])
	}
	wantCalls := strings.Replace(namedCalls, "$plot->scale(factor:", "$plot->scale(by:", 1)
	if got["file:///run.php"] != wantCalls {
		t.Errorf("calls:\n got %s\nwant %s", got["file:///run.php"], wantCalls)
	}
}

func TestRenamingAFunctionParameterRenamesTheNamedArgumentsThatPassIt(t *testing.T) {
	sources := map[string]string{
		"file:///f.php": "<?php\nnamespace A;\nfunction scale(int $factor) { return scale(factor: $factor - 1); }\n",
		"file:///g.php": "<?php\nnamespace B;\nfunction scale(int $factor) {}\n",
		"file:///h.php": "<?php\nnamespace A;\nscale(factor: 1);\n\\A\\scale(factor: 2);\n\\B\\scale(factor: 3);\n$fn = fn (int $factor) => 1;\n$fn(factor: 4);\n",
	}
	got := renamed(t, sources, "file:///f.php", "$factor)", "by")
	if want := "<?php\nnamespace A;\nfunction scale(int $by) { return scale(by: $by - 1); }\n"; got["file:///f.php"] != want {
		t.Errorf("f.php:\n got %s\nwant %s", got["file:///f.php"], want)
	}
	if want := "<?php\nnamespace A;\nscale(by: 1);\n\\A\\scale(by: 2);\n\\B\\scale(factor: 3);\n$fn = fn (int $factor) => 1;\n$fn(factor: 4);\n"; got["file:///h.php"] != want {
		t.Errorf("h.php:\n got %s\nwant %s", got["file:///h.php"], want)
	}
	if _, changed := got["file:///g.php"]; changed {
		t.Errorf("B\\scale's file changed: %s", got["file:///g.php"])
	}
}

func TestRenamingAClosureOrVariadicParameterLeavesNamedArgumentsAlone(t *testing.T) {
	sources := map[string]string{"file:///Plot.php": namedPlot, "file:///run.php": namedCalls}
	got := renamed(t, sources, "file:///Plot.php", "$factor): void {}\n}\n\nclass Field", "$by")
	if _, changed := got["file:///run.php"]; changed {
		t.Errorf("a variadic parameter's named arguments were renamed:\n%s", got["file:///run.php"])
	}

	closure := "<?php\n$fn = function (int $factor) { return $factor; };\n$fn(factor: 1);\n"
	got = renamed(t, map[string]string{"file:///c.php": closure}, "file:///c.php", "$factor)", "$by")
	if want := "<?php\n$fn = function (int $by) { return $by; };\n$fn(factor: 1);\n"; got["file:///c.php"] != want {
		t.Errorf("closure:\n got %s\nwant %s", got["file:///c.php"], want)
	}
}

func TestRenamingAParameterFindsItsOwnMethodBesideANestedOneOfTheSameName(t *testing.T) {
	source := "<?php\nclass Outer {\n    public function run(int $x) {\n        return new class { public function run(int $x) {} };\n    }\n}\n(new Outer())->run(x: 1);\n"
	got := renamed(t, map[string]string{"file:///o.php": source}, "file:///o.php", "$x) {\n", "$y")
	want := "<?php\nclass Outer {\n    public function run(int $y) {\n        return new class { public function run(int $x) {} };\n    }\n}\n(new Outer())->run(y: 1);\n"
	if got["file:///o.php"] != want {
		t.Errorf("\n got %s\nwant %s", got["file:///o.php"], want)
	}
}
