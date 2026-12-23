package consumers_test

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

func TestAStaticPropertyNamesAContainerKeyOnlyWhileNothingElseCanWriteIt(t *testing.T) {
	const (
		holder    = "app/Defaults/Constant.php"
		writer    = "app/Defaults/Writer.php"
		repo      = `method App\Defaults\Repo::fetch`
		other     = `method App\Defaults\OtherRepo::fetch`
		header    = "class Constant"
		property  = "private static string $constant = Repo::class;"
		read      = "self::$constant"
		namespace = "<?php\n\nnamespace App\\Defaults;\n\n"
		fetches   = "{ public function fetch(): int { return 1; } }"
		outside   = "class Writer { public function set($given) { %s } }"
	)
	var request target.Request
	for _, written := range []string{repo, other} {
		parsed, err := target.Parse(written)
		if err != nil {
			t.Fatal(err)
		}
		request.Targets = append(request.Targets, parsed)
	}
	useOf := func(member string, resolution target.Resolution) string {
		return fmt.Sprintf(useLine, holder, 7, member, resolution)
	}
	typed := []string{useOf(repo, target.Typed)}
	unresolved := []string{useOf(other, target.UnresolvedReceiver), useOf(repo, target.UnresolvedReceiver)}
	body := func(statements string) string { return "public function set($given) { " + statements + " }" }
	from := func(statements string) string { return fmt.Sprintf(outside, statements) }
	for _, c := range []struct {
		name     string
		header   string
		property string
		read     string
		members  string
		beside   string
		want     []string
	}{
		{name: "only its default", want: typed},
		{name: "read late", read: "static::$constant", want: typed},
		{name: "a subclass that does not redeclare it", beside: "class Child extends Constant {}", want: typed},
		{name: "another property written", members: "private static $kept; " + body("self::$kept = $given;"), want: typed},
		{name: "another class's property of the name written", beside: "class Writer { private static $constant; " + body("self::$constant = $given;") + " }", want: typed},
		{name: "another property written by reflection", beside: from("(new \\ReflectionClass($given))->setStaticPropertyValue('other', $given);"), want: typed},
		{name: "passed by value", members: body("strlen(self::$constant); $this->keep(self::$constant);") + " private function keep(string $key): void {}", want: typed},
		{name: "a trait that leaves it alone", members: "use Leaves;", beside: "trait Leaves { public function leave(): void {} }", want: typed},

		{name: "assigned", members: body("self::$constant = $given;"), want: unresolved},
		{name: "assigned another class", members: body("self::$constant = OtherRepo::class;"), want: unresolved},
		{name: "assigned with a space before the name", members: body("self:: $constant = $given;"), want: unresolved},
		{name: "assigned late", members: body("static::$constant = $given;"), want: unresolved},
		{name: "assigned by class name", members: body("Constant::$constant = $given;"), want: unresolved},
		{name: "assigned through a class it cannot read", members: body("$given::$constant = OtherRepo::class;"), want: unresolved},
		{name: "assigned through a class alias", members: body("\\Aliased::$constant = $given;"), want: unresolved},
		{name: "assigned by a name it cannot read", members: body("$name = 'constant'; self::$$name = $given;"), want: unresolved},
		{name: "compound assignment", members: body("self::$constant .= $given;"), want: unresolved},
		{name: "coalescing assignment", members: body("self::$constant ??= $given;"), want: unresolved},
		{name: "offset assignment", members: body("self::$constant[0] = $given;"), want: unresolved},
		{name: "assigned a reference", members: body("self::$constant = &$given;"), want: unresolved},
		{name: "referenced", members: body("$held = &self::$constant; $held = $given;"), want: unresolved},
		{name: "referenced in an array", members: body("$held = [&self::$constant]; $held[0] = $given;"), want: unresolved},
		{name: "array destructuring", members: body("[self::$constant] = $given;"), want: unresolved},
		{name: "nested list destructuring", members: body("list('a' => list(self::$constant)) = $given;"), want: unresolved},
		{name: "foreach value", members: body("foreach ($given as self::$constant) {}"), want: unresolved},
		{name: "foreach key", members: body("foreach ($given as self::$constant => $value) {}"), want: unresolved},
		{name: "unset", members: body("unset(self::$constant);"), want: unresolved},
		{name: "incremented", members: body("self::$constant++;"), want: unresolved},
		{name: "decremented first", members: body("--self::$constant;"), want: unresolved},
		{name: "returned by reference", members: "public static function &lend() { return self::$constant; }", want: unresolved},
		{name: "passed to a method by reference", members: body("$this->fill(self::$constant);") + " private function fill(&$key): void {}", want: unresolved},
		{name: "passed to a builtin function by reference", members: body("settype(self::$constant, $given);"), want: unresolved},
		{name: "passed to a builtin method by reference", members: body("$given->bindParam(1, self::$constant);"), want: unresolved},
		{name: "passed to a builtin method that shares its name with a scanned one", members: body("$given->parse(self::$constant);"), beside: "class Writer { public function parse(string $key): void {} }", want: unresolved},
		{name: "passed to a method no scanned class declares", members: body("$given->declaredNowhere(self::$constant);"), want: unresolved},
		{name: "passed to a function it cannot read", members: body("$given(self::$constant);"), want: unresolved},
		{name: "included code", members: body("include $given;"), want: unresolved},
		{name: "evaluated code", members: body("eval($given);"), want: unresolved},
		{name: "a closure", members: body("return static function () use ($given) { self::$constant = $given; };"), want: unresolved},
		{name: "an arrow function", members: body("return static fn () => self::$constant = $given;"), want: unresolved},
		{name: "a trait it uses", members: "use Writes;", beside: "trait Writes { " + body("self::$constant = $given;") + " }", want: unresolved},
		{name: "a trait its trait uses", members: "use Uses;", beside: "trait Uses { use Writes; } trait Writes { " + body("static::$constant = $given;") + " }", want: unresolved},
		{name: "a trait it cannot read", members: "use \\Vendor\\Missing;", want: unresolved},
		{name: "a parent", header: "class Constant extends Base", beside: "class Base { " + body("static::$constant = $given;") + " }", want: unresolved},

		{name: "a closure bound to it", beside: from("\\Closure::bind(static function () use ($given) { self::$constant = $given; }, null, Constant::class)();"), want: unresolved},
		{name: "an arrow function bound to it", beside: from("(fn () => static::$constant = $given)->bindTo(null, Constant::class)();"), want: unresolved},
		{name: "a bound closure naming it", beside: from("\\Closure::bind(static fn () => Constant::$constant = $given, null, Constant::class)();"), want: unresolved},
		{name: "a bound closure writing any name", beside: from("\\Closure::bind(static fn ($name) => self::$$name = $given, null, Constant::class)('constant');"), want: unresolved},
		{name: "ReflectionClass", beside: from("(new \\ReflectionClass(Constant::class))->setStaticPropertyValue('constant', $given);"), want: unresolved},
		{name: "ReflectionClass in another case", beside: from("(new \\ReflectionClass(Constant::class))->SETSTATICPROPERTYVALUE('constant', $given);"), want: unresolved},
		{name: "ReflectionClass with named arguments", beside: from("(new \\ReflectionClass(Constant::class))->setStaticPropertyValue(value: 'other', name: 'constant');"), want: unresolved},
		{name: "ReflectionClass with a name it cannot read", beside: from("(new \\ReflectionClass(Constant::class))->setStaticPropertyValue($given, $given);"), want: unresolved},
		{name: "ReflectionProperty", beside: from("(new \\ReflectionProperty(Constant::class, 'constant'))->setValue(null, $given);"), want: unresolved},
		{name: "a property of a ReflectionClass", beside: from("(new \\ReflectionClass(Constant::class))->getProperty('constant')->setValue(null, $given);"), want: unresolved},
		{name: "a reflected property from elsewhere", beside: from("$given->setValue(null, OtherRepo::class);"), want: unresolved},
		{name: "a callable of a reflected property", beside: from("array_map([$given, 'setValue'], [OtherRepo::class]);"), want: unresolved},

		{name: "protected", property: "protected static string $constant = Repo::class;", want: unresolved},
		{name: "protected and written by a subclass", property: "protected static string $constant = Repo::class;", beside: "class Child extends Constant { " + body("self::$constant = $given;") + " }", want: unresolved},
		{name: "public", property: "public static string $constant = Repo::class;", want: unresolved},
		{name: "public and written from elsewhere", property: "public static string $constant = Repo::class;", beside: from("Constant::$constant = $given;"), want: unresolved},
		{name: "redeclared and read late", read: "static::$constant", beside: "class Child extends Constant { protected static string $constant = OtherRepo::class; }", want: unresolved},
		{name: "declared by a trait", property: "use Holds;", beside: "trait Holds { private static string $constant = Repo::class; }", want: unresolved},
		{name: "uninitialised", property: "private static string $constant;", want: unresolved},
		{name: "null by default", property: "private static ?string $constant = null;", want: unresolved},
		{name: "a default it cannot read", property: "private static string $constant = \\DEFINED_ELSEWHERE;", want: unresolved},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			project, err := index.Open(filepath.Join(fixtures, "project"))
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				holder: cmp.Or(c.header, header) + "\n{\n    public function run(): int { return app(" + cmp.Or(c.read, read) + ")->fetch(); }\n" + cmp.Or(c.property, property) + "\n" + c.members + "\n}\n",
				writer: c.beside, "app/Defaults/Repo.php": "class Repo " + fetches, "app/Defaults/OtherRepo.php": "class OtherRepo " + fetches,
			}
			overlay := map[string]index.Overlaid{}
			for path, code := range files {
				overlay[path] = index.Contents([]byte(namespace + code))
			}
			if project, err = project.Overlaid(overlay); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, use := range searcher(t, project).Uses(request).Uses {
				got = append(got, fmt.Sprintf(useLine, use.Path, use.Line, use.Target, use.Resolution))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
