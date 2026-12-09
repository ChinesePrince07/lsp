package resolve

import "testing"

// Cases found reviewing the 0.19.0 syntax-tree series: shapes the text
// typer handled, or got wrong, that the tree typer must keep or fix.
func TestAssignmentShapesFromTheSyntaxTreeSeries(t *testing.T) {
	src := `<?php
namespace App;
class User {}
class Query {}
class Repo {
    public function find(string $q): ?Query { return new Query(); }
    /** @return list<User> */
    public function all(): array { return []; }
}
class Holder {
    public function run(Repo $repo, ?Query $q): void {
        $silenced = @$repo->find('x');
        echo $silenced; // silenced call
        $silencedNew = @new User();
        echo $silencedNew; // silenced new
        $cb = function () use ($repo) { foreach ($repo->all() as $one) { echo $one; } };
        echo $one; // foreach in a one-line closure
        $filled = $q ??= $repo->find('x');
        echo $filled; // coalesce assignment
        $label = 'a';
        $joined = $label .= 'b';
        echo $joined; // concat assignment
    }
}
`
	typed, plain := assignedTypes(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$silenced", "silenced call", `?App\Query`},
		{"$silencedNew", "silenced new", `App\User`},
		{"$one", "foreach in a one-line closure", ``},
		{"$filled", "coalesce assignment", `?App\Query`},
		{"$joined", "concat assignment", `string`},
	} {
		if got := typed(c.v, c.marker); got != c.want {
			t.Errorf("%s (%s) = %q, want %q", c.v, c.marker, got, c.want)
		}
	}
	if got := plain("$joined", "concat assignment"); got != "string" {
		t.Errorf("plain $joined = %q, want string", got)
	}
}
