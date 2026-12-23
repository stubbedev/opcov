package consumers_test

import (
	"fmt"
	"io/fs"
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
	fixtures     = "../../testdata/projects"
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

var fixtureLayers = map[string][]string{"conventions": {"project", "conventions"}, "gaps": {"project"}}

type archive struct {
	layers   []string
	copied   bool
	header   string
	sections map[string]string
}

func readArchive(t *testing.T, path string) archive {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	dir := filepath.Base(filepath.Dir(path))
	layers, copied := fixtureLayers[dir]
	if !copied {
		layers = []string{dir}
	}
	a := archive{layers: layers, copied: copied, sections: map[string]string{}}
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
	root := a.root(t)
	project, err := index.Open(root)
	if err != nil {
		t.Fatalf("open %s: %v", root, err)
	}
	if _, tests := a.sections[testsSection]; tests {
		project = project.WithDevelopment()
	}
	if project, err = project.Overlaid(overlay); err != nil {
		t.Fatalf("overlay %s: %v", root, err)
	}
	return project
}

func (a archive) root(t *testing.T) string {
	t.Helper()
	if !a.copied {
		return filepath.Join(fixtures, a.layers[0])
	}
	root := t.TempDir()
	for _, layer := range a.layers {
		from := filepath.Join(fixtures, layer)
		err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel, err := filepath.Rel(from, path)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			to := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			return os.WriteFile(to, data, 0o600)
		})
		if err != nil {
			t.Fatalf("copy fixture %s: %v", layer, err)
		}
	}
	for name, contents := range a.sections {
		if slices.Contains(reservedSections, name) {
			continue
		}
		to := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := os.WriteFile(to, []byte(contents), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

func searcher(t *testing.T, project *index.Project) *consumers.Searcher {
	t.Helper()
	x, err := index.Build(project, index.NewScans(nil))
	if err != nil {
		t.Fatalf("build %s: %v", project.Root(), err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Errorf("close %s: %v", project.Root(), err)
		}
	})
	plugins := consumers.Runtime(x)
	return consumers.New(x, plugins)
}

func TestUntypedTargetsAndBindings(t *testing.T) {
	const provider = "app/Providers/UnreadServiceProvider.php"
	project, err := index.Open(filepath.Join(fixtures, "container"))
	if err != nil {
		t.Fatal(err)
	}
	project, err = project.Overlaid(map[string]index.Overlaid{provider: index.Contents([]byte(`<?php

namespace App\Providers;

class UnreadServiceProvider extends \Illuminate\Support\ServiceProvider
{
    public function register(): void
    {
        $this->app->bind(config('unread.key'), config('unread.concrete'));
    }
}
`))})
	if err != nil {
		t.Fatal(err)
	}
	missing, err := target.Parse(`method App\Missing::run`)
	if err != nil {
		t.Fatal(err)
	}
	anonymous, err := target.Parse("method {anonymous-class:database/migrations/create_orders.php:5:8}::up")
	if err != nil {
		t.Fatal(err)
	}
	got := searcher(t, project).Uses(target.Request{Targets: []target.Target{missing, anonymous}}).Untyped
	want := []consumers.Untyped{
		{Path: `App\Missing`, Error: `cannot read the class App\Missing: no autoloaded file declares it`},
		{Path: provider, Error: "line 9 binds a container key opcov cannot read to a class it cannot read, so a facade call may reach a class not listed"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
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
