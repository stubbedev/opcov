package paths

import (
	"fmt"
	"math/big"

	"github.com/stubbedev/opcov/internal/report"
)

const (
	stateLimit       = 1 << 16
	stepLimit        = 1 << 20
	errContradiction = "path %s was taken, but opcov ruled it out as impossible: a type or docblock it relies on is wrong, or this is a bug in opcov"
)

type ContradictionError struct {
	Path report.PathKey
}

func (e *ContradictionError) Error() string {
	return fmt.Sprintf(errContradiction, e.Path)
}

type trie struct {
	next  map[report.OutcomeID]*trie
	ends  bool
	count int64
}

func (t *trie) add(outcomes []report.OutcomeID) {
	t.count++
	if len(outcomes) == 0 {
		t.ends = true
		return
	}
	if t.next == nil {
		t.next = map[report.OutcomeID]*trie{}
	}
	child, found := t.next[outcomes[0]]
	if !found {
		child = &trie{}
		t.next[outcomes[0]] = child
	}
	child.add(outcomes[1:])
}

func (t *trie) child(outcome report.OutcomeID) *trie {
	if t == nil {
		return nil
	}
	return t.next[outcome]
}

func (t *trie) taken() int64 {
	if t == nil {
		return 0
	}
	return t.count
}

type place struct {
	node report.NodeID
	key  string
}

type search struct {
	graph   *report.PathGraph
	effects map[report.OutcomeID]effect
	initial subjects
	live    []live
	counts  map[place]*big.Int
	steps   int
}

func newSearch(graph *report.PathGraph, effects map[report.OutcomeID]effect, initial subjects) *search {
	s := &search{graph: graph, effects: effects, initial: initial, live: make([]live, graph.Len()), counts: map[place]*big.Int{}}
	for index := graph.Len() - 1; index >= 0; index-- {
		reachable := newLive()
		for outcome, next := range graph.Node(report.NodeID(index)).Next {
			reachable.reads(effects[outcome])
			reachable.include(s.live[next])
		}
		s.live[index] = reachable
	}
	return s
}

func (s *search) step(at report.NodeID, from state, outcome report.OutcomeID) (report.NodeID, state, bool) {
	next := s.graph.Node(at).Next[outcome]
	reached, possible := from.after(s.initial, s.effects[outcome])
	if !possible {
		return next, state{}, false
	}
	return next, reached.within(s.live[next]), true
}

func (s *search) count(at report.NodeID, from state) (*big.Int, bool) {
	here := place{node: at, key: from.key()}
	if known, found := s.counts[here]; found {
		return known, true
	}
	if len(s.counts) >= stateLimit {
		return nil, false
	}
	node := s.graph.Node(at)
	total := new(big.Int)
	if node.Ends {
		total.SetInt64(1)
	}
	for _, outcome := range node.Outcomes() {
		next, reached, possible := s.step(at, from, outcome)
		if !possible {
			continue
		}
		below, counted := s.count(next, reached)
		if !counted {
			return nil, false
		}
		total.Add(total, below)
	}
	s.counts[here] = total
	return total, true
}

func (s *search) feasible(path report.PathKey) bool {
	at, from := s.graph.Entries()[path.Entry], state{}
	for _, outcome := range path.Outcomes {
		next, reached, possible := s.step(at, from, outcome)
		if !possible {
			return false
		}
		at, from = next, reached
	}
	return true
}

func (s *search) total() (*big.Int, bool) {
	total := new(big.Int)
	for _, entry := range s.graph.Entries() {
		counted, complete := s.count(entry, state{})
		if !complete {
			return nil, false
		}
		total.Add(total, counted)
	}
	return total, true
}

func (s *search) untaken(entries []*trie, limit int) []report.PathKey {
	var found []report.PathKey
	for entry, start := range s.graph.Entries() {
		s.descend(start, state{}, entries[entry], nil, func(outcomes []report.OutcomeID) bool {
			found = append(found, report.PathKey{Entry: uint32(entry), Outcomes: outcomes})
			return len(found) < limit
		})
		if len(found) >= limit {
			break
		}
	}
	return found
}

func (s *search) descend(at report.NodeID, from state, taken *trie, prefix []report.OutcomeID, emit func([]report.OutcomeID) bool) bool {
	s.steps++
	if s.steps > stepLimit {
		return false
	}
	if known, found := s.counts[place{node: at, key: from.key()}]; found && known.Cmp(big.NewInt(taken.taken())) == 0 {
		return true
	}
	node := s.graph.Node(at)
	if node.Ends && (taken == nil || !taken.ends) && !emit(append([]report.OutcomeID(nil), prefix...)) {
		return false
	}
	for _, outcome := range node.Outcomes() {
		next, reached, possible := s.step(at, from, outcome)
		if possible && !s.descend(next, reached, taken.child(outcome), append(prefix, outcome), emit) {
			return false
		}
	}
	return true
}
