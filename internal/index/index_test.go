package index_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/canonical/canonicaltest"
	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/index"
)

const (
	fixtures      = "../../testdata/projects"
	projectName   = "project"
	reachProject  = "testdata/reach"
	reachCases    = "reach.cases"
	reached       = "yes"
	emptyMap      = "<?php\n\n$vendorDir = dirname(__DIR__);\n$baseDir = dirname($vendorDir);\n\nreturn array(\n);\n"
	emptyPHP      = "<?php\n"
	notPHP        = "not php"
	manifest      = `{"autoload": {"psr-4": {"App\\": "src/"}}, "autoload-dev": {"psr-4": {"Tests\\": "tests/"}}}`
	composerDir   = "vendor/composer"
	manifestName  = index.RootManifest
	calc          = "src/Calc.php"
	calcTest      = "tests/CalcTest.php"
	clock         = "app/Services/Clock.php"
	calendar      = "app/Services/Calendar.php"
	notes         = "app/notes.txt"
	extraConfig   = "config/extra.php"
	clockClass    = `App\Services\Clock`
	calendarName  = `App\Services\Calendar`
	artisanAlias  = "Artisan"
	artisanFacade = `Illuminate\Support\Facades\Artisan`
	directoryMode = 0o755
	cacheIdentity = "opcov test build"
	otherIdentity = "opcov other build"
	fileMode      = 0o644

	errOpen     = "open %s: %v"
	errBuild    = "build %s: %v"
	errWrite    = "write %s: %v"
	errFiles    = "%s = %q, want %q"
	errClass    = "ClassFile(%s) = %q, %v; want %q, %v"
	errReached  = "%s reached = %v, want %v"
	errSources  = "Stats() = %+v, want %d sources"
	errAlias    = "Class(%s) = %s, %v; want %s"
	errFixtures = "glob %s: %v"
	sourceFiles = "SourceFiles()"
	allFiles    = "AllFiles()"
	filesMap    = "autoload_files.php"
)

var alwaysGenerated = []string{"autoload_classmap.php", "autoload_namespaces.php", "autoload_psr4.php", "autoload_real.php"}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		t.Fatalf(errWrite, path, err)
	}
	if err := os.WriteFile(path, []byte(contents), fileMode); err != nil {
		t.Fatalf(errWrite, path, err)
	}
}

func open(t *testing.T, root string) *index.Project {
	t.Helper()
	p, err := index.Open(root)
	if err != nil {
		t.Fatalf(errOpen, root, err)
	}
	return p
}

func overlay(t *testing.T, p *index.Project, contents map[string]index.Overlaid) *index.Project {
	t.Helper()
	overlaid, err := p.Overlaid(contents)
	if err != nil {
		t.Fatalf(errOpen, p.Root(), err)
	}
	return overlaid
}

func TestEmptyAutoloadMapsAreEmptyAndAutoloadDevCountsAsProjectCode(t *testing.T) {
	root := canonicaltest.TempDir(t)
	for _, generated := range append(slices.Clone(alwaysGenerated), filesMap) {
		write(t, filepath.Join(root, composerDir, generated), emptyMap)
	}
	expectAutoloadScope(t, root)
}

func TestAProjectThatAutoloadsNoFilesNeedsNoFilesMap(t *testing.T) {
	root := canonicaltest.TempDir(t)
	for _, generated := range alwaysGenerated {
		write(t, filepath.Join(root, composerDir, generated), emptyMap)
	}
	expectAutoloadScope(t, root)
}

func TestAProjectOpenedThroughASymlinkNamesItsFilesByTheirRealPaths(t *testing.T) {
	root := canonicaltest.TempDir(t)
	for _, generated := range alwaysGenerated {
		write(t, filepath.Join(root, composerDir, generated), emptyMap)
	}
	link := filepath.Join(canonicaltest.TempDir(t), projectName)
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	expectAutoloadScopeOpened(t, root, link)
	if got := open(t, link).Root(); got != root {
		t.Errorf("Root() = %q, want %q", got, root)
	}
}

func expectAutoloadScope(t *testing.T, root string) {
	t.Helper()
	expectAutoloadScopeOpened(t, root, root)
}

func expectAutoloadScopeOpened(t *testing.T, root, opened string) {
	t.Helper()
	write(t, filepath.Join(root, calc), emptyPHP)
	write(t, filepath.Join(root, calcTest), emptyPHP)
	write(t, filepath.Join(root, manifestName), manifest)
	p := open(t, opened)
	if got, want := p.SourceFiles(), []string{filepath.Join(root, calc)}; !slices.Equal(got, want) {
		t.Errorf(errFiles, sourceFiles, got, want)
	}
	if got, want := p.AllFiles(), []string{filepath.Join(root, calc), filepath.Join(root, calcTest)}; !slices.Equal(got, want) {
		t.Errorf(errFiles, allFiles, got, want)
	}
}

func TestAnOverlayReplacesRemovesAndAddsProjectSources(t *testing.T) {
	root, err := filepath.Abs(filepath.Join(fixtures, projectName))
	if err != nil {
		t.Fatal(err)
	}
	plain := open(t, root)
	overlaid := overlay(t, plain, map[string]index.Overlaid{
		clock:       index.Absent(),
		calendar:    index.Contents([]byte(emptyPHP)),
		notes:       index.Contents([]byte(notPHP)),
		extraConfig: index.Contents([]byte(emptyPHP)),
	})
	want := slices.DeleteFunc(plain.SourceFiles(), func(path string) bool { return path == filepath.Join(root, clock) })
	want = append(want, filepath.Join(root, calendar))
	slices.Sort(want)
	if got := overlaid.SourceFiles(); !slices.Equal(got, want) {
		t.Errorf(errFiles, sourceFiles, got, want)
	}
	for _, c := range []struct {
		project *index.Project
		class   string
		want    string
	}{
		{overlaid, clockClass, ""},
		{overlaid, calendarName, filepath.Join(root, calendar)},
		{plain, calendarName, ""},
	} {
		got, ok := c.project.ClassFile(c.class)
		if got != c.want || ok != (c.want != "") {
			t.Errorf(errClass, c.class, got, ok, c.want, c.want != "")
		}
	}
}

func TestVendorCodeIsIndexedWhereTheSourcesReachIt(t *testing.T) {
	x, err := index.Build(open(t, reachProject), index.NewScans(nil))
	if err != nil {
		t.Fatalf(errBuild, reachProject, err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	if got := x.Stats(); got.Sources != 1 {
		t.Errorf(errSources, got, 1)
	}
	for _, c := range casefile.Fixed(t, reachCases, 2) {
		_, got := x.Codebase().Class(c[0])
		if want := c[1] == reached; got != want {
			t.Errorf(errReached, c[0], got, want)
		}
	}
}

func TestALaravelRootAliasNamesItsFacade(t *testing.T) {
	root := filepath.Join(fixtures, projectName)
	x, err := index.Build(open(t, root), index.NewScans(nil))
	if err != nil {
		t.Fatalf(errBuild, root, err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	class, ok := x.Codebase().Class(artisanAlias)
	if !ok || class.Name() != artisanFacade {
		t.Errorf(errAlias, artisanAlias, class.Name(), ok, artisanFacade)
	}
}

func TestEveryComposerFixtureBuildsAndDiscoversItsLaravelRuntime(t *testing.T) {
	manifests, err := filepath.Glob(filepath.Join(fixtures, "*", manifestName))
	if err != nil || len(manifests) == 0 {
		t.Fatalf(errFixtures, fixtures, err)
	}
	for _, path := range manifests {
		root := filepath.Dir(path)
		t.Run(filepath.Base(root), func(t *testing.T) {
			x, err := index.Build(open(t, root), index.NewScans(nil))
			if err != nil {
				t.Fatalf(errBuild, root, err)
			}
			t.Cleanup(func() {
				if err := x.Close(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

func readCache(t *testing.T, path string, identity []byte) *index.Cache {
	t.Helper()
	c, err := index.ReadCache(path, identity)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func buildCached(t *testing.T, p *index.Project, previous *index.Cache) (x *index.Index, written string) {
	t.Helper()
	scans := index.NewScans(previous)
	x, err := index.BuildCached(p, scans, index.SaveTo(t, &written))
	if closed := scans.Close(); closed != nil {
		t.Error(closed)
	}
	if err != nil {
		t.Fatalf(errBuild, p.Root(), err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	return x, written
}

func TestACachedBuildReusesTheFilesThatDidNotChange(t *testing.T) {
	identity := []byte(cacheIdentity)
	plain := open(t, filepath.Join(fixtures, projectName))
	cold, written := buildCached(t, plain, index.NewCache(identity))
	if written == "" {
		t.Fatal("a build from an empty cache did not change it")
	}
	warm, rewritten := buildCached(t, plain, readCache(t, written, identity))
	if rewritten != "" || warm.Stats() != cold.Stats() {
		t.Errorf("a build from an unchanged cache: changed %v, stats %+v; want unchanged and %+v", rewritten != "", warm.Stats(), cold.Stats())
	}
	if _, edited := buildCached(t, overlay(t, plain, map[string]index.Overlaid{clock: index.Contents([]byte(emptyPHP))}), readCache(t, written, identity)); edited == "" {
		t.Error("a build after an edit left the cache unchanged")
	}
}

func TestACacheOfAnotherBuildIsEmptyAndACorruptOneIsRefused(t *testing.T) {
	identity := []byte(cacheIdentity)
	_, written := buildCached(t, open(t, filepath.Join(fixtures, projectName)), index.NewCache(identity))
	if _, rebuilt := buildCached(t, open(t, filepath.Join(fixtures, projectName)), readCache(t, written, []byte(otherIdentity))); rebuilt == "" {
		t.Error("a cache of another build was reused")
	}
	encoded, err := os.ReadFile(written)
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(encoded)
	flipped[len(flipped)/2] ^= 1
	for name, data := range map[string][]byte{
		"not a cache": []byte(notPHP),
		"truncated":   encoded[:len(encoded)/2],
		"flipped":     flipped,
	} {
		path := filepath.Join(t.TempDir(), filepath.Base(written))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := index.ReadCache(path, identity); !errors.Is(err, index.ErrCorruptCache) {
			t.Errorf("%s: ReadCache = %v, want %v", name, err, index.ErrCorruptCache)
		}
	}
}

func TestTheFacadeCountIsTheFacadesTheRuntimeResolves(t *testing.T) {
	for name, want := range map[string]int{projectName: 1, scriptsName: 1} {
		_, x := loadedBy(t, open(t, filepath.Join(fixtures, name)))
		if got := x.Stats().Facades; got != want {
			t.Errorf("%s: Stats().Facades = %d, want %d", name, got, want)
		}
	}
}

func TestAnOverlaidManifestReplacesTheAutoloadScope(t *testing.T) {
	plain := open(t, filepath.Join(fixtures, projectName))
	for name, c := range map[string]struct {
		manifest index.Overlaid
		kept     string
	}{
		"another directory": {index.Contents([]byte(`{"autoload": {"psr-4": {"App\\Services\\": "app/Services/"}}}`)), "app/Services"},
		"no manifest":       {index.Absent(), ""},
	} {
		t.Run(name, func(t *testing.T) {
			var want []string
			for _, file := range plain.SourceFiles() {
				if c.kept != "" && strings.HasPrefix(plain.Relative(file), c.kept) {
					want = append(want, file)
				}
			}
			if got := overlay(t, plain, map[string]index.Overlaid{index.RootManifest: c.manifest}).SourceFiles(); !slices.Equal(got, want) {
				t.Errorf(errFiles, sourceFiles, got, want)
			}
		})
	}
}

func TestOverlaidGeneratedAutoloadMapsReplaceTheClassmap(t *testing.T) {
	const vendored = "vendor/acme/Overlaid.php"
	plain := open(t, filepath.Join(fixtures, projectName))
	overlaid := overlay(t, plain, map[string]index.Overlaid{
		vendored:                                index.Contents([]byte("<?php\n\nnamespace Acme;\n\nclass Overlaid\n{\n}\n")),
		"vendor/composer/autoload_classmap.php": index.Contents([]byte("<?php\n\nreturn array(\n    'Acme\\\\Overlaid' => dirname(__DIR__) . '/acme/Overlaid.php',\n);\n")),
		"app/Uses/Overlaying.php":               index.Contents([]byte("<?php\n\nnamespace App\\Uses;\n\nclass Overlaying extends \\Acme\\Overlaid\n{\n}\n")),
	})
	_, x := loadedBy(t, overlaid)
	if _, ok := x.Hierarchy().Class(`Acme\Overlaid`); !ok {
		t.Errorf("the overlaid classmap names %s, but the index does not hold its class", vendored)
	}
}
