package inlayhint

import (
	"slices"
	"testing"
)

// Two classes share a short name in different namespaces; each block of the
// file imports its own, so hints in a block must come from that block's class.
const blockClasses = `<?php
namespace X;
class Dep { public function run(int $alpha, int $beta): int { return 0; } public function make(): Made { return new Made(); } }
class Made {}
namespace Y;
class Dep { public function run(int $gamma, int $delta): int { return 0; } public function make(): Built { return new Built(); } }
class Built {}
`

func TestInlayHintsResolveClassesThroughTheNamespaceBlock(t *testing.T) {
	for name, source := range map[string]string{
		"unbraced": `<?php
namespace A;
use X\Dep;
function a(Dep $d) {
    $d->run(1, 2);
    $made = $d->make();
    (new Dep())->run(3, 4);
}

namespace B;
use Y\Dep;
function b(Dep $d) {
    $d->run(5, 6);
    $made = $d->make();
    (new Dep())->run(7, 8);
}
`,
		"braced": `<?php
namespace A {
use X\Dep;
function a(Dep $d) {
    $d->run(1, 2);
    $made = $d->make();
    (new Dep())->run(3, 4);
}
}

namespace B {
use Y\Dep;
function b(Dep $d) {
    $d->run(5, 6);
    $made = $d->make();
    (new Dep())->run(7, 8);
}
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			p := setupProvider(t, "file:///deps.php", blockClasses, "file:///blocks.php", source)
			cfg := allCfg()
			cfg.SuppressSingleParam = false
			var got []string
			for _, h := range p.GetInlayHints("file:///blocks.php", source, cfg) {
				got = append(got, h.Label)
			}
			want := []string{"alpha:", "beta:", ": Made", "alpha:", "beta:", "gamma:", "delta:", ": Built", "gamma:", "delta:"}
			if !slices.Equal(got, want) {
				t.Errorf("hints = %v, want %v", got, want)
			}
		})
	}
}
