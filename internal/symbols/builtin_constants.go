package symbols

import (
	"slices"
	"sort"
	"strings"
)

type builtinConstant struct {
	Name      string
	Type      string
	Value     string
	Extension string
	Since     string
	PECL      bool
	Warnable  bool
}

func (c builtinConstant) availability() BuiltinAvailability {
	if a, ok := builtinAvailabilityByName[c.Name]; ok {
		return a
	}
	a := BuiltinAvailability{Since: c.Since}
	if c.PECL {
		a.Extension = c.Extension
	}
	return a
}

func (c builtinConstant) symbol() *Symbol {
	return &Symbol{Name: shortName(c.Name), FQN: c.Name, Kind: KindConstant, Source: SourceBuiltin, URI: builtinRegistryURI, Type: c.Type, Value: c.Value}
}

func lookupWarnableConstant(name string) (BuiltinAvailability, bool) {
	for _, c := range builtinConstantNamed(name) {
		if c.Warnable {
			return c.availability(), true
		}
	}
	return BuiltinAvailability{}, false
}

var builtinConstantIndex = func() map[string]int {
	byName := make(map[string]int, len(generatedBuiltinConstants))
	for i, c := range generatedBuiltinConstants {
		byName[c.Name] = i
	}
	return byName
}()

func builtinConstantNamed(fqn string) []builtinConstant {
	if strings.Contains(fqn, "::") {
		return nil
	}
	i, ok := builtinConstantIndex[fqn]
	if !ok {
		return nil
	}
	return generatedBuiltinConstants[i : i+1]
}

func builtinConstantsWithPrefix(prefix string) []builtinConstant {
	lp := FoldName(prefix)
	start := sort.Search(len(generatedBuiltinConstants), func(i int) bool {
		return compareFold(generatedBuiltinConstants[i].Name, lp) >= 0
	})
	end := start
	for end < len(generatedBuiltinConstants) && hasFoldPrefix(generatedBuiltinConstants[end].Name, lp) {
		end++
	}
	return generatedBuiltinConstants[start:end]
}

func (idx *Index) loadBuiltinConstants(constants []builtinConstant) bool {
	if len(constants) == 0 {
		return false
	}
	idx.mu.RLock()
	missing := slices.ContainsFunc(constants, idx.builtinConstantMissingLocked)
	idx.mu.RUnlock()
	if !missing {
		return false
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	loaded := false
	for _, c := range constants {
		if idx.builtinConstantMissingLocked(c) {
			idx.storeBuiltinLocked(c.symbol())
			loaded = true
		}
	}
	return loaded
}

func (idx *Index) builtinConstantMissingLocked(c builtinConstant) bool {
	return idx.builtinProfile != nil && idx.builtinLocked(c.Name) == nil && availableIn(c.availability(), *idx.builtinProfile)
}
