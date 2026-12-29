package types

import "slices"

// ClassSet holds classes, to tell whether one of them contains a type without
// comparing it with all.
type ClassSet struct {
	held   []Type
	placed int
	places map[uint64]int32
}

func (s *ClassSet) Reset() {
	if s.placed > 0 {
		clear(s.places)
	}
	s.held, s.placed = s.held[:0], 0
}

func (s *ClassSet) Add(class Type) { s.held = append(s.held, class) }

// place notes where the classes are that were added since it was last asked.
func (s *ClassSet) place() {
	if s.places == nil {
		s.places = map[uint64]int32{}
	}
	for ; s.placed < len(s.held); s.placed++ {
		h := classHash(s.held[s.placed].Class())
		if _, known := s.places[h]; !known {
			s.places[h] = int32(s.placed)
		}
	}
}

// Held gives the classes in the order they were added.
func (s *ClassSet) Held() []Type { return s.held }

// ContainedIn tells whether a class of the set contains the type.
func (c *Checker) ContainedIn(s *ClassSet, t Type) bool {
	if len(s.held) <= searchedAtoms || t.Atom(0).Kind() != KindNamed {
		return c.containedInAny(s.held, t)
	}
	s.place()
	return c.containedInMany(s, t)
}

// containedInMany looks for the class of the first atom and for what it extends:
// a class of the set that contains the type is one of them.
func (c *Checker) containedInMany(s *ClassSet, t Type) bool {
	contained := func(class string) bool {
		at, known := s.places[classHash(class)]
		return known && (c.Contains(s.held[at], t) || c.containedInAny(s.held, t))
	}
	first := t.Atom(0).Class()
	if contained(first) {
		return true
	}
	for ancestor := range c.h.Ancestors(first) {
		if contained(ancestor) {
			return true
		}
	}
	return false
}

func (c *Checker) containedInAny(classes []Type, t Type) bool {
	return slices.ContainsFunc(classes, func(class Type) bool { return c.Contains(class, t) })
}
