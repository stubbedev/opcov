package consumers

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
)

const sharedDirectory = "app/Shared/"

func sharedProject(t *testing.T, scans *index.Scans, sources map[string]string) *Searcher {
	t.Helper()
	p, err := index.Open(filepath.Join("..", "..", "testdata", "projects", "project"))
	if err != nil {
		t.Fatal(err)
	}
	overlay := map[string]index.Overlaid{}
	for name, members := range sources {
		overlay[sharedDirectory+classIn(name)+".php"] = index.Contents([]byte("<?php\n\nnamespace App\\Shared;\n\n" + name + "\n{\n" + members + "\n}\n"))
	}
	if p, err = p.Overlaid(overlay); err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p, scans)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	return New(x, Runtime(x))
}

func classIn(header string) string {
	_, named, _ := strings.Cut(strings.TrimPrefix(header, "final "), " ")
	class, _, _ := strings.Cut(named, " ")
	return class
}

func unequalFacts(sharing, alone *Searcher) []string {
	var unequal []string
	for i, source := range alone.x.Sources() {
		if !reflect.DeepEqual(sharing.facts(i), alone.facts(i)) {
			unequal = append(unequal, source.Path)
		}
	}
	return unequal
}

func TestEverySharedFactIsWhatTheBaseWouldFindAlone(t *testing.T) {
	const (
		stores  = "$this->kept = $given;"
		perhaps = "if ($given instanceof First) { $this->kept = $given; }"
	)
	hold := func(body string) string { return "public function hold(First|Second $given): void { " + body + " }" }
	kept := "public First|Second|null $kept = null;\npublic function run(): string { return $this->kept->go(); }\n"
	puts := func(class, call string) string {
		return "public function put" + class + "(First|Second $given): static { " + call + "; return $this; }"
	}
	touches := func(class, call string) string {
		return "\npublic function touch" + class + "(): void { " + call + " }"
	}
	itself := "\nfinal public function itself(): static { return $this; }"
	sources := map[string]string{
		"final class Sealed extends Parented": puts("Sealed", "$later = function () use ($given) { $this->hold($given); }") + touches("Sealed", "$later = function () { $this->touch(); };"),
		"class Hopping extends Parented":      "public function hop(): static { return $this->itself(); }\n" + puts("Hopping", "$this->hold($given)"),
		"class First":                         "public function go(): string { return ''; }",
		"class Second":                        "public function go(): string { return ''; }",
		"class Parented":                      kept + hold(stores) + touches("", "") + itself,
		"class Child extends Parented":        puts("Child", "$this->hold($given)") + touches("Child", "$this->touch();"),
		"class Leaf extends Child":            "",
		"class Closed extends Parented":       puts("Closed", "(function () use ($given) { $this->hold($given); })()") + touches("Closed", "$later = function () { $this->touch(); };"),
		"class Bound extends Parented":        puts("Bound", "\\Closure::bind(function () use ($given) { $this->hold($given); }, new Child(), Child::class)()"),
		"class Chained extends Parented":      "public function same(): static { return $this; }\npublic function other(): Child { return new Child(); }\n" + puts("Chained", "$this->same()->hold($given)") + "\npublic function away(First|Second $given): void { $this->other()->hold($given); }",
		"class Missing":                       "protected ?Child $child = null;\n" + kept + puts("Missing", "$this->hold($given)") + "\npublic function __call($name, $given) { return null; }",
		"trait Holding":                       kept + hold(stores),
		"trait Putting":                       puts("Putting", "$this->hold($given)"),
		"class Mixed":                         "use Holding, Putting;",
		"class Aliased":                       "use Holding { hold as keep; }\n" + puts("Aliased", "$this->keep($given)"),
		"class Fixed":                         "public static First|Second|null $kept = null;\npublic static function hold(First|Second $given): void { self::$kept = $given; }\npublic static function putFixed(First|Second $given): void { static::hold($given); self::hold($given); }\npublic static function run(): string { return self::$kept->go(); }",
		"class Raised extends Parented":       hold("parent::hold($given);") + "\n" + puts("Raised", "self::hold($given)"),
		"class Unrelated":                     kept + hold(stores) + "\n" + puts("Unrelated", "$this->hold($given)"),
	}
	for name := range maps.Clone(sources) {
		class := classIn(name)
		if strings.HasPrefix(name, "trait") || class == "First" || class == "Second" || class == "Parented" {
			continue
		}
		put, inherited := map[string]string{"Leaf": "putChild", "Mixed": "putPutting"}[class]
		if !inherited {
			put = "put" + class
		}
		narrowed := "$of->" + put + "(new Second()); $of->kept->go(); return $of->run();"
		sources["class Using"+class] = "public function typed(" + class + " $of): string { " + narrowed + " }\n" +
			"public function made(): string { $of = new " + class + "(); " + narrowed + " }\n" +
			"public function untouched(" + class + " $of): string { $of->kept = new Second(); $of->" + put + "(new First()); return $of->kept->go(); }\n" +
			"public function kept(" + class + " $of): string { $of->kept = new Second(); $of->run(); return $of->kept->go(); }"
		if class == "Hopping" {
			sources["class UsingHopping"] += "\npublic function hopped(Hopping $of): string { $of->hop()->putHopping(new Second()); return $of->kept->go(); }"
		}
		if strings.Contains(sources[name], "touch"+class) {
			sources["class Using"+class] += "\npublic function touched(" + class + " $of): string { $of->kept = new Second(); $of->touch" + class + "(); return $of->kept->go(); }\n" +
				"public function own(): string { $of = new " + class + "(); $of->kept = new Second(); $of->touch" + class + "(); return $of->kept->go(); }"
		}
	}
	for name, base := range map[string]map[string]string{
		"nothing":                        {},
		"a body":                         {"class Parented": kept + hold(perhaps) + touches("", "") + itself},
		"a body that writes":             {"class Parented": kept + hold(stores) + touches("", "unset($this->kept);") + itself},
		"a method that is not final":     {"class Parented": kept + hold(stores) + touches("", "") + strings.Replace(itself, "final ", "", 1)},
		"a private method":               {"class Parented": kept + strings.Replace(hold(stores), "public", "private", 1) + touches("", "") + itself},
		"a trait body":                   {"trait Holding": kept + hold(perhaps)},
		"a static body":                  {"class Fixed": strings.Replace(sources["class Fixed"], "self::$kept = $given;", "if ($given instanceof First) { self::$kept = $given; }", 1)},
		"a parameter by reference":       {"class Parented": kept + strings.Replace(hold(stores), "$given", "&$given", 1) + touches("", "") + itself},
		"an unrelated body":              {"class Unrelated": strings.Replace(sources["class Unrelated"], stores, perhaps, 1)},
		"a method the head removed":      {"class Child extends Parented": sources["class Child extends Parented"] + "\n" + hold(perhaps)},
		"a leaf method the head removed": {"class Leaf extends Child": hold(perhaps)},
		"a method the head added":        {"class Raised extends Parented": puts("Raised", "self::hold($given)")},
		"a method shadowing a trait":     {"class Mixed": "use Holding, Putting;\n" + hold(perhaps)},
		"a method moved to a child":      {"class Parented": kept + touches("", "") + itself, "class Child extends Parented": sources["class Child extends Parented"] + "\n" + hold(stores)},
		"a class the head removed":       {"class Extra extends Child": hold(perhaps)},
		"a class using a trait":          {"class Extra extends Child": "use Holding;"},
		"a method missing before":        {"class Missing": sources["class Missing"] + "\n" + hold(stores)},
		"a chain that leads away":        {"class Chained extends Parented": strings.Replace(sources["class Chained extends Parented"], "return $this; }\npublic function other", "return new static(); }\npublic function other", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			before := maps.Clone(sources)
			maps.Copy(before, base)
			var changed []string
			for written := range base {
				changed = append(changed, sharedDirectory+classIn(written)+".php")
			}
			for direction, sides := range map[string][2]map[string]string{"forwards": {before, sources}, "backwards": {sources, before}} {
				scans := index.NewScans(nil)
				sharing, alone, head := sharedProject(t, scans, sides[0]), sharedProject(t, scans, sides[0]), sharedProject(t, scans, sides[1])
				if err := scans.Close(); err != nil {
					t.Fatal(err)
				}
				head.Warm()
				shared := sharing.ShareUnaffected(head, changed)
				if len(shared) == 0 {
					t.Errorf("%s: nothing is shared", direction)
				}
				if unequal := unequalFacts(sharing, alone); len(unequal) > 0 {
					t.Errorf("%s: sharing changes the facts of %v, of which shared %v", direction, unequal, slices.DeleteFunc(unequal, func(path string) bool { return !slices.Contains(shared, path) }))
				}
			}
		})
	}
}
