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
