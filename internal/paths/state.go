package paths

import (
	"encoding/binary"
	"maps"
	"slices"
)

type operator uint8

const (
	opaque operator = iota
	not
	and
	or
	tested
	recalled
)

type condition struct {
	id      int
	op      operator
	left    *condition
	right   *condition
	subject int
	test    test
}

type truth uint8

const (
	unknown truth = iota
	holds
	fails
)

func truthOf(value bool) truth {
	if value {
		return holds
	}
	return fails
}

func (t truth) negated() truth {
	switch t {
	case holds:
		return fails
	case fails:
		return holds
	}
	return unknown
}

type assertion struct {
	condition *condition
	value     bool
}

type effect struct {
	dead     bool
	iterates bool
	enters   int
	requires int
	asserts  []assertion
	moves    []move
}

type state struct {
	values  map[int]value
	decided map[int]bool
	entered map[int]bool
}

func (s state) with(subject int, v value) state {
	values := maps.Clone(s.values)
	if values == nil {
		values = map[int]value{}
	}
	values[subject] = v
	s.values = values
	return s
}

func (s state) noting(id int, value bool) state {
	decided := maps.Clone(s.decided)
	if decided == nil {
		decided = map[int]bool{}
	}
	decided[id] = value
	s.decided = decided
	return s
}

func (s state) entering(loop int) state {
	entered := maps.Clone(s.entered)
	if entered == nil {
		entered = map[int]bool{}
	}
	entered[loop] = true
	s.entered = entered
	return s
}

type subjects []value

func (s state) value(initial subjects, subject int) value {
	if known, found := s.values[subject]; found {
		return known
	}
	return initial[subject]
}

func (s state) truth(initial subjects, c *condition) truth {
	if known, decided := s.decided[c.id]; decided {
		return truthOf(known)
	}
	switch c.op {
	case not:
		return s.truth(initial, c.left).negated()
	case and:
		return s.conjunction(initial, c, fails)
	case or:
		return s.conjunction(initial, c, holds)
	case recalled:
		if known := s.truth(initial, c.left); known != unknown {
			return known
		}
		return s.truth(initial, c.right)
	case tested:
		current := s.value(initial, c.subject)
		_, maybe := c.test.assert(current, true)
		_, maybeNot := c.test.assert(current, false)
		switch {
		case !maybe:
			return fails
		case !maybeNot:
			return holds
		}
	}
	return unknown
}

func (s state) conjunction(initial subjects, c *condition, stops truth) truth {
	left := s.truth(initial, c.left)
	if left == stops {
		return stops
	}
	right := s.truth(initial, c.right)
	if left == unknown && right != stops {
		return unknown
	}
	return right
}

func (s state) assert(initial subjects, c *condition, value bool) (state, bool) {
	if known := s.truth(initial, c); known != unknown && known != truthOf(value) {
		return s, false
	}
	s = s.noting(c.id, value)
	switch c.op {
	case not:
		return s.assert(initial, c.left, !value)
	case and:
		return s.assertPair(initial, c, value, true)
	case or:
		return s.assertPair(initial, c, value, false)
	case recalled:
		next, possible := s.assert(initial, c.left, value)
		if !possible {
			return s, false
		}
		return next.assert(initial, c.right, value)
	case tested:
		next, possible := c.test.assert(s.value(initial, c.subject), value)
		if !possible {
			return s, false
		}
		return s.with(c.subject, next), true
	}
	return s, true
}

func (s state) assertPair(initial subjects, c *condition, value, both bool) (state, bool) {
	if value == both {
		next, possible := s.assert(initial, c.left, both)
		if !possible {
			return s, false
		}
		return next.assert(initial, c.right, both)
	}
	if s.truth(initial, c.left) == truthOf(both) {
		return s.assert(initial, c.right, !both)
	}
	if s.truth(initial, c.right) == truthOf(both) {
		return s.assert(initial, c.left, !both)
	}
	return s, true
}

func (s state) after(initial subjects, e effect) (state, bool) {
	if e.dead || e.requires > 0 && !s.entered[e.requires] {
		return s, false
	}
	if e.enters > 0 {
		s = s.entering(e.enters)
	}
	for _, asserted := range e.asserts {
		if _, again := s.decided[asserted.condition.id]; again {
			s.decided = nil
		}
		next, possible := s.assert(initial, asserted.condition, asserted.value)
		if !possible {
			return s, false
		}
		s = next
	}
	if e.iterates {
		s.decided = nil
	}
	for _, moved := range e.moves {
		s = s.with(moved.to, moved.source.moved(s, initial))
	}
	return s, true
}

type live struct {
	subjects   map[int]bool
	conditions map[int]bool
	loops      map[int]bool
}

func newLive() live {
	return live{subjects: map[int]bool{}, conditions: map[int]bool{}, loops: map[int]bool{}}
}

func (l live) include(other live) {
	maps.Copy(l.subjects, other.subjects)
	maps.Copy(l.conditions, other.conditions)
	maps.Copy(l.loops, other.loops)
}

func (l live) reads(e effect) {
	if e.requires > 0 {
		l.loops[e.requires] = true
	}
	for _, asserted := range e.asserts {
		l.condition(asserted.condition)
	}
	for _, moved := range e.moves {
		moved.source.reads(l)
	}
}

func (l live) condition(c *condition) {
	if c == nil {
		return
	}
	l.conditions[c.id] = true
	if c.op == tested {
		l.subjects[c.subject] = true
	}
	l.condition(c.left)
	l.condition(c.right)
}

func (s state) within(l live) state {
	return state{values: kept(s.values, l.subjects), decided: kept(s.decided, l.conditions), entered: kept(s.entered, l.loops)}
}

func kept[V any](facts map[int]V, wanted map[int]bool) map[int]V {
	relevant := map[int]V{}
	for id, fact := range facts {
		if wanted[id] {
			relevant[id] = fact
		}
	}
	return relevant
}

func appendText(key []byte, text string) []byte {
	return append(binary.AppendUvarint(key, uint64(len(text))), text...)
}

func appendTexts(key []byte, texts []string) []byte {
	key = binary.AppendUvarint(key, uint64(len(texts)))
	for _, text := range texts {
		key = appendText(key, text)
	}
	return key
}

func appendFlags[K any](key []byte, sorted []K, name func([]byte, K) []byte, flag func(K) bool) []byte {
	key = binary.AppendUvarint(key, uint64(len(sorted)))
	for _, item := range sorted {
		key = name(key, item)
		if flag(item) {
			key = append(key, 1)
		} else {
			key = append(key, 0)
		}
	}
	return key
}

func appendID(key []byte, id int) []byte {
	return binary.AppendUvarint(key, uint64(id))
}

func (s state) key() string {
	var key []byte
	key = binary.AppendUvarint(key, uint64(len(s.values)))
	for _, subject := range slices.Sorted(maps.Keys(s.values)) {
		known := s.values[subject]
		key = appendID(key, subject)
		key = binary.AppendUvarint(key, uint64(known.classes))
		key = appendTexts(key, known.only)
		key = appendTexts(key, known.excluded)
		key = appendFlags(key, slices.Sorted(maps.Keys(known.answers)), appendText, func(question string) bool { return known.answers[question] })
	}
	key = appendFlags(key, slices.Sorted(maps.Keys(s.decided)), appendID, func(id int) bool { return s.decided[id] })
	key = appendFlags(key, slices.Sorted(maps.Keys(s.entered)), appendID, func(id int) bool { return s.entered[id] })
	return string(key)
}
