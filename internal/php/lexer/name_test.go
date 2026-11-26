package lexer

import "testing"

func TestLastSegment(t *testing.T) {
	for name, want := range map[string]string{
		"View":                             "View",
		`Facades\View`:                     "View",
		`\Illuminate\Support\Facades\View`: "View",
		`\view`:                            "view",
		"":                                 "",
	} {
		if got := LastSegment(name); got != want {
			t.Errorf("LastSegment(%q) = %q, want %q", name, got, want)
		}
	}
}
