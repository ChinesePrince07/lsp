package analyzer

import (
	"fmt"
	"slices"
	"strings"
	"testing"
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
