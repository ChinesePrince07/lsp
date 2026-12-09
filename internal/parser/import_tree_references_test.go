package parser

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func treeImportReferences(src string) ImportReferences {
	return treeImportReferencesIn(src, token.Latest)
}

func treeImportReferencesIn(src string, version token.Version) ImportReferences {
	tree := ParseTree(src, version)
	return ImportReferencesOf(src, tree, FileNodeOf(src, tree).Uses, func() []lexer.Token { return lexer.Lex(src, version) })
}

// TestImportReferencesOf holds ImportReferencesOf to every case of the old
// parser's ImportReferences, except where the syntax tree reads a name's role
// better than the tokens around it.
func TestImportReferencesOf(t *testing.T) {
	cases := make([]importReferencesCase, 0, len(importReferencesCases))
	for _, tc := range importReferencesCases {
		if tc.name == "class and const import folding to one name" {
			// `echo Foo;` reads a constant, which the class import doesn't
			// name: a class is read before `::`.
			tc.source = strings.Replace(tc.source, "echo Foo;", "echo Foo::X;", 1)
		}
		cases = append(cases, tc)
	}
	runImportReferencesCases(t, cases, treeImportReferences)
}

func TestImportReferencesOfDocComments(t *testing.T) {
	runImportDocReferencesCases(t, importDocReferencesCases, treeImportReferences)
}

func TestImportReferencesOfReadsEachNameInItsRole(t *testing.T) {
	runImportReferencesCases(t, []importReferencesCase{
		{"types", `<?php
use A\{Param, Nullable, Left, Right, Both, Other, Returned, Prop, Promoted, ClassConst, Closed, Arrow, Gen};
function f(Param $a, ?Nullable $b, Left|Right $c, (Both&Other)|null $d): Returned {}
class C {
    public Prop $p;
    const ClassConst X = 1;
    public function __construct(private Promoted $q) {}
}
$f = function (Closed $c): void {};
$g = fn (Arrow $a): Gen => $a;
`, map[string]bool{"Param": true, "Nullable": true, "Left": true, "Right": true, "Both": true, "Other": true, "Returned": true, "Prop": true, "Promoted": true, "ClassConst": true, "Closed": true, "Arrow": true, "Gen": true}},
		{"expressions", `<?php
use A\{Made, Called, Fetched, Prop, Tested, CaughtOne, CaughtTwo, Anonymous, Interpolated};
new Made();
Called::run();
echo Fetched::X, Prop::$p;
$x instanceof Tested;
try {} catch (CaughtOne|CaughtTwo $e) {}
$o = new class extends Anonymous {};
echo "{$o->m(Interpolated::class)}";
`, map[string]bool{"Made": true, "Called": true, "Fetched": true, "Prop": true, "Tested": true, "CaughtOne": true, "CaughtTwo": true, "Anonymous": true, "Interpolated": true}},
		{"declarations", `<?php
use A\{Base, Contract, Parent_, Backed, Mixin, Other, Attr, Arg};
#[Attr(Arg::class)]
class C extends Base implements Contract {
    use Mixin, Other { Mixin::run insteadof Other; Other::run as walk; }
}
interface I extends Parent_ {}
enum E: string implements Backed {}
`, map[string]bool{"Base": true, "Contract": true, "Parent_": true, "Backed": true, "Mixin": true, "Other": true, "Attr": true, "Arg": true}},
		{"functions and constants", `<?php
use function A\{called, callable_, unused};
use const A\{READ, UNREAD};
called();
$f = callable_(...);
echo READ, A\UNREAD;
`, map[string]bool{"function called": true, "function callable_": true, "function unused": false, "const READ": true, "const UNREAD": false}},
		{"a called name or a constant is not a class", "<?php\nuse A\\Foo;\nuse A\\Bar;\nFoo();\necho Bar;\n", map[string]bool{"Foo": false, "Bar": false}},
		{"declared names and labels are not uses", `<?php
use A\{Post, User, Tag, Comment, Draft, Hook};
const Post = 1;
enum E { case User; const Tag = 1; }
f(Comment: 1);
goto Draft;
Draft:
declare(Hook=1);
`, map[string]bool{"Post": false, "User": false, "Tag": false, "Comment": false, "Draft": false, "Hook": false}},
	}, treeImportReferences)
}

func TestImportReferencesOfReadsQualifiedNamesWithSpacesInPHP74(t *testing.T) {
	refs := treeImportReferencesIn("<?php\nuse A\\Foo;\nuse A\\Bar;\nnew Foo \\ Bar();\n", token.PHP74)
	if !refs.Used(UseNode{Alias: "Foo", Kind: "class"}) || refs.Used(UseNode{Alias: "Bar", Kind: "class"}) {
		t.Fatal("`Foo \\ Bar` uses the import of Foo and not the import of Bar")
	}
}

// PHP 7.4 reads an attribute as a comment, but the code may run on PHP 8 too.
func TestImportReferencesOfReadsAttributesUnderPHP74(t *testing.T) {
	src := "<?php\nuse A\\Route;\nuse A\\User;\n#[Route('/')]\nfunction f() {}\n"
	tree := ParseTree(src, token.PHP74)
	for _, lexedIn := range []token.Version{token.PHP74, token.Latest} {
		refs := ImportReferencesOf(src, tree, FileNodeOf(src, tree).Uses, func() []lexer.Token { return lexer.Lex(src, lexedIn) })
		if !refs.Used(UseNode{Alias: "Route", Kind: "class"}) {
			t.Errorf("lexed in %v: Route is used by an attribute", lexedIn)
		}
		if refs.Used(UseNode{Alias: "User", Kind: "class"}) {
			t.Errorf("lexed in %v: User is named only in its own import", lexedIn)
		}
	}
}

// A broken file's tree can leave out code: here the parser skips from the
// stray `)` to the end of the body, and with it `new Post()`.
func TestImportReferencesOfReadsTheTokensOfABrokenFile(t *testing.T) {
	refs := treeImportReferences("<?php\nuse A\\Post;\nuse A\\User;\nfunction f() { ) new Post(); }\n")
	if !refs.Used(UseNode{Alias: "Post", Kind: "class"}) {
		t.Error("Post is used after the parse error")
	}
	if refs.Used(UseNode{Alias: "User", Kind: "class"}) {
		t.Error("User is named only in its own import")
	}
}

func TestImportReferencesOfLexesOnlyForBlockCommentAnnotations(t *testing.T) {
	src := "<?php\nuse A\\Post;\nuse A\\User;\n/** @var Post $p */\n/* User */\n// @var User $u\n"
	tree := ParseTree(src, token.Latest)
	refs := ImportReferencesOf(src, tree, FileNodeOf(src, tree).Uses, func() []lexer.Token {
		t.Fatal("lexed a file whose comments the tree has")
		return nil
	})
	if !refs.Used(UseNode{Alias: "Post", Kind: "class"}) {
		t.Error("Post is used in a doc comment")
	}

	src = "<?php\nuse A\\Post;\n/* @var Post $p */\n"
	lexed := 0
	tree = ParseTree(src, token.Latest)
	refs = ImportReferencesOf(src, tree, FileNodeOf(src, tree).Uses, func() []lexer.Token {
		lexed++
		return lexer.Lex(src, token.Latest)
	})
	if !refs.Used(UseNode{Alias: "Post", Kind: "class"}) || lexed != 1 {
		t.Errorf("Post is used in a block comment annotation; lexed %d times", lexed)
	}
}

func TestImportReferencesOfStopsWhenEveryImportIsUsed(t *testing.T) {
	src := "<?php\nuse A\\Post;\nnew Post();\n/* @var Post $p */\n"
	tree := ParseTree(src, token.Latest)
	refs := ImportReferencesOf(src, tree, FileNodeOf(src, tree).Uses, func() []lexer.Token {
		t.Fatal("lexed a file whose imports are all used")
		return nil
	})
	if !refs.Used(UseNode{Alias: "Post", Kind: "class"}) {
		t.Error("Post is used")
	}
}
