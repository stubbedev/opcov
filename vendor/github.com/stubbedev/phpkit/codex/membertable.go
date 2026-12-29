package codex

import (
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/symbols"
)

const (
	sharedShare  = 4
	mostLayers   = 8
	missingLayer = -1
)

// memberTable holds the members of a class in order. One that adds little to what its parent
// has holds only what differs, on top of the table of the parent.
type memberTable struct {
	members []resolved
	places  memberPlaces
	below   *layer
}

// layer is what a table lies on: that of the parent, with the owner in the class for each
// one in the parent. The class has so many members in all, over so many tables.
type layer struct {
	parent *class
	owners []owner
	count  int
	layers int
}

func (t *memberTable) count() int {
	if t.below == nil {
		return len(t.members)
	}
	return t.below.count
}

func (t *memberTable) layers() int {
	if t.below == nil {
		return 1
	}
	return t.below.layers
}

// sharedWith tells whether a class that adds so many members lies on top of the table.
func (t *memberTable) sharedWith(added int) bool {
	return t.count() >= sharedShare*max(added, scannedMembers) && t.layers() < mostLayers
}

func (l *layer) mapped(r resolved) resolved {
	r.owner, r.docsOwner = l.owners[r.owner-ownClass], l.owners[r.docsOwner-ownClass]
	return r
}

func (t *memberTable) lookup(kind symbols.MemberKind, name string) (resolved, bool) {
	if t.places == nil && t.below == nil {
		return t.scan(kind, name)
	}
	return t.find(hashMember(kind, name), kind, name)
}

func (t *memberTable) find(hash uint32, kind symbols.MemberKind, name string) (resolved, bool) {
	if t.places == nil {
		if r, ok := t.scan(kind, name); ok {
			return r, true
		}
	} else if r, ok := t.places.find(t.members, hash, kind, name); ok {
		return *r, true
	}
	if t.below == nil {
		return resolved{}, false
	}
	r, ok := t.below.parent.members.find(hash, kind, name)
	if !ok {
		return resolved{}, false
	}
	return t.below.mapped(r), true
}

func (t *memberTable) scan(kind symbols.MemberKind, name string) (resolved, bool) {
	for i := range t.members {
		if r := &t.members[i]; r.names(kind, name) {
			return *r, true
		}
	}
	return resolved{}, false
}

// memberCursor goes through the members in order. Of the tables on top of each other the
// highest that has a member gives it.
type memberCursor struct {
	tables [mostLayers]*memberTable
	left   [mostLayers][]resolved
	layers int
}

func (t *memberTable) cursor() memberCursor {
	var c memberCursor
	for ; ; t = &t.below.parent.members {
		c.tables[c.layers], c.left[c.layers] = t, t.members
		c.layers++
		if t.below == nil {
			return c
		}
	}
}

func (c *memberCursor) next() (resolved, bool) {
	first := missingLayer
	for i := range c.layers {
		if len(c.left[i]) == 0 {
			continue
		}
		order := -1
		if first != missingLayer {
			order = compareResolved(c.left[i][0], c.left[first][0])
		}
		switch {
		case order < 0:
			first = i
		case order == 0:
			c.left[i] = c.left[i][1:]
		}
	}
	if first == missingLayer {
		return resolved{}, false
	}
	r := c.left[first][0]
	c.left[first] = c.left[first][1:]
	for i := first; i > 0; i-- {
		r = c.tables[i-1].below.mapped(r)
	}
	return r, true
}

// all gives the members in order.
func (t *memberTable) all() iter.Seq[resolved] {
	return func(yield func(resolved) bool) {
		c := t.cursor()
		for r, ok := c.next(); ok; r, ok = c.next() {
			if !yield(r) {
				return
			}
		}
	}
}

// named gives the members of the names that others have.
func (t *memberTable) named(others []resolved) iter.Seq[resolved] {
	return func(yield func(resolved) bool) {
		for i := range others {
			if r, ok := t.lookup(others[i].kind, others[i].name); ok && !yield(r) {
				return
			}
		}
	}
}

// addParent adds members of the parent, each where the passes over the others left a place
// for it.
func (s *memberSet) addParent(p *class, places [len(memberPasses)]int, members iter.Seq[resolved]) {
	s.mapOwners(p)
	for i := range s.parents {
		s.parents[i] = s.parents[i][:0]
	}
	for r := range members {
		record := p.memberOf(&r).r()
		r.owner, r.docsOwner = s.mapped(r.owner), s.mapped(r.docsOwner)
		for i, pass := range memberPasses {
			if pass.parent(record) {
				s.parents[i] = append(s.parents[i], r)
			}
		}
	}
	for i, at := range slices.Backward(places[:]) {
		s.out = slices.Insert(s.out, at, s.parents[i]...)
	}
}

// table keeps the settled members. On top of the table of a parent these are the ones of the
// names that not only the parent gives.
func (s *memberSet) table(below *class) memberTable {
	members := slices.Clone(s.out)
	if below == nil {
		return memberTable{members: members, places: placeMembers(members)}
	}
	l := &layer{parent: below, owners: slices.Clone(s.owners), count: below.members.count(), layers: below.members.layers() + 1}
	for _, r := range members {
		if _, ok := below.members.lookup(r.kind, r.name); !ok {
			l.count++
		}
	}
	return memberTable{members: members, places: placeMembers(members), below: l}
}
