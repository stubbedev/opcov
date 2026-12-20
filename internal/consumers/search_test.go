package consumers_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	fixtures     = "../../crates/opcov-php/tests/fixtures"
	usesCases    = "testdata/uses"
	caseGlob     = "*/*.txtar"
	sectionOpen  = "-- "
	sectionClose = " --"
	wantSection  = "want"
	skipSection  = "skip"
	testsSection = "tests"
	analysedWord = "analysed"
	analysedLine = analysedWord + " %d"
	useLine      = "%s:%d %s %s"
)

var reservedSections = []string{wantSection, skipSection, testsSection}

type archive struct {
	fixture  string
	header   string
	sections map[string]string
}

func readArchive(t *testing.T, path string) archive {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	a := archive{fixture: filepath.Join(fixtures, filepath.Base(filepath.Dir(path))), sections: map[string]string{}}
	current := ""
	var body strings.Builder
	flush := func() {
		if current == "" {
			a.header = body.String()
		} else {
			a.sections[current] = body.String()
		}
		body.Reset()
	}
	for line := range strings.Lines(string(data)) {
		name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), sectionOpen)
		if ok && strings.HasSuffix(name, sectionClose) {
			flush()
			current = strings.TrimSuffix(name, sectionClose)
			continue
		}
		body.WriteString(line)
	}
	flush()
	return a
}

func (a archive) overlay() map[string]index.Overlaid {
	overlay := map[string]index.Overlaid{}
	for name, contents := range a.sections {
		if !slices.Contains(reservedSections, name) {
			overlay[name] = index.Contents([]byte(contents))
		}
	}
	return overlay
}

func (a archive) want() []string {
	var want []string
	for line := range strings.Lines(a.sections[wantSection]) {
		want = append(want, strings.TrimSuffix(line, "\n"))
	}
	return want
}

func (a archive) project(t *testing.T, overlay map[string]index.Overlaid) *index.Project {
	t.Helper()
	project, err := index.Open(a.fixture)
	if err != nil {
		t.Fatalf("open %s: %v", a.fixture, err)
	}
	if _, tests := a.sections[testsSection]; tests {
		project = project.WithDevelopment()
	}
	return project.Overlaid(overlay)
}

func searcher(t *testing.T, project *index.Project) *consumers.Searcher {
	t.Helper()
	x, err := index.Build(project)
	if err != nil {
		t.Fatalf("build %s: %v", project.Root(), err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Errorf("close %s: %v", project.Root(), err)
		}
	})
	runtime, err := consumers.Runtime(x)
	if err != nil {
		t.Fatal(err)
	}
	return consumers.New(x, runtime)
}

func eachArchive(t *testing.T, dir string, check func(t *testing.T, a archive) []string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, caseGlob))
	if err != nil || len(paths) == 0 {
		t.Fatalf("glob %s: %v", dir, err)
	}
	for _, path := range paths {
		name, err := filepath.Rel(dir, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(strings.TrimSuffix(name, filepath.Ext(name)), func(t *testing.T) {
			a := readArchive(t, path)
			if reason, skipped := a.sections[skipSection]; skipped {
				t.Skip(strings.TrimSpace(reason))
			}
			if got, want := check(t, a), a.want(); !slices.Equal(got, want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestUses(t *testing.T) {
	eachArchive(t, usesCases, func(t *testing.T, a archive) []string {
		request, err := target.DecodeRequest([]byte(a.header))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		found := searcher(t, a.project(t, a.overlay())).Uses(request)
		want := a.want()
		var got []string
		if len(want) > 0 && strings.HasPrefix(want[0], analysedWord) {
			got = append(got, fmt.Sprintf(analysedLine, found.Analysed))
		}
		for _, use := range found.Uses {
			got = append(got, fmt.Sprintf(useLine, use.Path, use.Line, use.Target, use.Resolution))
		}
		return got
	})
}

func TestEveryFixtureDiscoversItsLaravelRuntime(t *testing.T) {
	manifests, err := filepath.Glob(filepath.Join(fixtures, "*", "composer.json"))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("glob %s: %v", fixtures, err)
	}
	for _, manifest := range manifests {
		root := filepath.Dir(manifest)
		t.Run(filepath.Base(root), func(t *testing.T) {
			project, err := index.Open(root)
			if err != nil {
				t.Fatalf("open %s: %v", root, err)
			}
			searcher(t, project)
		})
	}
}
