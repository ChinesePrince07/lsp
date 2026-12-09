package analyzer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func referencesIn(t *testing.T, sources map[string]string, uri, needle string) []string {
	t.Helper()
	a, read := setupRenameAnalyzer(sources)
	var got []string
	for _, l := range a.FindAllReferences(uri, sources[uri], positionOf(t, sources[uri], needle), read) {
		got = append(got, fmt.Sprintf("%s:%d:%d-%d", strings.TrimPrefix(l.URI, "file:///"), l.Range.Start.Line, l.Range.Start.Character, l.Range.End.Character))
	}
	slices.Sort(got)
	return got
}

const roomInItsOwnNamespace = `<?php
namespace App\Room;

class Room {}
`

const roomByQualifiedNames = `<?php
namespace App;

use App\Room\Room;

function rooms(\App\Room\Room $a, Room\Room $b): Room
{
    return new \App\Room\Room();
}
`

func TestReferencesOfAClassSkipItsNamespacesName(t *testing.T) {
	sources := map[string]string{"file:///Room.php": roomInItsOwnNamespace, "file:///rooms.php": roomByQualifiedNames}
	got := referencesIn(t, sources, "file:///Room.php", "Room {}")
	want := []string{"Room.php:3:6-10", "rooms.php:3:13-17", "rooms.php:5:25-29", "rooms.php:5:39-43", "rooms.php:5:49-53", "rooms.php:7:25-29"}
	if !slices.Equal(got, want) {
		t.Errorf("each name of App\\Room\\Room ends in the class, never in its namespace's segment of the same spelling, and the namespace declaration is not a reference:\n got %v\nwant %v", got, want)
	}
	if got := renamedAt(t, sources, "file:///Room.php", "Room {}", "Hall"); !slices.Equal(got, []string{"Room.php:3:6", "rooms.php:3:13", "rooms.php:5:25", "rooms.php:5:39", "rooms.php:5:49", "rooms.php:7:25"}) {
		t.Errorf("renaming the class leaves the namespace App\\Room alone: %v", got)
	}
}

const membersNamedLikeKeywords = `<?php
namespace App;

class Box
{
    public $class;
    public $namespace;

    public static function new(): static { return new static(); }

    public function use(?Box $other): ?Box
    {
        $f = function () use ($other) { return $other; };
        $this->class = $other?->class;
        return $other?->use($this) ?? $this->namespace;
    }
}

function pack(Box $b): string
{
    return Box::new()->use(other: $b)->class . "{$b->use($b)->class}";
}
`

func TestOccurrencesOfMembersNamedLikeKeywords(t *testing.T) {
	sources := map[string]string{"file:///Box.php": membersNamedLikeKeywords}
	for _, c := range []struct {
		needle string
		want   []string
	}{
		{"new(): static", []string{"Box.php:20:16-19", "Box.php:8:27-30"}},
		{"use(?Box", []string{"Box.php:10:20-23", "Box.php:14:24-27", "Box.php:20:23-26", "Box.php:20:53-56"}},
		{"$class;", []string{"Box.php:13:15-20", "Box.php:13:32-37", "Box.php:20:39-44", "Box.php:20:62-67", "Box.php:5:11-17"}},
		{"$namespace;", []string{"Box.php:14:45-54", "Box.php:6:11-21"}},
	} {
		if got := referencesIn(t, sources, "file:///Box.php", c.needle); !slices.Equal(got, c.want) {
			t.Errorf("references of %q, a member named like a keyword, at its declaration and after ->, ?-> and ::, inside a string too, never the keyword new, static or a closure's use:\n got %v\nwant %v", c.needle, got, c.want)
		}
	}
}

const keywordNamedDeclarations = `<?php
namespace App;

class Order
{
    const NEW = 'new', STATIC = 'static';

    public static function &new(): array { static $all = []; return $all; }

    public function states(): array
    {
        return [self::NEW, static::STATIC, self::new()];
    }
}
`

func TestHighlightsOfKeywordNamedDeclarations(t *testing.T) {
	a, _ := setupRenameAnalyzer(map[string]string{"file:///Order.php": keywordNamedDeclarations})
	for _, c := range []struct {
		needle string
		want   []highlightAt
	}{
		{"NEW, static", []highlightAt{{5, 10, write}, {11, 22, text}}},
		{"STATIC, self", []highlightAt{{5, 23, write}, {11, 35, text}}},
		{"new()]", []highlightAt{{7, 28, write}, {11, 49, text}}},
	} {
		var got []highlightAt
		for _, h := range a.GetDocumentHighlights("file:///Order.php", keywordNamedDeclarations, positionOf(t, keywordNamedDeclarations, c.needle)) {
			got = append(got, highlightAt{h.Range.Start.Line, h.Range.Start.Character, h.Kind})
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q is declared with a keyword's spelling, in a constant list or after function &:\n got %v\nwant %v", c.needle, got, c.want)
		}
	}
}

func TestHighlightsSkipTheSetOfAsymmetricVisibility(t *testing.T) {
	src := "<?php\nnamespace App;\nfunction set(): void {}\nclass Point {\n    public private(set) int $x = 0;\n}\nset();\n"
	a, _ := setupRenameAnalyzer(map[string]string{"file:///point.php": src})
	var got []highlightAt
	for _, h := range a.GetDocumentHighlights("file:///point.php", src, positionOf(t, src, "set();")) {
		got = append(got, highlightAt{h.Range.Start.Line, h.Range.Start.Character, h.Kind})
	}
	if want := []highlightAt{{2, 9, write}, {6, 0, text}}; !slices.Equal(got, want) {
		t.Errorf("private(set) is a modifier, not a call of set():\n got %v\nwant %v", got, want)
	}
}

func TestMentionsReadsTheLastSegmentOfAQualifiedName(t *testing.T) {
	room := &symbols.Symbol{Name: "Room", Kind: symbols.KindClass}
	for _, c := range []struct {
		src  string
		want bool
	}{
		{"<?php\nuse App\\Room\\Desk;\n", false},
		{"<?php\nuse App\\Room\\Room;\n", true},
		{"<?php\n$r = new \\App\\Room();\n", true},
		{"<?php\n$r = new namespace\\Room();\n", true},
		{"<?php\n$r = `ls Room`;\n", false},
	} {
		if got := mentions(c.src, room); got != c.want {
			t.Errorf("mentions(%q, Room) = %v, want %v", c.src, got, c.want)
		}
	}
}
