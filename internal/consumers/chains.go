package consumers

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type dispatchedCall struct {
	receivers   Classes
	throughThis bool
	held        *heldUse
	state       heldState
	resolution  target.Resolution
}

type reaching struct {
	any     bool
	classes []string
}

var reachingAny = reaching{any: true}

func wholeReaching(h *index.Hierarchy, key string) reaching {
	t, err := target.Parse(key)
	if err != nil || t.Class == "" || !h.Exists(t.Class) || h.IsTrait(t.Class) {
		return reachingAny
	}
	return reaching{classes: []string{t.Class}}
}

func runtimeReaching(h *index.Hierarchy, receivers Classes) reaching {
	if receivers.Open || len(receivers.Known) == 0 || slices.ContainsFunc(receivers.Known, func(class string) bool { return !h.Exists(class) || h.IsTrait(class) }) {
		return reachingAny
	}
	return reaching{classes: receivers.Known}
}

func (r reaching) empty() bool { return !r.any && len(r.classes) == 0 }

func (r reaching) meet(other reaching, h *index.Hierarchy) reaching {
	switch {
	case r.any:
		return other
	case other.any:
		return r
	}
	var met []string
	for _, left := range r.classes {
		for _, right := range other.classes {
			switch {
			case h.Is(left, right):
				met = append(met, left)
			case h.Is(right, left):
				met = append(met, right)
			}
		}
	}
	return reaching{classes: sortedSet(met)}
}

func (r reaching) retain(keep func(class string) bool) reaching {
	if r.any {
		return r
	}
	return reaching{classes: slices.DeleteFunc(slices.Clone(r.classes), func(class string) bool { return !keep(class) })}
}

func (r reaching) join(other reaching, h *index.Hierarchy) reaching {
	if r.any || other.any {
		return reachingAny
	}
	kept := slices.Clone(r.classes)
	for _, class := range other.classes {
		if slices.ContainsFunc(kept, func(existing string) bool { return h.Is(class, existing) }) {
			continue
		}
		kept = slices.DeleteFunc(kept, func(existing string) bool { return h.Is(existing, class) })
		kept = append(kept, class)
	}
	return reaching{classes: sortedSet(kept)}
}

func (r reaching) equal(other reaching) bool {
	return r.any == other.any && slices.EqualFunc(r.classes, other.classes, strings.EqualFold)
}

type methodBody struct {
	class  string
	method string
}

func methodBodyOf(owner string) *methodBody {
	t, err := target.Parse(owner)
	if err != nil || t.Kind != target.Method || t.Class == "" {
		return nil
	}
	return &methodBody{class: t.Class, method: t.Member}
}

type chainLink struct {
	used       string
	label      string
	level      uint32
	resolution target.Resolution
	runtime    reaching
	through    bool
	body       *methodBody
	held       *heldUse
	state      heldState
}

func (l chainLink) entered(guard reaching, h *index.Hierarchy) reaching {
	met := l.runtime.meet(guard, h)
	if !l.through || l.body == nil {
		return met
	}
	return met.retain(func(runtime string) bool { return h.Runs(runtime, l.body.class, l.body.method) })
}

type Chains struct {
	h         *index.Hierarchy
	framework func() *framework
	roots     map[string]bool
	links     map[string][]chainLink
}

type Chained struct {
	Resolution target.Resolution
	Level      uint32
	Uses       []string
}

func (s *Searcher) Chains() *Chains {
	return &Chains{h: s.x.Hierarchy(), framework: s.framework, roots: map[string]bool{}, links: map[string][]chainLink{}}
}

func (c *Chains) Root(key string) { c.roots[key] = true }

func (c *Chains) Link(owner, used string, u Use, level uint32) {
	for _, call := range u.calls {
		c.links[owner] = append(c.links[owner], chainLink{
			used: used, label: u.Target, level: level, resolution: call.resolution,
			runtime: runtimeReaching(c.h, call.receivers), through: call.throughThis, body: methodBodyOf(owner),
			held: call.held, state: call.state,
		})
	}
}

func (c *Chains) guards() map[string]reaching {
	guards := map[string]reaching{}
	for owner, links := range c.links {
		guards[owner] = wholeReaching(c.h, owner)
		for _, l := range links {
			guards[l.used] = wholeReaching(c.h, l.used)
		}
	}
	for changed := true; changed; {
		changed = false
		seen := maps.Clone(guards)
		for owner, links := range c.links {
			whole := wholeReaching(c.h, owner)
			guard := reaching{}
			for _, l := range links {
				reached := whole
				if l.through {
					reached = l.entered(seen[l.used], c.h)
				}
				guard = guard.join(reached, c.h)
			}
			if !guards[owner].equal(guard) {
				guards[owner] = guard
				changed = true
			}
		}
	}
	return guards
}

type settling struct {
	c       *Chains
	guards  map[string]reaching
	reached map[string]target.Resolution

	rematches map[rematch]rematched
}

func (s *settling) effective(l chainLink) (target.Resolution, bool) {
	if !s.admits(l) {
		return 0, false
	}
	via, ok := s.through(l.used, l.state)
	return l.resolution.Max(via), ok
}

func (c *Chains) Resolve() map[string]Chained {
	s := settling{c: c, guards: c.guards(), reached: map[string]target.Resolution{}, rematches: map[rematch]rematched{}}
	for changed := true; changed; {
		changed = false
		for owner, links := range c.links {
			for _, l := range links {
				r, ok := s.effective(l)
				if !ok {
					continue
				}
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
			if _, ok := s.effective(l); ok {
				uses[l.label] = true
				level = min(level, l.level)
			}
		}
		resolved[owner] = Chained{Resolution: resolution, Level: level, Uses: slices.Sorted(maps.Keys(uses))}
	}
	return resolved
}
