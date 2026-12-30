package analyzer

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	slotDepthLimit     = 3
	sharingSlots       = 2
	comparedReferences = 16
	sharedCellKey      = "\\cell\\"
)

type slot struct {
	variable string
	property ast.Expr
	root     string
	keys     []types.Type
}

// slotReference is a variable that refers to a slot. It is nulled when null is only
// among what the variable holds because a reference made the slot with it. Narrow
// is its place in the list of those that following again may change, from one on.
// A deep one refers to the slot or to something in it, further down than keys are
// followed. An owed one has yet to take what was written to its variable. A loose
// one refers to an item that something handed on, of which only the array is known
// that it is in, or one further down.
type slotReference struct {
	name string
	slot
	next     [numReferenceLinks]int32
	existing bool
	known    int
	path     string
	beyond   []types.Type
	written  valued
	stored   valued
	declared types.Type
	from     int32
	maybe    bool
	moved    bool
	dropped  bool
	nulled   bool
	deep     bool
	owed     bool
	loose    bool
	narrow   int32
}

func (x slot) equal(y slot) bool {
	return x.variable == y.variable && x.root == y.root && slices.EqualFunc(x.keys, y.keys, types.Equal)
}

// holds tells whether a slot may be this one or one in it.
func (x slot) holds(within slot) bool {
	return len(x.keys) <= len(within.keys) && sameKeys(x.keys, within.keys[:len(x.keys)])
}

// nests tells whether one of two slots is in the other, so that they are never the same.
func (x slot) nests(y slot) bool {
	return len(x.keys) != len(y.keys) && x.base() == y.base()
}

// sameKeys tells whether keys may lead to the same slot.
func sameKeys(x, y []types.Type) bool {
	for i := range x {
		if literalKey(x[i]) && literalKey(y[i]) && !types.Equal(x[i], y[i]) {
			return false
		}
	}
	return true
}

func (r *slotReference) toCertainItem() bool { return r.existing && !r.maybe }

// inside tells whether the slot is in the one that so many of its keys after the
// first lead to.
func (x slot) inside(depth int) bool { return len(x.keys) > depth+1 }

func (r slotReference) refersAs(o slotReference) bool {
	return r.name == o.name && r.deep == o.deep && r.equal(o.slot)
}

// base names what holds the slot: a variable, or the path of a property.
func (x slot) base() string { return x.variable + x.root }

func (x slot) within(key types.Type) slot {
	x.keys = append(slices.Clip(x.keys), key)
	return x
}

func (a *Analyzer) referencedSlots(target string, source ast.Expr, s *scope) []slotReference {
	switch source.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](source))
		if name != target {
			return []slotReference{{name: target, variable: name}}
		}
		return s.slotsOf(target)
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		if path, ok := a.pathOf(source); ok {
			return []slotReference{{name: target, root: path, property: source}}
		}
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](source)
		var key types.Type
		if !d.Dim().IsNil() {
			given := a.quietly(d.Dim(), s).typ
			a.provenKey(given, d.Dim().Span())
			key = a.arena.CastKey(given)
		}
		path, pathed := a.pathOf(source)
		held := pathed && s.surelyHolds(path)
		slots := a.referencedSlots(target, d.Array(), s)
		for i := range slots {
			slots[i].slot = slots[i].within(key)
			if held {
				slots[i].known = len(slots[i].keys)
			}
			if pathed {
				slots[i].path, slots[i].beyond = path, nil
			} else {
				slots[i].beyond = append(slices.Clip(slots[i].beyond), key)
			}
		}
		return slots
	}
	return nil
}

func (s *scope) slotsOf(name string) []slotReference {
	var slots []slotReference
	number := s.vars.names.find(name)
	for _, r := range s.references.named(number) {
		held := *r
		held.known = len(held.keys)
		slots = append(slots, held)
	}
	if !s.vars.holds(number) || s.vars.at(number).alias == 0 {
		return slots
	}
	for i, v := range s.vars.all() {
		if i != number && v.alias == s.vars.at(number).alias {
			slots = append(slots, slotReference{name: name, variable: v.name})
		}
	}
	return slots
}

// sharesSlot tells whether something else may hold what is written to a variable.
func (s *scope) sharesSlot(name string) bool {
	return s.references.live() > 0 && len(s.slotsOf(name)) > 0
}

func (s *scope) detach(name string) {
	if number := s.vars.names.find(name); s.references.variable(number) != nil {
		moved := s.leftToAlias(number)
		places := s.referringTo(number)
		for _, i := range places {
			r := s.references.at(int(i))
			for _, through := range s.slotsOf(name) {
				if through.variable != r.name {
					through.name, through.maybe = r.name, through.maybe || r.maybe
					through.keys, through.loose = append(slices.Clip(through.keys), r.keys...), through.loose || r.loose
					through.written, through.stored = r.written, r.stored
					moved = append(moved, through.bounded())
				}
			}
		}
		own := s.ownReferences()
		for i := range own.named(number) {
			own.drop(i)
		}
		for _, i := range places {
			own.drop(int(i))
		}
		for _, r := range moved {
			if s.findReference(r) == missing {
				s.addReference(r)
			}
		}
	}
	if i := s.find(name); i >= 0 {
		s.vars.edit(i).alias = 0
	}
	s.letGo(name)
}

// leftToAlias gives the references of a variable to one that shares its value, which still
// refers to the same slots once the variable is bound to something else.
func (s *scope) leftToAlias(number int) []slotReference {
	if !s.vars.holds(number) || s.vars.at(number).alias == 0 {
		return nil
	}
	for i, v := range s.vars.all() {
		if i == number || v.path || v.alias != s.vars.at(number).alias {
			continue
		}
		var left []slotReference
		for _, r := range s.references.named(number) {
			if r.variable != v.name {
				given := *r
				given.name, given.from = v.name, 0
				left = append(left, given)
			}
		}
		return left
	}
	return nil
}

// keepShared keeps what several slots may still share by a reference that a variable is
// about to leave, like an array and a copy of it. Slots that it refers to only perhaps are
// taken for one or the other.
func (a *Analyzer) keepShared(name string, at ast.Span, s *scope) {
	number := s.vars.names.find(name)
	if s.references.variable(number) == nil {
		return
	}
	slots, certain := 0, false
	for _, r := range s.references.named(number) {
		slots, certain = slots+1, certain || !r.maybe
	}
	held, ok := s.get(name)
	if !ok || !certain || slots < sharingSlots {
		return
	}
	shared := s.referred.shared[:0]
	for _, r := range s.references.named(number) {
		shared = append(shared, *r)
	}
	s.referred.shared = shared
	cell := sharedCellAt(at)
	s.detach(cell)
	s.assignCell(cell, held.valued)
	for _, r := range shared {
		if len(r.keys) == slotDepthLimit {
			s.doubtHeld(r.base())
			a.flow.doubts = true
			continue
		}
		r.name, r.maybe, r.path = cell, true, token.TextNone
		a.register(r, s)
	}
}

// captureShared doubts what an array that a lambda captures by value shares with the code
// around it: PHP keeps the references in it, so each may write to what the other one reads.
// It tells whether the lambda may.
func (a *Analyzer) captureShared(lambda ast.Expr, array string, inner, s *scope) (writes bool) {
	inner.doubtHeld(array)
	a.flow.doubts = true
	if !slices.Contains(a.sharing, lambda.ID()) {
		a.sharing = append(a.sharing, lambda.ID())
	}
	if writes = a.mayWriteItems(lambda.Node()); writes {
		s.doubt(array)
	}
	return writes
}

// givenByShared gives what a call of a lambda gives that captured an array with references in
// it, which may hold something else by then than when the lambda was made.
func (a *Analyzer) givenByShared(lambda ast.Expr, given types.Type) types.Type {
	if lambda.IsNil() || given.IsNil() || !slices.Contains(a.sharing, lambda.ID()) {
		return given
	}
	if a.strict&StrictAliases == 0 {
		return a.eachArray(a.arena.Generalize(given), a.arena.Generalize)
	}
	unknown := a.arena.Mixed(types.MixedAny)
	if !a.allOf(given, isArray) {
		return unknown
	}
	return a.eachArray(given, func(types.Type) types.Type { return unknown })
}

func (s *scope) sharesItems(array string) bool {
	if s.references.live() == 0 {
		return false
	}
	for _, r := range s.references.within(s.vars.names.find(array)) {
		if len(r.keys) > 0 {
			return true
		}
	}
	return false
}

func (s *scope) replaceSlots(variable string) {
	if s.references == nil {
		return
	}
	var left []slotReference
	for i, r := range s.references.within(s.vars.names.find(variable)) {
		left = append(left, *r)
		s.ownReferences().drop(i)
	}
	s.stayTogether(left)
	s.doubtObject(variable)
}

// stayTogether notes that references to an item that may be the same still write each other
// after the array that has it is gone.
func (s *scope) stayTogether(left []slotReference) {
	for i, r := range left {
		for _, o := range left[:i] {
			if r.name != o.name && (len(left) > comparedReferences || r.covers(o.slot, true) != absent || o.covers(r.slot, true) != absent) {
				s.reachMembers(r.name, s.arena.Never(), documented(s.arena.Mixed(types.MixedAny)))
				s.reachMembers(o.name, s.arena.Never(), documented(s.arena.Mixed(types.MixedAny)))
			}
		}
	}
}

func (a *Analyzer) targetWritten(target ast.Expr, s *scope) {
	if at, ok := a.assignedSlot(target); ok {
		s.slotWritten(at)
	}
}

// slotWritten notes that something is written to a slot, and with it to those it is
// in. What refers into a value that is replaced keeps its slot of the old one.
func (s *scope) slotWritten(at slot) {
	if n := len(at.keys); n > 0 && at.keys[n-1].IsNil() {
		at.keys = at.keys[:n-1]
	}
	if len(at.keys) == 0 {
		s.slotsWritten(s.whole(s.referred.found[:0], at.base()))
		return
	}
	found := s.whole(s.beneath(at), at.base())
	s.eachSlot(at, func(place, depth int) { found = s.slotted(found, place, depth) })
	s.slotsWritten(slices.DeleteFunc(found, func(i int32) bool { return !s.references.at(int(i)).holds(at) }))
}

// assignedSlot gives the slot an assignment is to. A key that is not written out is
// any key.
func (a *Analyzer) assignedSlot(target ast.Expr) (slot, bool) {
	switch target.Kind() {
	case ast.KindVariable:
		return slot{variable: ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target))}, true
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		path, ok := a.pathOf(target)
		return slot{root: path, property: target}, ok
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](target)
		at, ok := a.assignedSlot(d.Array())
		if d.Dim().IsNil() {
			return at.within(types.Type{}), ok
		}
		key, written := a.literalOffset(d.Dim())
		if !written {
			key = a.arena.ArrayKey()
		}
		return at.within(key), ok
	}
	return slot{}, false
}

// holderWritten notes that any slot of a variable or of a property may have been
// written to.
func (s *scope) holderWritten(name string) {
	s.rootsWritten(func(r *slotReference) bool { return r.base() == name })
}

func makesObject(e ast.Expr) bool { return e.Kind() == ast.KindNew || e.Kind() == ast.KindClone }

// objectReplaced notes that another object may have taken the place of the one
// the references to its properties were made on. What refers to a property holds
// what it held, and may refer to that of the object there is now.
func (a *Analyzer) objectReplaced(target ast.Expr, s *scope) {
	key, ok := a.stateKey(target)
	if !ok {
		return
	}
	a.objectShared(key, s)
	for _, i := range slices.Clone(s.readers(key)) {
		s.ownReferences().doubt(int(i))
		if r := *s.references.at(int(i)); r.stored != (valued{}) {
			s.noteHolder(r.root)
			a.followMoved(&r, s)
			a.noteReference(int(i), r, s)
		}
	}
}

// followMoved notes what the slot of a reference holds in the object that is
// there now, which is no news of the slot it was made for.
func (a *Analyzer) followMoved(r *slotReference, s *scope) {
	r.moved, r.stored = false, a.slotValue(r.slot, s)
}

// noteHolder notes what holds slots now as seen by the references to them.
func (s *scope) noteHolder(name string) {
	number := s.vars.names.find(name)
	if v := s.references.variable(number); v != nil && v.held != s.stateOf(number) {
		held := s.stateOf(number)
		s.ownReferences().variable(number).held = held
	}
}

// slotsWrittenIn notes that the properties of an object that forgotten tells of
// may have been written to.
func (s *scope) slotsWrittenIn(object string, forgotten func(rest string) bool) {
	s.propertiesWritten(func(path string) bool { return pathUnder(path, object) && forgotten(path[len(object):]) })
}

// propertiesWritten notes that the properties whose paths written tells of may have
// been written to, also where nothing is known of what they hold.
func (s *scope) propertiesWritten(written func(path string) bool) {
	s.rootsWritten(func(r *slotReference) bool { return !r.property.IsNil() && written(r.root) })
}

// rootsWritten notes that what holds the slots of the references that written tells
// of may have been written to.
func (s *scope) rootsWritten(written func(r *slotReference) bool) {
	found := s.referred.found[:0]
	for i, r := range s.references.narrower() {
		if written(r) {
			found = append(found, int32(i))
		}
	}
	s.slotsWritten(found)
}

// variableWritten notes that a variable is written to, which the slots it refers to
// have to take even where its type stays the same: what one of several items is
// replaced by need not be what it was, and another name of an object may tell more of what its
// property held.
func (s *scope) variableWritten(name string) {
	if s.references.live() == 0 {
		return
	}
	found := s.referred.found[:0]
	for i, r := range s.references.named(s.vars.names.find(name)) {
		if r.written != r.stored || !r.fixed() || !r.property.IsNil() && s.namedElsewhere(r.path) {
			found = append(found, int32(i))
		}
	}
	s.referred.found = found
	for _, i := range found {
		own := s.ownReferences()
		own.at(int(i)).owed = true
		own.pending = append(own.pending, i)
	}
}

// learn makes a variable hold what is learned of it, which writes nothing to the slots that
// it perhaps refers to.
func (s *scope) learn(number int, learned valued) {
	before := s.vars.at(number).valued
	s.vars.edit(number).valued = learned
	if s.references.live() == 0 {
		return
	}
	for i, r := range s.references.named(number) {
		if r.maybe && !r.owed && r.written == before && learned != before {
			own := s.ownReferences()
			own.at(i).written = learned
			own.narrowed(i)
		}
	}
}

// slotsWritten notes that something else than their variables may have been
// written to the slots of references, even where their types stay the same.
// Only those that hold something else than the type of the slot do not tell from it.
func (s *scope) slotsWritten(places []int32) {
	s.referred.found = places
	for _, i := range places {
		if r := s.references.at(int(i)); r.narrow != noReference && (r.maybe || r.written != r.stored) {
			own := s.ownReferences()
			r := own.at(int(i))
			r.stored, r.moved = valued{}, false
			own.pending = append(own.pending, i)
		}
	}
}

// replaceObject ends the references to properties of what a path held, which
// stay with the object that was there, where another one is there now.
func (a *Analyzer) replaceObject(path string, s *scope) {
	a.objectShared(path, s)
	for _, i := range s.readers(path) {
		if leadsThrough(s.references.at(int(i)).root, path) {
			s.ownReferences().drop(int(i))
		}
	}
}

// objectShared notes that what refers to properties of the object that a path holds may also
// be reached through one that is not known, which writes what the property is meant to hold.
func (a *Analyzer) objectShared(path string, s *scope) {
	for _, i := range s.readers(path) {
		if r := s.references.at(int(i)); leadsThrough(r.root, path) {
			s.reachMembers(r.name, s.propertyRead(r.root), a.meantForSlot(r))
		}
	}
}

// meantForSlot gives what may be written to the slot of a reference to a property as it is
// declared.
func (a *Analyzer) meantForSlot(r *slotReference) valued {
	if declared := a.keptWithin(a.expand(r.declared), r.keys); !isUnknown(declared) {
		return documented(declared)
	}
	return a.anyWritten()
}

// propertyRead gives the literal name of the property that a path ends in.
func (s *scope) propertyRead(path string) types.Type {
	at := strings.LastIndex(path, pathSeparator)
	if at < 0 || labelEnd(path, at+len(pathSeparator)) != len(path) {
		return types.Type{}
	}
	return s.arena.StringLit(path[at+len(pathSeparator):])
}

// doubtObject notes that the references to properties of what a path held may
// have stayed with another object than the one that is there.
func (s *scope) doubtObject(path string) {
	for _, i := range s.readers(path) {
		s.ownReferences().doubt(int(i))
		r := s.references.at(int(i))
		r.moved = r.moved || r.stored != (valued{})
	}
}

func (a *Analyzer) refer(slots []slotReference, s *scope) {
	for _, r := range slots {
		if len(r.keys) == 0 && r.property.IsNil() && !r.maybe {
			continue
		}
		held, ok := s.get(r.name)
		if !ok {
			return
		}
		if r.deep || len(r.keys) > slotDepthLimit {
			a.register(r, s)
			continue
		}
		found := a.slotPresence(r, s)
		if found != present {
			stored := certain(a.arena.Null())
			if found == maybePresent {
				stored = held.with(stored, a.either)
			}
			s.assignCell(r.name, stored)
			held, _ = s.get(r.name)
			a.sweptMade(&r, s)
		}
		r.written = held.valued
		s.noteTouched((*scope).pendChanged)
		made, untouched := s.untouchedSlot()
		var before valued
		if found == present {
			a.fill(r, r.written, s)
			r.nulled = untouched && s.references.at(int(made.by)-1).equal(r.slot)
		} else {
			before = a.makeSlot(r, s)
			r.nulled = true
		}
		if r.path != token.TextNone && len(r.beyond) == 0 && !r.maybe {
			s.narrowPath(r.path, r.written)
		}
		at := a.register(r, s)
		s.noteTouched((*scope).pendChanged)
		switch {
		case found == present && untouched:
			s.made = made
		case found != present && at != missing && !r.maybe:
			s.noteMade(at, before)
		}
	}
}

// makeSlot stores null in a slot that may be missing and gives what held it
// before. What holds the slot is different for that, and no other slot is, so of
// the references only those to what holds it are to be followed.
func (a *Analyzer) makeSlot(r slotReference, s *scope) valued {
	before, _ := a.slotContainer(r.slot, s)
	a.store(r, r.written, s)
	s.noteHolder(r.base())
	if s.references.live() == 0 {
		return before
	}
	own := s.ownReferences()
	own.pending = s.whole(own.pending, r.base())
	s.eachSlot(r.slot, func(place, depth int) {
		if r.inside(depth) {
			own.pending = s.exactly(own.pending, place, depth)
		}
	})
	return before
}

// noteMade notes what held the slot of a reference before the slot was there.
func (s *scope) noteMade(at int, before valued) {
	if holder := s.vars.names.find(s.references.at(at).base()); s.vars.holds(holder) {
		s.made = madeSlot{int32(at) + 1, holder, before, s.vars.at(holder).valued}
	}
}

// unmake takes the slot a reference made out of what holds it, if nothing else was
// written there since, and tells what is left. The null it was made with goes from
// the variables that refer to it.
func (a *Analyzer) unmake(at int, s *scope) (before valued, ok bool) {
	made, ok := s.untouchedSlot()
	if !ok || made.by != int32(at)+1 {
		return valued{}, false
	}
	maker := *s.references.at(at)
	s.vars.edit(made.holder).valued = made.before
	s.noteHolder(maker.base())
	if left := a.slotValue(maker.slot, s); a.holdsNull(left.typ) {
		return made.before, true
	}
	innermost, within := missing, 0
	s.eachSlot(maker.slot, func(place, depth int) { innermost, within = place, depth })
	for _, i := range s.references.listed(nil, slotLink(within), s.references.alongside(maker.slot, innermost, within)) {
		r := s.references.at(int(i))
		held, ok := s.get(r.name)
		if !r.nulled || r.owed || !r.equal(maker.slot) || !ok || held.valued != r.written {
			continue
		}
		if left := a.withoutNull(held.valued); !left.typ.IsNil() {
			s.assignCell(r.name, left)
			own := s.ownReferences()
			own.at(int(i)).written = left
			own.narrowed(int(i))
		}
	}
	return made.before, true
}

// unmakeWritten takes out the slot a reference made when that is what is written
// next, and what is known of it: what holds it may not have it without the reference.
func (a *Analyzer) unmakeWritten(target ast.Expr, s *scope) {
	if s.made.by == 0 || target.Kind() != ast.KindArrayDimFetch {
		return
	}
	s.noteTouched((*scope).pendChanged)
	if s.made.by == 0 {
		return
	}
	at := int(s.made.by) - 1
	r := s.references.at(at)
	if path, ok := a.pathOf(target); ok && path == r.path && len(r.beyond) == 0 && s.surelyHolds(path) {
		if _, unmade := a.unmake(at, s); unmade {
			s.dropPath(path)
		}
	}
}

// untouchedSlot gives the slot a reference made if nothing else was written there
// since.
func (s *scope) untouchedSlot() (madeSlot, bool) {
	made := s.made
	return made, made.by != 0 && s.vars.holds(made.holder) && s.vars.at(made.holder).valued == made.after
}

// sameSlotMade gives the slot that one reference made before two scopes went
// apart, if only that reference was written through in either.
func (s *scope) sameSlotMade(o *scope) (madeSlot, bool) {
	made, ok := s.untouchedSlot()
	other, same := o.untouchedSlot()
	if !ok || !same || made.holder != other.holder || made.before != other.before {
		return madeSlot{}, false
	}
	r := s.references.at(int(made.by) - 1)
	return made, !r.maybe && !r.dropped && o.findReference(*r) == int(other.by)-1 && !o.references.at(int(other.by)-1).maybe
}

// referToItem makes a variable refer to an item the array of source holds
// already, under a key of the given type.
func (a *Analyzer) referToItem(name string, source ast.Expr, key types.Type, s *scope) {
	if a.peeking() || !a.allOf(a.quietly(source, s).typ, a.holdsItems) {
		return
	}
	for _, r := range a.referencedSlots(name, source, s) {
		r.slot, r.existing, r.path = r.within(a.orArrayKey(key)), true, token.TextNone
		r.known = len(r.keys)
		a.register(r, s)
	}
}

func (s *scope) doubtItems(variable string) {
	if s.references == nil {
		return
	}
	number := s.vars.names.find(variable)
	if v := s.references.variable(number); v == nil || !v.items {
		return
	}
	own := s.ownReferences()
	own.variable(number).items = false
	for _, r := range own.within(number) {
		r.maybe = r.maybe || r.existing
	}
}

// replacedItem gives what every item of an array holds after a loop whose
// variable referred to nothing but the item at hand.
func (s *scope) replacedItem(name string) valued {
	held, ok := s.get(name)
	if !ok || held.maybe {
		return valued{}
	}
	r, ok := s.references.firstNamed(s.vars.names.find(name))
	if !ok || !r.existing || !r.property.IsNil() || r.maybe {
		return valued{}
	}
	return held.valued
}

func (a *Analyzer) holdsItems(atom types.Type) bool {
	return isArray(atom) || isCallableArray(atom) || isTemplate(atom) && a.allOf(a.unbound(atom), isArray)
}

// slotPresence tells whether a slot is there before something refers to it, which
// otherwise makes it and stores null in it.
func (a *Analyzer) slotPresence(r slotReference, s *scope) presence {
	container, _ := a.slotContainer(r.slot, s)
	t, found := container.typ, present
	for i, key := range r.keys {
		switch {
		case t.IsNil():
			return found
		case i < r.known:
		case key.IsNil(), a.allOf(t, vivifies):
			return absent
		case !a.allOf(t, takesItems):
			return found
		case a.offsetPresence(t, key) == absent:
			return absent
		case a.anyOf(t, vivifies), a.offsetPresence(t, key) == maybePresent:
			found = maybePresent
		}
		t = a.keptAt(t, key)
	}
	return found
}

func (a *Analyzer) slotContainer(at slot, s *scope) (valued, bool) {
	if held, ok := s.get(at.base()); at.property.IsNil() || ok {
		return held.valued, ok
	}
	return a.quietly(at.property, s), true
}

func (a *Analyzer) slotValue(at slot, s *scope) valued {
	container, _ := a.slotContainer(at, s)
	return container.each(func(t types.Type) types.Type { return a.keptWithin(t, at.keys) })
}

func (a *Analyzer) keptWithin(container types.Type, keys []types.Type) types.Type {
	for _, key := range keys {
		container = a.keptAt(container, key)
	}
	return container
}

func (a *Analyzer) keptAt(container, key types.Type) types.Type {
	switch {
	case container.IsNil() || container.Kind() == types.KindNull:
		return types.Type{}
	case !a.allOf(container, isArray):
		return a.arena.ExplicitMixed()
	}
	if literalKey(key) && a.allOf(container, isShape) {
		if a.offsetPresence(container, key) == absent {
			return types.Type{}
		}
		return a.shapeValues(container, key)
	}
	_, value := a.keyValue(container)
	return value
}

// fill writes a value to the slot of a reference, and checks what that leaves in
// the property the slot is in.
func (a *Analyzer) fill(r slotReference, value valued, s *scope) {
	settled := a.settledBeside(a.beside[:0], r, s)
	a.beside = nil
	defer func() { a.beside = settled }()
	if r.deep {
		value = documented(a.arena.ExplicitMixed())
	}
	if left := a.store(r, value, s); !left.IsNil() {
		a.provenReferencedWrite(r.property, left, s)
	}
	for _, i := range settled {
		if stored := a.slotValue(s.references.at(int(i)).slot, s); stored != s.references.at(int(i)).stored {
			own := s.ownReferences()
			own.at(int(i)).stored = stored
			own.narrowed(int(i))
		}
	}
}

// settledBeside adds the places of the other references of a variable whose slots
// read as they did when they were followed. Writing the value of the variable to one
// of its slots tells it nothing through the others, which hold that value or are not
// what it refers to.
func (a *Analyzer) settledBeside(places []int32, r slotReference, s *scope) []int32 {
	if s.references.live() == 0 {
		return places
	}
	for i, beside := range s.references.named(s.vars.names.find(r.name)) {
		if beside.maybe && beside.stored != (valued{}) && beside.stored == a.slotValue(beside.slot, s) {
			places = append(places, int32(i))
		}
	}
	return places
}

// store writes a value to the slot of a reference and gives what the property it
// is in holds then, where that is known.
func (a *Analyzer) store(r slotReference, value valued, s *scope) types.Type {
	container, ok := a.slotContainer(r.slot, s)
	if !ok {
		return types.Type{}
	}
	exact, kept := s.get(r.path)
	kept = kept && r.path != token.TextNone && !exact.maybe
	defer func() {
		if kept && !r.maybe {
			s.narrowPath(r.path, exact.with(value, func(held, value types.Type) types.Type { return a.filled(held, r.beyond, value) }))
		}
	}()
	filled := container.with(value, func(held, value types.Type) types.Type {
		held = a.uncalled(a.unbound(held))
		if r.existing {
			return a.withItemReplaced(held, r.keys, value)
		}
		return a.filled(held, r.keys, value)
	})
	if r.maybe {
		filled = container.with(filled, a.either)
	}
	if r.property.IsNil() {
		s.set(r.variable, filled)
		return types.Type{}
	}
	a.quiet++
	a.overwriteReferred(r.property, filled, s)
	a.quiet--
	if isUnknown(filled.typ) {
		s.forgetPath(r.root)
		s.noteTouched((*scope).pendChanged)
		return types.Type{}
	}
	return filled.typ
}

// takesItems tells whether writing an item to a value makes an array of it.
func takesItems(atom types.Type) bool { return isArray(atom) || vivifies(atom) }

// filled gives a container after a write to what keys lead to in it. What cannot
// hold the item stays, as it was not what was written to.
func (a *Analyzer) filled(container types.Type, keys []types.Type, value types.Type) types.Type {
	if len(keys) == 0 {
		return value
	}
	if !container.IsNil() && !a.allOf(container, takesItems) {
		if !a.anyOf(container, takesItems) {
			return container
		}
		others := a.filter(container, func(atom types.Type) bool { return !takesItems(atom) })
		return a.either(others, a.filled(a.filter(container, takesItems), keys, value))
	}
	if value.IsNil() {
		value = a.arena.Mixed(types.MixedAny)
	}
	if keys[0].IsNil() {
		return a.appended(container, a.filled(types.Type{}, keys[1:], value))
	}
	return a.withElement(container, keys[0], a.filled(a.keptAt(container, keys[0]), keys[1:], value))
}

func (a *Analyzer) withItemReplaced(container types.Type, keys []types.Type, value types.Type) types.Type {
	if len(keys) != 1 || literalKey(keys[0]) || !a.allOf(container, types.Type.IsList) {
		return a.filled(container, keys, value)
	}
	return a.arena.List(a.either(a.keptAt(container, keys[0]), a.orMixed(value)), types.NonEmptySize)
}

// followsFirst tells whether references are followed before what PHP calls unasked forgets
// anything, for which the function must make few of them.
func (a *Analyzer) followsFirst(s *scope) bool {
	live := s.references.live()
	return a.forgetsAliases() && (live == 0 || live <= scannedPaths && a.refersSeldom())
}

// refersSeldom tells whether the body of the function assigns but a few references.
func (a *Analyzer) refersSeldom() bool {
	if a.fn.refers == refersUnasked && !a.fn.body.IsNil() {
		a.fn.refers = refersFew
		made := 0
		ast.Walk(a.fn.body.Node(), func(n ast.Node) bool {
			if as, ok := ast.As[ast.Assign](n); ok && as.ByRef() {
				made++
			}
			if made > scannedPaths {
				a.fn.refers = refersMany
			}
			return a.fn.refers == refersFew
		})
	}
	return a.fn.refers != refersMany
}

// referring tells how many references the body of a function assigns, once that was asked.
type referring uint8

const (
	refersUnasked referring = iota
	refersFew
	refersMany
)

// followReferences brings every reference and its slot to the same value, until
// none changes another. The slots are read for that before any code runs that PHP is
// about to call.
func (a *Analyzer) followReferences(s *scope) {
	if s.references == nil || a.peeking() {
		return
	}
	if s.references.live() == 0 {
		s.shareReferences(nil)
		return
	}
	if a.followsFirst(s) {
		defer a.runsLater(a.runsHeldBack(0))
	}
	if s.references.sparse() {
		s.packReferences()
	}
	a.synced = a.synced[:0]
	a.syncAll(s)
	if a.itemsWritten && a.strict&StrictAliases != 0 {
		a.keptWrittenBut(s, func(name string) bool {
			return slices.ContainsFunc(a.synced, func(i int32) bool { r := s.references.at(int(i)); return r.name == name || r.base() == name })
		})
		a.syncAll(s)
	}
	a.itemsWritten = false
	for _, i := range a.synced {
		if r := s.references.at(int(i)); !r.dropped {
			number, holder := s.vars.names.find(r.base()), a.holderOf(r.slot, s)
			if holder != s.references.variable(number).holder {
				s.ownReferences().variable(number).holder = holder
			}
		}
	}
}

func (a *Analyzer) syncAll(s *scope) {
	for range s.references.live() {
		if !a.syncReferences(s) {
			break
		}
	}
}

// takePlaces takes the buffer for the places of references, which evaluating a
// property that is referred to asks for once more.
func (a *Analyzer) takePlaces() []int32 {
	places := a.syncing[:0]
	a.syncing = nil
	return places
}

func (a *Analyzer) syncReferences(s *scope) bool {
	changed := false
	places := a.unsettledReferences(a.takePlaces(), s)
	defer func() { a.syncing = places }()
	s.settleAll()
	for at := 0; at < len(places); at++ {
		i := int(places[at])
		r := *s.references.at(i)
		if r.dropped {
			continue
		}
		held, ok := s.get(r.name)
		if _, contained := a.slotContainer(r.slot, s); !ok || !contained {
			s.ownReferences().drop(i)
			continue
		}
		stored := a.slotValue(r.slot, s)
		if r.loose {
			changed = a.syncLoosely(i, r, stored, s) || changed
			a.synced = append(a.synced, int32(i))
			places = a.unsettledAfter(places, at, s)
			continue
		}
		var before valued
		made := false
		switch {
		case (r.owed || held.valued != r.written && (stored == r.stored || !held.onlyDoubts(r.written))) && (!r.existing || held.bound != boundByForeach):
			before, made = a.unmake(i, s)
			r.nulled = r.nulled && !r.maybe
			a.fill(r, held.valued, s)
			a.sharedWritten(&r, s)
			if s.references.anyNarrower() {
				s.slotWritten(r.slot)
			}
			a.noteOwnWrite(r.name, s)
			changed, a.itemsWritten = true, a.itemsWritten || len(r.keys) > 0
		case stored.typ.IsNil():
			s.ownReferences().drop(i)
			continue
		case r.maybe && a.noNews(r, stored):
			if r.moved {
				a.followMoved(&r, s)
			}
		case stored != r.stored:
			a.sweptThrough(&r, stored.typ)
			a.sharedWritten(&r, s)
			a.writeBack(i, &r, a.readThrough(&r, stored, held.valued), stored, s)
			a.keepApart(&r, held.valued, s)
			s.doubtBeneath(r.name)
			changed = true
		}
		r.maybe, r.moved = r.maybe || !a.slotHeld(r.slot, s), false
		held, _ = s.get(r.name)
		r.written, r.stored = held.valued, a.slotValue(r.slot, s)
		a.noteReference(i, r, s)
		a.synced = append(a.synced, int32(i))
		places = a.unsettledAfter(places, at, s)
		if made {
			s.noteMade(i, before)
		}
	}
	return changed
}

// writeBack lets a variable hold what the slot of a reference to it was found to hold. Where it
// may have held that before, nothing of it changes, and the other slots that it may refer to
// take what was stored.
func (a *Analyzer) writeBack(at int, r *slotReference, now, stored valued, s *scope) {
	held, _ := s.get(r.name)
	s.assignCell(r.name, now)
	if held.valued != now || !r.maybe {
		return
	}
	var few [aliasBuffer]int
	places := few[:0]
	for i, o := range s.references.named(s.vars.names.find(r.name)) {
		if i != at && o.maybe && !o.dropped && !o.stored.unknown() && o.stored != stored && !r.excludes(o) && !r.nests(o.slot) {
			places = append(places, i)
		}
	}
	for _, i := range places {
		a.mayTake(i, stored, s)
	}
}

// mayTake lets a slot that a variable may refer to hold what was stored in another one, unless it
// is known to or nothing is known of it.
func (a *Analyzer) mayTake(at int, stored valued, s *scope) {
	r := *s.references.at(at)
	if holds := a.slotValue(r.slot, s); holds.unknown() || holds.with(stored, a.either) == holds {
		return
	}
	a.fill(r, stored, s)
	a.sharedWritten(&r, s)
	r.stored = a.slotValue(r.slot, s)
	a.noteReference(at, r, s)
	s.ownReferences().narrowed(at)
}

// readThrough gives what a variable holds after something is written to the slot it
// refers to.
func (a *Analyzer) readThrough(r *slotReference, stored, held valued) valued {
	if r.deep {
		return documented(a.arena.ExplicitMixed())
	}
	if isUnknown(stored.typ) && !r.declared.IsNil() {
		if meant := a.meantForSlot(r); !isUnknown(meant.typ) {
			stored = meant
		}
	}
	if r.maybe || !r.fixed() {
		return stored.with(held, a.either)
	}
	return stored
}

// excludes tells whether a variable that refers to one slot does not refer to the
// other, as they were given to it by different assignments. A slot that was given
// the variable goes with any.
func (r *slotReference) excludes(o *slotReference) bool {
	return r.from != 0 && o.from != 0 && r.from != o.from
}

// keepApart leaves what a write to the slot of a reference made of its variable
// out of the slots the variable refers to instead, if it does.
func (a *Analyzer) keepApart(r *slotReference, before valued, s *scope) {
	if r.maybe && r.from != 0 {
		a.keepOut(r.name, before, r.excludes, s)
	}
}

// keepOut leaves what a variable was made to hold out of the slots that it may refer to
// instead. Those that have yet to take what it held before take that.
func (a *Analyzer) keepOut(name string, before valued, apart func(o *slotReference) bool, s *scope) {
	held, ok := s.get(name)
	if !ok {
		return
	}
	var few [aliasBuffer]int
	places := few[:0]
	for i, o := range s.references.named(s.vars.names.find(name)) {
		if apart(o) {
			places = append(places, i)
		}
	}
	for _, i := range places {
		r := *s.references.at(i)
		if (r.owed || r.written != before) && !r.loose && (!r.existing || held.bound != boundByForeach) {
			a.fill(r, before, s)
			r.stored = a.slotValue(r.slot, s)
		}
		r.written = held.valued
		a.noteReference(i, r, s)
		s.ownReferences().narrowed(i)
	}
}

// keepFromVariables leaves what a write to a property of an object that is not known made of a
// variable out of the variables that it refers to instead, if it does.
func (a *Analyzer) keepFromVariables(name string, before valued, s *scope) {
	if property, member := s.get(memberKey + name); !member || property.typ.Kind() != types.KindStringLit {
		return
	}
	a.keepOut(name, before, func(r *slotReference) bool { return r.root == token.TextNone }, s)
}

// noNews tells whether what the slot of a reference that may refer to it holds
// now is no write: another object took the place of the one it was in, or a test
// narrowed it. The reference holds what it held then.
func (a *Analyzer) noNews(r slotReference, stored valued) bool {
	return r.moved || !r.property.IsNil() && r.stored != (valued{}) && a.check.Contains(r.stored.typ, stored.typ)
}

// noteOwnWrite notes that what was written to the slots a variable refers to is
// what it holds itself.
func (a *Analyzer) noteOwnWrite(name string, s *scope) {
	for i, r := range s.references.named(s.vars.names.find(name)) {
		if r.stored == (valued{}) {
			stored := a.slotValue(r.slot, s)
			own := s.ownReferences()
			own.at(i).stored = stored
			own.narrowed(i)
		}
	}
}

// noteReference notes what following a reference made of it. Writing to its own
// slot leaves it as certain as it was.
func (a *Analyzer) noteReference(at int, r slotReference, s *scope) {
	held := s.references.at(at)
	wide := !r.loose && !r.stored.typ.IsNil() && !r.moved && a.readThrough(&r, r.stored, r.written) == r.written && a.readsAsNoted(&r, s)
	if held.maybe == r.maybe && held.moved == r.moved && held.written == r.written && held.stored == r.stored && held.nulled == r.nulled && !held.owed && wide == (held.narrow == noReference) {
		return
	}
	own := s.ownReferences()
	held = own.at(at)
	held.maybe, held.moved, held.written, held.stored, held.nulled, held.owed = r.maybe, r.moved, r.written, r.stored, r.nulled, false
	if wide {
		own.widened(at)
	} else {
		own.narrowed(at)
	}
	if held.toCertainItem() && held.property.IsNil() {
		own.variable(s.vars.names.find(held.variable)).items = true
	}
}

// readsAsNoted tells whether the slot of a reference read as is noted of what holds
// it when the reference was followed.
func (a *Analyzer) readsAsNoted(r *slotReference, s *scope) bool {
	container, _ := a.slotContainer(r.slot, s)
	return len(r.keys) == 0 || container.each(a.readAlike) == s.references.variable(s.vars.names.find(r.base())).read
}

// nulledAt tells whether a variable holds no null but that of the slot that the
// reference at a place made, or none where it does not refer to it.
func (a *Analyzer) nulledAt(at int, name string, s *scope) bool {
	if at != missing && s.references.at(at).nulled {
		return true
	}
	held, ok := s.get(name)
	return !ok || !a.holdsNull(held.typ)
}

func (a *Analyzer) holdsNull(t types.Type) bool {
	return !t.IsNil() && !types.Equal(a.nonNull(t), t)
}

func (s *scope) doubtBeneath(variable string) {
	for i, r := range s.references.within(s.vars.names.find(variable)) {
		if !r.maybe {
			s.ownReferences().doubt(i)
		}
	}
}

func (a *Analyzer) holderOf(at slot, s *scope) types.Type {
	container, _ := a.slotContainer(at, s)
	return container.typ
}

func (a *Analyzer) rearrangedReferences(s *scope) {
	if s.references == nil || a.peeking() {
		return
	}
	s.noteTouched((*scope).noteChanged)
	places := append(a.takePlaces(), s.references.pending...)
	defer func() { a.syncing = places }()
	for _, number := range s.references.changed {
		if v := s.references.variable(int(number)); v.within.first != noReference && a.holderOf(s.references.at(int(v.within.first-1)).slot, s) != v.holder {
			places = s.ownReferences().toRearrange(places, int(number))
		}
	}
	for _, at := range places {
		r := s.references.at(int(at))
		if r.dropped || len(r.keys) == 0 || a.holderOf(r.slot, s) == s.references.variable(s.vars.names.find(r.base())).holder {
			continue
		}
		moved := *r
		moved.keys = slices.Clone(r.keys)
		moved.keys[0] = a.arena.ArrayKey()
		own := s.ownReferences()
		if same := s.findReference(moved); same != missing && same != int(at) {
			own.doubt(same)
			own.pending = append(own.pending, int32(same))
			own.drop(int(at))
			continue
		}
		r = own.at(int(at))
		s.leaveSlots(int(at), r.slot)
		r.keys, r.path = moved.keys, token.TextNone
		own.doubt(int(at))
		own.pending = append(own.pending, at)
		s.enterSlots(int(at), r.slot)
	}
}

func (a *Analyzer) slotHeld(at slot, s *scope) bool {
	t := a.holderOf(at, s)
	for _, key := range at.keys {
		if t.IsNil() || literalKey(key) && a.allOf(t, isShape) && a.offsetPresence(t, key) != present {
			return false
		}
		t = a.keptAt(t, key)
	}
	return true
}

func (a *Analyzer) storeReferences(as ast.Assign, s *scope) {
	if destructures(as.Target()) {
		a.referToParts(as.Target(), a.referencedSlots(token.TextNone, as.Value(), s), s)
		a.copyParts(as.Target(), a.itemsGiven(as.Value(), s), s)
		return
	}
	byRef := as.ByRef() && as.Target().Kind() != ast.KindVariable
	if source, ok := a.stateKey(cloned(as.Value())); ok && s.references.live() > 0 && as.Value().Kind() == ast.KindClone {
		a.objectShared(source, s)
	}
	if makesObject(as.Value()) && s.references.live() > 0 {
		if key, ok := a.stateKey(as.Target()); ok {
			a.replaceObject(key, s)
		}
	}
	array, literal := ast.As[ast.Array](as.Value())
	if a.peeking() || s.references.live() == 0 && !byRef && (!literal || !holdsReference(array.Items())) {
		return
	}
	placed := a.referencedSlots(token.TextNone, as.Target(), s)
	if len(placed) != 1 {
		return
	}
	at := placed[0]
	if as.Target().Kind() != ast.KindVariable {
		s.replaceBeneath(at.slot, byRef)
	}
	if byRef {
		a.referTo(as.Value(), at, s)
		return
	}
	a.referWithin(as.Value(), at, s)
}

// referToParts makes what an array is destructured to by reference refer to the
// parts of it.
func (a *Analyzer) referToParts(target ast.Expr, from []slotReference, s *scope) {
	if a.peeking() || len(from) == 0 || !takesParts(target) {
		return
	}
	for i, item := range codex.Destructured(target).All() {
		if item.IsNil() {
			continue
		}
		key := a.arena.IntLit(int64(i))
		if !item.Key().IsNil() {
			key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
		}
		parts := slices.Clone(from)
		for i := range parts {
			parts[i].slot, parts[i].path = from[i].within(key), token.TextNone
		}
		v, ok := ast.As[ast.Variable](item.Value())
		switch {
		case !item.ByRef():
			a.referToParts(item.Value(), parts, s)
		case ok:
			for i := range parts {
				parts[i].name = ast.VariableName(a.src.Text, v)
			}
			a.refer(parts, s)
		default:
			for _, part := range parts {
				a.referTo(item.Value(), part, s)
			}
		}
	}
}

// takesParts tells whether destructuring to the target takes references.
func takesParts(target ast.Expr) bool {
	for _, item := range codex.Destructured(target).All() {
		if !item.IsNil() && (item.ByRef() || takesParts(item.Value())) {
			return true
		}
	}
	return false
}

// detachParts ends what the variables referred to that are about to refer to
// parts of an array.
func (a *Analyzer) detachParts(target ast.Expr, s *scope) {
	for _, item := range codex.Destructured(target).All() {
		if item.IsNil() {
			continue
		}
		if v, ok := ast.As[ast.Variable](item.Value()); ok && item.ByRef() {
			s.detach(ast.VariableName(a.src.Text, v))
		}
		a.detachParts(item.Value(), s)
	}
}

func (s *scope) replaceBeneath(at slot, itself bool) {
	if itself && len(at.keys) == 0 {
		s.referred.found = s.whole(s.referred.found[:0], at.base())
		for _, i := range s.referred.found {
			s.ownReferences().drop(int(i))
		}
	}
	for _, i := range s.beneath(at) {
		switch at.covers(s.references.at(int(i)).slot, itself) {
		case present:
			s.ownReferences().drop(int(i))
		case maybePresent:
			s.ownReferences().doubt(int(i))
		}
	}
}

func (x slot) covers(y slot, itself bool) presence {
	if x.variable != y.variable || x.root != y.root || len(x.keys) > len(y.keys) || !itself && len(x.keys) == len(y.keys) {
		return absent
	}
	covered := present
	for i, key := range x.keys {
		switch {
		case key.IsNil():
			return absent
		case !literalKey(key) || !literalKey(y.keys[i]):
			covered = maybePresent
		case !types.Equal(key, y.keys[i]):
			return absent
		}
	}
	return covered
}

func (a *Analyzer) referTo(source ast.Expr, at slotReference, s *scope) {
	if v, ok := ast.As[ast.Variable](source); ok {
		at.name = ast.VariableName(a.src.Text, v)
		a.register(at, s)
		return
	}
	cell := sharedCellAt(source.Span())
	at = at.settled(a.arena.Int())
	slots := a.referencedSlots(cell, source, s)
	if len(slots) == 0 {
		a.fill(at, documented(a.arena.Mixed(types.MixedAny)), s)
		return
	}
	s.detach(cell)
	s.assignCell(cell, a.quietly(source, s))
	a.refer(slots, s)
	held, _ := s.get(cell)
	a.fill(at, held.valued, s)
	at.name = cell
	a.register(at, s)
}

func sharedCellAt(at ast.Span) string {
	return sharedCellKey + strconv.FormatUint(uint64(at.Start), decimalBase)
}

func isSharedCellKey(name string) bool { return strings.HasPrefix(name, sharedCellKey) }

func (s *scope) assignCell(name string, value valued) {
	if isSharedCellKey(name) {
		s.rewritePath(name, value)
		return
	}
	s.renew(name, value)
}

func (a *Analyzer) referWithin(value ast.Expr, at slotReference, s *scope) {
	array, ok := ast.As[ast.Array](value)
	if !ok {
		a.copyReferences(value, at, s)
		return
	}
	var keys autoKeys
	for i, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		key := a.arena.Int()
		switch {
		case item.Unpack():
			keys.most++
			a.spreadReferences(item.Value(), i == array.Items().Len()-1, at, s)
			continue
		case !item.Key().IsNil():
			key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
			if key.Kind() == types.KindIntLit {
				keys.taken(key.IntValue())
			}
		case keys.least == keys.most:
			key = a.arena.IntLit(keys.most)
			keys.taken(keys.most)
		}
		inner := at
		inner.slot, inner.path = at.within(key), token.TextNone
		if item.ByRef() {
			a.referTo(item.Value(), inner, s)
			continue
		}
		a.referWithin(item.Value(), inner, s)
	}
}

// spreadReferences makes what refers into an array refer into one that takes its items. The
// keys that are texts stay as they are, and items that come later may replace theirs.
func (a *Analyzer) spreadReferences(value ast.Expr, last bool, at slotReference, s *scope) {
	given := a.itemsGiven(value, s)
	loose := given.loose
	if given.placed {
		at.maybe = at.maybe || !last
		for _, r := range a.referencesInside(given.from, s) {
			if r.keys[len(given.from.keys)].Kind() == types.KindStringLit {
				a.copyReference(r, given.from, at, s)
			} else {
				loose = append(loose, r)
			}
		}
	}
	a.referLoosely(loose, at, s)
}

// combineReferences makes what refers into the arrays that + or array_merge() put together
// refer into the result, and tells whether the value is such a one.
func (a *Analyzer) combineReferences(value ast.Expr, at slotReference, s *scope) bool {
	if b, ok := ast.As[ast.Binary](value); ok && b.Op() == token.Plus {
		a.referWithin(b.Left(), at, s)
		at.maybe = true
		a.referWithin(b.Right(), at, s)
		return true
	}
	name, args, ok := a.calledFunction(value)
	if !ok || name != functionArrayMerge {
		return false
	}
	given := args.Args()
	for i, arg := range given.All() {
		if arg.Unpack() {
			a.referLoosely(a.referencesGiven(arg.Value(), s), at, s)
			continue
		}
		a.spreadReferences(arg.Value(), i == given.Len()-1, at, s)
	}
	return true
}

func (a *Analyzer) copyReferences(value ast.Expr, at slotReference, s *scope) {
	if s.references.live() == 0 {
		return
	}
	eachCarried(value, !at.maybe, func(carried ast.Expr, certain bool) {
		to := at
		to.maybe = !certain
		if a.combineReferences(carried, to, s) {
			return
		}
		if carried.ID() != value.ID() && carried.Kind() == ast.KindArray {
			a.referWithin(carried, to, s)
			return
		}
		copied := a.referencedSlots(token.TextNone, carried, s)
		if len(copied) != 1 {
			a.referReturned(carried, to, s)
			return
		}
		a.copySlot(copied[0].slot, to, s)
	})
}

// copySlot makes what refers into one slot refer to the same place in a copy of it.
func (a *Analyzer) copySlot(from slot, at slotReference, s *scope) {
	for _, r := range a.referencesInside(from, s) {
		a.copyReference(r, from, at, s)
	}
}

func (a *Analyzer) copyReference(r slotReference, from slot, at slotReference, s *scope) {
	keys := append(slices.Clip(at.keys), r.keys[len(from.keys):]...)
	r.slot, r.keys, r.maybe = at.slot, keys, r.maybe || at.maybe
	r.path = token.TextNone
	a.register(r, s)
}

// referencesInside gives the references to what is in a slot, which are doubtful where
// they may be to what is in another one.
func (a *Analyzer) referencesInside(from slot, s *scope) []slotReference {
	var inside []slotReference
	for _, i := range s.insideOf(from) {
		r := s.references.at(int(i))
		if covered := from.covers(r.slot, false); covered != absent {
			inside = append(inside, *r)
			inside[len(inside)-1].maybe = r.maybe || covered == maybePresent
		}
	}
	return inside
}

// bounded gives a reference that is followed no further down than keys are.
func (r slotReference) bounded() slotReference {
	if len(r.keys) > slotDepthLimit || r.maybe && len(r.keys) == slotDepthLimit {
		r.keys, r.known = r.keys[:slotDepthLimit], min(r.known, slotDepthLimit)
		r.deep, r.maybe, r.nulled, r.path = true, true, false, token.TextNone
	}
	return r
}

func (r slotReference) settled(appended types.Type) slotReference {
	r.keys, r.beyond = slices.Clone(r.keys), slices.Clone(r.beyond)
	for _, keys := range [...][]types.Type{r.keys, r.beyond} {
		for i, key := range keys {
			if key.IsNil() {
				keys[i] = appended
			}
		}
	}
	return r
}

// register notes a reference and gives its place, or missing where nothing is
// noted.
func (a *Analyzer) register(r slotReference, s *scope) int {
	r = r.bounded()
	held, ok := s.get(r.name)
	if !ok || r.name == r.variable || r.property.IsNil() && s.find(r.variable) < 0 {
		return missing
	}
	r = r.settled(a.arena.Int())
	if r.deep {
		a.fill(r, held.valued, s)
	}
	r.written, r.stored = held.valued, a.slotValue(r.slot, s)
	at := s.findReference(r)
	if at != missing && !r.loose && s.references.at(at).loose {
		s.ownReferences().at(at).loose = false
	}
	if at == missing {
		at = len(s.ownReferences().refs)
		if !r.property.IsNil() {
			r.declared = a.targetPropertyType(r.property, s)
		}
		s.addReference(r)
		s.references.variable(s.vars.names.find(r.base())).holder = a.holderOf(r.slot, s)
	}
	return at
}

func (at slot) fixed() bool {
	return !slices.ContainsFunc(at.keys, func(key types.Type) bool { return !literalKey(key) })
}

func (a *Analyzer) joinReferences(dst, src *scope) {
	joinInto := func(into, from *scope) {
		for _, v := range from.vars.among(a.unjoined, anyVariable) {
			if v.alias == 0 || v.path {
				continue
			}
			i := into.find(v.name)
			if i < 0 || into.vars.at(i).alias == v.alias {
				continue
			}
			for _, r := range from.slotsOf(v.name) {
				if len(r.keys) == 0 && r.property.IsNil() && from.findReference(r) == missing {
					r.maybe, r.written, r.from = true, v.valued, -int32(v.alias)
					r.stored = a.slotValue(r.slot, from)
					from.addReference(r)
				}
			}
		}
	}
	joinInto(dst, src)
	joinInto(src, dst)
	if dst.references == src.references {
		return
	}
	for i, r := range dst.references.all() {
		at := src.findReference(*r)
		if !r.maybe && (at == missing || src.references.at(at).maybe) {
			dst.ownReferences().doubt(i)
		}
		from := r.from
		if at == missing {
			from = dst.givenBy(r)
		} else if other := src.references.at(at); other.from != from {
			if from = dst.givenBy(r); from != src.givenBy(other) {
				from = 0
			}
		}
		if from != r.from {
			dst.ownReferences().at(i).from = from
		}
		if r.nulled && !a.nulledAt(at, r.name, src) {
			dst.ownReferences().at(i).nulled = false
		}
	}
	for _, r := range src.references.all() {
		if dst.findReference(*r) == missing {
			added := *r
			added.maybe, added.nulled, added.from = true, r.nulled && a.nulledAt(missing, r.name, dst), src.givenBy(r)
			dst.addReference(added)
		}
	}
}

// givenBy tells which assignment made a variable refer to a slot, once another branch may have
// made it refer to one instead. It is not known where the variable refers to others as well.
func (s *scope) givenBy(r *slotReference) int32 {
	if r.from != 0 {
		return r.from
	}
	if v, ok := s.get(r.name); !ok || v.alias != 0 {
		return 0
	}
	places := 0
	for range s.references.named(s.vars.names.find(r.name)) {
		places++
	}
	if places > 1 {
		return 0
	}
	return int32(s.vars.names.find(r.base())) + 1
}

// settleReferences notes what the references of joined scopes hold, without
// following what changed. They stay pending.
func (a *Analyzer) settleReferences(s *scope) {
	if s.references == nil {
		return
	}
	places := a.unsettledReferences(a.takePlaces(), s)
	defer func() { a.syncing = places }()
	for _, i := range places {
		if r := *s.references.at(int(i)); !r.dropped {
			held, _ := s.get(r.name)
			r.written, r.stored = held.valued, a.slotValue(r.slot, s)
			a.noteReference(int(i), r, s)
		}
	}
}

func sameReferences(x, y *scope) bool {
	if x.references == y.references {
		return true
	}
	if x.references.live() != y.references.live() {
		return false
	}
	for _, r := range x.references.all() {
		if at := y.findReference(*r); at == missing || y.references.at(at).maybe != r.maybe {
			return false
		}
	}
	return true
}

func (a *Analyzer) followChanges(e ast.Expr, s *scope) {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		a.rearrangedReferences(s)
	case ast.KindAssign, ast.KindPostfix, ast.KindUnary:
	default:
		return
	}
	a.followReferences(s)
}

// refersToItself tells whether what is assigned by reference is the target.
func (a *Analyzer) refersToItself(as ast.Assign) bool {
	if !as.ByRef() {
		return false
	}
	if name, variable := a.referenceTarget(as); variable {
		source, ok := ast.As[ast.Variable](as.Value())
		return ok && ast.VariableName(a.src.Text, source) == name
	}
	target, ok := a.pathOf(as.Target())
	source, known := a.pathOf(as.Value())
	return ok && known && target == source
}

func (a *Analyzer) referenceTarget(as ast.Assign) (string, bool) {
	if !as.ByRef() {
		return token.TextNone, false
	}
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		return token.TextNone, false
	}
	return ast.VariableName(a.src.Text, v), true
}
