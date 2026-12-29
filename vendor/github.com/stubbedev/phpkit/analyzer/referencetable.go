package analyzer

import (
	"iter"

	"github.com/stubbedev/phpkit/types"
)

const (
	fewestDropped = 8
	noReference   = 0
)

// referenceTable holds the references of a scope in the order they were made.
// Scopes share one until either changes it. A reference that is not pending is
// settled: following it changes nothing while its variable and what holds its slot
// hold what is noted of them, and nothing else is written that the path of its
// property reads. Readers holds those references for each place they read. Narrow
// holds the references that following again may change although their slots read as
// before, and changed the holders whose items may read otherwise. Slots starts the
// lists of the references to the slot at each place, and inner of those to what is
// in it. Statics tells that one was made to a static property or to a part of one.
type referenceTable struct {
	refs       []slotReference
	variables  []referredVariable
	entries    []int32
	slots      []int32
	inner      []int32
	pending    []int32
	narrow     []int32
	changed    []int32
	properties []int32
	readers    numberLists
	dropped    int
	statics    bool
	owners     int32
	pool       *referencePool
}

// madeSlot is the slot that the reference at a place made last, and what holds it
// before and after. The reference is noted from one on. Until something else is
// written there, all that differs is what the slot holds.
type madeSlot struct {
	by            int32
	holder        int
	before, after valued
}

// referredVariable is a variable that refers to slots, or a variable or the path of
// a property that has slots which are referred to. Items tells that references to
// items it holds may be certain. Holder is what it held when all of them were
// followed, and read what each of its items read as then, if that is the same for
// all of them. Those up to rearranged were followed to where another order of the
// items may have brought them.
type referredVariable struct {
	number int
	held   variableState
	holder types.Type
	read   valued
	named  referenceList
	within referenceList
	items  bool

	rearranged int32
}

type variableState struct {
	valued
	held bool
}

// referenceList names the first and the last reference of a list, each by one
// more than its place in the table.
type referenceList struct{ first, last int32 }

type referenceLink uint8

const (
	linkNamed referenceLink = iota
	linkWithin
	linkSlot
	numReferenceLinks = linkSlot + slotDepthLimit
)

// referencePool keeps the tables no scope holds. Visited counts the references
// looked at.
type referencePool struct {
	spare   []*referenceTable
	found   []int32
	shared  []slotReference
	visited int
}

func (p *referencePool) take() *referenceTable {
	n := len(p.spare)
	if n == 0 {
		return &referenceTable{owners: 1, pool: p}
	}
	t := p.spare[n-1]
	p.spare = p.spare[:n-1]
	t.owners = 1
	return t
}

func (p *referencePool) leave(t *referenceTable) {
	if t == nil {
		return
	}
	if t.owners--; t.owners == 0 {
		t.empty()
		p.spare = append(p.spare, t)
	}
}

func (p *referencePool) wipe() {
	for _, t := range p.spare {
		wipe(&t.refs)
	}
}

func (t *referenceTable) empty() {
	for i := range t.variables {
		t.entries[t.variables[i].number] = noReference
	}
	clear(t.slots)
	clear(t.inner)
	t.readers.reset()
	t.refs, t.variables, t.pending, t.properties, t.dropped = t.refs[:0], t.variables[:0], t.pending[:0], t.properties[:0], 0
	t.narrow, t.changed, t.statics = t.narrow[:0], t.changed[:0], false
}

func (t *referenceTable) copied() *referenceTable {
	own := t.pool.take()
	t.pool.visited += len(t.refs)
	own.refs, own.variables = append(own.refs, t.refs...), append(own.variables, t.variables...)
	own.entries, own.slots, own.inner = append(own.entries[:0], t.entries...), append(own.slots[:0], t.slots...), append(own.inner[:0], t.inner...)
	own.pending, own.properties = append(own.pending, t.pending...), append(own.properties, t.properties...)
	own.readers.lists, own.readers.entries = append(own.readers.lists, t.readers.lists...), append(own.readers.entries, t.readers.entries...)
	own.narrow, own.changed = append(own.narrow, t.narrow...), append(own.changed, t.changed...)
	own.dropped, own.statics = t.dropped, t.statics
	return own
}

func (t *referenceTable) toStatics() bool { return t != nil && t.statics }

func (t *referenceTable) live() int {
	if t == nil {
		return 0
	}
	return len(t.refs) - t.dropped
}

// anyNarrower tells whether following a reference again may change it, whose slot
// then does not tell of every write by its type.
func (t *referenceTable) anyNarrower() bool { return t != nil && len(t.narrow) > 0 }

// narrowed notes that following a reference again may change it.
func (t *referenceTable) narrowed(at int) {
	if r := &t.refs[at]; r.narrow == noReference {
		t.narrow = append(t.narrow, int32(at))
		r.narrow = int32(len(t.narrow))
	}
}

// widened notes that following a reference again changes nothing.
func (t *referenceTable) widened(at int) {
	r := &t.refs[at]
	if r.narrow == noReference {
		return
	}
	last := t.narrow[len(t.narrow)-1]
	t.narrow[r.narrow-1], t.refs[last].narrow = last, r.narrow
	t.narrow, r.narrow = t.narrow[:len(t.narrow)-1], noReference
}

// narrower visits the references that following again may change.
func (t *referenceTable) narrower() iter.Seq2[int, *slotReference] {
	return func(yield func(int, *slotReference) bool) {
		if t == nil {
			return
		}
		for _, at := range t.narrow {
			t.pool.visited++
			if !yield(int(at), &t.refs[at]) {
				return
			}
		}
	}
}

func (t *referenceTable) sparse() bool { return t.dropped > max(fewestDropped, t.live()) }

func (t *referenceTable) at(i int) *slotReference { return &t.refs[i] }

// variable gives what is noted of the variable at a number, or nil.
func (t *referenceTable) variable(number int) *referredVariable {
	if t == nil || number < 0 || number >= len(t.entries) || t.entries[number] == noReference {
		return nil
	}
	return &t.variables[t.entries[number]-1]
}

func (t *referenceTable) noted(number int, held variableState) *referredVariable {
	if v := t.variable(number); v != nil {
		return v
	}
	t.entries = reaching(t.entries, number)
	t.variables = append(t.variables, referredVariable{number: number, held: held})
	t.entries[number] = int32(len(t.variables))
	return &t.variables[len(t.variables)-1]
}

func reaching(numbers []int32, at int) []int32 {
	for len(numbers) <= at {
		numbers = append(numbers, noReference)
	}
	return numbers
}

func (t *referenceTable) all() iter.Seq2[int, *slotReference] {
	return func(yield func(int, *slotReference) bool) {
		if t == nil {
			return
		}
		for i := range t.refs {
			t.pool.visited++
			if !t.refs[i].dropped && !yield(i, &t.refs[i]) {
				return
			}
		}
	}
}

func (t *referenceTable) along(link referenceLink, first int32) iter.Seq2[int, *slotReference] {
	return func(yield func(int, *slotReference) bool) {
		for at := first; at != noReference; at = t.refs[at-1].next[link] {
			t.pool.visited++
			if r := &t.refs[at-1]; !r.dropped && !yield(int(at-1), r) {
				return
			}
		}
	}
}

// named gives the slots that the variable at a number refers to.
func (t *referenceTable) named(number int) iter.Seq2[int, *slotReference] {
	first := int32(noReference)
	if v := t.variable(number); v != nil {
		first = v.named.first
	}
	return t.along(linkNamed, first)
}

// within gives the references to slots of the variable at a number.
func (t *referenceTable) within(number int) iter.Seq2[int, *slotReference] {
	first := int32(noReference)
	if v := t.variable(number); v != nil {
		first = v.within.first
	}
	return t.along(linkWithin, first)
}

func slotLink(depth int) referenceLink { return linkSlot + referenceLink(depth) }

func (t *referenceTable) slotted(place int) int32 {
	if t == nil {
		return noReference
	}
	return startAt(t.slots, place)
}

func (t *referenceTable) slottedIn(place int) int32 {
	if t == nil {
		return noReference
	}
	return startAt(t.inner, place)
}

// alongside gives where the list starts that a reference to a slot is in, by the
// innermost place of the slot.
func (t *referenceTable) alongside(x slot, place, depth int) int32 {
	if x.inside(depth) {
		return t.slottedIn(place)
	}
	return t.slotted(place)
}

func startAt(starts []int32, place int) int32 {
	if place < 0 || place >= len(starts) {
		return noReference
	}
	return starts[place]
}

func (t *referenceTable) toProperties() iter.Seq2[int, *slotReference] {
	return func(yield func(int, *slotReference) bool) {
		if t == nil {
			return
		}
		for _, i := range t.properties {
			t.pool.visited++
			if r := &t.refs[i]; !r.dropped && !yield(int(i), r) {
				return
			}
		}
	}
}

// doubt notes that a reference may not refer to its slot.
func (t *referenceTable) doubt(at int) {
	t.refs[at].maybe = true
	t.narrowed(at)
}

// add adds a reference, which is pending.
func (t *referenceTable) add(r slotReference) int {
	at := len(t.refs)
	r.next, r.dropped, r.narrow = [numReferenceLinks]int32{}, false, noReference
	t.refs, t.pending = append(t.refs, r), append(t.pending, int32(at))
	t.narrowed(at)
	return at
}

func (t *referenceTable) link(link referenceLink, list *referenceList, at int) {
	if list.last == noReference {
		list.first = int32(at + 1)
	} else {
		t.refs[list.last-1].next[link] = int32(at + 1)
	}
	list.last = int32(at + 1)
}

// slotStart gives where the list of a slot that a reference is in starts.
func (t *referenceTable) slotStart(at, place, depth int) *int32 {
	starts := &t.slots
	if t.refs[at].inside(depth) {
		starts = &t.inner
	}
	*starts = reaching(*starts, place)
	return &(*starts)[place]
}

func (t *referenceTable) linkSlot(at, place, depth int) {
	start := t.slotStart(at, place, depth)
	t.refs[at].next[slotLink(depth)], *start = *start, int32(at+1)
}

func (t *referenceTable) unlinkSlot(at, place, depth int) {
	link, next := slotLink(depth), t.slotStart(at, place, depth)
	for *next != int32(at+1) {
		t.pool.visited++
		next = &t.refs[*next-1].next[link]
	}
	*next = t.refs[at].next[link]
}

// listed adds the places of the references of a list to others.
func (t *referenceTable) listed(to []int32, link referenceLink, first int32) []int32 {
	for at := first; at != noReference; at = t.refs[at-1].next[link] {
		t.pool.visited++
		if !t.refs[at-1].dropped {
			to = append(to, at-1)
		}
	}
	return to
}

func (t *referenceTable) drop(at int) {
	if !t.refs[at].dropped {
		t.refs[at].dropped = true
		t.dropped++
		t.widened(at)
	}
}

// firstNamed gives the first slot that the variable at a number refers to.
func (t *referenceTable) firstNamed(number int) (*slotReference, bool) {
	for _, r := range t.named(number) {
		return r, true
	}
	return nil, false
}

// find gives the place of a reference like r, or missing. It would be on the
// list of its variable and on that of its slot, so the shorter one tells.
func (t *referenceTable) find(r slotReference, name, place, depth int) int {
	v := t.variable(name)
	if v == nil {
		return missing
	}
	for x, y := v.named.first, t.alongside(r.slot, place, depth); x != noReference && y != noReference; x, y = t.refs[x-1].next[linkNamed], t.refs[y-1].next[slotLink(depth)] {
		t.pool.visited++
		for _, at := range [...]int32{x, y} {
			if held := &t.refs[at-1]; !held.dropped && held.refersAs(r) {
				return int(at - 1)
			}
		}
	}
	return missing
}

// toRearrange adds the places of the references within a variable that were not
// followed yet to where another order of its items may bring them.
func (t *referenceTable) toRearrange(places []int32, number int) []int32 {
	v := t.variable(number)
	first := v.within.first
	if v.rearranged != noReference {
		first = t.refs[v.rearranged-1].next[linkWithin]
	}
	v.rearranged = v.within.last
	return t.listed(places, linkWithin, first)
}
