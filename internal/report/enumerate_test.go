package report

import (
	"math/big"
	"slices"
	"testing"
)

func TestAPathKeepsItsPositionWhenOthersAreExcluded(t *testing.T) {
	graph, err := NewPathGraph([]PathNode{
		{Next: map[OutcomeID]NodeID{0: 1, 1: 1, 2: 2}},
		{Next: map[OutcomeID]NodeID{3: 2, 4: 2}},
		{Ends: true},
	}, []NodeID{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		excluded OutcomeID
		length   int64
		listed   []string
	}{
		{9, 7, []string{"0 0:o0,o3", "1 0:o0,o4", "2 0:o1,o3", "3 0:o1,o4", "4 0:o2", "5 1:o3", "6 1:o4"}},
		{0, 5, []string{"2 0:o1,o3", "3 0:o1,o4", "4 0:o2", "5 1:o3", "6 1:o4"}},
		{3, 4, []string{"1 0:o0,o4", "3 0:o1,o4", "4 0:o2", "6 1:o4"}},
	} {
		list := graph.List(func(outcome OutcomeID) bool { return outcome == c.excluded })
		var listed []string
		list.Each(func(position *big.Int, path PathKey) { listed = append(listed, position.String()+" "+path.String()) })
		if list.Len().Int64() != c.length || !slices.Equal(listed, c.listed) {
			t.Errorf("without %s: %d paths %q, want %d: %q", c.excluded, list.Len(), listed, c.length, c.listed)
		}
	}
}
