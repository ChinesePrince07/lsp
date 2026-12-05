package scope

import (
	"slices"
	"testing"
)

func TestAutoGlobals(t *testing.T) {
	want := []string{"$GLOBALS", "$_COOKIE", "$_ENV", "$_FILES", "$_GET", "$_POST", "$_REQUEST", "$_SERVER", "$_SESSION"}
	if got := slices.Collect(AutoGlobals()); !slices.Equal(got, want) {
		t.Fatalf("AutoGlobals() = %v, want %v", got, want)
	}
	for _, name := range want {
		if !IsAutoGlobal(name) {
			t.Errorf("IsAutoGlobal(%q) = false", name)
		}
	}
	for _, name := range []string{"$this", "$argv", "$_get", "GLOBALS"} {
		if IsAutoGlobal(name) {
			t.Errorf("IsAutoGlobal(%q) = true", name)
		}
	}
}
