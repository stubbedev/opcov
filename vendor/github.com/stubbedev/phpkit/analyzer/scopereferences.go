package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (s *scope) shareReferences(t *referenceTable) {
	if t == nil {
		s.vars.touched, s.vars.followed, s.made = s.vars.touched[:0], false, madeSlot{}
	} else {
		t.owners++
	}
	s.referred.leave(s.references)
	s.references = t
}

// ownReferences gives the references of the scope to change.
func (s *scope) ownReferences() *referenceTable {
	switch t := s.references; {
	case t == nil:
		s.references, s.vars.followed = s.referred.take(), true
	case t.owners > 1:
		s.references = t.copied()
		s.referred.leave(t)
	}
	return s.references
}

func (s *scope) stateOf(number int) variableState {
	if !s.vars.holds(number) {
		return variableState{}
	}
	return variableState{valued: s.vars.at(number).valued, held: true}
}

func (s *scope) addReference(r slotReference) {
	t, names := s.ownReferences(), s.vars.names
	at, name := t.add(r), names.number(r.name)
	t.link(linkNamed, &t.noted(name, s.stateOf(name)).named, at)
	s.enterSlots(at, r.slot)
	if !r.property.IsNil() {
		t.properties = append(t.properties, int32(at))
		t.statics = t.statics || readsStatic(r.root)
		eachPlace(r.root, func(place, rest string) {
			if rest != token.TextNone {
				t.readers.add(names.places.number(place), at)
			}
		})
	}
	container := names.number(r.base())
	v := t.noted(container, s.stateOf(container))
	if len(r.keys) > 0 {
		v.items = v.items || r.property.IsNil() && r.toCertainItem()
		t.link(linkWithin, &v.within, at)
	}
}

// whole adds the places of the references to what a variable or the path of a
// property holds, and not to a slot of it.
func (s *scope) whole(to []int32, name string) []int32 {
	return s.slotted(to, s.vars.names.places.find(name), 0)
}

func (s *scope) within(to []int32, number int) []int32 {
	if v := s.references.variable(number); v != nil {
		return s.references.listed(to, linkWithin, v.within.first)
	}
	return to
}

// slotted adds the places of the references to the slot at a place so many keys
// deep, and to those in it.
func (s *scope) slotted(to []int32, place, depth int) []int32 {
	return s.inside(s.exactly(to, place, depth), place, depth)
}

func (s *scope) exactly(to []int32, place, depth int) []int32 {
	return s.references.listed(to, slotLink(depth), s.references.slotted(place))
}

func (s *scope) inside(to []int32, place, depth int) []int32 {
	return s.references.listed(to, slotLink(depth), s.references.slottedIn(place))
}

// packReferences leaves the dropped references behind.
func (s *scope) packReferences() {
	t, made := s.references, s.made
	s.references, s.made = s.referred.take(), madeSlot{}
	for i, r := range t.all() {
		s.addReference(*r)
		if made.by == int32(i)+1 {
			s.made = made
			s.made.by = int32(len(s.references.refs))
		}
	}
	s.referred.leave(t)
}

// eachSlot visits the places of the slots a reference is in, from the outermost
// one to the first whose key is not literal. A slot without keys is at the place
// of what holds it.
func (s *scope) eachSlot(x slot, visit func(place, depth int)) {
	names := s.vars.names
	names.key = append(names.key[:0], x.base()...)
	if len(x.keys) == 0 {
		visit(names.keyPlace(), 0)
	}
	for depth, key := range x.keys[:min(len(x.keys), slotDepthLimit)] {
		names.appendItem(key)
		visit(names.keyPlace(), depth)
		if !literalKey(key) {
			return
		}
	}
}

func (s *scope) enterSlots(at int, x slot) {
	s.eachSlot(x, func(place, depth int) { s.references.linkSlot(at, place, depth) })
}

func (s *scope) leaveSlots(at int, x slot) {
	s.eachSlot(x, func(place, depth int) { s.references.unlinkSlot(at, place, depth) })
}

func (s *scope) findReference(r slotReference) int {
	name := s.vars.names.find(r.name)
	if s.references.variable(name) == nil {
		return missing
	}
	if len(r.keys) == 0 {
		for i, held := range s.references.named(name) {
			if held.refersAs(r) {
				return i
			}
		}
		return missing
	}
	innermost, within := missing, 0
	s.eachSlot(r.slot, func(place, depth int) { innermost, within = place, depth })
	return s.references.find(r, name, innermost, within)
}

// referringTo gives the places of the references to a variable and to its slots, in
// order, until it is asked again.
func (s *scope) referringTo(number int) []int32 {
	found := s.within(s.whole(s.referred.found[:0], s.vars.names.names[number]), number)
	slices.Sort(found)
	s.referred.found = found
	return found
}

// beneath gives the places of the references that a slot may cover, in order,
// until it is asked again, but not of those to the whole of what holds it.
func (s *scope) beneath(at slot) []int32 { return s.covered(at, s.slotted) }

// insideOf gives those of them that refer to what is in the slot.
func (s *scope) insideOf(at slot) []int32 { return s.covered(at, s.inside) }

func (s *scope) covered(at slot, listed func(to []int32, place, depth int) []int32) []int32 {
	if s.references == nil || slices.ContainsFunc(at.keys, types.Type.IsNil) {
		return nil
	}
	found, names := s.referred.found[:0], s.vars.names
	names.key = append(names.key[:0], at.base()...)
	depth := 0
	for ; depth < min(len(at.keys), slotDepthLimit) && literalKey(at.keys[depth]); depth++ {
		outer := len(names.key)
		names.appendItem(types.Type{})
		found = listed(found, names.places.find(packed.Text(names.key)), depth)
		names.key = names.key[:outer]
		names.appendItem(at.keys[depth])
	}
	if depth > 0 {
		found = listed(found, names.places.find(packed.Text(names.key)), depth-1)
	} else {
		found = s.within(found, names.find(at.base()))
	}
	slices.Sort(found)
	s.referred.found = found
	return found
}

// readers gives the places of the references to properties whose paths read a key
// on their way, until it is asked again. No path reads a key without a place.
func (s *scope) readers(key string) []int32 {
	t, names := s.references, s.vars.names
	if t == nil || len(t.properties) == 0 {
		return nil
	}
	place, ok := readPlace(key)
	if !ok {
		return nil
	}
	s.referred.found = t.readers.appended(s.referred.found[:0], names.places.find(place))
	t.pool.visited += len(s.referred.found)
	return s.referred.found
}

// noteTouched makes the references pending whose variables hold something else
// than what is noted of them, those to properties whose paths read them, and of
// those within them the ones that take tells.
func (s *scope) noteTouched(take func(s *scope, number int, before variableState)) {
	for _, at := range s.vars.touched {
		number := int(at)
		if s.made.holder == number {
			s.made = madeSlot{}
		}
		held := s.stateOf(number)
		v := s.references.variable(number)
		if v != nil && v.held == held {
			continue
		}
		if readers := s.readers(s.vars.names.names[number]); len(readers) > 0 {
			own := s.ownReferences()
			own.pending = append(own.pending, readers...)
			if !held.held {
				s.doubtObject(s.vars.names.names[number])
			}
		}
		if v == nil {
			continue
		}
		if v.held.held && !held.held {
			s.holderWritten(s.vars.names.names[number])
		}
		own, before := s.ownReferences(), v.held
		own.variable(number).held = held
		own.pending = own.listed(own.pending, linkNamed, v.named.first)
		take(s, number, before)
	}
	s.vars.touched = s.vars.touched[:0]
}

// noteChanged notes a variable that holds something else than before.
func (s *scope) noteChanged(number int, _ variableState) {
	own := s.ownReferences()
	own.pending = s.whole(own.pending, s.vars.names.names[number])
	own.changed = append(own.changed, int32(number))
}

// pendChanged makes the references pending within a variable whose slots hold
// something else than before, or notes the variable where that is not known.
func (s *scope) pendChanged(number int, before variableState) {
	own, names := s.ownReferences(), s.vars.names
	v := own.variable(number)
	names.key = append(names.key[:0], names.names[number]...)
	base := len(names.key)
	pend := func(key types.Type) {
		names.key = names.key[:base]
		names.appendItem(key)
		own.pending = s.slotted(own.pending, names.places.find(packed.Text(names.key)), 0)
	}
	if before.overflows != v.held.overflows || !changedKeys(before.typ, v.held.typ, pend) || !changedKeys(before.native, v.held.native, pend) {
		s.noteChanged(number, before)
		return
	}
	pend(types.Type{})
	own.pending = s.whole(own.pending, names.names[number])
	v.holder = v.held.typ
}

func changedKeys(x, y types.Type, visit func(key types.Type)) bool {
	return x == y || !x.IsNil() && !y.IsNil() && types.ChangedKeys(x, y, visit)
}

// unsettledReferences adds the places of the references that following may change, in order.
func (a *Analyzer) unsettledReferences(places []int32, s *scope) []int32 {
	a.pendTouched(s)
	places = append(places, s.references.pending...)
	slices.Sort(places)
	return slices.Compact(places)
}

func (a *Analyzer) pendTouched(s *scope) {
	s.noteTouched((*scope).pendChanged)
	a.pendWithinChanged(s)
}

// pendWithinChanged makes the references pending within the variables that hold
// something else than before. Where their items read as before, those are that may
// change all the same.
func (a *Analyzer) pendWithinChanged(s *scope) {
	if len(s.references.changed) == 0 {
		return
	}
	own := s.ownReferences()
	for _, number := range own.changed {
		v := own.variable(int(number))
		if v.within.first == noReference {
			continue
		}
		container, _ := a.slotContainer(own.at(int(v.within.first-1)).slot, s)
		read := container.each(a.readAlike)
		v.holder = container.typ
		if read.typ.IsNil() || read != v.read {
			v.read = read
			own.pending = s.within(own.pending, int(number))
			continue
		}
		base := s.vars.names.names[number]
		for at, r := range own.narrower() {
			if r.base() == base {
				own.pending = append(own.pending, int32(at))
			}
		}
	}
	own.changed = own.changed[:0]
}

// readAlike gives what every item of a container reads as, if that is the same for
// all of them.
func (a *Analyzer) readAlike(container types.Type) types.Type {
	if container.IsNil() || a.anyOf(container, func(atom types.Type) bool { return isShape(atom) || isNull(atom) }) {
		return types.Type{}
	}
	return a.keptAt(container, a.arena.ArrayKey())
}

// unsettledAfter adds what became pending to the places that come after the one
// at hand. Those before it stay pending.
func (a *Analyzer) unsettledAfter(places []int32, at int, s *scope) []int32 {
	a.pendTouched(s)
	if len(s.references.pending) == 0 {
		return places
	}
	own := s.ownReferences()
	before := own.pending[:0]
	for _, i := range own.pending {
		if i > places[at] {
			places = append(places, i)
		} else {
			before = append(before, i)
		}
	}
	own.pending = before
	slices.Sort(places[at+1:])
	return places[:at+1+len(slices.Compact(places[at+1:]))]
}

func (s *scope) settleAll() {
	if len(s.references.pending) > 0 {
		own := s.ownReferences()
		own.pending = own.pending[:0]
	}
}
