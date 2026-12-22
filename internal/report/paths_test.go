package report

import (
	"errors"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	pathsRejectedCases = "paths_rejected.cases"
	functionEnd        = `"second":[]}]}`
	loopsEnd           = `"second":[]}]`
	examplePaths       = `,"paths":{"graph":{"nodes":[{"ends":false,"next":{"o7":1,"o8":2}},{"ends":true,"next":{"o8":2}},{"ends":true,"next":{}}],"entries":[0]},` +
		`"taken":[{"entry":0,"outcomes":["o7"],"hits":[0]},{"entry":0,"outcomes":["o7","o8"],"hits":[1]}],"gaps":["not_recorded","too_many_paths"]}`
	pathsWithoutGraph = `,"paths":{"graph":null,"taken":[],"gaps":["graph_too_large"]}`
	pathsUnexplained  = `,"paths":{"graph":null,"taken":[],"gaps":[]}`
	twoWays           = `{"nodes":[{"ends":false,"next":{"o0":1,"o1":1}},{"ends":true,"next":{}}],"entries":[0]}`
	straightWay       = `{"nodes":[{"ends":true,"next":{}}],"entries":[0]}`
	takenFirst        = `{"entry":0,"outcomes":["o0"],"hits":[0]}`
	takenSecond       = `{"entry":0,"outcomes":["o1"],"hits":[0]}`
	bothTaken         = `"taken":[` + takenFirst + `,` + takenSecond + `],"gaps":`
	checkUnexplained  = "no graph and no reason"
	checkGraphs       = "differing path graphs"
)

func examplePathsDocument(tb testing.TB, paths string) string {
	tb.Helper()
	return mutate(tb, testdata(tb, exampleFile), functionEnd, loopsEnd+paths+"}")
}

func basePaths(tb testing.TB, graph, taken string) string {
	tb.Helper()
	return mergeVariant(tb, emptyLoops, emptyLoops+`,"paths":{"graph":`+graph+`,"taken":[`+taken+`],"gaps":[]}`)
}

func TestAFunctionMayRecordThePathsItsTestsTook(t *testing.T) {
	for _, paths := range []string{examplePaths, pathsWithoutGraph} {
		roundTrips(t, examplePathsDocument(t, paths))
	}
}

func TestMalformedPathsAreRejected(t *testing.T) {
	for _, c := range casefile.Fixed(t, pathsRejectedCases, 3) {
		assertRejected(t, c[0], examplePathsDocument(t, mutate(t, examplePaths, c[1], c[2])))
	}
	assertRejected(t, checkUnexplained, examplePathsDocument(t, pathsUnexplained))
}

func TestDifferingPathGraphsAreRefused(t *testing.T) {
	err := mergeDocuments(t, basePaths(t, twoWays, ""), basePaths(t, straightWay, ""))
	conflict, ok := errors.AsType[*EntryConflict](err)
	if !ok {
		t.Fatalf(errWrongError, checkGraphs, err, err)
	}
	if _, named := conflict.Site.(PathGraphConflict); !named {
		t.Errorf(errWrongError, checkGraphs, conflict.Site, conflict.Site)
	}
}

func TestTakenPathsAreUnitedAndAnInputWithoutPathsLeavesAGap(t *testing.T) {
	left := mustRead(t, basePaths(t, twoWays, takenFirst))
	right := mustRead(t, basePaths(t, twoWays, takenSecond))
	without := mustRead(t, testdata(t, mergeBaseFile))
	for _, c := range []struct {
		reports []Report
		want    string
	}{
		{[]Report{left, right}, bothTaken + `[]`},
		{[]Report{left, without, right}, bothTaken + `["not_recorded"]`},
	} {
		if got := string(merged(t, c.reports...)); !strings.Contains(got, c.want) {
			t.Errorf(errMissingFragment, c.want)
		}
	}
}
