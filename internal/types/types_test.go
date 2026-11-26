package types

import "testing"

func TestParseArrayShapeBasic(t *testing.T) {
	fields := ParseArrayShape("array{name: string, age: int}")
	if len(fields) != 2 {
		t.Fatalf("expected 2 fields, got %d", len(fields))
	}
	if fields[0].Key != "name" || fields[0].Type != "string" {
		t.Errorf("field 0: got %+v", fields[0])
	}
	if fields[1].Key != "age" || fields[1].Type != "int" {
		t.Errorf("field 1: got %+v", fields[1])
	}
}

func TestParseArrayShapeOptional(t *testing.T) {
	fields := ParseArrayShape("array{name: string, address?: string}")
	if len(fields) != 2 {
		t.Fatalf("expected 2 fields, got %d", len(fields))
	}
	if fields[0].Optional {
		t.Error("name should not be optional")
	}
	if !fields[1].Optional || fields[1].Key != "address" {
		t.Errorf("address should be optional, got %+v", fields[1])
	}
}

func TestParseArrayShapeNested(t *testing.T) {
	fields := ParseArrayShape("array{user: array{name: string, age: int}, count: int}")
	if len(fields) != 2 {
		t.Fatalf("expected 2 fields, got %d", len(fields))
	}
	if fields[0].Type != "array{name: string, age: int}" {
		t.Errorf("unexpected nested field: %+v", fields[0])
	}
}

func TestParseArrayShapeInUnion(t *testing.T) {
	fields := ParseArrayShape("string|array{key: int}|null")
	if len(fields) != 1 {
		t.Fatalf("expected 1 field, got %d", len(fields))
	}
	if fields[0].Key != "key" || fields[0].Type != "int" {
		t.Errorf("got %+v", fields[0])
	}
}

func TestParseArrayShapeQuotedKeys(t *testing.T) {
	fields := ParseArrayShape("array{'content-type': string, 'x-api-key': string}")
	if len(fields) != 2 {
		t.Fatalf("expected 2 fields, got %d", len(fields))
	}
	if fields[0].Key != "content-type" {
		t.Errorf("expected unquoted key, got %q", fields[0].Key)
	}
}

func TestParseTypeStructured(t *testing.T) {
	tests := []struct {
		name  string
		input string
		kind  TypeKind
		out   string
	}{
		{"union", "Foo|Bar|null", TypeKindUnion, "Foo | Bar | null"},
		{"intersection", "Foo&Bar", TypeKindIntersection, "Foo & Bar"},
		{"generic", "Collection<int, User>", TypeKindGeneric, "Collection<int, User>"},
		{"array suffix", "User[]", TypeKindArray, "User[]"},
		{"callable", "callable(string, int): bool", TypeKindCallable, "callable(string, int): bool"},
		{"generic callable", "callable<T of array<int, User>, U>(T, U): T", TypeKindCallable, "callable<T of array<int, User>, U>(T, U): T"},
		{"bare callable", "callable", TypeKindCallable, "callable"},
		{"callable with a quoted bracket", "callable('a)', \"b>\"): void", TypeKindCallable, "callable('a)', \"b>\"): void"},
		{"generic callable with a quoted bracket", "callable<T of 'a>'>(T): T", TypeKindCallable, "callable<T of 'a>'>(T): T"},
		{"generic closure followed by text", "Closure<T>x", TypeKindNamed, "Closure<T>x"},
		{"unclosed callable", "callable(int", TypeKindNamed, "callable(int"},
		{"generic closure without a signature", "Closure<T>", TypeKindGeneric, "Closure<T>"},
		{"unclosed generic closure", "\\Closure<T(T): T", TypeKindNamed, "Closure<T(T): T"},
		{"literal", "'ok'", TypeKindLiteral, "'ok'"},
		{"conditional", "($input is class-string<T> ? T : object)", TypeKindConditional, "($input is class-string<T> ? T : object)"},
		{"object shape", "object{name: string, age?: int}", TypeKindShape, "object{name: string, age?: int}"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed := Parse(tt.input)
			if parsed == nil {
				t.Fatal("expected parsed type")
			}
			if parsed.Kind != tt.kind {
				t.Fatalf("kind = %v, want %v", parsed.Kind, tt.kind)
			}
			if got := parsed.String(); got != tt.out {
				t.Fatalf("String() = %q, want %q", got, tt.out)
			}
		})
	}
}

func TestParseTypeCallSiteVariance(t *testing.T) {
	tests := []struct {
		input    string
		name     string
		variance Variance
		nullable bool
	}{
		{"Box<covariant Animal>", "Animal", VarianceCovariant, false},
		{"Box<contravariant ?Animal>", "Animal", VarianceContravariant, true},
		{"Box<covariant\tAnimal>", "Animal", VarianceCovariant, false},
		{"Box<covariantAnimal>", "covariantAnimal", VarianceInvariant, false},
		{"Box<covariant>", "covariant", VarianceInvariant, false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			parsed := ParseTypeExpr(tt.input)
			if parsed.Kind != TypeKindGeneric || len(parsed.Params) != 1 {
				t.Fatalf("ParseTypeExpr(%q) = %+v, want one generic argument", tt.input, parsed)
			}
			arg := parsed.Params[0]
			if arg.Name != tt.name || arg.Variance != tt.variance || arg.Nullable != tt.nullable {
				t.Errorf("argument = {Name: %q, Variance: %v, Nullable: %v}, want {%q, %v, %v}", arg.Name, arg.Variance, arg.Nullable, tt.name, tt.variance, tt.nullable)
			}
		})
	}
	if got, want := ParseTypeExpr("Box<covariant Animal, contravariant ?Food>").String(), "Box<covariant Animal, contravariant ?Food>"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestExpandAliasesKeepsVariance(t *testing.T) {
	aliases := map[string]*Type{"Pet": Parse("Cat|Dog")}
	if got, want := ExpandAliases(Parse("Box<covariant Pet>"), aliases).String(), "Box<covariant Cat | Dog>"; got != want {
		t.Errorf("ExpandAliases() = %q, want %q", got, want)
	}
}

func TestExpandAliases(t *testing.T) {
	aliases := map[string]*Type{
		"Payload": Parse("array{id: int, user: User}"),
		"Result":  Parse("Payload|false"),
	}

	expanded := ExpandAliases(Parse("Result"), aliases)
	if expanded == nil {
		t.Fatal("expected expanded type")
	}
	if got := expanded.String(); got != "array{id: int, user: User} | false" {
		t.Fatalf("String() = %q", got)
	}
}

func TestExtractDocTypeString(t *testing.T) {
	tests := []struct {
		input    string
		wantType string
		wantRest string
	}{
		{"string $name", "string", "$name"},
		{"array{name: string, age: int} $config desc", "array{name: string, age: int}", "$config desc"},
		{"Collection<User> $users", "Collection<User>", "$users"},
		{"callable(string, int): bool $handler", "callable(string, int): bool", "$handler"},
		{"($input is class-string<T> ? T : object) description", "($input is class-string<T> ? T : object)", "description"},
		{"array<int, string>[] $rows", "array<int, string>[]", "$rows"},
		{"T['a b'] $v", "T['a b']", "$v"},
		{"", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			typ, rest := ExtractDocTypeString(tt.input)
			if typ != tt.wantType {
				t.Errorf("type = %q, want %q", typ, tt.wantType)
			}
			if rest != tt.wantRest {
				t.Errorf("rest = %q, want %q", rest, tt.wantRest)
			}
		})
	}
}

func TestUnionMembersKeepBracketsWhole(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{"(A&B)|null", []string{"(A & B)", "null"}},
		{"array{a: int|string}|false", []string{"array{a: int | string}", "false"}},
		{"callable(int|string): void|null", []string{"callable(int | string): void", "null"}},
		{"Collection<int, A|B>", []string{"Collection<int, A | B>"}},
		{"?Foo", []string{"Foo"}},
	}
	for _, c := range cases {
		members := ParseTypeExpr(c.raw).UnionMembers()
		got := make([]string, 0, len(members))
		for _, m := range members {
			got = append(got, m.String())
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: members %q, want %q", c.raw, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: members %q, want %q", c.raw, got, c.want)
				break
			}
		}
	}
}

func TestIsNullOnlyAtTheTop(t *testing.T) {
	for raw, want := range map[string]bool{
		"null":           true,
		"NULL":           true,
		"array{a: ?int}": false,
		"array{a: null}": false,
		"Foo":            false,
		"?Foo":           false,
	} {
		if got := ParseTypeExpr(raw).IsNull(); got != want {
			t.Errorf("IsNull(%s) = %v, want %v", raw, got, want)
		}
	}
	if expr := ParseTypeExpr("array{a: ?int}"); expr.Nullable {
		t.Error("array{a: ?int} is not nullable")
	}
}

func TestCompactWithNamesReplacesOnlyTypeNames(t *testing.T) {
	mark := func(name string) string { return "[" + name + "]" }
	for written, want := range map[string]string{
		`Foo|\App\Bar|null`:                  `[Foo]|[\App\Bar]|null`,
		`(A&B)|null`:                         `([A]&[B])|null`,
		`array{Foo: Foo, 'Bar'?: list<Bar>}`: `array{Foo: [Foo], Bar?: [list]<[Bar]>}`,
		`'Foo'|Foo`:                          `'Foo'|[Foo]`,
		`Collection<int, A|B>`:               `[Collection]<[int], [A]|[B]>`,
		`Closure(A): B`:                      `Closure([A]): [B]`,
		`($value is A ? B : C)`:              `($value is [A] ? [B] : [C])`,
		`list{Foo, int}`:                     `list{[Foo], [int]}`,
		`Foo[Bar]`:                           `[Foo][[Bar]]`,
		`A[]|?B`:                             `[A][]|?[B]`,
	} {
		if got := ParseTypeExpr(written).CompactWithNames(mark); got != want {
			t.Errorf("CompactWithNames(%s) = %q, want %q", written, got, want)
		}
	}
	if got := ParseTypeExpr(`A|B`).String(); got != `A | B` {
		t.Errorf("String() = %q, want the spaced form", got)
	}
}

func TestExtractParamListType(t *testing.T) {
	tests := []struct {
		input    string
		wantType string
		wantRest string
	}{
		{"string $name, int $n)", "string", "$name, int $n)"},
		{"array{a: int, b: int} $opts)", "array{a: int, b: int}", "$opts)"},
		{"Closure(A, B): C $cb)", "Closure(A, B): C", "$cb)"},
		{"array<int, list<int>> $m", "array<int, list<int>>", "$m"},
		{"'a, b' $x", "'a, b'", "$x"},
		{`'it\'s, ok' $x`, `'it\'s, ok'`, "$x"},
		{"int, string)", "int", ", string)"},
		{"int)", "int", ")"},
		{"int &$x", "int", "&$x"},
		{"int& $x", "int", "& $x"},
		{"int&$x", "int", "&$x"},
		{"string &...$xs", "string", "&...$xs"},
		{"int...$xs", "int", "...$xs"},
		{"A & B $x", "A & B", "$x"},
		{"A&B $x", "A&B", "$x"},
		{"A & $x", "A", "& $x"},
		{"A &", "A &", ""},
		{"int[] $xs", "int[]", "$xs"},
		{"int] $x", "int", "] $x"},
		{"1.5 $x", "1.5", "$x"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			typ, rest := ExtractParamListType(tt.input)
			if typ != tt.wantType {
				t.Errorf("type = %q, want %q", typ, tt.wantType)
			}
			if rest != tt.wantRest {
				t.Errorf("rest = %q, want %q", rest, tt.wantRest)
			}
		})
	}
}

func TestIsCallableName(t *testing.T) {
	for name, want := range map[string]bool{"callable": true, "Closure": true, `\Closure`: true, "closure": false, "Foo": false} {
		if got := IsCallableName(name); got != want {
			t.Errorf("IsCallableName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestFieldsAt(t *testing.T) {
	fields := ParseArrayShape("array{db: array{host: string, port?: int}, name: string}")
	if got := FieldsAt(fields, nil); len(got) != 2 {
		t.Errorf("no path: got %v", got)
	}
	if got := FieldsAt(fields, []string{"db"}); len(got) != 2 || got[0].Key != "host" || !got[1].Optional {
		t.Errorf("db: got %v", got)
	}
	if got := FieldsAt(fields, []string{"missing"}); got != nil {
		t.Errorf("a missing key: got %v", got)
	}
	if got := FieldsAt(fields, []string{"name", "x"}); got != nil {
		t.Errorf("a key of a string: got %v", got)
	}
}
