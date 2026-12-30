package types

const (
	sharedAfter   = 1 << 12
	reusedRelated = 1 << 14
	heavyWeight   = 4
)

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
	x, y  Type
	dst   *Arena
	exact bool
	mode  checkMode
}

type checkMode struct {
	accepting, normalizing, covariant bool
	strictMixed                       StrictMixed
}

type related struct {
	steps     int
	forgotten int
	contained map[typePair]bool
	met       map[typePair]Type
}

func (r *related) forget() {
	if len(r.contained)+len(r.met) > 0 {
		r.contained, r.met = emptied(r.contained), emptied(r.met)
	}
	r.forgotten = r.steps
}

func (r *related) remembers() bool { return r.steps-r.forgotten > sharedAfter }

func emptied[K comparable, V any](held map[K]V) map[K]V {
	if len(held) > reusedRelated {
		return nil
	}
	clear(held)
	return held
}

func keepRelated[V any](held *map[typePair]V, pair typePair, v V) {
	if *held == nil {
		*held = map[typePair]V{}
	}
	(*held)[pair] = v
}

func (c *Checker) mode() checkMode {
	return checkMode{accepting: c.accepting, normalizing: c.normalizing, covariant: c.covariant, strictMixed: c.strictMixed}
}

func (c *Checker) remembers(x, y Type) bool {
	c.related.steps++
	return (c.related.remembers() || heavy(x, y)) && len(c.assumed) == 0
}

// heavy tells whether two types have so many parts that it is cheaper to remember
// what was found out about them than to look again.
func heavy(x, y Type) bool { return min(x.n().weight, y.n().weight) > heavyWeight }

// PairsRelated tells how many pairs of types the checker has compared or
// intersected, with those that joining types on the way related.
func (c *Checker) PairsRelated() int {
	if c.scratch == nil {
		return c.related.steps
	}
	return c.related.steps + c.scratch.PairsRelated()
}

// PairsRelated tells how many pairs of types joining them in the arena related.
func (a *Arena) PairsRelated() int {
	if a.norm == nil {
		return 0
	}
	return a.norm.PairsRelated()
}

type Relation struct{ checker *Checker }

// Relate keeps what the checker works out until Done, for several questions about the same
// types.
func (c *Checker) Relate() Relation {
	c.enter()
	return Relation{c}
}

// Relate keeps what the arena works out until Done, for several unions of the same types.
func (a *Arena) Relate() Relation {
	if a.norm == nil || a.norm.scratch == nil {
		return Relation{}
	}
	return a.norm.Relate()
}

func (r Relation) Done() {
	if r.checker != nil {
		r.checker.leave()
	}
}
