package codecoverage

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	PathLimit        = 1 << 16
	gapSeparator     = ", "
	errPathsMissing  = "%s: the report records no paths for %s: run the tests with opcov.path_coverage=1"
	errPathsUndrawn  = "%s: the paths of %s could not be recorded (%s), so php-code-coverage's total for it is unknown"
	errPathsTooMany  = "%s: %s has %s paths, more than the %d opcov lists for one function"
	errPathsPosition = "%s: path %s of %s has no number php-code-coverage can hold"
	warnPathsPartial = "%s: some paths of %s may be missing as taken: %s"
)

type PathDetail uint8

const (
	WithoutPaths PathDetail = iota
	WithPaths
)

type Path struct {
	ID       int
	Branches []int
	Hits     Hits
}

func pathGaps(gaps []report.PathGap) string {
	names := make([]string, len(gaps))
	for index, gap := range gaps {
		names[index] = gap.String()
	}
	return strings.Join(names, gapSeparator)
}

type place struct {
	disk string
	key  cfg.FunctionKey
}

func pathsOf(at place, recorded *report.Paths, all, kept []Branch, hits testFilter) ([]Path, error) {
	if recorded == nil {
		return nil, fmt.Errorf(errPathsMissing, at.disk, at.key)
	}
	graph, drawn := recorded.Graph()
	if !drawn {
		return nil, fmt.Errorf(errPathsUndrawn, at.disk, at.key, pathGaps(recorded.Gaps()))
	}
	branches := make(map[report.OutcomeID]bool, len(all))
	for _, branch := range all {
		branches[report.OutcomeID(branch.ID)] = false
	}
	for _, branch := range kept {
		branches[report.OutcomeID(branch.ID)] = true
	}
	list := graph.List(func(outcome report.OutcomeID) bool {
		remains, isBranch := branches[outcome]
		return isBranch && !remains
	})
	if total := list.Len(); total.Cmp(big.NewInt(PathLimit)) > 0 {
		return nil, fmt.Errorf(errPathsTooMany, at.disk, at.key, total, PathLimit)
	}
	taken := make(map[string]Hits)
	for _, path := range recorded.Taken() {
		taken[path.Key.String()] = hits.hits(path.Hits)
	}
	paths := make([]Path, 0, list.Len().Int64())
	var unnumbered error
	list.Each(func(position *big.Int, path report.PathKey) {
		if !position.IsInt64() {
			unnumbered = fmt.Errorf(errPathsPosition, at.disk, path, at.key)
			return
		}
		crossed := make([]int, 0, len(path.Outcomes))
		for _, outcome := range path.Outcomes {
			if branches[outcome] {
				crossed = append(crossed, int(outcome))
			}
		}
		paths = append(paths, Path{ID: int(position.Int64()), Branches: crossed, Hits: taken[path.String()]})
	})
	return paths, unnumbered
}
