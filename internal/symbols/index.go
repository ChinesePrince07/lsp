package symbols

import (
	"hash/maphash"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/parser"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type SymbolKind int

const (
	KindClass SymbolKind = iota
	KindInterface
	KindTrait
	KindEnum
	KindFunction
	KindMethod
	KindProperty
	KindConstant
	KindEnumCase
)

type SymbolSource int

const (
	SourceProject SymbolSource = iota
	SourceBuiltin
	SourceVendor
	// SourceGenerated marks classes a framework writes at build time, which the
	// index builds on demand from the class they're generated for.
	SourceGenerated
)

type Symbol struct {
	Name          string
	FQN           string
	Kind          SymbolKind
	Source        SymbolSource
	URI           string
	Range         textpos.Range
	Visibility    string
	SetVisibility string // PHP 8.4 asymmetric visibility (e.g. "private" in public private(set))
	IsStatic      bool
	IsAbstract    bool
	IsFinal       bool
	IsReadonly    bool
	ReturnsByRef  bool
	Type          string
	DocComment    string
	ParentFQN     string
	Params        []ParamInfo
	ReturnType    string
	Children      []*Symbol
	Implements    []string
	Traits        []string
	traitRules    *traitRules
	// AliasOf is the trait method a member is an `as` alias of, under the
	// alias's own name in the class or trait whose use block makes it.
	AliasOf    *Symbol
	Extends    string
	BackedType string
	Value      string
	ValueType  string
	IsVirtual  bool
	// IsConditional marks a class declared inside a block, such as a
	// placeholder under `if (false)` or a polyfill under `if (!class_exists())`:
	// its members may not be those of the class code runs with.
	IsConditional bool
	Templates     []TemplateParam
	Supertypes    []Supertype
	TypeAliases   map[string]TypeAlias
	Hooks         []parser.PropertyHook // PHP 8.4 property hooks (get/set accessors)
	Attributes    []Attribute
}

func (s *Symbol) IsDeprecated() bool {
	return s.Attribute("Deprecated") != nil || (s.DocComment != "" && parser.ParseDocBlock(s.DocComment).Deprecated)
}

// Attribute is a PHP 8 attribute on a symbol.
type Attribute struct {
	Name string // as written
	FQN  string // what the name resolves to
	Args parser.AttributeArgs
}

// Attribute returns the attribute with this fully qualified name, if it has one.
func (s *Symbol) Attribute(fqn string) *Attribute {
	for i := range s.Attributes {
		if EqualFold(s.Attributes[i].FQN, fqn) {
			return &s.Attributes[i]
		}
	}
	return nil
}

// TemplateParam represents a generic type parameter on a class, method or
// function: @template T of Model = User.
type TemplateParam struct {
	Name    string
	Bound   string
	Default string
}

// Supertype is a parent class, interface or trait together with the type
// arguments a class gives it in @extends, @implements or @use:
// `@extends Collection<int, User>` is {FQN: Collection, Args: [int, User]}.
// Args are PHPDoc types as written, with the declaring file's imports
// qualified; they may name the class's own templates.
type Supertype struct {
	FQN  string
	Args []string
}

// TypeAlias represents a structured PHPDoc alias declared on a symbol owner.
// Imported aliases keep Import populated and Type empty until resolved lazily.
type TypeAlias struct {
	Name   string
	Type   string
	Import *ImportedTypeAlias
}

// ImportedTypeAlias describes @phpstan-import-type/@psalm-import-type metadata.
type ImportedTypeAlias struct {
	FromFQN    string
	ImportedAs string
}

type ParamInfo struct {
	Name         string
	Type         string
	DefaultValue string
	DefaultType  string
	IsVariadic   bool
	IsReference  bool
}

type Index struct {
	grammars          phpparser.GrammarRange
	grammarEpoch      uint64
	attributedSymbols atomic.Bool
	// generation counts changes to the index, so caches built from it can
	// tell when they're out of date.
	generation atomic.Uint64
	// narrowingNames counts, by lowercase name, the methods and functions
	// whose PHPDoc narrows a type (@phpstan-assert, @param-out, self-out).
	narrowingNames map[string]int
	// members caches member tables by class (see ClassMembersNamed).
	members              memberTables
	mu                   sync.RWMutex
	symbols              map[string]*Symbol
	builtinProfile       *BuiltinProfile
	shadowed             map[string][]*Symbol
	nameIndex            map[string][]string
	foldIndex            map[string][]string // lowercase FQN → FQNs of class-likes and functions, whose names PHP matches case-insensitively
	fileSymbols          map[string][]*Symbol
	namespaceIndex       map[string][]string
	optionalNamespaces   []string                   // lowercase prefixes of optional packages that aren't installed; see SetOptionalNamespaces
	callForwards         map[string][]string        // class FQN → types it forwards unknown calls to; see SetCallForwards
	scopeConventions     map[string]ScopeConvention // builder class FQN → how it finds its model's scopes; see SetScopeConventions
	templateMappings     map[string]TemplateMapping
	inheritanceMap       map[string]string
	childrenMap          map[string][]string // lowercase parent FQN → direct subclass FQNs, the reverse of inheritanceMap
	implementsMap        map[string][]string // class → interfaces it implements
	reverseImplementsMap map[string][]string // interface → classes that implement it
	subInterfaceMap      map[string][]string // interface → interfaces that extend it
	traitMap             map[string][]string
	traitUsersMap        map[string][]string // lowercase trait FQN → class-likes that use it, the reverse of traitMap
	sortedNames          sortedKeys          // nameIndex's keys, for prefix search by name
	sortedFQNs           sortedKeys          // FQNs of named class-likes, functions and constants, for prefix search by FQN
	fileSource           map[string]indexedText
	diskSources          map[string]diskSource
	parses               indexedParses
	textSeed             maphash.Seed
	ready                atomic.Bool // true once project + vendor indexing has completed at least once
	generator            atomic.Pointer[classGeneratorHolder]
	loader               atomic.Pointer[classLoaderHolder]
	generatedURIs        map[string]bool     // URIs of generated classes, which are not files on disk
	generatedFrom        map[string][]string // lowercase source FQN → URIs of the classes generated from it
	// templateFiles holds the URIs of templates (Blade views) in the
	// workspace. They declare no symbols, but references and rename read the
	// PHP in them.
	templateFiles map[string]struct{}
	files         fileTree
}

// Generation changes whenever symbols are added to or removed from the index.
// A cache of answers derived from the index keeps the generation it was built
// at and starts over when it differs.
func (idx *Index) Generation() uint64 {
	return idx.generation.Load()
}

// narrowsTypes reports whether a method or function's PHPDoc narrows the
// type of something passed to it or called on it.
func narrowsTypes(sym *Symbol) bool {
	if sym.Kind != KindMethod && sym.Kind != KindFunction || sym.DocComment == "" {
		return false
	}
	d := sym.DocComment
	return strings.Contains(d, "-assert") || strings.Contains(d, "param-out") ||
		strings.Contains(d, "self-out") || strings.Contains(d, "this-out")
}

// MayNarrow reports whether some method or function called name has PHPDoc
// that narrows types: @phpstan-assert and friends, @param-out, self-out.
// Code that narrows variables only needs to look at calls to those.
func (idx *Index) MayNarrow(name string) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.narrowingNames[FoldName(name)] > 0
}

func NewIndex() *Index {
	return NewIndexFor(phpparser.AnyGrammar())
}

func NewIndexFor(grammars phpparser.GrammarRange) *Index {
	return &Index{
		grammars:             grammars,
		symbols:              make(map[string]*Symbol),
		nameIndex:            make(map[string][]string),
		foldIndex:            make(map[string][]string),
		fileSymbols:          make(map[string][]*Symbol),
		namespaceIndex:       make(map[string][]string),
		inheritanceMap:       make(map[string]string),
		childrenMap:          make(map[string][]string),
		implementsMap:        make(map[string][]string),
		reverseImplementsMap: make(map[string][]string),
		subInterfaceMap:      make(map[string][]string),
		traitMap:             make(map[string][]string),
		traitUsersMap:        make(map[string][]string),
		fileSource:           make(map[string]indexedText),
		diskSources:          make(map[string]diskSource),
		textSeed:             maphash.MakeSeed(),
		generatedURIs:        make(map[string]bool),
		generatedFrom:        make(map[string][]string),
		files:                fileTree{windows: hostWindows},
	}
}

var builtinGrammars = phpparser.OnlyGrammar(token.Latest)

func (idx *Index) Grammars() phpparser.GrammarRange {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.grammars
}

func (idx *Index) GrammarOf(uri string) phpparser.GrammarRange {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if indexed, ok := idx.fileSource[uri]; ok {
		return idx.grammarsForLocked(indexed.from).After(indexed.grammar)
	}
	if disk, ok := idx.diskSources[uri]; ok {
		return idx.grammarsForLocked(SourceVendor).After(disk.grammar)
	}
	return idx.grammars
}

func (idx *Index) grammarsForLocked(src SymbolSource) phpparser.GrammarRange {
	if src == SourceBuiltin {
		return builtinGrammars
	}
	return idx.grammars
}

func (idx *Index) IndexFile(uri string, source string) {
	idx.IndexFileWithSource(uri, source, SourceProject)
}

// IndexIDEHelperFile indexes an IDE helper file (e.g. _ide_helper_models.php) by
// merging virtual members from @property/@method docblocks into existing class symbols.
// Classes that don't already exist in the index are indexed normally.
func (idx *Index) IndexIDEHelperFile(uri string, source string) {
	file := parser.ParseFileIn(source, idx.GrammarOf(uri))
	if file == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.indexIDEHelperParsedLocked(uri, source, file)
}

func (idx *Index) indexIDEHelperParsedLocked(uri, source string, file *parser.FileNode) {
	// Remove any previously indexed symbols from this URI (for re-indexing)
	idx.removeFileSymbols(uri)
	idx.fileSource[uri] = indexedText{text: source, ideHelper: true, grammar: file.Grammar, clean: file.Clean}
	if _, ok := idx.fileSymbols[uri]; !ok {
		idx.fileSymbols[uri] = nil
		idx.files.add(uri)
	}

	for _, c := range file.Classes {
		fqn := c.FullName
		resolve, uses := namespaceResolver(c.Namespace), c.Namespace.Uses
		existing := idx.symbols[fqn]
		if existing != nil {
			// Class already exists — only inject virtual members from this file's docblock
			if c.DocComment != "" {
				doc := parser.ParseDocBlock(c.DocComment)
				indexTypeAliases(existing, doc, resolve)
				templates := templateNames(existing.Templates)
				for _, prop := range doc.Properties {
					if prop.Name == "" {
						continue
					}
					propName := "$" + prop.Name
					if idx.symbols[fqn+"::"+propName] != nil {
						continue
					}
					ps := &Symbol{
						Name:       propName,
						FQN:        fqn + "::" + propName,
						Kind:       KindProperty,
						URI:        uri,
						Visibility: "public",
						Type:       resolveDocTypeString(prop.Type, resolve, templates),
						ParentFQN:  fqn,
						IsVirtual:  true,
						DocComment: prop.Description,
					}
					existing.Children = append(existing.Children, ps)
					idx.addSymbolWithSource(uri, ps, SourceProject)
				}
				for _, method := range doc.Methods {
					if idx.symbols[fqn+"::"+method.Name] != nil {
						continue
					}
					ms := docMethodSymbol(fqn, uri, method, resolve, templates)
					existing.Children = append(existing.Children, ms)
					idx.addSymbolWithSource(uri, ms, SourceProject)
				}
			}
		} else {
			// Class doesn't exist yet — index it normally
			sym := &Symbol{Name: c.Name, FQN: fqn, Kind: KindClass, URI: uri, DocComment: qualifyDocTypes(c.DocComment, uses),
				IsAbstract: c.IsAbstract, IsFinal: c.IsFinal, IsReadonly: c.IsReadonly, IsConditional: c.Conditional,
				Implements: resolveNames(c.Implements, resolve), Traits: resolveNames(c.Traits, resolve), traitRules: newTraitRules(fqn, c.TraitRules, resolve),
				Range: symRange(c.StartLine, c.StartCol, len(c.Name))}
			if c.Extends != "" {
				sym.Extends = resolve(c.Extends)
			}
			addProperties(uri, sym, c.Properties, resolve, uses)
			addMethods(uri, sym, c.Methods, resolve, uses)
			addVirtualMembers(uri, sym, resolve)
			idx.addDeclarationLocked(uri, sym, SourceProject)
		}
	}
}

type indexedText struct {
	text      string
	from      SymbolSource
	ideHelper bool
	grammar   token.Version
	clean     bool
}

type diskSource struct {
	size    int
	digest  uint64
	words   wordFilter
	grammar token.Version
	clean   bool
}

func (d diskSource) sameText(other diskSource) bool {
	return d.size == other.size && d.digest == other.digest
}

func (idx *Index) IndexFileWithSource(uri string, source string, src SymbolSource) {
	indexed, disk := idx.entryFor(source, src)
	grammars, already := idx.indexedAlready(uri, indexed, disk)
	if already {
		return
	}
	tree := parser.ParseTreeIn(source, grammars)
	file := parser.FileNodeOf(source, tree)
	if file == nil {
		return
	}
	decls := declarationsOf(uri, source, file, &indexed, &disk)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.replaceFileLocked(uri, indexed, disk, decls)
	if src != SourceVendor {
		idx.parses.put(indexedParse{uri: uri, text: source, tree: tree, file: file})
	}
}

func (idx *Index) entryFor(source string, src SymbolSource) (indexedText, diskSource) {
	indexed := indexedText{text: source, from: src}
	var disk diskSource
	if src == SourceVendor {
		disk = diskSource{size: len(source), digest: maphash.String(idx.textSeed, source)}
	}
	return indexed, disk
}

func declarationsOf(uri, source string, file *parser.FileNode, indexed *indexedText, disk *diskSource) []*Symbol {
	indexed.grammar, disk.grammar = file.Grammar, file.Grammar
	indexed.clean, disk.clean = file.Clean, file.Clean
	if indexed.from == SourceVendor {
		file.Detach()
		disk.words = newWordFilter(source)
	}
	return fileDeclarations(uri, file)
}

func (idx *Index) replaceFileLocked(uri string, indexed indexedText, disk diskSource, decls []*Symbol) {
	foreign := idx.foreignMembersLocked(uri)
	idx.removeFileSymbols(uri)
	if indexed.from == SourceVendor {
		idx.diskSources[uri] = disk
	} else {
		idx.fileSource[uri] = indexed
	}
	idx.addDeclarationsLocked(uri, decls, indexed.from)
	idx.reattachForeignMembersLocked(foreign)
}

// indexedAlready reports whether uri is indexed with this text already, and
// otherwise the grammars to parse it with: the project's range, after the
// grammar the file was read with before.
func (idx *Index) indexedAlready(uri string, indexed indexedText, disk diskSource) (phpparser.GrammarRange, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	grammars := idx.grammarsForLocked(indexed.from)
	if indexed.from == SourceVendor {
		previous, ok := idx.diskSources[uri]
		if !ok {
			return grammars, false
		}
		return grammars.After(previous.grammar), previous.sameText(disk)
	}
	previous, ok := idx.fileSource[uri]
	if !ok {
		return grammars, false
	}
	same := previous.text == indexed.text && previous.from == indexed.from && !previous.ideHelper
	return grammars.After(previous.grammar), same
}

// foreignMembersLocked returns, by class, the members other files added to
// the classes uri declares, such as an IDE helper file's @property columns
// on a model. Re-indexing uri replaces those classes, so the members are
// attached again to the new ones afterwards.
func (idx *Index) foreignMembersLocked(uri string) map[string][]*Symbol {
	var out map[string][]*Symbol
	for _, sym := range idx.fileSymbols[uri] {
		if sym.Kind.IsMember() {
			continue
		}
		for _, child := range sym.Children {
			if child.URI != uri && idx.symbols[child.FQN] == child {
				if out == nil {
					out = map[string][]*Symbol{}
				}
				out[sym.FQN] = append(out[sym.FQN], child)
			}
		}
	}
	return out
}

// reattachForeignMembersLocked gives each class back the members other files
// added to it, unless the class now declares a member of that name itself.
func (idx *Index) reattachForeignMembersLocked(foreign map[string][]*Symbol) {
	for fqn, members := range foreign {
		parent := idx.symbols[fqn]
		if parent == nil {
			continue
		}
		for _, m := range members {
			if idx.symbols[m.FQN] != m {
				continue
			}
			declared := false
			for _, c := range parent.Children {
				if c.Kind == m.Kind && c.Name == m.Name {
					declared = true
					break
				}
			}
			if !declared {
				parent.Children = append(parent.Children, m)
			}
		}
	}
}

// addDeclarationsLocked adds the symbols fileDeclarations built for uri. The
// caller holds the write lock and has removed the file's previous symbols.
func (idx *Index) addDeclarationsLocked(uri string, decls []*Symbol, src SymbolSource) {
	if _, ok := idx.fileSymbols[uri]; !ok {
		idx.fileSymbols[uri] = nil
		idx.files.add(uri)
	}
	for _, sym := range decls {
		idx.addDeclarationLocked(uri, sym, src)
	}
}

func (idx *Index) addDeclarationLocked(uri string, sym *Symbol, src SymbolSource) {
	var previous *Symbol
	if src == SourceBuiltin && sym.Kind.IsClassLike() {
		previous = idx.builtinLocked(sym.FQN)
	}
	idx.addSymbolWithSource(uri, sym, src)
	if !sym.Kind.IsClassLike() {
		return
	}
	kept := sym.Children[:0]
	for _, member := range sym.Children {
		if member.IsVirtual && idx.symbols[member.FQN] != nil {
			continue
		}
		idx.addSymbolWithSource(uri, member, src)
		kept = append(kept, member)
	}
	sym.Children = kept
	mergeEarlierLayer(sym, previous)
	idx.linkTypeLocked(sym)
}

func (idx *Index) addSymbol(uri string, sym *Symbol) {
	idx.generation.Add(1)
	if narrowsTypes(sym) {
		if idx.narrowingNames == nil {
			idx.narrowingNames = make(map[string]int)
		}
		idx.narrowingNames[FoldName(sym.Name)]++
	}
	if idx.declaredOverBuiltinLocked(sym) {
		if sym.Kind.IsMember() {
			idx.fileSymbols[uri] = append(idx.fileSymbols[uri], sym)
		} else {
			idx.shadowBuiltinLocked(sym)
		}
		return
	}
	if sym.Source != SourceGenerated && !sym.Kind.IsMember() {
		// A real declaration replaces a class generated under the same name.
		idx.dropGeneratedLocked(sym.FQN)
	}
	if sym.isGlobal() {
		idx.shadowLocked(sym)
	}
	idx.storeSymbolLocked(sym, pendingRemovals{})
	if len(sym.Attributes) > 0 {
		idx.attributedSymbols.Store(true)
	}
	idx.fileSymbols[uri] = append(idx.fileSymbols[uri], sym)
}

func (idx *Index) storeSymbolLocked(sym *Symbol, pending pendingRemovals) {
	if _, ok := idx.symbols[sym.FQN]; !ok {
		idx.indexNamesLocked(sym, pending)
	}
	idx.symbols[sym.FQN] = sym
}

func (idx *Index) indexNamesLocked(sym *Symbol, pending pendingRemovals) {
	if sym.Kind == KindClass && sym.Name == parser.AnonymousClassName {
		// Found by its FQN only: no one can write its name.
		return
	}
	if !pending.byName.take(sym.Name, sym.FQN) {
		if len(idx.nameIndex[sym.Name]) == 0 {
			idx.sortedNames.add(sym.Name)
		}
		idx.nameIndex[sym.Name] = append(idx.nameIndex[sym.Name], sym.FQN)
	}
	if sym.Kind.IsMember() {
		return
	}
	if ns := namespaceForFQN(sym.FQN); !pending.byNamespace.take(ns, sym.FQN) {
		idx.namespaceIndex[ns] = append(idx.namespaceIndex[ns], sym.FQN)
	}
	if key := FoldName(sym.FQN); !pending.byFold.take(key, sym.FQN) {
		idx.sortedFQNs.add(sym.FQN)
		idx.foldIndex[key] = append(idx.foldIndex[key], sym.FQN)
	}
}

// LookupFold finds a class-like or function the way PHP does, ignoring case:
// `new stdclass`, `PclZip` declared as `pclzip`, `floatVal()`. An exact match
// wins. match, when not nil, must accept the symbol (for example to want a
// class and not a function of the same name).
func (idx *Index) LookupFold(fqn string, match func(*Symbol) bool) *Symbol {
	idx.ensureClass(fqn)
	if sym := idx.lookupFold(fqn, match); sym != nil {
		return sym
	}
	if idx.loadBuiltinConstants(builtinConstantNamed(fqn)) {
		return idx.lookupFold(fqn, match)
	}
	return nil
}

func (idx *Index) lookupFold(fqn string, match func(*Symbol) bool) *Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if sym := idx.symbols[fqn]; sym != nil && (match == nil || match(sym)) {
		return sym
	}
	for _, candidate := range idx.foldIndex[FoldName(fqn)] {
		if sym := idx.symbols[candidate]; sym != nil && (match == nil || match(sym)) {
			return sym
		}
	}
	return nil
}

func (idx *Index) addSymbolWithSource(uri string, sym *Symbol, src SymbolSource) {
	sym.Source = src
	idx.addSymbol(uri, sym)
}

func (idx *Index) removeFileSymbols(uri string) {
	idx.generation.Add(1)
	var pending pendingRemovals
	for _, sym := range idx.fileSymbols[uri] {
		// A member this file added to a class another file declares (an IDE
		// helper's @property) leaves that class's members with it.
		if sym.Kind.IsMember() && sym.ParentFQN != "" {
			if parent := idx.symbols[sym.ParentFQN]; parent != nil && parent.URI != uri {
				parent.Children = withoutSymbol(parent.Children, sym)
			}
		}
		if narrowsTypes(sym) {
			key := FoldName(sym.Name)
			if idx.narrowingNames[key] <= 1 {
				delete(idx.narrowingNames, key)
			} else {
				idx.narrowingNames[key]--
			}
		}
		if !sym.Kind.IsMember() {
			// Classes generated from this one are rebuilt on their next lookup.
			idx.dropGeneratedFromLocked(sym.FQN)
		}
		if idx.symbols[sym.FQN] != sym {
			idx.unshadowLocked(sym)
			continue
		}
		if sym.isGlobal() && idx.promoteShadowedLocked(sym, pending) {
			continue
		}
		delete(idx.symbols, sym.FQN)
		pending.byName.add(sym.Name, sym.FQN)
		if !sym.Kind.IsMember() {
			pending.byNamespace.add(namespaceForFQN(sym.FQN), sym.FQN)
			pending.byFold.add(FoldName(sym.FQN), sym.FQN)
		}
		idx.unlinkTypeLocked(sym)
	}
	pending.byName.applyTo(idx.nameIndex)
	pending.byNamespace.applyTo(idx.namespaceIndex)
	pending.byFold.applyTo(idx.foldIndex)
	for name := range pending.byName {
		if len(idx.nameIndex[name]) == 0 {
			idx.sortedNames.remove(name)
		}
	}
	for _, fqns := range pending.byFold {
		for _, fqn := range fqns {
			idx.sortedFQNs.remove(fqn)
		}
	}
	if _, ok := idx.fileSymbols[uri]; ok {
		idx.files.remove(uri)
	}
	delete(idx.fileSymbols, uri)
	delete(idx.fileSource, uri)
	delete(idx.diskSources, uri)
	idx.parses.remove(uri)
	delete(idx.generatedURIs, uri)
}

func (idx *Index) shadowLocked(sym *Symbol) {
	prev := idx.symbols[sym.FQN]
	if prev == nil || prev == sym || !prev.isGlobal() || prev.Source == SourceGenerated || sym.Source == SourceGenerated ||
		(prev.Source == SourceBuiltin && sym.Source == SourceBuiltin) {
		return
	}
	if idx.shadowed == nil {
		idx.shadowed = make(map[string][]*Symbol)
	}
	idx.shadowed[sym.FQN] = append(idx.shadowed[sym.FQN], prev)
	idx.unlinkTypeLocked(prev)
}

func (idx *Index) unshadowLocked(sym *Symbol) {
	defs, ok := idx.shadowed[sym.FQN]
	if !ok {
		return
	}
	if defs = withoutSymbol(defs, sym); len(defs) > 0 {
		idx.shadowed[sym.FQN] = defs
	} else {
		delete(idx.shadowed, sym.FQN)
	}
}

func (idx *Index) promoteShadowedLocked(removed *Symbol, pending pendingRemovals) bool {
	defs := idx.shadowed[removed.FQN]
	if len(defs) == 0 {
		return false
	}
	promoted := defs[len(defs)-1]
	idx.unshadowLocked(promoted)
	idx.unlinkTypeLocked(removed)
	idx.storeSymbolLocked(promoted, pending)
	for _, child := range promoted.Children {
		idx.storeSymbolLocked(child, pending)
	}
	idx.linkTypeLocked(promoted)
	return true
}

func (idx *Index) linkTypeLocked(sym *Symbol) {
	fqn := sym.FQN
	if sym.Extends != "" {
		idx.setParentLocked(fqn, sym.Extends)
	}
	for _, parent := range sym.Implements {
		idx.implementsMap[fqn] = appendUnique(idx.implementsMap[fqn], parent)
		if sym.Kind == KindInterface {
			idx.subInterfaceMap[parent] = appendUnique(idx.subInterfaceMap[parent], fqn)
		} else {
			idx.reverseImplementsMap[parent] = appendUnique(idx.reverseImplementsMap[parent], fqn)
		}
	}
	for _, tr := range sym.Traits {
		idx.traitMap[fqn] = appendUnique(idx.traitMap[fqn], tr)
		key := FoldName(tr)
		idx.traitUsersMap[key] = appendUnique(idx.traitUsersMap[key], fqn)
	}
}

func (idx *Index) unlinkTypeLocked(sym *Symbol) {
	fqn := sym.FQN
	for _, parent := range idx.implementsMap[fqn] {
		if sym.Kind == KindInterface {
			idx.subInterfaceMap[parent] = removeFromSlice(idx.subInterfaceMap[parent], fqn)
		} else {
			idx.reverseImplementsMap[parent] = removeFromSlice(idx.reverseImplementsMap[parent], fqn)
		}
	}
	delete(idx.implementsMap, fqn)
	idx.clearParentLocked(fqn)
	for _, tr := range idx.traitMap[fqn] {
		key := FoldName(tr)
		if users := removeFromSlice(idx.traitUsersMap[key], fqn); len(users) > 0 {
			idx.traitUsersMap[key] = users
		} else {
			delete(idx.traitUsersMap, key)
		}
	}
	delete(idx.traitMap, fqn)
}

func resolveNames(names []string, resolve func(string) string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, resolve(name))
	}
	return out
}

func (idx *Index) clearParentLocked(fqn string) {
	parent, ok := idx.inheritanceMap[fqn]
	if !ok {
		return
	}
	key := FoldName(parent)
	if children := removeFromSlice(idx.childrenMap[key], fqn); len(children) > 0 {
		idx.childrenMap[key] = children
	} else {
		delete(idx.childrenMap, key)
	}
	delete(idx.inheritanceMap, fqn)
}

// withoutSymbol returns a copy of syms without sym; readers may hold the
// original slice.
func withoutSymbol(syms []*Symbol, sym *Symbol) []*Symbol {
	for i, s := range syms {
		if s == sym {
			out := make([]*Symbol, 0, len(syms)-1)
			out = append(out, syms[:i]...)
			return append(out, syms[i+1:]...)
		}
	}
	return syms
}

func namespaceForFQN(fqn string) string {
	if i := strings.LastIndex(fqn, "\\"); i >= 0 {
		return fqn[:i]
	}
	return ""
}

func shortName(fqn string) string {
	return fqn[strings.LastIndex(fqn, "\\")+1:]
}

// mergeEarlierLayer keeps what an earlier stub layer declared when a later one
// only adds members to the same class, as version deltas do. A method the later
// layer redeclares without native types takes them from the earlier one.
func mergeEarlierLayer(sym, previous *Symbol) {
	if previous == nil || previous.URI == sym.URI || previous.Kind != sym.Kind {
		return
	}
	declared := make(map[string]*Symbol, len(sym.Children))
	for _, child := range sym.Children {
		declared[child.Name] = child
	}
	for _, child := range previous.Children {
		if redeclared := declared[child.Name]; redeclared != nil {
			inheritNativeTypes(redeclared, child)
			continue
		}
		sym.Children = append(sym.Children, child)
	}
	if previous.URI == builtinRegistryURI {
		return
	}
	if sym.DocComment == "" {
		sym.DocComment = previous.DocComment
	}
	if len(sym.Templates) == 0 {
		sym.Templates = previous.Templates
	}
	if len(sym.Supertypes) == 0 {
		sym.Supertypes = previous.Supertypes
	}
	if sym.Extends == "" {
		sym.Extends = previous.Extends
	}
	for _, impl := range previous.Implements {
		sym.Implements = appendUnique(sym.Implements, impl)
	}
	for _, tr := range previous.Traits {
		sym.Traits = appendUnique(sym.Traits, tr)
	}
	if sym.traitRules == nil {
		sym.traitRules = previous.traitRules
	}
}

// inheritNativeTypes fills in the native return and parameter types method
// leaves out from earlier, the same method in an earlier layer. A parameter
// takes a type only from the parameter of the same name at its position.
func inheritNativeTypes(method, earlier *Symbol) {
	if method.Kind != KindMethod || earlier.Kind != KindMethod {
		return
	}
	if method.ReturnType == "" {
		method.ReturnType = earlier.ReturnType
	}
	for i := range min(len(method.Params), len(earlier.Params)) {
		if p := &method.Params[i]; p.Type == "" && p.Name == earlier.Params[i].Name {
			p.Type = earlier.Params[i].Type
		}
	}
}

func indexAttributes(attrs []parser.AttributeDef, resolve func(string) string) []Attribute {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]Attribute, 0, len(attrs))
	for _, attr := range attrs {
		out = append(out, Attribute{Name: attr.Name, FQN: resolve(attr.Name), Args: attr.Args})
	}
	return out
}

func docMethodSymbol(classFQN, uri string, method parser.DocMethod, resolve func(string) string, templates map[string]bool) *Symbol {
	sym := &Symbol{
		Name:       method.Name,
		FQN:        classFQN + "::" + method.Name,
		Kind:       KindMethod,
		URI:        uri,
		Visibility: "public",
		ReturnType: resolveDocTypeString(method.ReturnType, resolve, templates),
		ParentFQN:  classFQN,
		IsVirtual:  true,
		IsStatic:   method.IsStatic,
		DocComment: method.Description,
	}
	if len(method.Params) > 0 {
		sym.Params = make([]ParamInfo, len(method.Params))
		for i, p := range method.Params {
			sym.Params[i] = ParamInfo{
				Name:         p.Name,
				Type:         resolveDocTypeString(p.Type, resolve, templates),
				DefaultValue: p.Default,
				IsVariadic:   p.IsVariadic,
				IsReference:  p.IsReference,
			}
		}
	}
	return sym
}

func (idx *Index) Lookup(fqn string) *Symbol {
	if sym := idx.lookupExact(fqn); sym != nil {
		return sym
	}
	if idx.loadBuiltinConstants(builtinConstantNamed(fqn)) || idx.ensureClass(fqn) {
		return idx.lookupExact(fqn)
	}
	return nil
}

func (idx *Index) lookupExact(fqn string) *Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.symbols[fqn]
}

// LookupTypeAlias returns the alias declared or imported on the given owner symbol.
func (idx *Index) LookupTypeAlias(ownerFQN, aliasName string) (TypeAlias, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	owner := idx.symbols[ownerFQN]
	if owner == nil || owner.TypeAliases == nil {
		return TypeAlias{}, false
	}
	alias, ok := owner.TypeAliases[aliasName]
	return alias, ok
}

func (idx *Index) LookupByName(name string) []*Symbol {
	idx.loadBuiltinConstants(builtinConstantNamed(name))
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	for _, fqn := range idx.nameIndex[name] {
		if sym, ok := idx.symbols[fqn]; ok {
			results = append(results, sym)
		}
	}
	return results
}

// ensureSortedNames brings the sorted name list in step with the index,
// taking the write lock only when names were added or removed since.
func (idx *Index) ensureSortedNames() {
	idx.mu.RLock()
	stale := idx.sortedNames.needsUpdate()
	idx.mu.RUnlock()
	if !stale {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedNamesLocked()
}

func (idx *Index) updateSortedNamesLocked() {
	if !idx.sortedNames.needsUpdate() {
		return
	}
	idx.sortedNames.update(func(yield func(string)) {
		for name := range idx.nameIndex {
			yield(name)
		}
	})
}

// ensureSortedFQNs is ensureSortedNames for the sorted FQN list.
func (idx *Index) ensureSortedFQNs() {
	idx.mu.RLock()
	stale := idx.sortedFQNs.needsUpdate()
	idx.mu.RUnlock()
	if !stale {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedFQNsLocked()
}

func (idx *Index) updateSortedFQNsLocked() {
	if !idx.sortedFQNs.needsUpdate() {
		return
	}
	idx.sortedFQNs.update(func(yield func(string)) {
		for fqn, sym := range idx.symbols {
			// Only top-level symbols are needed for FQN-prefix search, and
			// never an anonymous class, which no one can write.
			if sym.Kind.IsMember() || sym.Name == parser.AnonymousClassName {
				continue
			}
			yield(fqn)
		}
	})
}

// FirstDeclaredByName returns the declared symbols (not builtins, and with a
// file) whose kind keep accepts, in case-insensitive name order, stopping at
// the first name that brings the count to limit or beyond. Every symbol of
// that last name is included, so which ones are returned doesn't depend on
// the order they were indexed in.
func (idx *Index) FirstDeclaredByName(limit int, keep func(SymbolKind) bool) []*Symbol {
	if limit <= 0 {
		return nil
	}
	idx.ensureSortedNames()

	idx.mu.RLock()
	defer idx.mu.RUnlock()
	results := make([]*Symbol, 0, limit)
	for _, name := range idx.sortedNames.keys {
		for _, fqn := range idx.nameIndex[name] {
			sym, ok := idx.symbols[fqn]
			if !ok || IsBuiltin(sym) || sym.URI == "" || !keep(sym.Kind) {
				continue
			}
			results = append(results, sym)
		}
		if len(results) >= limit {
			break
		}
	}
	return results
}

func (idx *Index) SearchByPrefix(prefix string) []*Symbol {
	idx.loadBuiltinConstants(builtinConstantsWithPrefix(prefix))
	// Empty prefix: return all symbols without touching the sorted slice.
	if prefix == "" {
		idx.mu.RLock()
		defer idx.mu.RUnlock()
		var results []*Symbol
		for _, fqns := range idx.nameIndex {
			for _, fqn := range fqns {
				if sym, ok := idx.symbols[fqn]; ok {
					results = append(results, sym)
				}
			}
		}
		return results
	}

	idx.ensureSortedNames()

	// Binary search for the first matching prefix under a read lock.
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	lp := FoldName(prefix)
	names := idx.sortedNames.keys
	start := sort.Search(len(names), func(i int) bool {
		return compareFold(names[i], lp) >= 0
	})

	var results []*Symbol
	for i := start; i < len(names); i++ {
		name := names[i]
		if !hasFoldPrefix(name, lp) {
			break
		}
		for _, fqn := range idx.nameIndex[name] {
			if sym, ok := idx.symbols[fqn]; ok {
				results = append(results, sym)
			}
		}
	}
	return results
}

// SearchByFQNPrefix returns symbols whose FQN starts with the given prefix,
// plus unique namespace segments at the next level for progressive completion.
// For example, prefix "Illuminate\" returns both direct symbols in that namespace
// and child namespace names like "Foundation", "Http", "Support", etc.
// Uses binary search over a sorted FQN slice — O(log N + K) where K is the
// number of matching symbols.
func (idx *Index) SearchByFQNPrefix(prefix string) ([]*Symbol, []string) {
	idx.ensureSortedFQNs()

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	lp := FoldName(prefix)
	fqns := idx.sortedFQNs.keys
	// Find the first FQN >= prefix (case-insensitive)
	start := sort.Search(len(fqns), func(i int) bool {
		return compareFold(fqns[i], lp) >= 0
	})

	var syms []*Symbol
	nsSeen := make(map[string]bool)
	var nsSegments []string

	for i := start; i < len(fqns); i++ {
		fqn := fqns[i]
		if !hasFoldPrefix(fqn, lp) {
			break
		}
		sym, ok := idx.symbols[fqn]
		if !ok {
			continue
		}
		// Compute the suffix after the prefix (using original case for slicing)
		// Account for case-insensitive prefix match: find actual offset
		rest := fqn[len(prefix):]
		if sepIdx := strings.Index(rest, "\\"); sepIdx >= 0 {
			// This symbol is in a deeper namespace — extract the next segment
			seg := rest[:sepIdx]
			if seg != "" && !nsSeen[seg] {
				nsSeen[seg] = true
				nsSegments = append(nsSegments, seg)
			}
		} else {
			// Direct member of this namespace prefix
			syms = append(syms, sym)
		}
	}
	return syms, nsSegments
}

// WarmSearchIndexes eagerly builds the sorted lookup slices used by prefix and
// FQN-prefix search so serving reads can stay on the read lock path only.
func (idx *Index) WarmSearchIndexes() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedNamesLocked()
	idx.updateSortedFQNsLocked()
}

func (idx *Index) GetFileSymbols(uri string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.fileSymbols[uri]
}

func (idx *Index) GetClassMembers(classFQN string) []*Symbol {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.getClassMembersRecursive(classFQN, make(map[string]bool))
}

func (idx *Index) TraitMembers(fqn string) []*Symbol {
	idx.ensureClass(fqn)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.appendTraitMembersLocked(nil, idx.traitMap[fqn], idx.traitRulesLocked(fqn), map[string]bool{fqn: true})
}

func (idx *Index) appendTraitMembersLocked(members []*Symbol, traits []string, rules *traitRules, visited map[string]bool) []*Symbol {
	start := len(members)
	var aliases []*Symbol
	for _, tr := range traits {
		if rules == nil {
			members = append(members, idx.getClassMembersRecursive(tr, visited)...)
			continue
		}
		for _, member := range idx.getClassMembersRecursive(tr, visited) {
			kept, renamed := rules.adapt(tr, member)
			aliases = append(aliases, renamed...)
			if kept != nil {
				members = append(members, kept)
			}
		}
	}
	members = append(members, aliases...)
	return members[:start+len(withoutAbstractsImplemented(members[start:]))]
}

func withoutAbstractsImplemented(members []*Symbol) []*Symbol {
	if !slices.ContainsFunc(members, isAbstractMethod) {
		return members
	}
	concrete := make(map[string]bool)
	for _, m := range members {
		if m.Kind == KindMethod && !m.IsAbstract {
			concrete[FoldName(m.Name)] = true
		}
	}
	if len(concrete) == 0 {
		return members
	}
	return slices.DeleteFunc(members, func(m *Symbol) bool {
		return isAbstractMethod(m) && concrete[FoldName(m.Name)]
	})
}

func isAbstractMethod(m *Symbol) bool {
	return m.Kind == KindMethod && m.IsAbstract
}

func (idx *Index) getClassMembersRecursive(fqn string, visited map[string]bool) []*Symbol {
	// A union, intersection or DNF type has the members of each class in it.
	if strings.ContainsAny(fqn, "|&(") {
		var members []*Symbol
		for _, part := range strings.FieldsFunc(fqn, func(r rune) bool { return strings.ContainsRune("|&()", r) }) {
			members = append(members, idx.getClassMembersRecursive(strings.TrimPrefix(strings.TrimPrefix(part, "?"), "\\"), visited)...)
		}
		return members
	}
	if visited[fqn] {
		return nil
	}
	visited[fqn] = true
	var own []*Symbol
	var rules *traitRules
	if sym, ok := idx.symbols[fqn]; ok {
		own, rules = sym.Children, sym.traitRules
		if sym.Kind == KindTrait {
			defer delete(visited, fqn)
		}
	}
	return idx.membersLocked(own, idx.traitMap[fqn], rules, idx.inheritanceMap[fqn], idx.implementsMap[fqn], visited)
}

func (idx *Index) Definitions(fqn string) []*Symbol {
	idx.ensureClass(fqn)
	idx.loadBuiltinConstants(builtinConstantNamed(fqn))
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	current := idx.symbols[fqn]
	if current == nil {
		return nil
	}
	shadowed := idx.shadowed[fqn]
	defs := make([]*Symbol, 0, 1+len(shadowed))
	return append(append(defs, current), shadowed...)
}

func (idx *Index) DefinitionMembers(def *Symbol) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if idx.symbols[def.FQN] == def {
		return idx.getClassMembersRecursive(def.FQN, make(map[string]bool))
	}
	return idx.membersLocked(def.Children, def.Traits, def.traitRules, def.Extends, def.Implements, map[string]bool{def.FQN: true})
}

func (idx *Index) membersLocked(own []*Symbol, traits []string, rules *traitRules, parent string, interfaces []string, visited map[string]bool) []*Symbol {
	members := append([]*Symbol(nil), own...)
	// PHP's precedence: the class's own members, then its traits', then the
	// parent's. Callers take the first match, so the order matters.
	members = idx.appendTraitMembersLocked(members, traits, rules, visited)
	if parent != "" {
		members = append(members, idx.getClassMembersRecursive(parent, visited)...)
	}
	// Interfaces come last: their constants, and the methods nothing above
	// declares, which an abstract class may leave to its subclasses. A method
	// the class or a parent declares wins over the interface's signature.
	var declared map[string]bool
	for _, iface := range interfaces {
		for _, member := range idx.getClassMembersRecursive(iface, visited) {
			switch member.Kind {
			case KindConstant:
				members = append(members, member)
			case KindMethod:
				if declared == nil {
					declared = methodNames(members)
				}
				key := FoldName(member.Name)
				if !declared[key] {
					declared[key] = true
					members = append(members, member)
				}
			}
		}
	}
	return members
}

// methodNames returns the lowercased names of the methods in members.
func methodNames(members []*Symbol) map[string]bool {
	names := make(map[string]bool, len(members))
	for _, m := range members {
		if m.Kind == KindMethod {
			names[FoldName(m.Name)] = true
		}
	}
	return names
}

// HasAttributedSymbols reports whether anything indexed so far has attributes.
func (idx *Index) HasAttributedSymbols() bool {
	return idx.attributedSymbols.Load()
}

// OverridesInherited reports whether a class-like inherits a method of this name
// from a parent, interface or trait. known is false when one of those isn't
// indexed, so the answer can't be trusted.
func (idx *Index) OverridesInherited(classFQN, method string) (overrides, known bool) {
	return idx.overridesInherited(classFQN, method, KindMethod)
}

// OverridesInheritedConstant is OverridesInherited for a class constant or
// enum case, which PHP 8.6's #[\Override] may mark: whether an ancestor
// declares a constant of that name. Constant names are case-sensitive.
func (idx *Index) OverridesInheritedConstant(classFQN, name string) (overrides, known bool) {
	return idx.overridesInherited(classFQN, name, KindConstant)
}

func (idx *Index) overridesInherited(classFQN, method string, kind SymbolKind) (overrides, known bool) {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	known = true
	visited := map[string]bool{classFQN: true}
	var walk func(fqn string, viaTrait bool)
	walk = func(fqn string, viaTrait bool) {
		if visited[fqn] {
			return
		}
		visited[fqn] = true
		sym, ok := idx.symbols[fqn]
		if !ok {
			known = false
			return
		}
		for _, child := range sym.Children {
			// Of a trait's methods, only abstract ones are overridden rather than
			// just being the same method.
			sameName := EqualFold(child.Name, method)
			if kind == KindConstant {
				sameName = child.Name == method
			}
			if child.Kind == kind && sameName && child.Visibility != "private" && (!viaTrait || child.IsAbstract) {
				overrides = true
			}
		}
		// A parent class's traits are part of that class, so their concrete
		// methods are overridden too; only the class's own traits (and the
		// traits they use) merely provide the same method.
		idx.walkAncestors(fqn, func(next string, isTrait bool) { walk(next, viaTrait && isTrait) })
	}
	idx.walkAncestors(classFQN, func(next string, isTrait bool) { walk(next, isTrait) })
	return overrides, known
}

func (idx *Index) walkAncestors(fqn string, visit func(next string, isTrait bool)) {
	if parent, ok := idx.inheritanceMap[fqn]; ok {
		visit(parent, false)
	}
	for _, iface := range idx.implementsMap[fqn] {
		visit(iface, false)
	}
	for _, tr := range idx.traitMap[fqn] {
		visit(tr, true)
	}
}

// IsSubtypeOf reports whether child is parent or extends, implements or uses
// it, directly or further up. Only child's ancestors are visited.
func (idx *Index) IsSubtypeOf(child, parent string) bool {
	idx.ensureClass(child)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.isSubtypeOfLocked(child, parent)
}

func (idx *Index) isSubtypeOfLocked(child, parent string) bool {
	if EqualFold(child, parent) {
		return true
	}
	visited := map[string]bool{child: true}
	found := false
	var walk func(fqn string)
	walk = func(fqn string) {
		idx.walkAncestors(fqn, func(next string, _ bool) {
			if found || visited[next] {
				return
			}
			visited[next] = true
			if EqualFold(next, parent) {
				found = true
				return
			}
			walk(next)
		})
	}
	walk(child)
	return found
}

func (idx *Index) GetInheritanceChain(classFQN string) []string {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var chain []string
	visited := make(map[string]bool)
	current := classFQN
	for {
		if visited[current] {
			break
		}
		visited[current] = true
		parent, ok := idx.inheritanceMap[current]
		if !ok || parent == "" {
			break
		}
		chain = append(chain, parent)
		current = parent
	}
	return chain
}

// GetDescendants returns all classes that directly or indirectly extend baseFQN.
func (idx *Index) GetDescendants(baseFQN string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	for childFQN, parentFQN := range idx.inheritanceMap {
		if idx.isDescendantOf(childFQN, baseFQN, make(map[string]bool)) {
			if sym, ok := idx.symbols[childFQN]; ok {
				results = append(results, sym)
			}
		}
		_ = parentFQN
	}
	return results
}

func (idx *Index) isDescendantOf(fqn, baseFQN string, visited map[string]bool) bool {
	if visited[fqn] {
		return false
	}
	visited[fqn] = true
	parent, ok := idx.inheritanceMap[fqn]
	if !ok || parent == "" {
		return false
	}
	if parent == baseFQN {
		return true
	}
	return idx.isDescendantOf(parent, baseFQN, visited)
}

// AddVirtualMember adds a virtual member to an existing class symbol.
// Thread-safe — acquires the write lock.
func (idx *Index) AddVirtualMember(parentFQN string, member *Symbol) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.symbols[member.FQN] != nil {
		return // already exists
	}
	parent := idx.symbols[parentFQN]
	if parent == nil {
		return
	}
	member.ParentFQN = parentFQN
	parent.Children = append(parent.Children, member)
	idx.addSymbol(member.URI, member)
}

func (idx *Index) RefineProperty(fqn, fallbackType string, readonly bool) bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	existing := idx.symbols[fqn]
	if existing == nil {
		return false
	}
	refined := *existing
	if refined.Type == "" || refined.Type == "mixed" {
		refined.Type = fallbackType
	}
	refined.IsReadonly = refined.IsReadonly || readonly
	if refined.Type != existing.Type || refined.IsReadonly != existing.IsReadonly {
		idx.replaceSymbolLocked(existing, &refined)
	}
	return true
}

func (idx *Index) replaceSymbolLocked(old, replacement *Symbol) {
	idx.generation.Add(1)
	idx.symbols[old.FQN] = replacement
	idx.fileSymbols[old.URI] = withSymbolReplaced(idx.fileSymbols[old.URI], old, replacement)
	if parent := idx.symbols[old.ParentFQN]; parent != nil {
		parent.Children = withSymbolReplaced(parent.Children, old, replacement)
	}
}

func withSymbolReplaced(syms []*Symbol, old, replacement *Symbol) []*Symbol {
	for i, s := range syms {
		if s == old {
			out := append([]*Symbol(nil), syms...)
			out[i] = replacement
			return out
		}
	}
	return syms
}

func (idx *Index) GetImplementors(ifaceFQN string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	seen := make(map[string]bool)
	for _, classFQN := range idx.reverseImplementsMap[ifaceFQN] {
		idx.collectImplementorLocked(classFQN, seen, &results)
	}
	return results
}

func (idx *Index) collectImplementorLocked(classFQN string, seen map[string]bool, results *[]*Symbol) {
	if seen[classFQN] {
		return
	}
	seen[classFQN] = true
	if sym, ok := idx.symbols[classFQN]; ok {
		*results = append(*results, sym)
	}
	for childFQN, parentFQN := range idx.inheritanceMap {
		if parentFQN == classFQN {
			idx.collectImplementorLocked(childFQN, seen, results)
		}
	}
}

func (idx *Index) GetImplementedInterfaces(classFQN string) []string {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.implementsMap[classFQN]
}

func (idx *Index) GetNamespaceMembers(ns string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	for _, fqn := range idx.namespaceIndex[ns] {
		if sym, ok := idx.symbols[fqn]; ok {
			results = append(results, sym)
		}
	}
	return results
}

func symRange(line, col, nameLen int) textpos.Range {
	start := textpos.Position{Line: line, Character: col}
	end := textpos.Position{Line: line, Character: col + nameLen}
	return textpos.Range{Start: start, End: end}
}

func buildFQN(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "\\" + name
}

var phpBuiltinTypes = map[string]bool{
	"string": true, "int": true, "float": true, "bool": true, "array": true,
	"object": true, "callable": true, "iterable": true, "void": true, "never": true,
	"null": true, "false": true, "true": true, "mixed": true, "self": true,
	"static": true, "parent": true, "resource": true,
}

// IsPHPBuiltinType returns true if the name is a PHP primitive/built-in type.
func IsPHPBuiltinType(name string) bool {
	return phpBuiltinTypes[FoldName(name)]
}

// IsBuiltin reports whether the symbol comes from the PHP builtin registry
// or embedded stubs. Built-in symbols are opaque to navigation: callers
// should not return a Location for them or scan the workspace for refs.
func IsBuiltin(sym *Symbol) bool {
	return sym != nil && sym.Source == SourceBuiltin
}

func resolveTypeName(name string, currentNs string, uses []parser.UseNode) string {
	if name == "" {
		return ""
	}
	// Strip nullable prefix for resolution, then re-add
	prefix := ""
	if strings.HasPrefix(name, "?") {
		prefix = "?"
		name = name[1:]
	}
	// Union, intersection and DNF types keep their shape: (App\A&App\B)|null.
	if strings.ContainsAny(name, "|&(") {
		var sb strings.Builder
		start := 0
		for i := 0; i <= len(name); i++ {
			if i < len(name) && !strings.ContainsRune("|&()", rune(name[i])) {
				continue
			}
			if i > start {
				sb.WriteString(resolveTypeName(name[start:i], currentNs, uses))
			}
			if i < len(name) {
				sb.WriteByte(name[i])
			}
			start = i + 1
		}
		return prefix + sb.String()
	}
	// Built-in types are never namespace-qualified
	if phpBuiltinTypes[FoldName(name)] {
		return prefix + name
	}
	return prefix + parser.ResolveImportedName(name, currentNs, uses, "class")
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

type pendingRemovals struct {
	byName, byNamespace, byFold keyedRemovals
}

type keyedRemovals map[string][]string

func (r *keyedRemovals) add(key, fqn string) {
	if *r == nil {
		*r = make(keyedRemovals)
	}
	(*r)[key] = append((*r)[key], fqn)
}

func (r keyedRemovals) take(key, fqn string) bool {
	fqns := r[key]
	i := slices.Index(fqns, fqn)
	if i < 0 {
		return false
	}
	if fqns = slices.Delete(fqns, i, i+1); len(fqns) > 0 {
		r[key] = fqns
	} else {
		delete(r, key)
	}
	return true
}

func (r keyedRemovals) applyTo(index map[string][]string) {
	for key, fqns := range r {
		if kept := withoutAll(index[key], fqns); len(kept) > 0 {
			index[key] = kept
		} else {
			delete(index, key)
		}
	}
}

func withoutAll(slice, drop []string) []string {
	kept := slice[:0]
	if len(drop) == 1 {
		for _, s := range slice {
			if s != drop[0] {
				kept = append(kept, s)
			}
		}
	} else {
		dropped := make(map[string]struct{}, len(drop))
		for _, s := range drop {
			dropped[s] = struct{}{}
		}
		for _, s := range slice {
			if _, ok := dropped[s]; !ok {
				kept = append(kept, s)
			}
		}
	}
	clear(slice[len(kept):])
	return kept
}

func removeFromSlice(slice []string, item string) []string {
	result := make([]string, 0, len(slice))
	for _, s := range slice {
		if s != item {
			result = append(result, s)
		}
	}
	return result
}

// GetAllFileURIs returns all file URIs that have been indexed.
func (idx *Index) GetAllFileURIs() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	uris := make([]string, 0, len(idx.fileSymbols))
	for uri := range idx.fileSymbols {
		if idx.generatedURIs[uri] {
			continue // not a file on disk
		}
		uris = append(uris, uri)
	}
	return uris
}

// AddTemplateFile records a template (a Blade view) in the workspace. Only its
// URI is kept.
func (idx *Index) AddTemplateFile(uri string) {
	idx.mu.Lock()
	if idx.templateFiles == nil {
		idx.templateFiles = make(map[string]struct{})
	}
	idx.templateFiles[uri] = struct{}{}
	idx.files.add(uri)
	idx.mu.Unlock()
}

// TemplateFileURIs returns the URIs recorded with AddTemplateFile, as a new
// slice.
func (idx *Index) TemplateFileURIs() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	uris := make([]string, 0, len(idx.templateFiles))
	for uri := range idx.templateFiles {
		uris = append(uris, uri)
	}
	return uris
}

// GetFileSource returns the source of an indexed file. A vendor file's source
// isn't kept in memory, so it is read from disk on every call, and may differ
// from the text it was indexed from if the file changed since. It returns ""
// for a file that isn't indexed or can't be read.
func (idx *Index) GetFileSource(uri string) string {
	idx.mu.RLock()
	entry, stored := idx.fileSource[uri]
	_, onDisk := idx.diskSources[uri]
	idx.mu.RUnlock()
	if stored || !onDisk {
		return entry.text
	}
	text, err := ReadURIText(uri)
	if err != nil {
		return ""
	}
	return text
}

// RemoveVendorFilesExcept removes the symbols of every vendor file not in
// keep, and returns how many files it removed.
func (idx *Index) RemoveVendorFilesExcept(keep map[string]struct{}) int {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	removed := 0
	for uri := range idx.diskSources {
		if _, ok := keep[uri]; !ok {
			idx.removeFileSymbols(uri)
			removed++
		}
	}
	return removed
}

// MayMention reports whether the file at uri may contain word, ignoring
// case. It is false only when the file certainly doesn't: a vendor file
// whose words, as indexed, don't include it. Every other file may. word must
// be a single name: the filter splits the source at every character that
// can't be part of one, the backslash included, so a qualified name such as
// Foo\Bar is not found even in a file that contains it.
func (idx *Index) MayMention(uri, word string) bool {
	idx.mu.RLock()
	disk, onDisk := idx.diskSources[uri]
	idx.mu.RUnlock()
	return !onDisk || disk.words.mayContain(word)
}

// Ready reports whether at least one full workspace + composer indexing pass
// has completed. Diagnostic rules that depend on cross-file symbol presence
// (unknown-class, unknown-function, unknown-member) should consult this and
// suppress findings during the warm-up window.
func (idx *Index) Ready() bool {
	return idx.ready.Load()
}

// MarkReady flips the index into the ready state. Called once by the LSP
// server after the async workspace + composer indexers finish. Safe to call
// multiple times.
func (idx *Index) MarkReady() {
	idx.ready.Store(true)
	idx.loader.Store(nil)
}

// TraitsOf returns a copy of the trait FQNs used by the class identified by
// fqn. Returns nil when the class uses no traits or is not indexed. The
// returned slice is safe to use after the lock is released.
func (idx *Index) TraitsOf(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return append([]string(nil), idx.traitMap[fqn]...)
}

func (idx *Index) LookupStandalone(word, enclosingFQN string) *Symbol {
	name := word
	if i := strings.LastIndex(word, "\\"); i >= 0 {
		name = word[i+1:]
	}
	var candidates []*Symbol
	for _, sym := range idx.LookupByName(name) {
		if sym.ParentFQN == "" || sym.ParentFQN == enclosingFQN {
			candidates = append(candidates, sym)
		}
	}
	return PickBestStandalone(candidates, word)
}

// PickBestStandalone selects the most appropriate symbol when multiple symbols
// share the same short name and the word appears in standalone context (not
// after -> or ::). Prefers functions over classes over constants over
// methods/properties. Among equally-ranked kinds, prefers an exact case match.
func PickBestStandalone(syms []*Symbol, word string) *Symbol {
	var best *Symbol
	bestRank := 999
	bestExact := false

	for _, s := range syms {
		// Properties are never standalone in PHP — they require -> or :: access.
		if s.Kind == KindProperty {
			continue
		}
		r := standaloneRank(s)
		exact := s.Name == word
		if r < bestRank || (r == bestRank && exact && !bestExact) {
			best = s
			bestRank = r
			bestExact = exact
		}
	}
	return best
}

func standaloneRank(s *Symbol) int {
	switch s.Kind {
	case KindFunction:
		return 0
	case KindClass, KindInterface, KindEnum, KindTrait:
		return 1
	case KindConstant, KindEnumCase:
		return 2
	default: // KindMethod, KindProperty
		return 3
	}
}

// setParentLocked records that fqn extends parent, in both directions.
func (idx *Index) setParentLocked(fqn, parent string) {
	if old, ok := idx.inheritanceMap[fqn]; ok && old != parent {
		key := FoldName(old)
		idx.childrenMap[key] = removeFromSlice(idx.childrenMap[key], fqn)
	}
	idx.inheritanceMap[fqn] = parent
	key := FoldName(parent)
	idx.childrenMap[key] = appendUnique(idx.childrenMap[key], fqn)
}

// Implementations returns every class-like below fqn: the classes that extend
// it, the interfaces that extend it, the classes that implement any of those,
// and so on down, nearest first. Like Subclasses, it follows reverse maps and
// visits only what is below fqn.
func (idx *Index) Implementations(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []string
	seen := map[string]bool{FoldName(fqn): true}
	queue := []string{fqn}
	visit := func(names []string) {
		for _, name := range names {
			key := FoldName(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
			queue = append(queue, name)
		}
	}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		idx.directSubtypesLocked(next, visit)
	}
	return out
}

func (idx *Index) DirectSubtypes(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []string
	seen := map[string]bool{FoldName(fqn): true}
	idx.directSubtypesLocked(fqn, func(names []string) {
		for _, name := range names {
			if key := FoldName(name); !seen[key] {
				seen[key] = true
				out = append(out, name)
			}
		}
	})
	return out
}

func (idx *Index) directSubtypesLocked(fqn string, visit func([]string)) {
	visit(idx.childrenMap[FoldName(fqn)])
	visit(idx.reverseImplementsMap[fqn])
	visit(idx.subInterfaceMap[fqn])
	visit(idx.traitUsersMap[FoldName(fqn)])
}

func (idx *Index) DirectSupertypes(fqn string) []string {
	idx.ensureGenerated(fqn)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []string
	idx.walkAncestors(fqn, func(next string, _ bool) { out = append(out, next) })
	return out
}

// Subclasses returns every class that extends fqn, directly or further down,
// nearest first. It follows the parent → children map, so it visits only the
// classes below fqn rather than every inheritance edge. Parent names match
// regardless of case, as in PHP.
func (idx *Index) Subclasses(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []string
	seen := map[string]bool{FoldName(fqn): true}
	queue := []string{fqn}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, child := range idx.childrenMap[FoldName(next)] {
			key := FoldName(child)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}
