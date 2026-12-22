package outcomes

import (
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/consumers"
)

const (
	fixturesRoot  = "../../crates/opcov-php/tests/fixtures"
	fixtureCases  = "fixtures.cases"
	loopSite      = "loop"
	endSite       = "end"
	errLine       = "%s:%s is no line: %v"
	errAsserted   = "%s: %s, want %s"
	errWaitedPass = "%s passes now: take its reason off " + fixtureCases
)

func siteAt(tb testing.TB, source, line, text string) uint32 {
	tb.Helper()
	number, err := strconv.Atoi(line)
	if err != nil {
		tb.Fatalf(errLine, text, line, err)
	}
	start := 0
	for range number - 1 {
		start += strings.Index(source[start:], "\n") + 1
	}
	return find(tb, source, uint32(start), text)
}

func decided(tb testing.TB, p *Prover, path, site, text string, at uint32) string {
	tb.Helper()
	past := at + uint32(len(text))
	switch site {
	case loopSite:
		return answer(prove(tb, p, path, Sites{Loops: []uint32{at}}).Loops[0].Iteration)
	case endSite:
		if len(prove(tb, p, path, Sites{Ends: []uint32{past}}).Ends) == 1 {
			return yes
		}
		return undecided
	default:
		found := prove(tb, p, path, Sites{Branches: []Branch{{Start: at, End: past, Test: testsByName[site]}}})
		if len(found.Branches) == 1 {
			return found.Branches[0].Always.String()
		}
		return undecided
	}
}

func TestTheSitesOfEachFixtureAreDecidedOnlyWhenItsTypesProveThem(t *testing.T) {
	projects := maps.Clone(chunksProjects)
	for _, c := range casefile.Fixed(t, fixtureCases, 7) {
		name, path, line, site, text, want, reason := c[0], c[1], c[2], c[3], c[4], c[5], c[6]
		project, opened := projects[name]
		if !opened {
			project = &fixture{root: filepath.Join(fixturesRoot, name), overlay: t.TempDir(), runtime: consumers.Runtime}
			projects[name] = project
		}
		label := fmt.Sprintf("%s:%s:%s:%s", name, path, line, text)
		t.Run(label, func(t *testing.T) {
			p := project.open(t)
			got := decided(t, p, path, site, text, siteAt(t, project.source(t, path), line, text))
			switch {
			case reason == undecided && got != want:
				t.Errorf(errAsserted, label, got, want)
			case reason != undecided && got == want:
				t.Errorf(errWaitedPass, label)
			case reason != undecided:
				t.Skip(reason)
			}
		})
	}
}
