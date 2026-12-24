package consumers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stubbedev/opcov/internal/frozen"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

var projects = filepath.Join("..", "..", "testdata", "projects")

func built(t *testing.T, root string, scans *index.Scans) (*index.Project, *Searcher) {
	t.Helper()
	p, err := index.Open(root)
	if err != nil {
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
	return p, New(x, Runtime(x))
}

func thaws[T any](t *testing.T, path string, codec *frozen.Codec[T], want *T) int {
	t.Helper()
	block, err := frozenPart(codec, want)
	if err != nil {
		t.Errorf("%s: %v", path, err)
	}
	if block == "" {
		return 0
	}
	if got := codec.Thaw(block); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: thawed\n%+v\nwant\n%+v", path, got, want)
	}
	return 1
}

func TestEveryStoredPartThawsAsItWasFound(t *testing.T) {
	entries, err := os.ReadDir(projects)
	if err != nil {
		t.Fatal(err)
	}
	stored := 0
	for _, entry := range entries {
		if _, err := os.Stat(filepath.Join(projects, entry.Name(), index.RootManifest)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			_, s := built(t, filepath.Join(projects, entry.Name()), index.NewScans(nil))
			wirings := s.wired()
			for i, source := range s.x.Sources() {
				stored += thaws(t, source.Path, factsCodec(), s.facts(i))
				stored += thaws(t, source.Path, hooksCodec(), s.surveys[i].hooks())
				stored += thaws(t, source.Path, wiringCodec(), wirings[i])
			}
		})
	}
	if stored == 0 {
		t.Error("nothing was stored")
	}
}

const (
	sharedClass   = "<?php\n\nnamespace App\\Shared;\n\n%s\n{\n%s\n}\n"
	storingBuild  = "build"
	resultsName   = "results.cache"
	settledFiles  = 2100 * time.Millisecond
	vendoredClass = "vendor/laravel/framework/src/Illuminate/Support/Arr.php"
)

type edited struct {
	t    *testing.T
	root string
}

func (e edited) put(name, text string) {
	e.t.Helper()
	path := filepath.Join(e.root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e edited) class(name, header, body string) {
	e.t.Helper()
	e.put(sharedDirectory+name+".php", fmt.Sprintf(sharedClass, header, body))
}

func returningProject(t *testing.T) edited {
	t.Helper()
	e := edited{t: t, root: t.TempDir()}
	if err := os.CopyFS(e.root, os.DirFS(filepath.Join(projects, "project"))); err != nil {
		t.Fatal(err)
	}
	const fetches = "public function fetch(): int { return 1; }"
	e.class("Repo", "class Repo", fetches)
	e.class("OtherRepo", "class OtherRepo", fetches)
	e.class("Source", "class Source", "public function make() { return new Repo(); }")
	e.class("Relay", "class Relay", "public function pass(Source $source) { return $source->make(); }")
	e.class("Caller", "class Caller", "public function run(Relay $relay, Source $source): int { return $relay->pass($source)->fetch(); }\n"+
		"public function later(): void { (new Later())->arrive()->fetch(); }")
	time.Sleep(settledFiles)
	return e
}

func (e edited) reusing(stored string) (s *Searcher, reused bool) {
	e.t.Helper()
	scans := index.NewScans(nil)
	p, s := built(e.t, e.root, scans)
	if stored != "" {
		file, held, err := ReadResults(stored, []byte(storingBuild))
		if err != nil || held == nil {
			e.t.Fatalf("ReadResults = %v, %v", held, err)
		}
		e.t.Cleanup(func() {
			if err := file.Close(); err != nil {
				e.t.Error(err)
			}
		})
		donor, err := s.Reuse(held, func(changed map[string]index.Overlaid) (*index.Index, error) {
			before, err := p.Overlaid(changed)
			if err != nil {
				return nil, err
			}
			return index.Build(before, scans)
		})
		if err != nil {
			e.t.Fatal(err)
		}
		if donor != nil {
			e.t.Cleanup(func() {
				if err := donor.Close(); err != nil {
					e.t.Error(err)
				}
			})
		}
	}
	if err := scans.Close(); err != nil {
		e.t.Fatal(err)
	}
	return s, slices.ContainsFunc(s.memos, func(m *memo) bool { return m.stored != "" })
}

func (e edited) unlikeFresh(s *Searcher) []string {
	e.t.Helper()
	_, alone := built(e.t, e.root, index.NewScans(nil))
	return unequalFacts(s, alone)
}

func (e edited) stored(s *Searcher) string {
	e.t.Helper()
	results, err := s.Results()
	if err != nil {
		e.t.Fatal(err)
	}
	if results == nil {
		return ""
	}
	path := filepath.Join(e.t.TempDir(), resultsName)
	if err := results.Write(path, []byte(storingBuild)); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func TestStoredResultsAreWhatAFreshAnalysisFinds(t *testing.T) {
	e := returningProject(t)
	var stored string
	for _, step := range []struct {
		name   string
		edit   func()
		reused bool
	}{
		{"nothing is stored yet", func() {}, false},
		{"nothing changed", func() {}, true},
		{"a body returns another class", func() { e.class("Source", "class Source", "public function make() { return new OtherRepo(); }") }, true},
		{"nothing changed since", func() {}, true},
		{"a missing class appears", func() { e.class("Later", "class Later", "public function arrive() { return new Repo(); }") }, false},
		{"a body changes beside it", func() {
			e.class("Relay", "class Relay", "public function pass(Source $source) { return $source->make() ?: null; }")
		}, true},
		{"an override appears", func() {
			e.class("ChildSource", "class ChildSource extends Source", "public function make() { return new Repo(); }")
		}, false},
		{"a class disappears", func() {
			if err := os.Remove(filepath.Join(e.root, sharedDirectory, "Later.php")); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a config file changes", func() { e.put("config/app.php", "<?php\nreturn ['name' => \\App\\Shared\\Repo::class];\n") }, false},
		{"a vendor file changes", func() {
			e.put(vendoredClass, "<?php\nnamespace Illuminate\\Support;\nclass Arr { public static function get($a, $b) { return new \\App\\Shared\\Repo(); } }\n")
		}, false},
	} {
		step.edit()
		s, reused := e.reusing(stored)
		if step.reused && !reused {
			t.Errorf("%s: nothing was reused", step.name)
		}
		if unequal := e.unlikeFresh(s); len(unequal) > 0 {
			t.Errorf("%s: the reused facts of %v differ from fresh ones", step.name, unequal)
		}
		if written := e.stored(s); written != "" {
			stored = written
		}
	}
	if file, held, err := ReadResults(stored, []byte("another build")); file != nil || held != nil || err != nil {
		t.Errorf("results of another build read as %v, %v, %v", file, held, err)
	}
	damaged, err := os.ReadFile(stored)
	if err != nil {
		t.Fatal(err)
	}
	damaged[len(damaged)/2] ^= 1
	path := filepath.Join(t.TempDir(), resultsName)
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadResults(path, []byte(storingBuild)); !errors.Is(err, ErrCorruptResults) {
		t.Errorf("damaged results read with %v, want %v", err, ErrCorruptResults)
	}
}

func TestAnEditInPlaceForgetsTheStoredResultsItMoves(t *testing.T) {
	e := returningProject(t)
	fresh, _ := e.reusing("")
	fresh.Warm()
	s, reused := e.reusing(e.stored(fresh))
	if !reused {
		t.Fatal("nothing was reused")
	}
	const source = "public function make() { return new OtherRepo(); }"
	e.class("Source", "class Source", source)
	if rebuild, err := s.Edit(sharedDirectory+"Source.php", fmt.Appendf(nil, sharedClass, "class Source", source)); err != nil || rebuild != index.InPlace {
		t.Fatalf("Edit = %v, %v", rebuild, err)
	}
	if unequal := e.unlikeFresh(s); len(unequal) > 0 {
		t.Errorf("the facts of %v differ from fresh ones", unequal)
	}
}

func TestAFileNobodyUsesLeavesTheStoredResultsOfOthers(t *testing.T) {
	e := returningProject(t)
	fresh, _ := e.reusing("")
	fresh.Warm()
	e.class("Alone", "class Alone", "public function make() { return new Repo(); }\npublic function pass() { return $this->make(); }")
	s, _ := e.reusing(e.stored(fresh))
	for i, source := range s.x.Sources() {
		if source.Path != sharedDirectory+"Alone.php" && s.memos[i].stored == "" && !s.memos[i].unstorable {
			t.Errorf("%s is analysed again", source.Path)
		}
	}
	if unequal := e.unlikeFresh(s); len(unequal) > 0 {
		t.Errorf("the facts of %v differ from fresh ones", unequal)
	}
}

func TestWiringIsKeptOnlyWhileDeclarationsStay(t *testing.T) {
	const script = sharedDirectory + "script.php"
	e := returningProject(t)
	e.put(script, "<?php\n\nnew App\\Shared\\Repo();\n")
	time.Sleep(settledFiles)
	fresh, _ := e.reusing("")
	fresh.Warm()
	stored := e.stored(fresh)
	for _, edit := range []struct {
		name string
		edit func()
		kept bool
	}{
		{"a script without declarations", func() { e.put(script, "<?php\n\nnew App\\Shared\\OtherRepo();\n") }, true},
		{"a script that declares a function", func() { e.put(script, "<?php\n\nfunction made(callable $by) {}\n") }, false},
		{"a script restored", func() { e.put(script, "<?php\n\nnew App\\Shared\\Repo();\n") }, true},
		{"a body", func() { e.class("Source", "class Source", "public function make() { return new OtherRepo(); }") }, true},
		{"a declaration", func() {
			e.class("Source", "class Source", "public function make(?Repo $repo = null) { return new Repo(); }")
		}, false},
	} {
		edit.edit()
		s, _ := e.reusing(stored)
		position, _ := s.x.Position(sharedDirectory + "Repo.php")
		if kept := s.wiringData[position] != ""; kept != edit.kept {
			t.Errorf("%s changed: the wiring of another file is kept: %v, want %v", edit.name, kept, edit.kept)
		}
		_, alone := built(t, e.root, index.NewScans(nil))
		for i, want := range alone.wired() {
			if got := s.wired()[i]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s changed: the wiring of %s is\n%+v\nwant\n%+v", edit.name, alone.x.Sources()[i].Path, got, want)
			}
		}
	}
}

func TestAClassFirstScannedReachesTheFilesItsMethodsMayAffect(t *testing.T) {
	const relayer = "vendor/laravel/framework/src/Illuminate/Support/Relayer.php"
	vendored := func(method string) string {
		return "<?php\n\nnamespace Illuminate\\Support;\n\nclass Relayer\n{\n    " + method + "\n}\n"
	}
	const holding = "private $kept;\npublic function __construct() { $this->kept = new Repo(); }\npublic function hand($to): int { $to->relayThrough($this->kept); return $this->kept->fetch(); }"
	const sharing = "private static $kept = Repo::class;\npublic function hand($to): int { $to->relayThrough(self::$kept); return (new self::$kept())->fetch(); }"
	uses := func(e edited) {
		e.class("Source", "class Source", "public function make() { new \\Illuminate\\Support\\Relayer(); return new Repo(); }")
	}
	for _, c := range []struct {
		name, method, handing string
		edit                  func(e edited)
	}{
		{"a name it takes", "public function relayThrough(callable $by): void {}", "public function hand($to, string $name): void { $to->relayThrough($name); }", uses},
		{"a property it takes by reference", "public function relayThrough(&$into): void {}", holding, uses},
		{"a static property it takes by reference", "public function relayThrough(&$into): void {}", sharing, uses},
		{"a static property it takes by value", "public function relayThrough($by): void {}", sharing, uses},
		{"a property a new project class takes by reference", "", holding, func(e edited) {
			e.class("Relaying", "class Relaying", "public function relayThrough(&$into): void {}")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := returningProject(t)
			e.put(relayer, vendored(c.method))
			e.class("Handing", "class Handing", c.handing)
			time.Sleep(settledFiles)
			fresh, _ := e.reusing("")
			fresh.Warm()
			stored := e.stored(fresh)
			c.edit(e)
			s, _ := e.reusing(stored)
			if unequal := e.unlikeFresh(s); len(unequal) > 0 {
				t.Errorf("the facts of %v differ from fresh ones", unequal)
			}
			_, alone := built(t, e.root, index.NewScans(nil))
			for i, want := range alone.wired() {
				if got := s.wired()[i]; !reflect.DeepEqual(got, want) {
					t.Errorf("the wiring of %s is\n%+v\nwant\n%+v", alone.x.Sources()[i].Path, got, want)
				}
			}
		})
	}
}

func TestOnlyAnUnchangedProjectReusesTheStoredListeners(t *testing.T) {
	e := returningProject(t)
	fresh, _ := e.reusing("")
	fresh.Warm()
	stored := e.stored(fresh)
	s, _ := e.reusing(stored)
	if s.heldListeners == "" {
		t.Fatal("the listeners of an unchanged project are found again")
	}
	got, want := s.framework(), fresh.framework()
	if len(want.listeners.registrations) == 0 {
		t.Fatal("the project registers no listeners")
	}
	if !reflect.DeepEqual(got.listeners, want.listeners) || !reflect.DeepEqual(got.registry.untyped, want.registry.untyped) {
		t.Errorf("the stored listeners are\n%+v\nwant\n%+v", got.listeners, want.listeners)
	}
	e.class("Source", "class Source", "public function make() { return new OtherRepo(); }")
	if edited, _ := e.reusing(stored); edited.heldListeners != "" {
		t.Error("the stored listeners are reused after an edit")
	}
}

func TestASearchOverStoredResultsThawsOnlyTheFilesThatMayUseTheTarget(t *testing.T) {
	e := returningProject(t)
	fresh, _ := e.reusing("")
	fresh.Warm()
	s, _ := e.reusing(e.stored(fresh))
	wanted, err := target.Parse(`method App\Shared\Repo::fetch`)
	if err != nil {
		t.Fatal(err)
	}
	request := target.Request{Targets: []target.Target{wanted}}
	_, alone := built(t, e.root, index.NewScans(nil))
	got, want := s.Uses(request), alone.Uses(request)
	if len(want.Uses) == 0 {
		t.Fatal("nothing uses the target")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the search over stored results finds\n%+v\nwant\n%+v", got, want)
	}
	if !slices.ContainsFunc(s.memos, func(m *memo) bool { return m.stored != "" && m.facts.Load() == nil }) {
		t.Error("every stored file was thawed")
	}
}
