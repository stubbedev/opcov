package consumers

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const lineKey = "%s:%d"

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

type unresolvedUseJSON struct {
	Path   string  `json:"path"`
	Line   uint32  `json:"line"`
	Member *string `json:"member"`
	Target string  `json:"target"`
	Reason string  `json:"reason"`
}

func Optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (u UnresolvedUse) MarshalJSON() ([]byte, error) {
	return json.Marshal(unresolvedUseJSON{Path: u.Path, Line: u.Line, Member: Optional(u.Member), Target: u.Target, Reason: u.Reason.String()})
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

func SplitVia(used string) (string, string) {
	found, class, ok := strings.Cut(used, via)
	if !ok {
		return used, ""
	}
	return found, class
}

func Attributed(m index.Member, class string) index.Member {
	if class != "" && m.Target.Class != "" {
		m.Target.Class = class
	}
	return m
}

type touched struct {
	members []index.Member
	keys    map[string]*Keys
}

func (s *Searcher) changed(changed []changes.File) touched {
	t := touched{keys: map[string]*Keys{}}
	for _, change := range changed {
		source, ok := s.x.Source(change.Path)
		if !ok {
			continue
		}
		declared := source.Members()
		for _, m := range declared.Found {
			if !Touches(change, m) {
				continue
			}
			if entries, ok := declared.Entries[m.Target]; ok {
				judged := Within(change, m).Keys(m, entries)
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
	return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last), a.Target.Compare(b.Target))
}

type found struct {
	key      string
	consumer Consumer
	callable *index.Member
}

func (s *Searcher) Answer(q Query) Tree {
	changed := s.changed(q.Changes)
	chain := s.Chains()
	searched := map[string]bool{}
	var frontier []target.Target
	for _, t := range slices.Concat(memberTargets(changed.members), q.Request.Targets) {
		name := t.String()
		chain.Root(name)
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
	resolutions := map[string]Chained{}
	for level := uint32(1); level <= q.Depth && len(frontier) > 0; level++ {
		search := s.Uses(target.Request{Targets: frontier, Within: q.Request.Within})
		frontier = nil
		untyped = append(untyped, search.Untyped...)
		for _, use := range search.Uses {
			used, class := SplitVia(use.Target)
			if k, ok := changed.keys[used]; ok && !k.Admits(use.Key) {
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
				owner = Attributed(owner, class)
			}
			key := fmt.Sprintf(lineKey, use.Path, use.Line)
			if owned {
				key = owner.Target.String()
			}
			slot := use.Path + "\x00" + key
			if owned && chain.roots[key] && consumers[slot] == nil {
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
			if consumers[slot] == nil {
				consumers[slot] = consumerAt(key, use.Path, use.Line, owner, owned)
				order = append(order, slot)
			}
			chain.Link(key, used, use, level)
		}
		resolutions = chain.Resolve()
		for _, slot := range order {
			entry := consumers[slot]
			reached, ok := resolutions[entry.key]
			if !ok || entry.callable == nil || reached.Resolution.ByName() {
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
		UnresolvedUses: SortedUnresolved(unresolved),
		Analysed:       s.Analysed(),
		Untyped:        SortedUntyped(untyped),
	}
}

func memberTargets(members []index.Member) []target.Target {
	targets := make([]target.Target, len(members))
	for i, m := range members {
		targets[i] = m.Target
	}
	return targets
}

func consumerAt(key, path string, line uint32, owner index.Member, owned bool) *found {
	entry := &found{key: key, consumer: Consumer{Path: path, First: line, Last: line, Resolution: target.ByName}}
	if !owned {
		return entry
	}
	entry.consumer.First, entry.consumer.Last, entry.consumer.Member = owner.First, owner.Last, owner.Target.String()
	if owner.Target.Kind.Callable() {
		entry.callable = &owner
	}
	return entry
}

func (m *matcher) runs(caller held, inner chainLink) bool {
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

func ranked(consumers map[string]*found, resolutions map[string]Chained) []Consumer {
	ranked := make([]Consumer, 0, len(consumers))
	for _, entry := range consumers {
		reached, ok := resolutions[entry.key]
		if !ok {
			continue
		}
		c := entry.consumer
		c.Depth = reached.Level
		c.Uses = reached.Uses
		c.Resolution = reached.Resolution
		ranked = append(ranked, c)
	}
	slices.SortFunc(ranked, func(a, b Consumer) int {
		return cmp.Or(cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.Path, b.Path), cmp.Compare(a.First, b.First), cmp.Compare(a.Member, b.Member))
	})
	return ranked
}

func SortedUnresolved(unresolved map[UnresolvedUse]bool) []UnresolvedUse {
	sorted := slices.AppendSeq(make([]UnresolvedUse, 0, len(unresolved)), maps.Keys(unresolved))
	slices.SortFunc(sorted, func(a, b UnresolvedUse) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Member, b.Member), cmp.Compare(a.Target, b.Target), cmp.Compare(a.Reason, b.Reason))
	})
	return sorted
}

func SortedUntyped(untyped []Untyped) []Untyped {
	sorted := append(make([]Untyped, 0, len(untyped)), untyped...)
	slices.SortFunc(sorted, func(a, b Untyped) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Error, b.Error)) })
	return slices.Compact(sorted)
}
