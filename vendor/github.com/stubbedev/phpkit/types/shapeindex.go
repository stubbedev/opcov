package types

import "slices"

const (
	postedLiterals = 16
	keptPostings   = 1 << 14
	unposted       = -1
)

const (
	sameItems postingKind = iota + 1
	withoutValue
	withoutItem
	plainValue
	plainKey
	looseValue
	looseKey
	plainEqual
	looseEqual
	listLength
)

type postingKind uint64

// at gives where a kind of posting is for a hash. The kind is mixed first: beside a number
// as small as itself it would only change that into another small one.
func (k postingKind) at(hash uint64) uint64 { return mix(mix(0, uint64(k)), hash) }

// shapeIndex finds the shapes held by a union that another shape may join
// with. Two sealed shapes join only when they agree on a required item, or
// differ in it alone and are equal in any other. A list also joins with one
// too short to have the item.
// Shapes of single literal values, which are most, are found by a signature of
// their items with one left out.
type shapeIndex struct {
	heads    map[uint64]postings
	postings []posting
	held     map[ID]heldShape
	open     []ID
	found    []ID
	added    uint32
	surveys  uint32
	passed   int
}

type postings struct{ last, count int32 }

type posting struct {
	id   ID
	next int32
}

type heldShape struct{ added, survey uint32 }

func newShapeIndex() shapeIndex {
	return shapeIndex{heads: map[uint64]postings{}, held: map[ID]heldShape{}}
}

func (x *shapeIndex) reset() {
	if len(x.postings) > keptPostings {
		*x = newShapeIndex()
		return
	}
	clear(x.heads)
	clear(x.held)
	x.postings, x.open, x.added, x.surveys = x.postings[:0], x.open[:0], 0, 0
}

func (x *shapeIndex) add(a *Arena, id ID) {
	if held, known := x.held[id]; known {
		held.survey = x.surveys
		x.held[id] = held
		return
	}
	x.added++
	x.held[id] = heldShape{added: x.added, survey: x.surveys}
	o := a.outline(id)
	if !o.sealed {
		x.open = append(x.open, id)
		return
	}
	items := a.list(a.nodes[id])
	plain := o.plain && a.staysApart(items)
	if plain {
		x.sign(a, id, items)
	}
	if a.Type(id).IsList() {
		x.post(listLength.at(uint64(len(items))), id)
	}
	for _, item := range items {
		x.postItem(a, id, a.nodes[item], plain)
	}
}

func (x *shapeIndex) drop(id ID) { delete(x.held, id) }

func (x *shapeIndex) dropUnsurveyed() {
	for id, held := range x.held {
		if held.survey != x.surveys {
			x.drop(id)
		}
	}
}

func (x *shapeIndex) sign(a *Arena, id ID, items []ID) {
	total := a.signatureOf(items)
	x.post(sameItems.at(total), id)
	for _, item := range leftOut(items) {
		rest := total - a.itemSignature(item)
		x.post(withoutValue.at(mix(rest, uint64(a.nodes[item].a))), id)
		x.post(withoutItem.at(rest), id)
	}
}

func (x *shapeIndex) postItem(a *Arena, id ID, item node, plain bool) {
	value, key, equal := looseValue, looseKey, looseEqual
	if plain {
		value, key, equal = plainValue, plainKey, plainEqual
	}
	x.post(equal.at(a.equalAt(item)), id)
	literals := a.literalsOf(ID(item.b))
	if literals == nil {
		x.post(key.at(uint64(item.a)), id)
	}
	for _, literal := range literals {
		x.post(value.at(a.valueAt(item.a, literal)), id)
	}
}

func (x *shapeIndex) post(at uint64, id ID) {
	head, posted := x.heads[at]
	if !posted {
		head.last = unposted
	}
	x.postings = append(x.postings, posting{id: id, next: head.last})
	x.heads[at] = postings{last: int32(len(x.postings) - 1), count: head.count + 1}
}

// find lists the held shapes posted there and forgets the others, which joining
// the same shape again and again would leave behind.
func (x *shapeIndex) find(at uint64) {
	head, posted := x.heads[at]
	if !posted {
		return
	}
	kept := postings{last: unposted}
	last := &kept.last
	x.passed += int(head.count)
	for i := head.last; i != unposted; i = x.postings[i].next {
		if id := x.postings[i].id; x.holds(id) {
			x.found = append(x.found, id)
			*last, last = i, &x.postings[i].next
			kept.count++
		}
	}
	if kept.count < head.count {
		*last = unposted
		x.heads[at] = kept
	}
}

func (x *shapeIndex) holds(id ID) bool {
	_, held := x.held[id]
	return held
}

// candidates lists the held shapes that id may join with, in the order they
// were added, or reports that any of them may.
func (x *shapeIndex) candidates(a *Arena, id ID) ([]ID, bool) {
	o := a.outline(id)
	if !o.sealed {
		return nil, false
	}
	defer func(before int) { a.passed += x.passed - before }(x.passed)
	items := a.list(a.nodes[id])
	x.found = x.found[:0]
	for _, open := range x.open {
		if x.holds(open) {
			x.found = append(x.found, open)
		}
	}
	plain := o.plain && a.staysApart(items)
	if plain {
		x.findSigned(a, items)
	}
	if !x.findAgreeing(a, items, a.Type(id).IsList(), plain) {
		return nil, false
	}
	slices.SortFunc(x.found, func(l, r ID) int { return int(x.held[l].added) - int(x.held[r].added) })
	x.found = slices.Compact(x.found)
	return x.found, true
}

func (x *shapeIndex) findSigned(a *Arena, items []ID) {
	total := a.signatureOf(items)
	x.find(sameItems.at(total))
	x.find(withoutItem.at(total))
	for _, item := range leftOut(items) {
		rest := total - a.itemSignature(item)
		x.find(withoutValue.at(mix(rest, uint64(a.nodes[item].a))))
		x.find(sameItems.at(rest))
	}
}

func (x *shapeIndex) findAgreeing(a *Arena, items []ID, list, plain bool) bool {
	required := x.rarestAgreeing(a, items, list, plain)
	if required == unposted {
		return false
	}
	x.findItem(a, items[required], plain)
	if list {
		for shorter := 1; shorter <= required; shorter++ {
			x.find(listLength.at(uint64(shorter)))
		}
	}
	if len(items) == 1 {
		return a.staysApart(items)
	}
	equal := x.rarestEqual(a, items, required, plain)
	x.find(looseEqual.at(equal))
	if !plain {
		x.find(plainEqual.at(equal))
	}
	return true
}

// rarestAgreeing gives the place of the required item that the fewest shapes
// agree on or are too short for.
func (x *shapeIndex) rarestAgreeing(a *Arena, items []ID, list, plain bool) int {
	at, fewest, short := unposted, int32(0), int32(0)
	for i, item := range items {
		if list && i > 0 {
			short += x.heads[listLength.at(uint64(i))].count
		}
		n := a.nodes[item]
		if n.flags&flagOptional != 0 {
			continue
		}
		literals := a.literalsOf(ID(n.b))
		if literals == nil {
			continue
		}
		if count := short + x.agreeing(a, n.a, literals, plain); at == unposted || count < fewest {
			at, fewest = i, count
		}
	}
	return at
}

// rarestEqual gives the hash of the item beside the required one that the fewest shapes
// have as well.
func (x *shapeIndex) rarestEqual(a *Arena, items []ID, required int, plain bool) uint64 {
	rarest, fewest := uint64(0), int32(unposted)
	for i, item := range items {
		if i == required {
			continue
		}
		hash := a.equalAt(a.nodes[item])
		count := x.heads[looseEqual.at(hash)].count
		if !plain {
			count += x.heads[plainEqual.at(hash)].count
		}
		if fewest == unposted || count < fewest {
			rarest, fewest = hash, count
		}
	}
	return rarest
}

func (x *shapeIndex) agreeing(a *Arena, key uint32, literals []ID, plain bool) int32 {
	count := x.heads[looseKey.at(uint64(key))].count
	for _, literal := range literals {
		at := a.valueAt(key, literal)
		count += x.heads[looseValue.at(at)].count
		if !plain {
			count += x.heads[plainValue.at(at)].count
		}
	}
	return count
}

func (x *shapeIndex) findItem(a *Arena, item ID, plain bool) {
	n := a.nodes[item]
	x.find(looseKey.at(uint64(n.a)))
	if !plain {
		x.find(plainKey.at(uint64(n.a)))
	}
	for _, literal := range a.literalsOf(ID(n.b)) {
		at := a.valueAt(n.a, literal)
		x.find(looseValue.at(at))
		if !plain {
			x.find(plainValue.at(at))
		}
	}
}

// leftOut lists the items to leave out in turn: none of a single one, whose
// values stay apart.
func leftOut(items []ID) []ID {
	if len(items) == 1 {
		return nil
	}
	return items
}

// staysApart tells whether the shape does not join with one of the same single
// key and another value.
func (a *Arena) staysApart(items []ID) bool {
	if len(items) > 1 {
		return true
	}
	for _, literal := range a.literalsOf(ID(a.nodes[items[0]].b)) {
		if k := a.nodes[literal].kind; k == KindShape || boolKinds.has(k) {
			return false
		}
	}
	return true
}

// literalsOf lists the single values the type consists of, or nothing when it
// has others or too many of them.
func (a *Arena) literalsOf(value ID) []ID {
	a.literals = append(a.literals[:0], value)
	if t := a.Type(value); t.IsUnion() {
		a.literals = append(a.literals[:0], t.ids()...)
	}
	if len(a.literals) > postedLiterals {
		return nil
	}
	for _, literal := range a.literals {
		if !a.plainValue(literal) {
			return nil
		}
	}
	return a.literals
}

func (a *Arena) signatureOf(items []ID) uint64 {
	total := uint64(0)
	for _, item := range items {
		total += a.itemSignature(item)
	}
	return total
}

func (a *Arena) itemSignature(item ID) uint64 {
	n := a.nodes[item]
	return a.valueAt(n.a, ID(n.b))
}

func (a *Arena) valueAt(key uint32, value ID) uint64 {
	hash := uint64(value)
	if n := a.nodes[value]; textLiterals.has(n.kind) {
		hash = classHash(a.str(n.a, n.b))
	}
	return mix(mix(uint64(textLiterals), uint64(key)), hash)
}

// equalAt hashes a key with its value so that equal values hash alike.
func (a *Arena) equalAt(item node) uint64 {
	value := ID(item.b)
	h := mix(mix(0, uint64(item.a)), a.equalHash(value))
	if layouts[a.nodes[value].kind].has(listCD) {
		for _, id := range a.list(a.nodes[value]) {
			h = mix(h, a.equalHash(id))
			if n := a.nodes[id]; n.kind == KindShapeItem {
				h = mix(h, a.equalHash(ID(n.b)))
			}
		}
	}
	return h
}

func (a *Arena) equalHash(id ID) uint64 {
	n := a.nodes[id]
	if interned.has(n.kind) || n.kind == KindShape && a.outline(id).plain {
		return uint64(id)
	}
	h, f := mix(uint64(n.kind), uint64(n.flags&^derivedFlags)), layouts[n.kind]
	if f.has(textAB) {
		h = mix(h, classHash(a.str(n.a, n.b)))
	}
	if f.has(textCD) {
		h = mix(h, classHash(a.str(n.c, n.d)))
	}
	return h
}
