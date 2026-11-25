package container

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type sourcePhase uint8

const (
	phaseLaravelProvider sourcePhase = iota
	phaseSymfonyServicesYAML
	phaseSymfonyServicesPHP
	phaseSymfonyAttributeAlias
	phaseSymfonyClass
)

type contribution interface {
	apply(set *bindingSet)
}

type part struct {
	phase        sourcePhase
	contribution contribution
}

type source struct {
	seq   uint64
	parts []part
}

// Analyze reads every file the container bindings come from and replaces
// what the analyzer knows with what it found.
func (ca *ContainerAnalyzer) Analyze() {
	seq := ca.seq.Add(1)
	ca.storeAll(seq, ca.readAll(seq))
}

func (ca *ContainerAnalyzer) readAll(seq uint64) map[string]source {
	found := make(map[string]source)
	for _, dir := range ca.sourceDirs() {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			phase, ok := ca.phaseOf(path)
			if !ok {
				return nil
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			found[path] = source{seq: seq, parts: ca.parse(phase, path, string(content))}
			return nil
		})
	}
	return found
}

func (ca *ContainerAnalyzer) storeAll(seq uint64, found map[string]source) {
	ca.sourcesMu.Lock()
	defer ca.sourcesMu.Unlock()
	for path, src := range ca.sources {
		if _, ok := found[path]; !ok && src.seq < seq {
			delete(ca.sources, path)
		}
	}
	for path, src := range found {
		if current, ok := ca.sources[path]; ok && current.seq > seq {
			continue
		}
		ca.sources[path] = src
	}
	ca.view.Store(ca.rebuild())
}

// Update re-reads the given files after they changed on disk and replaces
// only their contributions to the bindings, rebuilding the merged view once.
// Files the bindings are not read from are ignored; a file that no longer
// exists drops its contribution.
func (ca *ContainerAnalyzer) Update(paths ...string) error {
	seq := ca.seq.Add(1)
	changed := make(map[string]source, len(paths))
	var errs []error
	for _, path := range paths {
		path = filepath.Clean(path)
		phase, ok := ca.phaseOf(path)
		if !ok {
			continue
		}
		src, err := ca.read(seq, path, phase)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		changed[path] = src
	}
	ca.store(changed)
	return errors.Join(errs...)
}

func (ca *ContainerAnalyzer) read(seq uint64, path string, phase sourcePhase) (source, error) {
	src := source{seq: seq}
	content, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return source{}, fmt.Errorf("re-read container bindings from %s: %w", path, err)
	default:
		src.parts = ca.parse(phase, path, string(content))
	}
	return src, nil
}

func (ca *ContainerAnalyzer) store(changed map[string]source) {
	if len(changed) == 0 {
		return
	}
	ca.sourcesMu.Lock()
	defer ca.sourcesMu.Unlock()
	for path, src := range changed {
		if current, ok := ca.sources[path]; ok && current.seq > src.seq {
			continue
		}
		ca.sources[path] = src
	}
	ca.view.Store(ca.rebuild())
}

// WatchGlobs returns the file watcher globs for sources the editor's PHP
// globs don't cover: a Symfony project's services YAML files.
func (ca *ContainerAnalyzer) WatchGlobs() []string {
	if ca.framework != "symfony" {
		return nil
	}
	globs := make([]string, len(symfonyServicesYAMLFiles))
	for i, name := range symfonyServicesYAMLFiles {
		globs[i] = "**/config/" + name
	}
	return globs
}

func (ca *ContainerAnalyzer) sourceDirs() []string {
	switch ca.framework {
	case "laravel":
		return []string{ca.laravelProvidersDir()}
	case "symfony":
		return []string{ca.symfonyConfigDir(), ca.symfonySrcDir()}
	}
	return nil
}

func (ca *ContainerAnalyzer) laravelProvidersDir() string {
	return filepath.Join(ca.rootPath, "app", "Providers")
}

func (ca *ContainerAnalyzer) symfonyConfigDir() string {
	return filepath.Join(ca.rootPath, "config")
}

func (ca *ContainerAnalyzer) symfonySrcDir() string {
	return filepath.Join(ca.rootPath, "src")
}

var symfonyServicesYAMLFiles = []string{"services.yaml", "services.yml"}

func (ca *ContainerAnalyzer) phaseOf(path string) (sourcePhase, bool) {
	php := filepath.Ext(path) == ".php"
	switch ca.framework {
	case "laravel":
		if php && within(ca.laravelProvidersDir(), path) {
			return phaseLaravelProvider, true
		}
	case "symfony":
		configDir := ca.symfonyConfigDir()
		switch {
		case filepath.Dir(path) == configDir && slices.Contains(symfonyServicesYAMLFiles, filepath.Base(path)):
			return phaseSymfonyServicesYAML, true
		case php && within(configDir, path):
			return phaseSymfonyServicesPHP, true
		case php && within(ca.symfonySrcDir(), path):
			return phaseSymfonyClass, true
		}
	}
	return 0, false
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (ca *ContainerAnalyzer) parse(phase sourcePhase, path, content string) []part {
	switch phase {
	case phaseLaravelProvider:
		return []part{{phase, ca.parseLaravelProvider(path, content)}}
	case phaseSymfonyServicesYAML:
		return []part{{phase, parseSymfonyServicesYAML(path, content)}}
	case phaseSymfonyServicesPHP:
		return []part{{phase, ca.parseSymfonyPHPConfigFile(path, content)}}
	default:
		aliases, classes := ca.parseSymfonyClasses(path, content)
		return []part{{phaseSymfonyAttributeAlias, aliases}, {phase, classes}}
	}
}

func (ca *ContainerAnalyzer) rebuild() *bindingSet {
	type placed struct {
		path string
		part part
	}
	set := newBindingSet(defaultBindings(ca.framework))
	parts := make([]placed, 0, len(ca.sources))
	for path, src := range ca.sources {
		for _, p := range src.parts {
			parts = append(parts, placed{path, p})
		}
	}
	slices.SortFunc(parts, func(a, b placed) int {
		return cmp.Or(cmp.Compare(a.part.phase, b.part.phase), compareWalkOrder(a.path, b.path))
	})
	for _, p := range parts {
		p.part.contribution.apply(set)
	}
	set.resolveAliases()
	return set
}

func compareWalkOrder(a, b string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		switch {
		case a[i] == b[i]:
			continue
		case a[i] == filepath.Separator:
			return -1
		case b[i] == filepath.Separator:
			return 1
		}
		return cmp.Compare(a[i], b[i])
	}
	return cmp.Compare(len(a), len(b))
}

type bindingSet struct {
	bindings   map[string]*ServiceBinding
	configured map[string]bool
}

func newBindingSet(defaults []ServiceBinding) *bindingSet {
	set := &bindingSet{bindings: make(map[string]*ServiceBinding, len(defaults)), configured: make(map[string]bool)}
	for _, b := range defaults {
		set.bindings[b.Abstract] = &b
	}
	return set
}

func (set *bindingSet) resolve(name string, seen map[string]bool) *ServiceBinding {
	if seen[name] {
		return nil
	}
	seen[name] = true
	binding, ok := set.bindings[name]
	if !ok {
		return nil
	}
	if binding.Alias != "" {
		if resolved := set.resolve(binding.Alias, seen); resolved != nil {
			return resolved
		}
	}
	return binding
}

func (set *bindingSet) resolveAliases() {
	resolved := make(map[*ServiceBinding]ServiceBinding)
	for serviceID, binding := range set.bindings {
		if binding.Alias == "" || binding.Concrete != binding.Alias {
			continue
		}
		resolved[binding] = *set.resolve(serviceID, map[string]bool{})
	}
	for binding, target := range resolved {
		binding.Concrete = target.Concrete
		binding.Singleton = target.Singleton
	}
}

func (set *bindingSet) ensure(serviceID, sourcePath string, pos textpos.Position) *ServiceBinding {
	definition := textpos.Range{
		Start: pos,
		End:   textpos.Position{Line: pos.Line, Character: pos.Character + len(serviceID)},
	}
	if binding, ok := set.bindings[serviceID]; ok {
		if binding.DefinitionURI == "" {
			binding.DefinitionURI = symbols.PathToURI(sourcePath)
			binding.Definition = definition
		}
		if binding.Source == "" {
			binding.Source = sourcePath
		}
		return binding
	}
	binding := &ServiceBinding{
		Abstract:      serviceID,
		Concrete:      serviceID,
		Singleton:     true,
		Source:        sourcePath,
		DefinitionURI: symbols.PathToURI(sourcePath),
		Definition:    definition,
	}
	set.bindings[serviceID] = binding
	return binding
}

type providerBindings []ServiceBinding

func (p providerBindings) apply(set *bindingSet) {
	for _, b := range p {
		set.bindings[b.Abstract] = &b
	}
}

type classBindings []ServiceBinding

func (c classBindings) apply(set *bindingSet) {
	for _, b := range c {
		if _, exists := set.bindings[b.Abstract]; !exists {
			set.bindings[b.Abstract] = &b
		}
	}
}

type sharing uint8

const (
	sharingKept sharing = iota
	sharingShared
	sharingUnshared
)

type serviceDefinition struct {
	id      string
	source  string
	at      textpos.Position
	class   string
	alias   string
	sharing sharing
	tags    []string
}

func (d *serviceDefinition) setAlias(target string) {
	d.alias = target
	d.class = cmp.Or(d.class, target)
}

type serviceDefinitions []serviceDefinition

func (defs serviceDefinitions) apply(set *bindingSet) {
	for _, d := range defs {
		set.define(d)
		set.configured[d.id] = true
	}
}

type attributeAliases []serviceDefinition

func (defs attributeAliases) apply(set *bindingSet) {
	for _, d := range defs {
		if !set.configured[d.id] {
			set.define(d)
		}
	}
}

func (set *bindingSet) define(d serviceDefinition) {
	b := set.ensure(d.id, d.source, d.at)
	if d.class != "" {
		b.Concrete = d.class
	}
	if d.alias != "" {
		b.Alias = d.alias
	}
	switch d.sharing {
	case sharingShared:
		b.Singleton = true
	case sharingUnshared:
		b.Singleton = false
	}
	b.Tags = append(b.Tags, d.tags...)
}
