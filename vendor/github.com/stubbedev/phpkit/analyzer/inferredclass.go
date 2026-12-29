package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	inferredClassBytes = 1 << 17
	valueSlot          = 0
	firstParamSlot     = 1
)

// memberSlot is something of a private member that has one type for the whole
// class: what a property holds or a method returns, or what a parameter of the
// method is given.
type memberSlot struct {
	member codex.Member
	param  int
}

type slotValue struct {
	typ       types.Type
	overflows overflow
	doubted   bool
	missable  bool
}

// heldSlot is what a slot of a class holds, and how often that changed while the class was
// read again for others that rest on it.
type heldSlot struct {
	slotValue
	changes int
}

// inferredSlot is open when nothing is known of it, as it is unknown what it holds or as
// that may not be seen. It counts the passes that changed it, for what keeps growing to be
// widened and in the end given up, and how often it got deeper: each body of a pass
// can put what is there into one more array.
type inferredSlot struct {
	slotValue
	member  int
	open    bool
	unknown bool
	readers []int
	passes  int
	pass    int
	deeper  int
}

// classMember is a private member of the class that is read, or another method of
// which only the class itself is told what it returns: its slots, how many of its
// parameters nothing is known of, and the body it has.
type classMember struct {
	codex.Member
	first int
	slots int
	lacks int
	takes bool
	body  int
}

// memberSite is a place in the class that writes a property or calls a method. One
// of no member writes any property of an object.
type memberSite struct {
	member int
	file   *codex.File
	at     ast.Span
}

// classBody is a method of the class. It is wanted when it writes properties or calls
// methods that slots are of, or when the class is asked what it returns.
type classBody struct {
	in       Input
	look     codex.Lookup
	member   int
	wanted   bool
	returns  bool
	left     bool
	pass     int
	sites    []int
	due      bool
	underway bool
	skips    bool
}

type dueBody struct {
	body int
	pass int
}

// classReader finds the types of the private members of a class together, as
// what one holds depends on what the others do: it starts from nothing and reads
// the bodies again until none adds to what is known.
type classReader struct {
	a         *Analyzer
	class     codex.Class
	arena     *types.Arena
	slots     []inferredSlot
	members   []classMember
	numbers   map[codex.Member]int
	bodies    []classBody
	sites     map[memberSite]bool
	queue     []dueBody
	reading   int
	nested    int
	touched   []int
	refers    bool
	changed   bool
	conceded  int
	holdsBack bool
	pass      int
	visited   int
}

// inferredIn gives the type of a slot of a class to code in the scope of it.
func (a *Analyzer) inferredIn(k codex.Class, slot memberSlot) (slotValue, bool) {
	if r := a.inferred.reader; r != nil && r.class.Name() == k.Name() {
		return r.read(slot)
	}
	if a.twin.analysed() {
		a.refusedTwin = true
	}
	found := a.inferenceFor(neededInference{class: k})
	if found == nil {
		return slotValue{}, false
	}
	if found.unmade {
		return slotValue{typ: a.arena.Never()}, true
	}
	held, ok := found.slots[slot]
	return held.importedInto(a.arena), ok
}

// readsWhole tells whether it is certain that this code of the class runs and all
// of it can be read.
func (a *Analyzer) readsWhole(k codex.Class) bool {
	if !a.infersUndeclared() || k == (codex.Class{}) || k.Decl().Kind() == symbols.Trait || !a.cb.OnlyClass(k.Name()) {
		return false
	}
	for range k.Decl().Adaptations() {
		return false
	}
	size := k.Decl().Span().End - k.Decl().Span().Start
	for name := range k.Decl().Traits() {
		trait, ok := a.cb.Class(name)
		if !ok || trait.Decl().Kind() != symbols.Trait || !a.cb.OnlyClass(trait.Name()) {
			return false
		}
		for range trait.Decl().Traits() {
			return false
		}
		size += trait.Decl().Span().End - trait.Decl().Span().Start
	}
	for f := range a.classFiles(k) {
		if !a.readable(f) {
			return false
		}
	}
	return size <= inferredClassBytes
}

// classFiles gives the files that hold the code of a class of which every trait is
// known: its own and those of the traits.
// classFiles gives the file of a class, and then those of its traits.
func (a *Analyzer) classFiles(k codex.Class) iter.Seq[*codex.File] {
	return func(yield func(*codex.File) bool) {
		if !yield(k.Decl().File()) {
			return
		}
		for name := range k.Decl().Traits() {
			if trait, _ := a.cb.Class(name); !yield(trait.Decl().File()) {
				return
			}
		}
	}
}

func (a *Analyzer) classInputs(k codex.Class) []Input {
	var inputs []Input
	for f := range a.classFiles(k) {
		inputs = append(inputs, a.fileInput(f))
	}
	return inputs
}

func (s slotValue) importedInto(arena *types.Arena) slotValue {
	s.typ = arena.Import(s.typ)
	return s
}

// inferredSource notes of what is evaluated that it holds what was inferred.
func (a *Analyzer) inferredSource(held slotValue) {
	a.sources.overflows |= held.overflows
	a.sources.doubted = a.sources.doubted || held.doubted
	a.sources.missable = a.sources.missable || held.missable
	a.flow.doubts = a.flow.doubts || held.doubted
}

func (a *Analyzer) inferredProperty(look codex.Lookup) types.Type {
	k, ok := a.ownMember(look, codex.Class.Property)
	if !ok {
		return types.Type{}
	}
	held, ok := a.inferredIn(k, memberSlot{look.Member(), valueSlot})
	if !ok {
		return types.Type{}
	}
	a.inferredSource(held)
	return a.provenUnions(held.typ)
}

// returnedInClass gives what a method returns, and whether the class tells: else
// the body of the method is read on its own.
func (a *Analyzer) returnedInClass(d declared) (held slotValue, told bool) {
	returned := memberSlot{d.look.Member(), valueSlot}
	if r := a.inferred.reader; r != nil && inferredKeyOf(d).class == r.class.Name() && r.wants(returned.member) {
		held, _ = r.read(returned)
		return held, true
	}
	k, ok := a.ownMember(d.look, codex.Class.Method)
	if !ok {
		return slotValue{}, false
	}
	held, _ = a.inferredIn(k, returned)
	return held, true
}

// ownMember gives the class of the code that is read when the member is a
// private one of it.
func (a *Analyzer) ownMember(look codex.Lookup, find func(codex.Class, string) (codex.Lookup, bool)) (codex.Class, bool) {
	if !a.infersUndeclared() || look.Visibility() != symbols.Private || look.Member().Origin() != codex.Declared || !a.fn.inClass {
		return codex.Class{}, false
	}
	if own, ok := find(a.fn.class, look.Name()); !ok || own.Member() != look.Member() {
		return codex.Class{}, false
	}
	return a.fn.class, a.readsWhole(a.fn.class)
}

func (a *Analyzer) bindInferred(k codex.Class, look codex.Lookup, params []parameter, s *scope) {
	if !a.infersUndeclared() || !takesInferred(look) {
		return
	}
	for i := range params {
		if !undeclaredParam(params[i]) {
			continue
		}
		if !a.readsWhole(k) {
			return
		}
		if held, ok := a.inferredIn(k, memberSlot{look.Member(), firstParamSlot + i}); ok {
			s.set(params[i].name, documented(held.typ).overflowing(held.overflows).doubting(held.doubted).missing(held.missable))
			a.flow.doubts = a.flow.doubts || held.doubted
			s.bind(params[i].name, boundAs(params[i].flags))
		}
	}
}

func undeclaredParam(p parameter) bool {
	return p.typ.IsNil() && p.flags&(symbols.ByRef|symbols.Variadic) == 0
}

func takesInferred(look codex.Lookup) bool {
	m := look.Member()
	return look.Visibility() == symbols.Private && m.Origin() == codex.Declared && !strings.HasPrefix(m.Name(), token.TextMagicPrefix)
}

// inferClass reads the class, and adds what it holds to what is known before. What it could
// not see it holds back where that may be for want of what others give.
func (a *Analyzer) inferClass(k codex.Class, inputs []Input, before *inference) (gives *inference, holdsBack bool) {
	r := &classReader{a: a, class: k, arena: types.NewArena(), numbers: map[codex.Member]int{}, sites: map[memberSite]bool{}}
	r.collect()
	if len(r.slots) > 0 {
		r.collectOthers()
		r.scan(inputs)
		a.inferred.reader = r
		r.solve()
		a.inferred.reader = nil
	}
	a.inferred.shared.visited.Add(int64(r.visited))
	gives = r.gives(before)
	return gives, r.holdsBack
}

func (r *classReader) collect() {
	a := r.a
	for look := range r.class.OwnMembers() {
		m := look.Member()
		if look.Visibility() != symbols.Private || m.Origin() != codex.Declared {
			continue
		}
		switch m.Kind() {
		case symbols.Property:
			if m.Flags()&(symbols.Promoted|symbols.Abstract) == 0 && m.Stated()&codex.HookedProperty == 0 && a.memberType(look).IsNil() {
				r.add(m, false, nil)
			}
		case symbols.Method:
			if m.Flags()&symbols.Abstract != 0 || !takesInferred(look) {
				continue
			}
			returned := a.memberType(look)
			params, declared := a.lookupParams(r.class, look), !returned.IsNil() && !a.leavesItemsUntold(look, returned)
			if !declared || slices.ContainsFunc(params, undeclaredParam) {
				r.add(m, declared, params)
			}
		}
	}
}

// collectOthers adds the methods that are not private, as code of the class calls
// them too.
func (r *classReader) collectOthers() {
	for look := range r.class.OwnMembers() {
		if m := look.Member(); m.Kind() == symbols.Method && m.Origin() == codex.Declared && m.Flags()&symbols.Abstract == 0 &&
			r.numberOf(m) == missing && r.a.memberType(look).IsNil() {
			r.add(m, false, nil)
		}
	}
}

// add takes a member with a slot for its value and one for each parameter. Those
// that declare a type stay as open as what nothing is found out about.
func (r *classReader) add(m codex.Member, declared bool, params []parameter) {
	number := len(r.members)
	added := classMember{Member: m, first: len(r.slots), slots: firstParamSlot + len(params), body: missing}
	r.slots = append(r.slots, inferredSlot{member: number, open: declared})
	for _, p := range params {
		undeclared := undeclaredParam(p)
		if undeclared {
			added.takes = true
			added.lacks++
		}
		r.slots = append(r.slots, inferredSlot{member: number, open: !undeclared})
	}
	r.members = append(r.members, added)
	r.numbers[m] = number
}

func (r *classReader) numberOf(m codex.Member) int {
	if number, ok := r.numbers[m]; ok {
		return number
	}
	return missing
}

// wants has the body of a method read from now on, if it is one of those the class
// tells about.
func (r *classReader) wants(m codex.Member) bool {
	number := r.numberOf(m)
	if number == missing || r.members[number].body == missing {
		return false
	}
	b := &r.bodies[r.members[number].body]
	if b.returns {
		return true
	}
	if b.returns = true; !b.wanted || b.left {
		b.wanted = true
		r.enqueue(r.members[number].body)
	}
	return true
}

func (r *classReader) wanted(m *classMember) bool {
	return m.body != missing && r.bodies[m.body].wanted
}

func (r *classReader) slot(at int) *inferredSlot {
	r.visited++
	return &r.slots[at]
}

func (r *classReader) read(slot memberSlot) (slotValue, bool) {
	number := r.numberOf(slot.member)
	if number == missing {
		return slotValue{}, false
	}
	m := &r.members[number]
	s := r.slot(m.first + slot.param)
	if !s.open && m.Kind() == symbols.Method && slot.param == valueSlot {
		r.follow(m.body)
	}
	switch {
	case s.open:
		return slotValue{}, false
	case len(s.readers) == 0 || s.readers[len(s.readers)-1] != r.reading:
		s.readers = append(s.readers, r.reading)
	}
	if s.typ.IsNil() {
		return slotValue{typ: r.a.arena.Never()}, true
	}
	return s.importedInto(r.a.arena), true
}

// follow reads the body of a method that is called before its turn, for the code
// after the call to know what it returns.
func (r *classReader) follow(i int) {
	if i == missing || r.a.inferred.stopped() || !r.bodies[i].due || r.bodies[i].pass == r.pass || r.bodies[i].underway || r.nested == inferredNesting {
		return
	}
	outer, reading := r.a, r.reading
	r.nested++
	r.a = outer.inferred.shared.borrow(outer)
	r.a.inferred = outer.inferred.within(r)
	resume := outer.notingIn(r.bodies[i].in.Asks)
	r.evaluate(i)
	resume()
	outer.inferred.shared.giveBack(r.a)
	r.nested--
	r.a, r.reading = outer, reading
}

// change has the bodies read again that have read the slot. They note that anew
// when they do.
func (r *classReader) change(at int, first bool) {
	r.changed = true
	s := &r.slots[at]
	m := &r.members[s.member]
	if first && at != m.first {
		if m.lacks--; m.body != missing {
			r.enqueue(m.body)
		}
	}
	readers := s.readers
	s.readers = readers[:0]
	for _, body := range readers {
		r.visited++
		r.enqueue(body)
	}
}

// enqueue has a body read once it is wanted and all its parameters are given.
func (r *classReader) enqueue(body int) {
	if b := &r.bodies[body]; b.wanted && !b.due && (b.member == missing || r.members[b.member].lacks == 0) {
		b.due = true
		r.queue = append(r.queue, dueBody{body, r.pass + 1})
	}
}

func (r *classReader) opens(at int) {
	if s := r.slot(at); !s.open {
		s.open = true
		r.change(at, s.typ.IsNil())
	}
}

func (r *classReader) openParams(member int) {
	m := &r.members[member]
	for at := m.first + firstParamSlot; at < m.first+m.slots; at++ {
		r.opens(at)
	}
}

// openSite gives up what a place that writes or calls the member decides.
func (r *classReader) openSite(member int) {
	if m := &r.members[member]; m.Kind() == symbols.Property {
		r.opens(m.first)
		return
	}
	r.openParams(member)
}

func (r *classReader) openAll(kind symbols.MemberKind) {
	for i := range r.members {
		if r.members[i].Kind() == kind {
			r.openSite(i)
		}
	}
}

func (r *classReader) openEverything() {
	r.openAll(symbols.Property)
	r.openAll(symbols.Method)
}

func (r *classReader) join(at int, value valued) {
	a, s := r.a, r.slot(at)
	if s.open || value.typ.Kind() == types.KindNever && !value.typ.IsNil() {
		return
	}
	passes := s.passes
	if s.pass != r.pass {
		passes++
	}
	if isUnknown(value.typ) || passes > inferredRounds {
		s.unknown = passes <= inferredRounds
		r.opens(at)
		return
	}
	before := a.arena.Never()
	if !s.typ.IsNil() {
		before = a.arena.Import(s.typ)
	}
	t := a.grown(before, value.typ, passes)
	if depth, deeper := deepened(before, t); deeper {
		if s.deeper++; s.deeper > preciseRounds {
			t = a.arena.Flattened(t, depth)
		}
	}
	overflows, doubted, missable := s.overflows|value.overflows&overflowsTyped, s.doubted || value.doubted, s.missable || value.missable
	if at == r.members[s.member].first && r.members[s.member].Kind() == symbols.Method && onlyBool(before, value.typ) {
		t, doubted = value.typ, true
	}
	switch {
	case isUnknown(t):
		s.unknown = true
		r.opens(at)
	case s.typ.IsNil() || !types.Equal(before, t) || overflows != s.overflows || doubted != s.doubted || missable != s.missable:
		first := s.typ.IsNil()
		s.slotValue = slotValue{typ: r.arena.Import(t), overflows: overflows, doubted: doubted, missable: missable}
		s.passes, s.pass = passes, r.pass
		r.change(at, first)
	}
}

func (r *classReader) solve() {
	for i := range r.bodies {
		r.enqueue(i)
	}
	for r.settle(); !r.a.inferred.stopped() && r.concede(); r.settle() {
	}
}

func (r *classReader) settle() {
	for len(r.queue) > 0 && !r.a.inferred.stopped() {
		due := r.queue[0]
		r.queue = r.queue[1:]
		if r.bodies[due.body].due {
			r.pass = due.pass
			r.evaluate(due.body)
		}
	}
}

// tells whether the body can still tell something: what it returns, or what a member
// it writes or calls is given.
func (r *classReader) tells(b *classBody) bool {
	return b.returns && !r.slot(r.members[b.member].first).open || slices.ContainsFunc(b.sites, r.undecided)
}

func (r *classReader) undecided(member int) bool {
	if member == missing {
		return slices.ContainsFunc(r.members, func(m classMember) bool { return m.Kind() == symbols.Property && !r.slot(m.first).open })
	}
	m := &r.members[member]
	at := m.first
	if m.Kind() == symbols.Method {
		at += firstParamSlot
	}
	for ; at < m.first+m.slots; at++ {
		if !r.slot(at).open {
			return true
		}
	}
	return false
}

func (r *classReader) evaluate(i int) {
	b := &r.bodies[i]
	b.due, b.left = false, !r.tells(b)
	if b.left {
		return
	}
	r.visited++
	r.reading, b.pass, b.underway, b.skips = i, r.pass, true, false
	r.a.arena.Reset()
	r.a.begin(b.in)
	returned, ok := r.a.returnedFrom(declared{member: b.look.Member(), look: b.look, class: r.class, name: b.look.Name(), kind: MethodCall, ok: true, exact: true})
	switch {
	case b.member == missing:
	case !ok:
		r.opens(r.members[b.member].first)
	default:
		r.join(r.members[b.member].first, returned)
	}
	b.underway = false
}

// concede gives up what the bodies did not tell: parameters no call was found
// for, members written or called where reading them did not get to, and what
// holds nothing yet and may be filled in ways that are not seen.
func (r *classReader) concede() bool {
	for ; r.conceded < len(r.bodies); r.conceded++ {
		if b := &r.bodies[r.conceded]; b.wanted && b.member != missing && r.members[b.member].lacks > 0 {
			if r.a.inferred.reading.uncertain() && r.called(b.member) {
				r.holdsBack = true
				continue
			}
			r.openLacking(b.member)
			return true
		}
	}
	r.changed = false
	if r.a.inferred.reading.uncertain() {
		r.holdsBack = r.holdsBack || r.guesses()
		return false
	}
	for i := range r.bodies {
		if b := &r.bodies[i]; b.skips && b.member != missing {
			r.opens(r.members[b.member].first)
		}
	}
	for _, member := range r.unseen() {
		if member == missing {
			r.openAll(symbols.Property)
		} else {
			r.openSite(member)
		}
	}
	for i := range r.slots {
		if r.tellsNothing(i) {
			r.opens(i)
		}
	}
	return r.changed
}

// guesses tells whether there is something to give up as it was not seen.
func (r *classReader) guesses() bool {
	for i := range r.bodies {
		if b := &r.bodies[i]; b.skips && b.member != missing {
			return true
		}
	}
	for i := range r.slots {
		if r.tellsNothing(i) {
			return true
		}
	}
	return len(r.unseen()) > 0
}

// called tells whether the class has a call of the method.
func (r *classReader) called(member int) bool {
	for site := range r.sites {
		if site.member == member {
			return true
		}
	}
	return false
}

// tellsNothing tells whether a slot holds only what it may have been given before it
// was filled.
func (r *classReader) tellsNothing(at int) bool {
	s := r.slot(at)
	m := &r.members[s.member]
	return !s.open && !s.typ.IsNil() && (at != m.first || m.Kind() == symbols.Property) && r.a.allOf(s.typ, tellsNothing)
}

// unseen gives the members of the sites that reading the bodies did not get to.
func (r *classReader) unseen() []int {
	var members []int
	for site, seen := range r.sites {
		if !seen {
			members = append(members, site.member)
		}
	}
	slices.Sort(members)
	return slices.Compact(members)
}

func (r *classReader) openLacking(member int) {
	m := &r.members[member]
	for at := m.first + firstParamSlot; at < m.first+m.slots; at++ {
		if r.slot(at).typ.IsNil() {
			r.opens(at)
		}
	}
}

func tellsNothing(t types.Type) bool { return isNull(t) || types.IsEmptyShape(t) }

// gives adds what the slots hold to what was known before.
func (r *classReader) gives(before *inference) *inference {
	gives := &inference{slots: make(map[memberSlot]heldSlot, len(r.slots))}
	kept := types.NewArena()
	same := !before.unmade
	for i := range r.slots {
		m := &r.members[r.slots[i].member]
		slot := memberSlot{m.Member, i - m.first}
		known, was := before.slots[slot]
		if !was && !before.unmade {
			continue
		}
		found, holds := r.held(i)
		if holds {
			found, holds = r.added(known, found)
		}
		if !holds {
			same = false
			continue
		}
		same = same && found.changes == known.changes
		found.slotValue = found.importedInto(kept)
		gives.slots[slot] = found
	}
	if same {
		return before
	}
	kept.Freeze()
	return gives
}

func (r *classReader) held(at int) (heldSlot, bool) {
	s := r.slot(at)
	m := &r.members[s.member]
	switch {
	case m.Visibility() != symbols.Private:
		return heldSlot{}, false
	case s.unknown && r.a.inferred.reading.uncertain():
		r.holdsBack = true
		return heldSlot{typ: r.a.arena.Never()}, true
	case s.open:
		return heldSlot{}, false
	case !s.typ.IsNil():
		return heldSlot{slotValue: s.slotValue}, true
	}
	returned := m.Kind() == symbols.Method && at == m.first
	return heldSlot{typ: r.a.arena.Never()}, returned && r.wanted(m) || !returned && r.holdsBack
}

// added adds what a slot is found to hold to what was known of it, unless that goes on
// changing.
func (r *classReader) added(known, found heldSlot) (heldSlot, bool) {
	if known.typ.IsNil() {
		return found, true
	}
	a := r.a
	before, change := a.arena.Import(known.typ), known.changes+1
	t := a.arena.Import(found.typ)
	switch {
	case t.Kind() == types.KindNever:
		t = before
	case before.Kind() != types.KindNever:
		t = a.grown(before, t, change)
	}
	overflows, doubted, missable := known.overflows|found.overflows, known.doubted || found.doubted, known.missable || found.missable
	if types.Equal(before, t) && overflows == known.overflows && doubted == known.doubted && missable == known.missable {
		return known, true
	}
	return heldSlot{slotValue{typ: t, overflows: overflows, doubted: doubted, missable: missable}, change}, settles(before, t, change)
}

// ofAnyObject gives a type as code sees it that works on another object of the class:
// what is of the same object there is of any here.
func (a *Analyzer) ofAnyObject(v valued) valued {
	v.typ = a.ofAnyCall(v.typ)
	return v
}

// ofAnyCall gives a type as another call sees it, which may be on another object and
// with other templates.
func (a *Analyzer) ofAnyCall(t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	return a.arena.Map(a.unwrapped(t), func(atom types.Type) (types.Type, bool) {
		switch {
		case isTemplate(atom):
			if bound := atom.Bound(); !bound.IsNil() && !types.HasTemplate(bound) {
				return bound, true
			}
			return a.arena.Mixed(types.MixedAny), true
		case isStaticObject(atom):
			return a.arena.Named(atom.Class(), types.Exact, slices.Collect(atom.Elems())...), true
		}
		return types.Type{}, false
	})
}

func (a *Analyzer) inferredAssigned(target ast.Expr, value valued, s *scope) {
	r := a.inferred.reader
	if r == nil || unreached(s) || a.observesClosures() {
		return
	}
	root := codex.OffsetsRemoved(target)
	at := r.propertyAt(root)
	if at == missing {
		return
	}
	if a.mayBelong(root, s) {
		if root.ID() != target.ID() {
			value = valued{}
			if a.pathHeldIn(root, s) {
				value = a.quietly(root, s)
			}
		}
		r.join(at, a.ofAnyObject(value))
	}
	r.saw(r.slots[at].member, target.Span())
}

// skipsReturn tells whether a return is not reached with what is known so far. While the
// static variables are inferred that says nothing, as more is known of them in the end.
func (a *Analyzer) skipsReturn(s *scope) bool {
	r := a.inferred.reader
	if r == nil || a.inClosure() || !unreached(s) {
		return false
	}
	r.bodies[r.reading].skips = r.bodies[r.reading].skips || len(s.watched.statics) == 0
	return true
}

func (r *classReader) saw(member int, at ast.Span) {
	if site := (memberSite{member, r.a.file, at}); !r.sites[site] {
		if _, known := r.sites[site]; known {
			r.sites[site] = true
		}
	}
}

// propertyAt finds the property that a fetch may be one of.
func (r *classReader) propertyAt(fetch ast.Expr) int {
	name, ok := fetchedName(fetch, r.a.src.Text)
	if !ok {
		return missing
	}
	return r.propertyNamed(name)
}

func (r *classReader) propertyNamed(name string) int {
	if look, ok := r.class.Property(name); ok {
		if number := r.numberOf(look.Member()); number != missing {
			return r.members[number].first
		}
	}
	return missing
}

// methodCalled finds the method of that name if calls of it tell what one of its
// parameters is given.
func (r *classReader) methodCalled(name string) int {
	if look, ok := r.class.Method(name); ok {
		if number := r.numberOf(look.Member()); number != missing && r.members[number].takes {
			return number
		}
	}
	return missing
}

func fetchedName(fetch ast.Expr, src string) (string, bool) {
	switch fetch.Kind() {
	case ast.KindPropertyFetch:
		return codex.PropertyName(ast.Narrow[ast.PropertyFetch](fetch), src)
	case ast.KindStaticPropertyFetch:
		if v, ok := ast.As[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](fetch).Name()); ok {
			return ast.VariableName(src, v), true
		}
	}
	return token.TextNone, false
}

func (a *Analyzer) mayBelong(fetch ast.Expr, s *scope) bool {
	p, ok := ast.As[ast.PropertyFetch](fetch)
	if !ok {
		ref, named := codex.ClassOf(ast.Narrow[ast.StaticPropertyFetch](fetch).Class(), a.src)
		return !named || a.inferred.reader.mayBe(ref.Name)
	}
	return isThis(p.Object(), a.src.Text) || a.mayBeOwn(a.quietly(p.Object(), s).typ)
}

// mayBe tells whether an object of the class that is read can be one of the named
// class.
func (r *classReader) mayBe(name string) bool {
	k, ok := r.a.classNamed(name)
	own := r.class.Name()
	return !ok || k.Extends(own) || r.class.Extends(k.Name()) || k.Decl().Kind() == symbols.Interface && !r.a.cb.Final(own)
}

// mayBeOwn tells whether a value can be an object of the class that is read.
func (a *Analyzer) mayBeOwn(object types.Type) bool {
	return isUnknown(object) || a.anyOf(object, func(atom types.Type) bool {
		if atom.Kind() == types.KindNamed {
			return a.inferred.reader.mayBe(atom.Class())
		}
		return !cannotHoldObject(atom)
	})
}

// inferredReceiver looks at a call of a method on another object than the own
// one, which calls the private method when the object is of the same class.
func (a *Analyzer) inferredReceiver(call ast.MethodCall, name string, object types.Type, s *scope) {
	r := a.inferred.reader
	if r == nil || unreached(s) || a.observesClosures() || isThis(call.Object(), a.src.Text) {
		return
	}
	m := r.methodCalled(name)
	switch {
	case m == missing:
	case !a.mayBeOwn(object):
		r.saw(m, call.Span())
	case isUnknown(object) || !a.allOf(object, func(atom types.Type) bool {
		return isNull(atom) || atom.Kind() == types.KindNamed && (strings.EqualFold(atom.Class(), r.class.Name()) || !a.mayBeOwn(atom))
	}):
		r.openParams(m)
	}
}

func (a *Analyzer) inferredCalled(look codex.Lookup, params []parameter, args []argument, at ast.Span) {
	r := a.inferred.reader
	if r == nil || a.callUnreached || a.observesClosures() {
		return
	}
	m := look.Member()
	number := r.numberOf(m)
	if number == missing || !r.members[number].takes {
		return
	}
	defer r.saw(number, at)
	if slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack }) {
		r.openParams(number)
		return
	}
	mark := len(a.pairs)
	defer func() { a.pairs = a.pairs[:mark] }()
	for _, given := range a.pair(callee{params: params, member: m}, args) {
		i := slices.IndexFunc(params, func(p parameter) bool { return p.name == given.param.name })
		slot := r.members[number].first + firstParamSlot + i
		if given.arg.shared {
			r.opens(slot)
		}
		r.join(slot, a.ofAnyObject(given.arg.valued))
	}
}

func (a *Analyzer) inferredUnset(target ast.Expr, s *scope) {
	if target.Kind() == ast.KindArrayDimFetch {
		a.inferredAssigned(target, valued{}, s)
	}
}

// unreached tells whether what is known so far keeps code from running, which it
// may do once more is known.
func unreached(s *scope) bool { return s.exited || s.dead > 0 || s.nativeDead > 0 }
