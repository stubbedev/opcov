package analyzer

import (
	"iter"
	"math/bits"
	"slices"
)

// propertySet holds names of properties by their numbers. It never changes, so that the
// methods of a class that call each other share what they come to write.
type propertySet struct {
	names *propertyNames
	words []uint64
}

const fewestSetWords = 256

// propertyNames numbers the names of properties and has room for the sets of them.
type propertyNames struct {
	numbering
	room []uint64
}

func (p *propertyNames) reset() {
	p.numbering.reset()
	p.room = p.room[:0]
}

// copied gives a set of its own with the words of another, of at least so many.
func (p *propertyNames) copied(words []uint64, least int) propertySet {
	n := max(least, len(words))
	if cap(p.room)-len(p.room) < n {
		p.room = make([]uint64, 0, max(fewestSetWords, 2*cap(p.room), n))
	}
	from := len(p.room)
	p.room = p.room[:from+n]
	own := p.room[from : from+n : from+n]
	clear(own[copy(own, words):])
	return propertySet{names: p, words: own}
}

func (s propertySet) empty() bool { return len(s.words) == 0 }

func (s propertySet) has(name string) bool {
	if s.empty() {
		return false
	}
	n := s.names.find(name)
	return n != missing && s.holds(n)
}

func (s propertySet) holds(n int) bool {
	return n/bits.UintSize < len(s.words) && s.words[n/bits.UintSize]&(1<<(n%bits.UintSize)) != 0
}

func (s propertySet) covers(x propertySet) bool {
	if len(x.words) > len(s.words) {
		return false
	}
	for i, word := range x.words {
		if word&^s.words[i] != 0 {
			return false
		}
	}
	return true
}

func (s propertySet) meets(x propertySet) bool {
	for i := range min(len(s.words), len(x.words)) {
		if s.words[i]&x.words[i] != 0 {
			return true
		}
	}
	return false
}

func (s propertySet) equal(x propertySet) bool { return slices.Equal(s.words, x.words) }

func (s propertySet) with(x propertySet) propertySet {
	switch {
	case s.covers(x):
		return s
	case x.covers(s):
		return x
	case len(s.words) < len(x.words):
		s, x = x, s
	}
	joined := s.names.copied(s.words, 0)
	for i, word := range x.words {
		joined.words[i] |= word
	}
	return joined
}

// all gives the names in the order they were first asked for.
func (s propertySet) all() iter.Seq[string] {
	return func(yield func(string) bool) {
		for i, word := range s.words {
			for ; word != 0; word &= word - 1 {
				if !yield(s.names.names[i*bits.UintSize+bits.TrailingZeros64(word)]) {
					return
				}
			}
		}
	}
}

func (a *Analyzer) withProperty(s propertySet, name string) propertySet {
	n := a.propertyNames.number(name)
	if s.holds(n) {
		return s
	}
	s = a.propertyNames.copied(s.words, n/bits.UintSize+1)
	s.words[n/bits.UintSize] |= 1 << (n % bits.UintSize)
	return s
}

func (a *Analyzer) withProperties(s propertySet, added iter.Seq[string]) propertySet {
	own := false
	for name := range added {
		n := a.propertyNames.number(name)
		if s.holds(n) {
			continue
		}
		if words := n/bits.UintSize + 1; !own || words > len(s.words) {
			s, own = a.propertyNames.copied(s.words, words), true
		}
		s.words[n/bits.UintSize] |= 1 << (n % bits.UintSize)
	}
	return s
}
