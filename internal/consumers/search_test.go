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
	fixture      = "../../crates/opcov-php/tests/fixtures/project"
	usesCases    = "testdata/uses"
	caseGlob     = "*.txtar"
	sectionOpen  = "-- "
	sectionClose = " --"
	wantSection  = "want"
	skipSection  = "skip"
	analysedWord = "analysed"
	analysedLine = analysedWord + " %d"
	useLine      = "%s:%d %s %s"
)

type archive struct {
	header   string
	sections map[string]string
}

func readArchive(t *testing.T, path string) archive {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	a := archive{sections: map[string]string{}}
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
		if name != wantSection && name != skipSection {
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

func searcher(t *testing.T, overlay map[string]index.Overlaid) *consumers.Searcher {
	t.Helper()
	project, err := index.Open(fixture)
	if err != nil {
		t.Fatalf("open %s: %v", fixture, err)
	}
	x, err := index.Build(project.Overlaid(overlay))
	if err != nil {
		t.Fatalf("build %s: %v", fixture, err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Errorf("close %s: %v", fixture, err)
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
		t.Run(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), func(t *testing.T) {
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
		found := searcher(t, a.overlay()).Uses(request)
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
