package analyzer

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const roomSource = `<?php
namespace App;
class Room {
    public $area;
    const SIZE = 1;
    public function area(): int { return 1; }
}
function use_room(Room $room) {
    $room->AREA();
    $room->area;
    Room::SIZE;
    Room::size;
}
`

func roomAnalyzer() *Analyzer {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Room.php", roomSource)
	return NewAnalyzer(idx, nil)
}

func TestDefinitionOfAMethodCalledInAnotherCase(t *testing.T) {
	a := roomAnalyzer()
	for _, tc := range []struct {
		line, word string
		want       int
	}{
		{"$room->AREA()", "AREA", 5},
		{"$room->area;", "area", 3},
		{"Room::SIZE", "SIZE", 4},
	} {
		loc := a.FindDefinition("file:///app/Room.php", roomSource, charPosOf(t, roomSource, tc.word, tc.line))
		if loc == nil || loc.Range.Start.Line != tc.want {
			t.Errorf("definition of %s opens line %d, got %+v", tc.line, tc.want, loc)
		}
	}
	if loc := a.FindDefinition("file:///app/Room.php", roomSource, charPosOf(t, roomSource, "size", "Room::size")); loc != nil {
		t.Errorf("a constant matches only in its own case, got %+v", loc)
	}
}

func TestHighlightsOfAMethodIgnoreCase(t *testing.T) {
	a := roomAnalyzer()
	var lines []int
	for _, h := range a.GetDocumentHighlights("file:///app/Room.php", roomSource, charPosOf(t, roomSource, "AREA", "$room->AREA()")) {
		lines = append(lines, h.Range.Start.Line)
	}
	slices.Sort(lines)
	if !slices.Equal(lines, []int{5, 8}) {
		t.Errorf("the method's declaration and its call in another case are highlighted, not the property: lines %v", lines)
	}
	var decl protocol.DocumentHighlightKind
	for _, h := range a.GetDocumentHighlights("file:///app/Room.php", roomSource, charPosOf(t, roomSource, "AREA", "$room->AREA()")) {
		if h.Range.Start.Line == 5 {
			decl = h.Kind
		}
	}
	if decl != protocol.DocumentHighlightKindWrite {
		t.Errorf("the declaration is the write, got %v", decl)
	}
}

func TestHighlightsOfAClassIgnoreCase(t *testing.T) {
	source := roomSource + "$r = new ROOM();\n"
	a := roomAnalyzer()
	var lines []int
	for _, h := range a.GetDocumentHighlights("file:///app/Room.php", source, charPosOf(t, source, "Room", "function use_room")) {
		lines = append(lines, h.Range.Start.Line)
	}
	slices.Sort(lines)
	if !slices.Equal(lines, []int{2, 7, 10, 11, 13}) {
		t.Errorf("the class's declaration and every use in any case are highlighted: lines %v", lines)
	}
}

func TestDefinitionOfAClassWrittenInAnotherCase(t *testing.T) {
	source := roomSource + "$r = new ROOM();\nroom::SIZE;\n"
	a := roomAnalyzer()
	for _, line := range []string{"new ROOM()", "room::SIZE"} {
		word := "ROOM"
		if line == "room::SIZE" {
			word = "room"
		}
		if loc := a.FindDefinition("file:///app/use.php", source, charPosOf(t, source, word, line)); loc == nil || loc.Range.Start.Line != 2 {
			t.Errorf("definition of %s opens class Room, got %+v", line, loc)
		}
	}
	if loc := a.FindDefinition("file:///app/use.php", source, charPosOf(t, source, "SIZE", "room::SIZE")); loc == nil || loc.Range.Start.Line != 4 {
		t.Errorf("a constant on a class written in another case resolves, got %+v", loc)
	}
}

func highlightLines(a *Analyzer, uri, source string, pos protocol.Position) []int {
	var lines []int
	for _, h := range a.GetDocumentHighlights(uri, source, pos) {
		lines = append(lines, h.Range.Start.Line)
	}
	slices.Sort(lines)
	return lines
}

func TestHighlightsOfAClassSkipMembersAndFunctionsOfTheSameName(t *testing.T) {
	source := roomSource + "$room->room;\nRoom::ROOM;\nfunction room() {}\nfunction &ROOM() {}\n"
	got := highlightLines(roomAnalyzer(), "file:///app/Room.php", source, charPosOf(t, source, "Room", "function use_room"))
	if want := []int{2, 7, 10, 11, 14}; !slices.Equal(got, want) {
		t.Errorf("a property, a constant and functions named like the class, by reference or not, are not highlighted: lines %v, want %v", got, want)
	}
}

func TestHighlightsOfAClassInASnippetWithoutAnOpenTag(t *testing.T) {
	source := "Room::SIZE;\n$r = new Room();\n"
	got := highlightLines(roomAnalyzer(), "file:///app/snippet.php", source, protocol.Position{Line: 1, Character: 13})
	if want := []int{0, 1}; !slices.Equal(got, want) {
		t.Errorf("the class at the very start of a snippet is highlighted with the other use: lines %v, want %v", got, want)
	}
}

func TestHighlightsOfAConstantMatchItsCaseAndSkipCallsAndProperties(t *testing.T) {
	source := `<?php
namespace App;
class Room {
    const SIZE = 1;
    public function area(): int { return self::SIZE; }
}
function use_room(Room $room) {
    Room::SIZE;
    Room::size;
    $room->SIZE;
    SIZE();
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Room.php", source)
	got := highlightLines(NewAnalyzer(idx, nil), "file:///app/Room.php", source, charPosOf(t, source, "SIZE", "Room::SIZE"))
	if want := []int{3, 4, 7}; !slices.Equal(got, want) {
		t.Errorf("the constant's declaration and uses in its own case are highlighted: lines %v, want %v", got, want)
	}
}

const roomFetchSource = `<?php
namespace App;
class Box {}
class Room {
    public $area;
    public function area(): Box { return new Box(); }
}
function f(Room $room) {
    $room->area();
    echo $room->AREA;
    echo $room->Area;
    echo $room->area;
}
`

func TestAPropertyFetchInAnotherCaseNamesNoMethod(t *testing.T) {
	const uri = "file:///app/Room.php"
	a, read := setupRenameAnalyzer(map[string]string{uri: roomFetchSource})
	for _, line := range []string{"$room->AREA", "$room->Area"} {
		pos := charPosOf(t, roomFetchSource, line[7:], line)
		if loc := a.FindDefinition(uri, roomFetchSource, pos); loc != nil {
			t.Errorf("definition of %s opens nothing, got %+v", line, loc)
		}
		if locs := a.FindTypeDefinition(uri, roomFetchSource, pos); len(locs) != 0 {
			t.Errorf("type definition of %s opens nothing, got %+v", line, locs)
		}
	}
	if loc := a.FindDefinition(uri, roomFetchSource, charPosOf(t, roomFetchSource, "area", "echo $room->area")); loc == nil || loc.Range.Start.Line != 4 {
		t.Errorf("definition of $room->area opens the property, got %+v", loc)
	}

	call := charPosOf(t, roomFetchSource, "area", "$room->area()")
	if got, want := highlightLines(a, uri, roomFetchSource, call), []int{5, 8}; !slices.Equal(got, want) {
		t.Errorf("highlights of area(): lines %v, want %v", got, want)
	}
	var refs []int
	for _, loc := range a.FindReferences(uri, roomFetchSource, call) {
		refs = append(refs, loc.Range.Start.Line)
	}
	slices.Sort(refs)
	if want := []int{5, 8}; !slices.Equal(refs, want) {
		t.Errorf("references of area(): lines %v, want %v", refs, want)
	}
	edit := a.Rename(uri, roomFetchSource, call, "size", read)
	if edit == nil {
		t.Fatal("area() can be renamed")
	}
	var renamed []int
	for _, e := range edit.Changes[uri] {
		renamed = append(renamed, e.Range.Start.Line)
	}
	slices.Sort(renamed)
	if want := []int{5, 8}; !slices.Equal(renamed, want) {
		t.Errorf("renaming area() edits lines %v, want %v", renamed, want)
	}
}
