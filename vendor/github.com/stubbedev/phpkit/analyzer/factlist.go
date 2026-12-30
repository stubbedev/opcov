package analyzer

import "slices"

const (
	noFact            = -1
	scannedFacts      = 32
	searchedFacts     = 8
	scans             = 4
	factsPerPairLimit = 16
	factsLimit        = 1024
)

type factPair struct{ subject, variable string }

type factChain struct{ first, last int32 }

type factIndex[K comparable] struct {
	chains map[K]factChain
	next   []int32
	linked int
}

func (x *factIndex[K]) reset() {
	if x.chains == nil {
		x.chains = map[K]factChain{}
	}
	clear(x.chains)
	x.next = x.next[:0]
}

func (x *factIndex[K]) link(key K) {
	at := int32(len(x.next))
	x.next = append(x.next, noFact)
	x.linked++
	chain, ok := x.chains[key]
	if ok {
		x.next[chain.last] = at
	} else {
		chain.first = at
	}
	chain.last = at
	x.chains[key] = chain
}

func (x *factIndex[K]) first(key K) int32 {
	if chain, ok := x.chains[key]; ok {
		return chain.first
	}
	return noFact
}

// factList is a list of facts that finds those about a subject and a variable,
// in the order of the list. A list is indexed only once it is long and has been
// scanned a few times.
type factList struct {
	facts   []fact
	pairs   factIndex[factPair]
	scanned int
	indexed bool
}

// over makes the list one of facts.
func (l *factList) over(facts []fact) *factList {
	l.facts, l.scanned, l.indexed = facts, 0, false
	return l
}

func (l *factList) index() {
	l.pairs.reset()
	for i := range l.facts {
		l.pairs.link(l.facts[i].pair())
	}
	l.indexed = true
}

func (f *fact) pair() factPair { return factPair{f.subject, f.variable} }

func (l *factList) append(f fact) {
	l.facts = append(l.facts, f)
	if l.indexed {
		l.pairs.link(f.pair())
	}
}

func (l *factList) remove(at int) { l.over(slices.Delete(l.facts, at, at+1)) }

// full tells whether the list takes no more facts, which bounds the cost of
// joining a long condition over many variables.
func (l *factList) full() bool { return len(l.facts) >= factsLimit }

// after gives the first position past at that holds a fact about what f is
// about, or noFact.
func (l *factList) after(f fact, at int) int {
	if !l.indexed && at == noFact && len(l.facts) > scannedFacts {
		if l.scanned++; l.scanned > scans {
			l.index()
		}
	}
	if !l.indexed {
		for at++; at < len(l.facts); at++ {
			if l.facts[at].about(f) {
				return at
			}
		}
		return noFact
	}
	if at != noFact {
		at = int(l.pairs.next[at])
	} else {
		at = int(l.pairs.first(f.pair()))
	}
	for at != noFact && !l.facts[at].about(f) {
		at = int(l.pairs.next[at])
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

// cascade is the enforcing of the facts about a variable and about those it
// settles, during which no fact changes.
type cascade struct {
	depth    int
	indexed  bool
	subjects factIndex[string]
}

func (c *cascade) leave() {
	c.depth--
	c.indexed = c.indexed && c.depth > 0
}

func (c *cascade) index(facts []fact) {
	if c.indexed {
		return
	}
	c.subjects.reset()
	for i := range facts {
		c.subjects.link(facts[i].subject)
	}
	c.indexed = true
}

func (a *Analyzer) enforceAbout(s *scope, subject string, applies func(f *fact) bool) {
	c, facts := &a.cascade, s.facts
	c.depth++
	defer c.leave()
	if c.depth == 1 || len(facts) <= scannedFacts {
		for i := range facts {
			if f := &facts[i]; f.subject == subject && applies(f) {
				a.enforce(s, s.find(f.variable), *f)
			}
		}
		return
	}
	c.index(facts)
	for at := c.subjects.first(subject); at != noFact; at = c.subjects.next[at] {
		if f := &facts[at]; applies(f) {
			a.enforce(s, s.find(f.variable), *f)
		}
	}
}
