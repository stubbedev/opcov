package analyzer

import "slices"

const (
	noFact            = -1
	scannedFacts      = 32
	factsPerPairLimit = 16
	factsLimit        = 1024
)

type factPair struct{ subject, variable string }

type factChain struct{ first, last int32 }

// factList is a list of facts that finds those about a subject and a variable,
// in the order of the list. A short list is scanned instead of indexed.
type factList struct {
	facts   []fact
	chains  map[factPair]factChain
	next    []int32
	indexed bool
}

// over makes the list one of facts, reusing its index.
func (l *factList) over(facts []fact) *factList {
	l.facts, l.next, l.indexed = facts, l.next[:0], len(facts) > scannedFacts
	if !l.indexed {
		return l
	}
	if l.chains == nil {
		l.chains = map[factPair]factChain{}
	}
	clear(l.chains)
	for i := range facts {
		l.link(&facts[i])
	}
	return l
}

func (l *factList) link(f *fact) {
	pair, at := factPair{f.subject, f.variable}, int32(len(l.next))
	l.next = append(l.next, noFact)
	chain, ok := l.chains[pair]
	if ok {
		l.next[chain.last] = at
	} else {
		chain.first = at
	}
	chain.last = at
	l.chains[pair] = chain
}

func (l *factList) append(f fact) {
	l.facts = append(l.facts, f)
	switch {
	case l.indexed:
		l.link(&f)
	case len(l.facts) > scannedFacts:
		l.over(l.facts)
	}
}

func (l *factList) remove(at int) { l.over(slices.Delete(l.facts, at, at+1)) }

// full tells whether the list takes no more facts, which bounds the cost of
// joining a long condition over many variables.
func (l *factList) full() bool { return len(l.facts) >= factsLimit }

// after gives the first position past at that holds a fact about what f is
// about, or noFact.
func (l *factList) after(f fact, at int) int {
	if !l.indexed {
		for at++; at < len(l.facts); at++ {
			if l.facts[at].about(f) {
				return at
			}
		}
		return noFact
	}
	if at != noFact {
		at = int(l.next[at])
	} else if chain, ok := l.chains[factPair{f.subject, f.variable}]; ok {
		at = int(chain.first)
	}
	for at != noFact && !l.facts[at].about(f) {
		at = int(l.next[at])
	}
	return at
}

// matching gives the position of a fact that says what f says, trying near
// first, or noFact.
func (l *factList) matching(f fact, near int) int {
	if near < len(l.facts) && f.matches(l.facts[near]) {
		return near
	}
	at := l.after(f, noFact)
	for at != noFact && !f.matches(l.facts[at]) {
		at = l.after(f, at)
	}
	return at
}
