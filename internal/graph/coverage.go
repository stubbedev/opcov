package graph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/impact"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/markdown"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/source"
	"github.com/stubbedev/opcov/internal/stream"
	"github.com/stubbedev/opcov/internal/syntax"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	noBody          = "it has no body to execute"
	stateMeasured   = "measured"
	stateNever      = "never_loaded"
	stateUnmeasured = "unmeasured"
	readVerb        = "read"
	memberSeparator = "::"
	errCreatedBase  = "cannot measure %s: the graph places a base member in it, but the diff creates it"
)

type Ratio struct {
	Covered int `json:"covered"`
	Total   int `json:"total"`
}

func ratioOf(c impact.Coverage) Ratio { return Ratio{Covered: c.Covered, Total: c.Total} }

type NodeCoverage interface {
	json.Marshaler
	untested() bool
	shown() (coverage, tests string)
}

type Measured struct {
	Lines    Ratio
	Outcomes Ratio
	Tests    []string
}

type NeverLoaded struct{}

type Unmeasured struct{ Reason string }

func (m Measured) untested() bool  { return len(m.Tests) == 0 }
func (NeverLoaded) untested() bool { return true }
func (Unmeasured) untested() bool  { return false }

func (r Ratio) String() string { return strconv.Itoa(r.Covered) + "/" + strconv.Itoa(r.Total) }

func (m Measured) shown() (string, string) {
	return "lines " + m.Lines.String() + ", branches " + m.Outcomes.String(), strconv.Itoa(len(m.Tests))
}

func (NeverLoaded) shown() (string, string) { return "never loaded", "0" }

func (u Unmeasured) shown() (string, string) { return markdown.Cell(u.Reason), unknownCell }

func (m Measured) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		State    string   `json:"state"`
		Lines    Ratio    `json:"lines"`
		Outcomes Ratio    `json:"outcomes"`
		Tests    []string `json:"tests"`
	}{stateMeasured, m.Lines, m.Outcomes, m.Tests})
}

func (NeverLoaded) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		State string `json:"state"`
	}{stateNever})
}

func (u Unmeasured) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}{stateUnmeasured, u.Reason})
}

type CoverageTarget struct {
	Node     int
	Path     string
	Function string
}

type Covered struct {
	Node     int
	Coverage NodeCoverage
}

func (g *Graph) CoverageTargets() []CoverageTarget {
	var found []CoverageTarget
	for i, n := range g.Nodes {
		if n.ID.isScript() || !n.ID.member.Kind.Callable() || n.Base == nil {
			continue
		}
		function := n.ID.member.Member
		if n.ID.member.Kind != target.Function {
			function = n.ID.member.Class + memberSeparator + function
		}
		found = append(found, CoverageTarget{Node: i, Path: n.Base.Path, Function: function})
	}
	return found
}

func (g *Graph) Cover(covered []Covered) {
	for _, c := range covered {
		g.Nodes[c.Node].Coverage = c.Coverage
	}
	untested := []NodeID{}
	for _, n := range g.Nodes {
		if n.Coverage != nil && n.Coverage.untested() {
			untested = append(untested, n.ID)
		}
	}
	g.Risks.Untested = &untested
}

type baseFile struct {
	targets []CoverageTarget
	sha     report.Sha256
	file    *syntax.SourceFile
}

func baseBytes(root string, overlay map[string]index.Overlaid, path string) ([]byte, *failure.Failure) {
	if entry, overlaid := overlay[path]; overlaid {
		contents, present := entry.Read()
		if !present {
			return nil, failure.NewFailed(fmt.Sprintf(errCreatedBase, path))
		}
		return contents, nil
	}
	disk := filepath.Join(root, path)
	contents, err := os.ReadFile(disk) //nolint:gosec
	if err != nil {
		return nil, failure.IO(readVerb, disk, err)
	}
	return contents, nil
}

func measuredNode(header report.Header, file report.FileCoverage, base *syntax.SourceFile, function string) NodeCoverage {
	functions := base.Functions()
	index := slices.IndexFunc(functions, func(f syntax.FunctionSource) bool { return strings.EqualFold(f.Key().String(), function) })
	if index < 0 {
		return Unmeasured{Reason: noBody}
	}
	found := impact.FunctionCoverage(header.Tests, file, functions, index)
	return Measured{Lines: ratioOf(found.Lines), Outcomes: ratioOf(found.Outcomes), Tests: found.Tests}
}

func plan(header report.Header, root string, overlay map[string]index.Overlaid, g *Graph) ([]Covered, map[report.SourcePath]*baseFile, *failure.Failure) {
	grouped := map[string][]CoverageTarget{}
	var paths []string
	for _, t := range g.CoverageTargets() {
		if _, seen := grouped[t.Path]; !seen {
			paths = append(paths, t.Path)
		}
		grouped[t.Path] = append(grouped[t.Path], t)
	}
	var covered []Covered
	bases := map[report.SourcePath]*baseFile{}
	for _, path := range paths {
		targets := grouped[path]
		resolved, inside := gate.Resolve(header.Paths, root, path)
		if !inside {
			for _, t := range targets {
				covered = append(covered, Covered{Node: t.Node, Coverage: Unmeasured{Reason: gate.OutsideRoot}})
			}
			continue
		}
		contents, failed := baseBytes(root, overlay, path)
		if failed != nil {
			return nil, nil, failed
		}
		key, err := source.KeyFile(resolved)
		if err != nil {
			return nil, nil, failure.NewFailed(err.Error())
		}
		parsed, err := syntax.Parse(key, string(contents))
		if err != nil {
			return nil, nil, failure.NewFailed(err.Error())
		}
		bases[resolved] = &baseFile{targets: targets, sha: report.Digest(contents), file: parsed}
	}
	return covered, bases, nil
}

type readCoverage struct {
	path  report.SourcePath
	nodes []Covered
	stale string
}

func Measure(reportPath, root string, overlay map[string]index.Overlaid, g *Graph) ([]Covered, *failure.Failure) {
	header, failed := stream.Header(reportPath)
	if failed != nil {
		return nil, failed
	}
	covered, bases, failed := plan(header, root, overlay, g)
	if failed != nil {
		return nil, failed
	}
	found := map[report.SourcePath]bool{}
	var stale []string
	err := stream.Entries(reportPath, header, func(path report.SourcePath) bool { return bases[path] != nil },
		func(_ int, path report.SourcePath, file report.FileCoverage) (readCoverage, error) {
			base := bases[path]
			if base.sha != file.Sha256 {
				return readCoverage{stale: fmt.Sprintf(impact.ErrStaleBase, path, base.sha, file.Sha256)}, nil
			}
			nodes := make([]Covered, len(base.targets))
			for i, t := range base.targets {
				nodes[i] = Covered{Node: t.Node, Coverage: measuredNode(header, file, base.file, t.Function)}
			}
			return readCoverage{path: path, nodes: nodes}, nil
		},
		func(r readCoverage) error {
			if r.stale != "" {
				stale = append(stale, r.stale)
				return nil
			}
			found[r.path] = true
			covered = append(covered, r.nodes...)
			return nil
		})
	if err != nil {
		return nil, failure.Of(err)
	}
	if len(stale) > 0 {
		return nil, impact.StaleFailure(reportPath, stale)
	}
	return unloaded(header, root, bases, found, covered)
}

func unloaded(header report.Header, root string, bases map[report.SourcePath]*baseFile, found map[report.SourcePath]bool, covered []Covered) ([]Covered, *failure.Failure) {
	var selection *filter.Selection
	for path, base := range bases {
		if found[path] {
			continue
		}
		if selection == nil {
			chosen, failed := gate.Selection(header.Settings, root)
			if failed != nil {
				return nil, failed
			}
			selection = &chosen
		}
		var unread NodeCoverage = NeverLoaded{}
		if reason, unmeasurable := gate.Unmeasurable(header.Settings, *selection, header.Paths.DiskPath(path)); unmeasurable {
			unread = Unmeasured{Reason: reason}
		}
		for _, t := range base.targets {
			covered = append(covered, Covered{Node: t.Node, Coverage: unread})
		}
	}
	return covered, nil
}
