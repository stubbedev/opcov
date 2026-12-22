package report

import (
	"math/big"
	"slices"
)

type PathList struct {
	graph    *PathGraph
	excludes func(OutcomeID) bool
	all      []*big.Int
	listed   []*big.Int
}

func (g *PathGraph) List(excludes func(OutcomeID) bool) *PathList {
	return &PathList{
		graph:    g,
		excludes: excludes,
		all:      g.countFrom(func(OutcomeID) bool { return false }),
		listed:   g.countFrom(excludes),
	}
}

func (g *PathGraph) countFrom(excludes func(OutcomeID) bool) []*big.Int {
	counts := make([]*big.Int, len(g.nodes))
	for index := len(g.nodes) - 1; index >= 0; index-- {
		count := new(big.Int)
		if g.nodes[index].Ends {
			count.SetInt64(1)
		}
		for outcome, next := range g.nodes[index].Next {
			if !excludes(outcome) {
				count.Add(count, counts[next])
			}
		}
		counts[index] = count
	}
	return counts
}

func (l *PathList) Len() *big.Int {
	total := new(big.Int)
	for _, entry := range l.graph.entries {
		total.Add(total, l.listed[entry])
	}
	return total
}

func (l *PathList) Each(visit func(position *big.Int, path PathKey)) {
	position := new(big.Int)
	for index, entry := range l.graph.entries {
		l.descend(entry, position, PathKey{Entry: uint32(index)}, visit)
	}
}

func (l *PathList) descend(at NodeID, position *big.Int, path PathKey, visit func(*big.Int, PathKey)) {
	if l.listed[at].Sign() == 0 {
		position.Add(position, l.all[at])
		return
	}
	node := l.graph.nodes[at]
	if node.Ends {
		visit(position, path)
		position.Add(position, big.NewInt(1))
	}
	for _, outcome := range node.Outcomes() {
		next := node.Next[outcome]
		if l.excludes(outcome) {
			position.Add(position, l.all[next])
			continue
		}
		l.descend(next, position, PathKey{Entry: path.Entry, Outcomes: append(slices.Clip(path.Outcomes), outcome)}, visit)
	}
}
