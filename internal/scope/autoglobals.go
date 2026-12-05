package scope

import (
	"iter"
	"slices"
)

var autoGlobals = []string{"$GLOBALS", "$_COOKIE", "$_ENV", "$_FILES", "$_GET", "$_POST", "$_REQUEST", "$_SERVER", "$_SESSION"}

func AutoGlobals() iter.Seq[string] {
	return slices.Values(autoGlobals)
}

func IsAutoGlobal(name string) bool {
	return slices.Contains(autoGlobals, name)
}
