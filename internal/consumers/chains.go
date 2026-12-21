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

type chains struct {
	roots map[string]bool
	links map[string][]chainLink
}

type chained struct {
	resolution target.Resolution
	level      uint32
	uses       []string
}

func newChains() *chains {
	return &chains{roots: map[string]bool{}, links: map[string][]chainLink{}}
}

func (c *chains) root(key string) { c.roots[key] = true }

func (c *chains) link(owner string, l chainLink) { c.links[owner] = append(c.links[owner], l) }

type runner func(caller held, inner chainLink) bool

type settling struct {
	c       *chains
	runs    runner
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
	return resolution, slices.ContainsFunc(s.c.links[l.used], func(inner chainLink) bool { return s.runs(l.held, inner) })
}

func (c *chains) resolve(runs runner) map[string]chained {
	s := settling{c: c, runs: runs, reached: map[string]target.Resolution{}}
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
	resolved := make(map[string]chained, len(s.reached))
	for owner, resolution := range s.reached {
		uses := map[string]bool{}
		level := ^uint32(0)
		for _, l := range c.links[owner] {
			if _, ok := s.through(l); ok {
				uses[l.label] = true
				level = min(level, l.level)
			}
		}
		resolved[owner] = chained{resolution: resolution, level: level, uses: slices.Sorted(maps.Keys(uses))}
	}
	return resolved
}
