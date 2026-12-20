package index_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
)

const (
	fixtures      = "../../crates/opcov-php/tests/fixtures"
	projectName   = "project"
	reachProject  = "testdata/reach"
	reachCases    = "reach.cases"
	reached       = "yes"
	emptyMap      = "<?php\n\n$vendorDir = dirname(__DIR__);\n$baseDir = dirname($vendorDir);\n\nreturn array(\n);\n"
	emptyPHP      = "<?php\n"
	notPHP        = "not php"
	manifest      = `{"autoload": {"psr-4": {"App\\": "src/"}}, "autoload-dev": {"psr-4": {"Tests\\": "tests/"}}}`
	composerDir   = "vendor/composer"
	manifestName  = "composer.json"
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
)

var generatedMaps = []string{"autoload_classmap.php", "autoload_files.php", "autoload_namespaces.php", "autoload_psr4.php", "autoload_real.php"}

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

func TestEmptyAutoloadMapsAreEmptyAndAutoloadDevCountsAsProjectCode(t *testing.T) {
	root := t.TempDir()
	for _, generated := range generatedMaps {
		write(t, filepath.Join(root, composerDir, generated), emptyMap)
	}
	write(t, filepath.Join(root, calc), emptyPHP)
	write(t, filepath.Join(root, calcTest), emptyPHP)
	write(t, filepath.Join(root, manifestName), manifest)
	p := open(t, root)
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
	overlaid := plain.Overlaid(map[string]index.Overlaid{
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
	x, err := index.Build(open(t, reachProject))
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
	x, err := index.Build(open(t, root))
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

var fixturesWaiting = map[string]string{
	"providers": "phpkit's Laravel discovery refuses extra.laravel.providers given as one string, which Laravel casts to a list",
}

func TestEveryComposerFixtureBuildsAndDiscoversItsLaravelRuntime(t *testing.T) {
	manifests, err := filepath.Glob(filepath.Join(fixtures, "*", manifestName))
	if err != nil || len(manifests) == 0 {
		t.Fatalf(errFixtures, fixtures, err)
	}
	for _, path := range manifests {
		root := filepath.Dir(path)
		t.Run(filepath.Base(root), func(t *testing.T) {
			if reason, waiting := fixturesWaiting[filepath.Base(root)]; waiting {
				t.Skip(reason)
			}
			x, err := index.Build(open(t, root))
			if err != nil {
				t.Fatalf(errBuild, root, err)
			}
			t.Cleanup(func() {
				if err := x.Close(); err != nil {
					t.Error(err)
				}
			})
			if _, err := consumers.Runtime(x); err != nil {
				t.Error(err)
			}
		})
	}
}
