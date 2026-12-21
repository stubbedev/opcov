package consumers

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const lineKey = "%s:%d"

func touches(c changes.File, m index.Member) bool {
	if c.Whole {
		return true
	}
	for _, r := range c.Ranges {
		if r.First <= m.Last && m.First <= r.Last {
			return true
		}
	}
	for _, deletion := range c.Deletions {
		if m.First < deletion.Before && deletion.Before <= m.Last {
			return true
		}
	}
	return false
}

type hunks struct {
	ranges        []changes.LineRange
	removedBefore []uint32
}

func within(c changes.File, m index.Member) hunks {
	if c.Whole {
		return hunks{ranges: []changes.LineRange{{First: m.First, Last: m.Last}}}
	}
	var h hunks
	for _, r := range c.Ranges {
		if r.First <= m.Last && m.First <= r.Last {
			h.ranges = append(h.ranges, changes.LineRange{First: max(r.First, m.First), Last: min(r.Last, m.Last)})
		}
	}
	for _, deletion := range c.Deletions {
		if m.First < deletion.Before && deletion.Before <= m.Last {
			h.removedBefore = append(h.removedBefore, deletion.Before)
		}
	}
	return h
}

type keys struct {
	any     bool
	literal map[string]bool
}

func (k keys) admits(key EntryKey) bool { return k.any || !key.Literal || k.literal[key.Name] }

func (k *keys) absorb(other keys) {
	if k.any || other.any {
		*k = keys{any: true}
		return
	}
	maps.Copy(k.literal, other.literal)
}

func (h hunks) keys(m index.Member, entries index.Entries) keys {
	if len(h.removedBefore) > 0 {
		return keys{any: true}
	}
	changed := map[string]bool{}
	for _, r := range h.ranges {
		first, last := max(r.First, m.First), min(r.Last, m.Last)
		if first == m.First || last == m.Last {
			return keys{any: true}
		}
		for line := first; line <= last; line++ {
			if !entries.Covers(line) {
				return keys{any: true}
			}
		}
		for _, key := range entries.Covering(first, last) {
			changed[key] = true
		}
	}
	if len(changed) == 0 {
		return keys{any: true}
	}
	return keys{literal: changed}
}

type Consumer struct {
	Depth      uint32
	Path       string
	First      uint32
	Last       uint32
	Member     string
	Uses       []string
	Resolution target.Resolution
}

func (c Consumer) Gated() bool { return !c.Resolution.ByName() }

type UnresolvedUse struct {
	Path   string
	Line   uint32
	Member string
	Target string
	Reason target.Unknown
}

type Tree struct {
	Changed        []index.Member
	Consumers      []Consumer
	UnresolvedUses []UnresolvedUse
	Analysed       int
	Untyped        []Untyped
}

func (t Tree) Members() ([]target.Target, error) {
	members := memberTargets(t.Changed)
	for _, c := range t.Consumers {
		if c.Member == "" {
			continue
		}
		parsed, err := target.Parse(c.Member)
		if err != nil {
			return nil, err
		}
		members = append(members, parsed)
	}
	return members, nil
}

type Query struct {
	Changes []changes.File
	Request target.Request
	Depth   uint32
}

func splitVia(used string) (string, string) {
	found, class, ok := strings.Cut(used, via)
	if !ok {
		return used, ""
	}
	return found, class
}

func attributedMember(m index.Member, class string) index.Member {
	if class != "" && m.Target.Class != "" {
		m.Target.Class = class
	}
	return m
}

type touched struct {
	members []index.Member
	keys    map[string]*keys
}

func (s *Searcher) changed(changed []changes.File) touched {
	t := touched{keys: map[string]*keys{}}
	for _, change := range changed {
		source, ok := s.x.Source(change.Path)
		if !ok {
			continue
		}
		declared := source.Members()
		for _, m := range declared.Found {
			if !touches(change, m) {
				continue
			}
			if entries, ok := declared.Entries[m.Target]; ok {
				judged := within(change, m).keys(m, entries)
				name := m.Target.String()
				if existing, ok := t.keys[name]; ok {
					existing.absorb(judged)
				} else {
					t.keys[name] = &judged
				}
			}
			t.members = append(t.members, m)
		}
	}
	slices.SortFunc(t.members, compareMembers)
	t.members = slices.CompactFunc(t.members, func(a, b index.Member) bool { return compareMembers(a, b) == 0 })
	return t
}

func compareMembers(a, b index.Member) int {
	return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last),
		cmp.Compare(a.Target.Kind, b.Target.Kind), cmp.Compare(a.Target.Class, b.Target.Class), cmp.Compare(a.Target.Member, b.Target.Member))
}

type link struct {
	used       string
	resolution target.Resolution
	held       held
}

type found struct {
	consumer Consumer
	callable *index.Member
	level    uint32
	uses     map[string]bool
	links    []link
}

func (s *Searcher) Answer(q Query) Tree {
	changed := s.changed(q.Changes)
	roots := map[string]bool{}
	searched := map[string]bool{}
	var frontier []target.Target
	for _, t := range slices.Concat(memberTargets(changed.members), q.Request.Targets) {
		name := t.String()
		roots[name] = true
		if !searched[name] {
			searched[name] = true
			frontier = append(frontier, t)
		}
	}
	members := map[string][]index.Member{}
	consumers := map[string]*found{}
	var order []string
	var untyped []Untyped
	unresolved := map[UnresolvedUse]bool{}
	resolutions := map[string]target.Resolution{}
	for level := uint32(1); level <= q.Depth && len(frontier) > 0; level++ {
		search := s.Uses(target.Request{Targets: frontier, Within: q.Request.Within})
		frontier = nil
		untyped = append(untyped, search.Untyped...)
		for _, use := range search.Uses {
			used, class := splitVia(use.Target)
			if k, ok := changed.keys[used]; ok && !k.admits(use.Key) {
				continue
			}
			inFile, ok := members[use.Path]
			if !ok {
				if source, isSource := s.x.Source(use.Path); isSource {
					inFile = source.Members().Found
				}
				members[use.Path] = inFile
			}
			owner, owned := index.Innermost(inFile, use.Line)
			if owned {
				owner = attributedMember(owner, class)
			}
			key := fmt.Sprintf(lineKey, use.Path, use.Line)
			if owned {
				key = owner.Target.String()
			}
			slot := use.Path + "\x00" + key
			if owned && roots[key] && consumers[slot] == nil {
				continue
			}
			if reason, ok := use.Resolution.Unknown(); ok {
				u := UnresolvedUse{Path: use.Path, Line: use.Line, Target: use.Target, Reason: reason}
				if owned {
					u.Member = owner.Target.String()
				}
				unresolved[u] = true
				continue
			}
			entry := consumers[slot]
			if entry == nil {
				entry = consumerAt(use.Path, use.Line, owner, owned, level)
				consumers[slot] = entry
				order = append(order, slot)
			}
			entry.uses[use.Target] = true
			entry.links = append(entry.links, link{used: used, resolution: use.Resolution, held: use.held})
		}
		resolutions = s.settle(consumers, roots)
		for _, slot := range order {
			entry := consumers[slot]
			resolution, ok := resolutions[slot]
			if !ok || entry.callable == nil || resolution.ByName() {
				continue
			}
			if name := entry.callable.Target.String(); !searched[name] {
				searched[name] = true
				frontier = append(frontier, entry.callable.Target)
			}
		}
	}
	return Tree{
		Changed:        changed.members,
		Consumers:      ranked(consumers, resolutions),
		UnresolvedUses: sortedUnresolved(unresolved),
		Analysed:       s.Analysed(),
		Untyped:        sortedUntyped(untyped),
	}
}

func memberTargets(members []index.Member) []target.Target {
	targets := make([]target.Target, len(members))
	for i, m := range members {
		targets[i] = m.Target
	}
	return targets
}

func consumerAt(path string, line uint32, owner index.Member, owned bool, level uint32) *found {
	entry := &found{
		consumer: Consumer{Path: path, First: line, Last: line, Resolution: target.ByName},
		level:    level,
		uses:     map[string]bool{},
	}
	if !owned {
		return entry
	}
	entry.consumer.First, entry.consumer.Last, entry.consumer.Member = owner.First, owner.Last, owner.Target.String()
	if owner.Target.Kind.Callable() {
		entry.callable = &owner
	}
	return entry
}

func (s *Searcher) runs(m *matcher, caller held, inner link) bool {
	if !inner.held.throughThis || caller.receivers.Open {
		return true
	}
	t, err := target.Parse(inner.used)
	if err != nil || t.Kind != target.Method {
		return true
	}
	return slices.ContainsFunc(caller.receivers.Known, func(receiver string) bool {
		return m.reaches(caller.dispatch, t.Kind, receiver, t.Class, t.Member)
	})
}

func (s *Searcher) settle(consumers map[string]*found, roots map[string]bool) map[string]target.Resolution {
	m := newMatcher(s.framework(), nil)
	byMember := map[string]string{}
	for slot, entry := range consumers {
		if entry.consumer.Member != "" {
			byMember[entry.consumer.Member] = slot
		}
	}
	reached := map[string]target.Resolution{}
	through := func(l link) (target.Resolution, bool) {
		if roots[l.used] {
			return target.Typed, true
		}
		used, ok := byMember[l.used]
		if !ok {
			return 0, false
		}
		resolution, ok := reached[used]
		runs := slices.ContainsFunc(consumers[used].links, func(inner link) bool { return s.runs(m, l.held, inner) })
		return resolution, ok && runs
	}
	for changed := true; changed; {
		changed = false
		for slot, entry := range consumers {
			for _, l := range entry.links {
				via, ok := through(l)
				if !ok {
					continue
				}
				r := l.resolution.Max(via)
				if best, seen := reached[slot]; !seen || r < best {
					reached[slot] = r
					changed = true
				}
			}
		}
	}
	return reached
}

func ranked(consumers map[string]*found, resolutions map[string]target.Resolution) []Consumer {
	ranked := make([]Consumer, 0, len(consumers))
	for slot, entry := range consumers {
		resolution, ok := resolutions[slot]
		if !ok {
			continue
		}
		c := entry.consumer
		c.Depth = entry.level
		c.Uses = slices.Sorted(maps.Keys(entry.uses))
		c.Resolution = resolution
		ranked = append(ranked, c)
	}
	slices.SortFunc(ranked, func(a, b Consumer) int {
		return cmp.Or(cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.Path, b.Path), cmp.Compare(a.First, b.First), cmp.Compare(a.Member, b.Member))
	})
	return ranked
}

func sortedUnresolved(unresolved map[UnresolvedUse]bool) []UnresolvedUse {
	sorted := slices.Collect(maps.Keys(unresolved))
	slices.SortFunc(sorted, func(a, b UnresolvedUse) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Member, b.Member), cmp.Compare(a.Target, b.Target), cmp.Compare(a.Reason, b.Reason))
	})
	return sorted
}

func sortedUntyped(untyped []Untyped) []Untyped {
	slices.SortFunc(untyped, func(a, b Untyped) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Error, b.Error)) })
	return slices.Compact(untyped)
}
