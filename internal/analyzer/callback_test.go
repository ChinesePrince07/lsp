package analyzer

import (
	"fmt"
	"slices"
	"testing"
)

const callbackShop = `<?php
namespace App;

class Base {
    public function inherited() {}
}

class Shop extends Base {
    public function boot(Other $other) {
        add_action('init', array( $this, 'loaded' ));
        add_action('init', [self::class, 'loaded']);
        add_action('init', [$this, 'inherited']);
        add_action('init', [$other, 'loaded']);
        add_action('init', [Other::class, 'loaded']);
        add_action('init', ['App\Other', 'loaded']);
        add_action('init', [$unknown, 'loaded']);
        $x = $data['loaded'];
        $y = ['loaded', 'loaded'];
    }

    public function loaded() {}
}

class Other {
    public function loaded(): void {}
}
`

func callbackReferences(t *testing.T, needle string) []string {
	t.Helper()
	a, read := setupRenameAnalyzer(map[string]string{"file:///Shop.php": callbackShop})
	var got []string
	for _, l := range a.FindAllReferences("file:///Shop.php", callbackShop, positionOf(t, callbackShop, needle), read) {
		got = append(got, fmt.Sprintf("%d:%d-%d", l.Range.Start.Line, l.Range.Start.Character, l.Range.End.Character))
	}
	slices.Sort(got)
	return got
}

func TestReferencesOfAMethodIncludeTheCallableArraysThatNameIt(t *testing.T) {
	want := []string{"10:42-48", "20:20-26", "9:42-48"}
	if got := callbackReferences(t, "loaded() {}"); !slices.Equal(got, want) {
		t.Errorf("Shop::loaded's declaration and the callbacks on $this and self::class; never Other's, an unresolved receiver's, an array key or a list:\n got %v\nwant %v", got, want)
	}
	want = []string{"12:37-43", "13:43-49", "14:42-48", "24:20-26"}
	if got := callbackReferences(t, "loaded(): void"); !slices.Equal(got, want) {
		t.Errorf("Other::loaded's declaration and the callbacks on an Other:\n got %v\nwant %v", got, want)
	}
	want = []string{"11:36-45", "4:20-29"}
	if got := callbackReferences(t, "inherited']"); !slices.Equal(got, want) {
		t.Errorf("from the callback, the inherited method and the callback:\n got %v\nwant %v", got, want)
	}
}

func TestDefinitionOfACallableArraysMethodFollowsItsReceiver(t *testing.T) {
	a, _ := setupRenameAnalyzer(map[string]string{"file:///Shop.php": callbackShop})
	for needle, want := range map[string]int{"loaded' ));": 20, "inherited']": 4, "loaded']);\n        add_action('init', [Other": 24, "loaded']);\n        add_action('init', [$unknown": 24} {
		loc := a.FindDefinition("file:///Shop.php", callbackShop, positionOf(t, callbackShop, needle))
		if loc == nil || loc.Range.Start.Line != want {
			t.Errorf("%q: got %+v, want line %d", needle, loc, want)
		}
	}
	if loc := a.FindDefinition("file:///Shop.php", callbackShop, positionOf(t, callbackShop, "loaded']);\n        $x")); loc != nil {
		t.Errorf("a receiver that resolves to nothing names no method, got %+v", loc)
	}
}

func TestRenameOfAMethodRenamesTheCallableArraysThatNameIt(t *testing.T) {
	a, read := setupRenameAnalyzer(map[string]string{"file:///Shop.php": callbackShop})
	edit := a.Rename("file:///Shop.php", callbackShop, positionOf(t, callbackShop, "loaded' ));"), "ready", read)
	if edit == nil {
		t.Fatal("Shop::loaded can be renamed from its callback")
	}
	var got []string
	for _, e := range edit.Changes["file:///Shop.php"] {
		got = append(got, fmt.Sprintf("%d:%d-%d=%s", e.Range.Start.Line, e.Range.Start.Character, e.Range.End.Character, e.NewText))
	}
	slices.Sort(got)
	want := []string{"10:42-48=ready", "20:20-26=ready", "9:42-48=ready"}
	if !slices.Equal(got, want) {
		t.Errorf("only the name inside the quotes is renamed:\n got %v\nwant %v", got, want)
	}
}

func TestADestructuringPatternIsNoCallableArray(t *testing.T) {
	src := "<?php\nnamespace App;\nclass Shop {\n    public function boot($pair) {\n        [$other, 'loaded'] = $pair;\n    }\n    public function loaded() {}\n}\n"
	a, _ := setupRenameAnalyzer(map[string]string{"file:///Shop.php": src})
	if loc := a.FindDefinition("file:///Shop.php", src, positionOf(t, src, "loaded'] =")); loc != nil {
		t.Errorf("a string in a destructuring pattern names no method, got %+v", loc)
	}
}
