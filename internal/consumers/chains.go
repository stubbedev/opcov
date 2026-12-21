package consumers

import (
	"maps"
	"slices"

	"github.com/stubbedev/opcov/internal/target"
)

type chainLink struct {
	used       string
	label      string
	level      uint32
	resolution target.Resolution
	held       held
}

type Chains struct {
	roots map[string]bool
	links map[string][]chainLink
	runs  func(caller held, inner chainLink) bool
}

type Chained struct {
	Resolution target.Resolution
	Level      uint32
	Uses       []string
}

func (s *Searcher) Chains() *Chains {
	return &Chains{roots: map[string]bool{}, links: map[string][]chainLink{}, runs: newMatcher(s.framework(), nil).runs}
}

func (c *Chains) Root(key string) { c.roots[key] = true }

func (c *Chains) Link(owner, used string, u Use, level uint32) {
	c.links[owner] = append(c.links[owner], chainLink{used: used, label: u.Target, level: level, resolution: u.Resolution, held: u.held})
}

type settling struct {
	c       *Chains
	reached map[string]target.Resolution
}

func (s *settling) through(l chainLink) (target.Resolution, bool) {
	if s.c.roots[l.used] {
		return target.Typed, true
	}
	resolution, ok := s.reached[l.used]
	if !ok {
		return 0, false
	}
	return resolution, slices.ContainsFunc(s.c.links[l.used], func(inner chainLink) bool { return s.c.runs(l.held, inner) })
}

func (c *Chains) Resolve() map[string]Chained {
	s := settling{c: c, reached: map[string]target.Resolution{}}
	for changed := true; changed; {
		changed = false
		for owner, links := range c.links {
			for _, l := range links {
				via, ok := s.through(l)
				if !ok {
					continue
				}
				r := l.resolution.Max(via)
				if best, seen := s.reached[owner]; !seen || r < best {
					s.reached[owner] = r
					changed = true
				}
			}
		}
	}
	resolved := make(map[string]Chained, len(s.reached))
	for owner, resolution := range s.reached {
		uses := map[string]bool{}
		level := ^uint32(0)
		for _, l := range c.links[owner] {
			if _, ok := s.through(l); ok {
				uses[l.label] = true
				level = min(level, l.level)
			}
		}
		resolved[owner] = Chained{Resolution: resolution, Level: level, Uses: slices.Sorted(maps.Keys(uses))}
	}
	return resolved
}
