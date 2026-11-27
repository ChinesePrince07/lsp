package symbols

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

func TestQualifyDocTypes(t *testing.T) {
	uses := []parser.UseNode{
		{FullName: "Magento\\Catalog\\Model\\Product", Alias: "Product", Kind: "class"},
		{FullName: "Illuminate\\Support\\Collection", Alias: "Collection"},
		{FullName: "App\\Models", Alias: "Models"},
		{FullName: "App\\helper", Alias: "helper", Kind: "function"},
	}
	tests := []struct{ name, in, want string }{
		{"return", "/** @return Product */", "/** @return \\Magento\\Catalog\\Model\\Product */"},
		{"nullable union", "/** @return ?Product|null */", "/** @return ?\\Magento\\Catalog\\Model\\Product|null */"},
		{"generic and template", "/** @return Collection<int, TValue> */", "/** @return \\Illuminate\\Support\\Collection<int, TValue> */"},
		{"param keeps variable and description", "/**\n * @param Product $product The Product to save\n */",
			"/**\n * @param \\Magento\\Catalog\\Model\\Product $product The Product to save\n */"},
		{"var", "/** @var Product[] */", "/** @var \\Magento\\Catalog\\Model\\Product[] */"},
		{"phpstan prefix", "/** @phpstan-return list<Product> */", "/** @phpstan-return list<\\Magento\\Catalog\\Model\\Product> */"},
		{"namespace import", "/** @return Models\\User */", "/** @return \\App\\Models\\User */"},
		{"shape keys stay", "/** @return array{Product: Product, Collection?: int} */",
			"/** @return array{Product: \\Magento\\Catalog\\Model\\Product, Collection?: int} */"},
		{"class constant", "/** @param Product::TYPE_* $t */", "/** @param \\Magento\\Catalog\\Model\\Product::TYPE_* $t */"},
		{"quoted literal", "/** @param 'Product'|Product $p */", "/** @param 'Product'|\\Magento\\Catalog\\Model\\Product $p */"},
		{"fully qualified stays", "/** @return \\Other\\Product */", "/** @return \\Other\\Product */"},
		{"not imported stays", "/** @return Order|TModel */", "/** @return Order|TModel */"},
		{"function import ignored", "/** @return helper */", "/** @return helper */"},
		{"method return and parameter types", "/** @method Product find(Collection $items, int $n = 1, Product &...$rest) Finds a Product */",
			"/** @method \\Magento\\Catalog\\Model\\Product find(\\Illuminate\\Support\\Collection $items, int $n = 1, \\Magento\\Catalog\\Model\\Product &...$rest) Finds a Product */"},
		{"static method with a callable return type", "/**\n * @method static Closure(Product): Collection make(array{p: Product} $o)\n */",
			"/**\n * @method static Closure(\\Magento\\Catalog\\Model\\Product): \\Illuminate\\Support\\Collection make(array{p: \\Magento\\Catalog\\Model\\Product} $o)\n */"},
		{"method without a return type", "/** @method make(Product $p, Product) */",
			"/** @method make(\\Magento\\Catalog\\Model\\Product $p, \\Magento\\Catalog\\Model\\Product) */"},
		{"method without parentheses", "/** @method Product getProduct */", "/** @method \\Magento\\Catalog\\Model\\Product getProduct */"},
		{"method naming no import stays", "/** @method Order find(int $id) */\n * @return Product", "/** @method Order find(int $id) */\n * @return \\Magento\\Catalog\\Model\\Product"},
		{"tag without a value", "/**\n * @return\n * @param Product $p\n */", "/**\n * @return\n * @param \\Magento\\Catalog\\Model\\Product $p\n */"},
		{"assert", "/** @phpstan-assert !Product $p */", "/** @phpstan-assert !\\Magento\\Catalog\\Model\\Product $p */"},
		{"template bound and default", "/** @template T of Product = Product */", "/** @template T of \\Magento\\Catalog\\Model\\Product = \\Magento\\Catalog\\Model\\Product */"},
		{"global", "/** @global Product $product */", "/** @global \\Magento\\Catalog\\Model\\Product $product */"},
		{"var with the name first", "/* @var $p Product */", "/* @var $p \\Magento\\Catalog\\Model\\Product */"},
		{"WordPress hash type", "/** @type Product $product */", "/** @type \\Magento\\Catalog\\Model\\Product $product */"},
		{"require extends and sealed", "/**\n * @phpstan-require-extends Product\n * @phpstan-sealed Product|Collection\n */",
			"/**\n * @phpstan-require-extends \\Magento\\Catalog\\Model\\Product\n * @phpstan-sealed \\Magento\\Catalog\\Model\\Product|\\Illuminate\\Support\\Collection\n */"},
		{"type alias body", "/** @phpstan-type Row array{product: Product} */", "/** @phpstan-type Row array{product: \\Magento\\Catalog\\Model\\Product} */"},
		{"imported type alias source", "/** @phpstan-import-type Row from Product as ProductRow */", "/** @phpstan-import-type Row from \\Magento\\Catalog\\Model\\Product as ProductRow */"},
		{"covariant template and call-site variance", "/**\n * @template-covariant T of Product\n * @param Collection<covariant Product> $c\n */",
			"/**\n * @template-covariant T of \\Magento\\Catalog\\Model\\Product\n * @param \\Illuminate\\Support\\Collection<covariant \\Magento\\Catalog\\Model\\Product> $c\n */"},
		{"description naming an import stays", "/** @param int $n the Product count */", "/** @param int $n the Product count */"},
		{"type over several lines", "/**\n * @return array{\n *     p: Product,\n *     c: Collection<int, Product>,\n * } Product rows\n * Product description\n */",
			"/**\n * @return array{\n *     p: \\Magento\\Catalog\\Model\\Product,\n *     c: \\Illuminate\\Support\\Collection<int, \\Magento\\Catalog\\Model\\Product>,\n * } Product rows\n * Product description\n */"},
		{"method parameters over several lines", "/**\n * @method Product find(\n *     Collection $items,\n * )\n */",
			"/**\n * @method \\Magento\\Catalog\\Model\\Product find(\n *     \\Illuminate\\Support\\Collection $items,\n * )\n */"},
		{"other tags stay", "/** @see Product\n * Product description */", "/** @see Product\n * Product description */"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := qualifyDocTypes(tt.in, uses); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestQualifyDocTypesNoImportsDoesNotAllocate(t *testing.T) {
	uses := []parser.UseNode{{FullName: "A\\B", Alias: "B"}}
	doc := "/**\n * @param string $x\n * @return int\n */"
	if n := testing.AllocsPerRun(100, func() { qualifyDocTypes(doc, uses) }); n != 0 {
		t.Errorf("allocations = %v, want 0", n)
	}
}

func BenchmarkQualifyDocTypes(b *testing.B) {
	uses := []parser.UseNode{
		{FullName: "Magento\\Catalog\\Model\\Product", Alias: "Product"},
		{FullName: "Magento\\Framework\\Exception\\LocalizedException", Alias: "LocalizedException"},
		{FullName: "Psr\\Log\\LoggerInterface", Alias: "LoggerInterface"},
	}
	imported := "/**\n * Initialize the product.\n *\n * @param int $id\n * @param Product|null $product\n * @return Product\n * @throws LocalizedException\n */"
	plain := "/**\n * Initialize the product.\n *\n * @param int $id\n * @param array<string, mixed> $data\n * @return bool\n */"
	b.Run("imported", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			qualifyDocTypes(imported, uses)
		}
	})
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			qualifyDocTypes(plain, uses)
		}
	})
}

func TestForEachDocClassNameGivesEveryNameWithItsPlace(t *testing.T) {
	doc := "/**\n * Finds a user. User is not a type here.\n * @param User|\\App\\Models\\Team $owner\n * @param array{user: Post, n: int} $shape\n * @return Collection<int, Models\\User>\n * @throws 'User'\n */"
	var got []string
	ForEachDocClassName(doc, func(start, end int, name string) {
		if doc[start:end] != name {
			t.Errorf("%q is at %d:%d, which holds %q", name, start, end, doc[start:end])
		}
		got = append(got, name)
	})
	want := []string{"User", `\App\Models\Team`, "array", "Post", "int", "Collection", "int", `Models\User`}
	if !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}

func TestADocTypeInsideAnotherIsReadOnce(t *testing.T) {
	doc := "/** @template T of Foo<A =B> */"
	var got []string
	ForEachDocClassName(doc, func(_, _ int, name string) { got = append(got, name) })
	if want := []string{"Foo", "A", "B"}; !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q: the default after = lies inside the bound and is not a type of its own", got, want)
	}
	uses := []parser.UseNode{{FullName: "Vendor\\B", Alias: "B"}}
	if got, want := qualifyDocTypes(doc, uses), "/** @template T of Foo<A =\\Vendor\\B> */"; got != want {
		t.Errorf("qualified to %q, want %q", got, want)
	}
}

func TestIndexedClassDocQualifiesMethodParameterTypes(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///post.php", "<?php\nnamespace App;\n\nuse Illuminate\\Support\\Collection;\n\n/**\n * @method void fill(Collection<int, Tag> $items)\n */\nclass Post {}\n")
	doc := idx.Lookup(`App\Post`).DocComment
	if want := `@method void fill(\Illuminate\Support\Collection<int, Tag> $items)`; !strings.Contains(doc, want) {
		t.Errorf("doc comment = %q, want it to contain %q", doc, want)
	}
}
