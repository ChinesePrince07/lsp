package checks

import (
	"strings"
	"testing"
)

func TestUnknownMemberExistenceGuards(t *testing.T) {
	decl := `<?php
namespace App;
class Note { public string $title = ''; public $n; public function get() {} }
class Other {}
`
	vars := map[string]string{
		"$v":       `App\Note`,
		"$w":       `App\Note`,
		"$this":    `App\Note`,
		"$this->n": `App\Note`,
		"static":   `App\Note`,
		"self":     `App\Note`,
	}
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"method_exists in an if", "if (method_exists($v, 'toArray')) {\nreturn $v->toArray(1);\n}", nil},
		{"early return", "if (! method_exists($v, 'toArray')) {\nreturn;\n}\nreturn $v->toArray();", nil},
		{"ternary", "return method_exists($v, 'toArray') ? $v->toArray() : null;", nil},
		{"and chain", "return \\method_exists($v, 'toArray') && $v->toArray();", nil},
		{"spaced arguments", "if (method_exists( $v , \"toArray\" )) { $v->toArray(); }", nil},
		{"is_callable", "if (is_callable([$v, 'toArray'])) { $v->toArray(); }", nil},
		{"property_exists", "if (property_exists($v, 'extra')) { return $v->extra; }", nil},
		{"on $this", "if (method_exists($this, 'toArray')) { $this->toArray(); }", nil},
		{"on a property of $this", "if (method_exists($this->n, 'failed')) {\n$this->n->failed();\n}", nil},
		{"nullsafe access", "if (method_exists($v, 'toArray')) { $v?->toArray(); }", nil},
		{"static::class", "if (method_exists(static::class, 'boot')) { static::boot(); }", nil},
		{"$x::class", "if (method_exists($v::class, 'toArray')) { $v->toArray(); }", nil},
		{"method names ignore case", "if (method_exists($v, 'TOARRAY')) { $v->toArray(); }", nil},
		{"guard in a closure of the same method", "$f = function () use ($v) { return method_exists($v, 'toArray'); };\nif ($f()) { $v->toArray(); }", nil},
		{"arguments over several lines", "if (method_exists(\n    $v,\n    'toArray'\n)) {\n$v->toArray();\n}", nil},
		{"is_callable over several lines", "if (is_callable([\n    $v,\n    'toArray',\n])) { $v->toArray(); }", nil},
		{"is_callable with array()", "if (is_callable( array( $v, 'toArray' ) )) { $v->toArray(); }", nil},
		{"is_callable with array() in a ternary", "return is_callable(array($v, 'toArray')) ? $v->toArray() : array();", nil},
		{"is_callable with array() and more conditions", "if ($v && is_callable(array($v, 'toArray'))) { $v->toArray(); }", nil},
		{"function name in upper case", "if (METHOD_EXISTS($v, 'toArray')) { $v->toArray(); }", nil},
		{"function name in mixed case", "if (Property_Exists($v, 'extra')) { return $v->extra; }", nil},
		{"a comment between the arguments", "if (method_exists($v, /* the hook */ 'toArray')) { $v->toArray(); }", nil},
		{"a comment inside the guard's receiver", "if (method_exists($this->/* x */n, 'toArray')) { $this->n->toArray(); }", nil},
		{"a comment inside the call's receiver", "if (method_exists($this->n, 'toArray')) { $this->/* x */n->toArray(); }", nil},
		{"a line comment inside the receiver", "if (method_exists($this-> // x\nn, 'toArray')) { $this->n->toArray(); }", nil},

		{"a function of that name in another namespace", "if (Lib\\method_exists($v, 'toArray')) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"a static method of that name", "if (Util::method_exists($v, 'toArray')) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"an interpolated name", "if (method_exists($v, \"to{$x}\")) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},

		{"property names don't ignore case", "if (property_exists($v, 'Extra')) { return $v->extra; }", []string{"Unknown member 'extra' on 'Note'"}},
		{"a different member", "if (method_exists($v, 'toArray')) { $v->toMail(); }", []string{"Unknown member 'toMail' on 'Note'"}},
		{"a different receiver", "if (method_exists($v, 'toArray')) { $w->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"a variable that only starts the same", "if (method_exists($v, 'toArray')) { $vv->toArray(); $w->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"before the guard", "$v->toArray();\nif (method_exists($v, 'toArray')) {}", []string{"Unknown member 'toArray' on 'Note'"}},
		{"method_exists doesn't cover properties", "if (method_exists($v, 'extra')) { return $v->extra; }", []string{"Unknown member 'extra' on 'Note'"}},
		{"property_exists doesn't cover calls", "if (property_exists($v, 'toArray')) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"a name in a variable", "if (method_exists($v, $m)) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"a computed receiver", "if (method_exists($v->get(), 'toArray')) { $v->toArray(); }", []string{"Unknown member 'toArray' on 'Note'"}},
		{"in a comment", "// method_exists($v, 'toArray')\n$v->toArray();", []string{"Unknown member 'toArray' on 'Note'"}},
		{"in a string", "$s = \"method_exists($v, 'toArray')\";\n$v->toArray();", []string{"Unknown member 'toArray' on 'Note'"}},
		{"a method of that name", "if ($v->method_exists($v, 'toArray')) { $v->toArray(); }", []string{"Unknown member 'method_exists' on 'Note'", "Unknown member 'toArray' on 'Note'"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "<?php\nnamespace App\\Http;\nclass Channel {\npublic function send() {\n" + tc.body + "\n}\n}\n"
			got := unknownMemberMessages(checkUnknownMembers(t, vars, decl, source))
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A guard answers only for the function or method it is in.
func TestUnknownMemberGuardStaysInItsMethod(t *testing.T) {
	decl := "<?php\nnamespace App;\nclass Note {}\n"
	source := `<?php
namespace App\Http;
class Channel {
    public function guarded($v) {
        if (method_exists($v, 'toArray')) {
            return $v->toArray();
        }
    }
    public function unguarded($v) {
        return $v->toArray();
    }
}
function helper($v) {
    if (method_exists($v, 'toMail')) { $v->toMail(); }
}
function other($v) {
    $v->toMail();
}
`
	got := checkUnknownMembers(t, map[string]string{"$v": `App\Note`}, decl, source)
	want := []string{"Unknown member 'toArray' on 'Note'", "Unknown member 'toMail' on 'Note'"}
	if strings.Join(unknownMemberMessages(got), ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", unknownMemberMessages(got), want)
	}
	if got[0].StartLine != 9 || got[1].StartLine != 16 {
		t.Errorf("want findings on lines 9 and 16, got %d and %d", got[0].StartLine, got[1].StartLine)
	}
}

// A property, $this or a call tested with instanceof isn't narrowed by the
// type resolver, so the rule spares members of the tested class itself.
func TestUnknownMemberInstanceofOnProperty(t *testing.T) {
	decl := `<?php
namespace App;
class Post { public function publish() {} }
class Thread { public function lock() {} }
`
	source := `<?php
namespace App;
class C {
    public function f(): void {
        if ($this->item instanceof Thread) {
            $this->item->lock();
        }
        $this->item->nope();
    }
}
`
	got := unknownMemberMessages(checkUnknownMembers(t, map[string]string{"$this->item": `App\Post`}, decl, source))
	want := []string{"Unknown member 'nope' on 'Post|Thread'"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMemberGuardsComeFromCalls(t *testing.T) {
	decl := `<?php
namespace App;
class Post {}
`
	source := `<?php
namespace App;
class C {
    public function f(): void {
        if (method_exists(
            $this->post,
            'publish',
        )) { $this->post->publish(); }
        if (is_callable([$this
            -> post, 'archive'])) { $this->post->archive(); }
        $partial = method_exists(?, 'x');
        if (is_callable([$this->post, 'a', 'b']) || is_callable($this->post) || is_callable(['x' => $this->post, 'y' => 'z'])) {}
        if (method_exists($other->items(), 'count') || method_exists($this->post, $name) || method_exists($this->post)) {}
        if (Helper::method_exists($this->post, 'draft')) { $this->post->draft(); }
    }
}
`
	got := unknownMemberMessages(checkUnknownMembers(t, map[string]string{"$this->post": `App\Post`}, decl, source))
	if want := []string{"Unknown member 'draft' on 'Post'"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMemberGuardsReadArgumentsByPositionOrName(t *testing.T) {
	decl := `<?php
namespace App;
class Post {}
`
	source := `<?php
namespace App;
class C {
    public function f(): void {
        if (is_callable([$this->post, 'publish'], true)) { $this->post->publish(); }
        if (is_callable(array($this->post, 'archive'), false, $name)) { $this->post->archive(); }
        if (method_exists(method: 'restore', object_or_class: $this->post)) { $this->post->restore(); }
        if (property_exists(property: 'title', object_or_class: $this->post)) { echo $this->post->title; }
        if (method_exists(method: 'other', object_or_class: $this->other)) { $this->post->other(); }
    }
}
`
	got := unknownMemberMessages(checkUnknownMembers(t, map[string]string{"$this->post": `App\Post`}, decl, source))
	if want := []string{"Unknown member 'other' on 'Post'"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v", got, want)
	}
}
