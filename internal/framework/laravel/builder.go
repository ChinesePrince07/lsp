package laravel

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type BuilderNames int

const (
	BuilderColumns BuilderNames = iota + 1
	BuilderDBColumns
	BuilderRelations
)

type BuilderArray int

const (
	NoNamesInArray BuilderArray = iota
	NameList
	NamesOrNameKeys
	NameKeys
)

type BuilderSecondName int

const (
	NoSecondName BuilderSecondName = iota
	RelatedModelColumn
	KeyColumn
	ComparedColumn
)

type BuilderMethod struct {
	Parameter    string
	Names        BuilderNames
	Array        BuilderArray
	MayNameAlias bool
	Second       BuilderSecondName
}

func (m BuilderMethod) SecondNameAt(argCount int) (int, bool) {
	switch m.Second {
	case RelatedModelColumn, KeyColumn:
		return 1, true
	case ComparedColumn:
		if argCount > 2 {
			return 2, true
		}
		return 1, true
	}
	return 0, false
}

func (m BuilderMethod) SecondParameter() string {
	switch m.Second {
	case RelatedModelColumn:
		return "column"
	case KeyColumn:
		return "key"
	case ComparedColumn:
		return "second"
	}
	return ""
}

func (m BuilderMethod) NamesValues() bool {
	return m.Array == NameList || m.Array == NamesOrNameKeys
}

func (m BuilderMethod) NamesKeys() bool {
	return m.Array == NameKeys || m.Array == NamesOrNameKeys
}

var builderMethods = map[string]BuilderMethod{
	"where":           {Parameter: "column", Names: BuilderColumns, Array: NameKeys},
	"whereIn":         {Parameter: "column", Names: BuilderColumns},
	"whereNotIn":      {Parameter: "column", Names: BuilderColumns},
	"whereNull":       {Parameter: "columns", Names: BuilderColumns, Array: NameList},
	"whereNotNull":    {Parameter: "columns", Names: BuilderColumns, Array: NameList},
	"whereBetween":    {Parameter: "column", Names: BuilderColumns},
	"whereNotBetween": {Parameter: "column", Names: BuilderColumns},
	"whereDate":       {Parameter: "column", Names: BuilderColumns},
	"whereMonth":      {Parameter: "column", Names: BuilderColumns},
	"whereDay":        {Parameter: "column", Names: BuilderColumns},
	"whereYear":       {Parameter: "column", Names: BuilderColumns},
	"whereTime":       {Parameter: "column", Names: BuilderColumns},
	"whereColumn":     {Parameter: "first", Names: BuilderColumns, Second: ComparedColumn},
	"orWhereColumn":   {Parameter: "first", Names: BuilderColumns, Second: ComparedColumn},
	"orderBy":         {Parameter: "column", Names: BuilderColumns, MayNameAlias: true},
	"orderByDesc":     {Parameter: "column", Names: BuilderColumns, MayNameAlias: true},
	"latest":          {Parameter: "column", Names: BuilderColumns, MayNameAlias: true},
	"oldest":          {Parameter: "column", Names: BuilderColumns, MayNameAlias: true},
	"groupBy":         {Parameter: "groups", Names: BuilderColumns, Array: NameList, MayNameAlias: true},
	"having":          {Parameter: "column", Names: BuilderColumns, MayNameAlias: true},
	"select":          {Parameter: "columns", Names: BuilderColumns, Array: NameList},
	"addSelect":       {Parameter: "column", Names: BuilderColumns, Array: NameList},
	"pluck":           {Parameter: "column", Names: BuilderColumns, Second: KeyColumn},
	"value":           {Parameter: "column", Names: BuilderColumns},
	"increment":       {Parameter: "column", Names: BuilderColumns},
	"decrement":       {Parameter: "column", Names: BuilderColumns},
	"get":             {Parameter: "columns", Names: BuilderDBColumns, Array: NameList},
	"with":            {Parameter: "relations", Names: BuilderRelations, Array: NamesOrNameKeys},
	"without":         {Parameter: "relations", Names: BuilderRelations, Array: NameList},
	"has":             {Parameter: "relation", Names: BuilderRelations},
	"doesntHave":      {Parameter: "relation", Names: BuilderRelations},
	"whereHas":        {Parameter: "relation", Names: BuilderRelations},
	"whereDoesntHave": {Parameter: "relation", Names: BuilderRelations},
	"withCount":       {Parameter: "relations", Names: BuilderRelations, Array: NamesOrNameKeys},
	"withSum":         {Parameter: "relation", Names: BuilderRelations, Array: NamesOrNameKeys, Second: RelatedModelColumn},
	"withAvg":         {Parameter: "relation", Names: BuilderRelations, Array: NamesOrNameKeys, Second: RelatedModelColumn},
	"withMin":         {Parameter: "relation", Names: BuilderRelations, Array: NamesOrNameKeys, Second: RelatedModelColumn},
	"withMax":         {Parameter: "relation", Names: BuilderRelations, Array: NamesOrNameKeys, Second: RelatedModelColumn},
	"withExists":      {Parameter: "relation", Names: BuilderRelations, Array: NamesOrNameKeys},
	"load":            {Parameter: "relations", Names: BuilderRelations, Array: NamesOrNameKeys},
	"loadMissing":     {Parameter: "relations", Names: BuilderRelations, Array: NamesOrNameKeys},
	"loadCount":       {Parameter: "relations", Names: BuilderRelations, Array: NamesOrNameKeys},
}

func BuilderMethodNamed(name string) (BuilderMethod, bool) {
	m, ok := builderMethods[name]
	return m, ok
}

const (
	RelationDocSuffix = " relation"
	AccessorDocPrefix = "Accessor from "
	DatabaseColumnDoc = "(database column)"
)

func WithoutAlias(name string) string {
	name, _, _ = strings.Cut(name, " as ")
	return name
}

func IsRelationProperty(m *symbols.Symbol) bool {
	return m.Kind == symbols.KindProperty && m.IsVirtual && strings.HasSuffix(m.DocComment, RelationDocSuffix)
}

func IsColumnProperty(m *symbols.Symbol) bool {
	if m.Kind != symbols.KindProperty {
		return false
	}
	return !m.IsVirtual || !strings.HasSuffix(m.DocComment, RelationDocSuffix) && !strings.HasPrefix(m.DocComment, AccessorDocPrefix)
}

func IsDBColumnProperty(m *symbols.Symbol) bool {
	return m.Kind == symbols.KindProperty && m.IsVirtual && IsColumnProperty(m)
}

func IsLiveDBColumnProperty(m *symbols.Symbol) bool {
	return m.Kind == symbols.KindProperty && m.IsVirtual && strings.HasPrefix(m.DocComment, DatabaseColumnDoc)
}

func RelatedModel(index *symbols.Index, model, relation string) string {
	for _, m := range index.GetClassMembers(model) {
		if IsRelationProperty(m) && strings.TrimPrefix(m.Name, "$") == relation {
			related, singular := strings.CutPrefix(m.Type, "?")
			if !singular {
				return ""
			}
			return related
		}
	}
	return ""
}

type relationCardinality int

const (
	singularRelation relationCardinality = iota + 1
	pluralRelation
)

var relationTypes = map[string]relationCardinality{
	"HasOne": singularRelation, "BelongsTo": singularRelation, "MorphOne": singularRelation,
	"MorphTo": singularRelation, "HasOneThrough": singularRelation,
	"HasMany": pluralRelation, "BelongsToMany": pluralRelation, "MorphMany": pluralRelation,
	"MorphToMany": pluralRelation, "MorphedByMany": pluralRelation, "HasManyThrough": pluralRelation,
}

var relationTypesByCall = func() map[string]string {
	byCall := make(map[string]string, len(relationTypes))
	for name := range relationTypes {
		byCall[strings.ToLower(name)] = name
	}
	return byCall
}()

func RelationTypeCalled(method string) (string, bool) {
	name, ok := relationTypesByCall[strings.ToLower(method)]
	return name, ok
}

func IsRelationType(short string) bool {
	_, ok := relationTypes[short]
	return ok
}

func IsSingularRelationType(short string) bool {
	return relationTypes[short] == singularRelation
}

func IsPluralRelationType(short string) bool {
	return relationTypes[short] == pluralRelation
}
