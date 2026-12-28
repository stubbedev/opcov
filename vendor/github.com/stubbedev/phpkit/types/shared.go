package types

const sharedAfter = 1 << 12

type shared struct {
	steps int
	done  map[Type]Type
}

func (s *shared) seen(t Type) (Type, bool) {
	s.steps++
	if s.steps <= sharedAfter {
		return Type{}, false
	}
	done, ok := s.done[t]
	return done, ok
}

func (s *shared) keep(t, done Type) {
	if s.steps <= sharedAfter {
		return
	}
	if s.done == nil {
		s.done = map[Type]Type{}
	}
	s.done[t] = done
}

type copying struct {
	shared
	depth int
}

type typePair struct {
	x, y Type
	dst  *Arena
	mode checkMode
}

type checkMode struct {
	accepting, sameArity, covariant bool
	strictMixed                     StrictMixed
}

type related struct {
	steps     int
	contained map[typePair]bool
	met       map[typePair]Type
}

func (c *Checker) mode() checkMode {
	return checkMode{accepting: c.accepting, sameArity: c.sameArity, covariant: c.covariant, strictMixed: c.strictMixed}
}

func (c *Checker) remembers() bool {
	c.related.steps++
	return c.related.steps > sharedAfter && len(c.assumed) == 0
}
