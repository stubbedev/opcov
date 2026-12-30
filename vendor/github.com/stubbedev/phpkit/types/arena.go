package types

import (
	"slices"

	"github.com/stubbedev/phpkit/internal/intern"
	"github.com/stubbedev/phpkit/internal/packed"
)

type ID uint32

type node struct {
	kind   Kind
	aux    uint8
	weight uint16
	flags  flag
	a      uint32
	b      uint32
	c      uint32
	d      uint32
	e      uint32
}

type fields uint8

const (
	typeA fields = 1 << iota
	typeB
	typeE
	textAB
	textCD
	listCD
	originE
)

var layouts = [numKinds]fields{
	KindMixed:          typeA | originE,
	KindObject:         typeA,
	KindClassString:    typeA | textCD,
	KindString:         textCD,
	KindStringLit:      textAB,
	KindClassStringLit: textAB,
	KindParamRef:       textAB,
	KindNamed:          textAB | listCD,
	KindEnumCase:       textAB | textCD,
	KindClassConst:     textAB | textCD,
	KindAlias:          textAB | textCD,
	KindTemplate:       textAB | textCD | typeE,
	KindObjectShape:    listCD,
	KindIntersection:   listCD,
	KindUnion:          listCD,
	KindConditional:    listCD,
	KindOperator:       listCD,
	KindArray:          typeA | typeB,
	KindList:           typeA | typeB,
	KindIterable:       typeA | typeB,
	KindShape:          typeA | typeB | listCD,
	KindShapeItem:      typeA | typeB,
	KindCallable:       typeA | listCD | originE,
	KindParam:          typeA | typeB | textCD,
	KindRecursive:      typeA,
	KindRecursion:      textCD,
	KindAppliedAlias:   typeE | listCD,
}

func (f fields) has(x fields) bool { return f&x != 0 }

// Arena holds types. A Type is of one arena, and Import brings one into another.
type Arena struct {
	nodes []node
	lists []ID
	text  []byte
	*builder
}

type builder struct {
	texts      intern.Set
	seen       []slot
	scratch    []ID
	hierarchy  Hierarchy
	norm       *Checker
	parts      []Type
	apart      bool
	exact      bool
	joins      bool
	signed     bool
	valueIDs   map[uint64]ID
	lineages   *lineages
	shapeJoins shapeIndex
	literals   []ID
	outlines   map[ID]shapeOutline
	itemsHeld  map[ID]int
	merged     map[mergedPair]ID
	spread     map[settledID]arrayParts
	unions     unionLists
	grown      grownShapes
	passed     int
	joinedOf   int
	places     []int
	removed    []Range
	constants  [2][]string
	watch      *Watch
	copying    copying
	capped     map[ID]ID
}

// NewArena makes an empty arena, which owns the types that are built in it.
func NewArena() *Arena {
	return &Arena{nodes: []node{{}}, builder: &builder{texts: intern.New()}}
}

// Reset forgets all types of the arena and keeps its memory. Those handed out before may not
// be used again.
func (a *Arena) Reset() {
	if a.nodes = packed.Emptied(a.nodes); a.nodes == nil {
		a.seen = nil
	}
	a.nodes, a.lists, a.text = append(a.nodes, node{}), packed.Emptied(a.lists), packed.Emptied(a.text)
	a.texts.Reset()
	clear(a.seen)
	a.forgetTypes()
	a.copying = copying{}
	clear(a.capped)
}

func (a *Arena) Empty() bool { return a.Len() == 0 && len(a.lists) == 0 && len(a.text) == 0 }

// Adopt makes the arena a copy of from, in which the same IDs give the same types.
func (a *Arena) Adopt(from *Arena) {
	a.nodes, a.lists, a.text = append(a.nodes[:0], from.nodes...), append(a.lists[:0], from.lists...), append(a.text[:0], from.text...)
	a.seen = nil
	a.texts.Reset()
	a.forgetTypes()
}

// forgetTypes drops what is known of types by their numbers.
func (a *Arena) forgetTypes() {
	clear(a.outlines)
	a.lineages.forget()
	a.itemsHeld, a.merged, a.spread = emptied(a.itemsHeld), emptied(a.merged), emptied(a.spread)
	a.unions.forget()
	a.grown.reset()
}

// Freeze gives back the memory for building types. The arena can only be read afterwards, by
// any number of goroutines.
func (a *Arena) Freeze() {
	a.nodes, a.lists, a.text = slices.Clip(a.nodes), slices.Clip(a.lists), slices.Clip(a.text)
	a.builder = nil
}

// Len gives how many types the arena holds.
func (a *Arena) Len() int { return len(a.nodes) - 1 }

// Type gives the type of an ID that a type of this arena had.
func (a *Arena) Type(id ID) Type { return Type{a, id} }

func (a *Arena) str(at, length uint32) string { return packed.Text(a.text[at : at+length]) }

func (a *Arena) Text(parts ...string) string { return a.str(a.intern(parts...)) }

// TextRef is a text that an arena holds.
type TextRef struct{ at, length uint32 }

func (a *Arena) Intern(text string) TextRef {
	at, length := a.intern(text)
	return TextRef{at: at, length: length}
}

func (a *Arena) TextAt(r TextRef) string { return a.str(r.at, r.length) }

func (a *Arena) TextOf(b []byte) string { return a.Text(packed.Text(b)) }

func (a *Arena) intern(parts ...string) (uint32, uint32) {
	start := len(a.text)
	if start > 0 && a.texts.Empty() {
		a.indexTexts()
	}
	for _, part := range parts {
		a.text = append(a.text, part...)
	}
	length := len(a.text) - start
	if length == 0 {
		return 0, 0
	}
	var at uint32
	a.text, at = a.texts.Dedupe(a.text, start)
	if a.watch != nil {
		a.watch.sight(at, a.text[at:at+uint32(length)])
	}
	return at, uint32(length)
}

func (a *Arena) indexTexts() {
	for _, n := range a.nodes {
		if f := layouts[n.kind]; f.has(textAB) && n.b > 0 {
			a.texts.Keep(a.text[:n.a+n.b], int(n.a))
		}
		if f := layouts[n.kind]; f.has(textCD) && n.d > 0 {
			a.texts.Keep(a.text[:n.c+n.d], int(n.c))
		}
	}
}

func (a *Arena) list(n node) []ID { return a.lists[n.c : n.c+n.d] }

const (
	hashMultiplier = 0x9E3779B97F4A7C15
	hashShift      = 29
	halfWord       = 32
	auxShift       = 8
	flagsShift     = 16
)

func mix(h, v uint64) uint64 {
	h = (h ^ v) * hashMultiplier
	return h ^ h>>hashShift
}

func (a *Arena) hash(n node) uint32 {
	rest := uint64(n.c) | uint64(n.d)<<halfWord
	if layouts[n.kind].has(listCD) {
		rest = a.hashList(n)
	}
	return hashNode(&n, rest)
}

func (a *Arena) hashList(n node) uint64 {
	h := uint64(0)
	for _, id := range a.list(n) {
		h = mix(h, uint64(id))
	}
	return h
}

func hashNode(n *node, rest uint64) uint32 {
	h := mix(0, uint64(n.kind)|uint64(n.aux)<<auxShift|uint64(n.flags)<<flagsShift)
	h = mix(h, uint64(n.a)|uint64(n.b)<<halfWord)
	h = mix(h, rest)
	return uint32(mix(h, uint64(n.e)))
}

func (a *Arena) same(x, y node) bool {
	if !layouts[x.kind].has(listCD) {
		return x == y
	}
	xc, yc := x.c, y.c
	x.c, y.c = 0, 0
	return x == y && slices.Equal(a.lists[xc:xc+x.d], a.lists[yc:yc+y.d])
}

func (a *Arena) inherited(n node) flag {
	var held flag
	switch {
	case n.kind == KindTemplate:
		return flagTemplate | a.nodes[n.e].flags&flagAlike
	case n.kind == KindFloatLit, n.kind == KindMixed && n.e != 0, n.kind == KindCallable && n.b|n.e != 0:
		held = flagAlike
	}
	f := layouts[n.kind]
	if f&(typeA|typeB|typeE|listCD) == 0 {
		return held
	}
	if f.has(typeA) {
		held |= a.nodes[n.a].flags
	}
	if f.has(typeB) {
		held |= a.nodes[n.b].flags
	}
	if f.has(typeE) {
		held |= a.nodes[n.e].flags
	}
	if f.has(listCD) {
		for _, id := range a.list(n) {
			held |= a.nodes[id].flags
		}
	}
	if n.kind == KindCallable && n.b > 0 && !a.mentionsOuter(n) {
		held &^= flagTemplate
	}
	return held & derivedFlags
}

func (a *Arena) mentionsOuter(callable node) bool {
	all := a.list(callable)
	own, outer := all[:callable.b], false
	walk := func(id ID) {
		a.Type(id).Walk(func(atom Type) bool {
			outer = outer || atom.Kind() == KindTemplate && !slices.ContainsFunc(own, func(o ID) bool { return sameTemplate(a.Type(o), atom) })
			return !outer && HasTemplate(atom) && atom.Kind() != KindTemplate
		})
	}
	walk(ID(callable.a))
	for _, id := range all[callable.b:] {
		walk(id)
	}
	return outer
}

type slot struct {
	hash uint32
	id   ID
}

const (
	minSlots     = 16
	loadNumer    = 3
	loadDenom    = 4
	growthFactor = 2
)

func (a *Arena) add(n node) Type {
	weight := a.weigh(n)
	if weight > maxWeight {
		return a.withinWeight(n)
	}
	return a.weighed(n, weight)
}

func (a *Arena) weighed(n node, weight int) Type {
	n.weight = uint16(weight)
	n.flags = n.flags&^(flagTemplate|flagAlike) | a.inherited(n)
	if loadDenom*len(a.nodes) >= loadNumer*len(a.seen) {
		a.makeSlots()
	}
	h := a.hash(n)
	mask := uint32(len(a.seen) - 1)
	for i := h & mask; ; i = (i + 1) & mask {
		s := a.seen[i]
		if s.id == 0 {
			return a.settle(i, h, n)
		}
		if s.hash == h && a.same(a.nodes[s.id], n) {
			return a.Type(s.id)
		}
	}
}

// probe gives the first slot from a place on that has the hash or is free.
func (a *Arena) probe(hash, from uint32) uint32 {
	mask := uint32(len(a.seen) - 1)
	for i := from & mask; ; i = (i + 1) & mask {
		if s := a.seen[i]; s.id == 0 || s.hash == hash {
			return i
		}
	}
}

func (a *Arena) settle(at, hash uint32, n node) Type {
	id := ID(len(a.nodes))
	a.nodes = append(a.nodes, n)
	a.seen[at] = slot{hash, id}
	return a.Type(id)
}

func (a *Arena) makeSlots() {
	if loadDenom*len(a.nodes) < loadNumer*len(a.seen) {
		return
	}
	held, size := a.seen, max(minSlots, growthFactor*len(a.seen))
	for loadDenom*len(a.nodes) >= loadNumer*size {
		size *= growthFactor
	}
	a.seen = make([]slot, size)
	if len(held) > 0 {
		for _, s := range held {
			if s.id != 0 {
				a.seen[a.freeSlot(s.hash)] = s
			}
		}
		return
	}
	for id := 1; id < len(a.nodes); id++ {
		h := a.hash(a.nodes[id])
		a.seen[a.freeSlot(h)] = slot{h, ID(id)}
	}
}

func (a *Arena) freeSlot(hash uint32) uint32 {
	mask := uint32(len(a.seen) - 1)
	i := hash & mask
	for a.seen[i].id != 0 {
		i = (i + 1) & mask
	}
	return i
}

func (a *Arena) own(t Type) ID {
	if t.a == a && a.nodes[t.id].flags&flagPrefixed == 0 {
		return t.id
	}
	return a.WithoutPrefix(t).id
}

func (a *Arena) withList(n node, items []Type) Type {
	mark := len(a.scratch)
	for _, t := range items {
		id := a.own(t)
		a.scratch = append(a.scratch, id)
	}
	out := a.withIDs(n, a.scratch[mark:])
	a.scratch = a.scratch[:mark]
	return out
}

func (a *Arena) withIDs(n node, ids []ID) Type {
	n.c, n.d = uint32(len(a.lists)), uint32(len(ids))
	a.lists = append(a.lists, ids...)
	t := a.add(n)
	if t.n().c != n.c && n.c+n.d == uint32(len(a.lists)) {
		a.lists = a.lists[:n.c]
	}
	return t
}

func (a *Arena) withItemValue(shape Type, i int, value Type) Type {
	shape = a.Import(shape)
	mark := len(a.scratch)
	defer a.truncate(mark)
	a.scratch = append(a.scratch, shape.ids()...)
	item := *shape.At(i).n()
	item.b = uint32(a.own(value))
	a.scratch[mark+i] = a.add(item).id
	return a.withIDs(*shape.n(), a.scratch[mark:])
}

// Import copies a type of another arena into this one.
func (a *Arena) Import(t Type) Type {
	if t.a == a || t.IsNil() {
		return t
	}
	c := &a.copying
	if c.depth == 0 {
		c.shared = shared{}
	}
	if done, ok := c.seen(t); ok {
		return done
	}
	c.depth++
	out := a.copied(t)
	c.depth--
	c.keep(t, out)
	return out
}

func (a *Arena) copied(t Type) Type {
	src := *t.n()
	n := src
	f := layouts[n.kind]
	if n.flags&flagBesideUntyped != 0 {
		if a.joins {
			return a.withUntyped(t)
		}
		n.flags &^= flagBesideUntyped
	}
	switch {
	case subtractingKinds.has(n.kind):
		n.a = a.lacked(t.Subtracted())
	case f.has(typeA):
		n.a = uint32(a.own(t.a.Type(ID(src.a))))
	}
	if f.has(typeB) {
		n.b = uint32(a.own(t.a.Type(ID(src.b))))
	}
	if f.has(typeE) || f.has(originE) && src.e != 0 {
		n.e = uint32(a.own(t.a.Type(ID(src.e))))
	}
	if f.has(textAB) {
		n.a, n.b = a.intern(t.a.str(src.a, src.b))
	}
	if f.has(textCD) {
		n.c, n.d = a.intern(t.a.str(src.c, src.d))
	}
	if !f.has(listCD) {
		return a.add(n)
	}
	mark := len(a.scratch)
	for _, child := range t.a.list(src) {
		id := a.Import(t.a.Type(child)).id
		a.scratch = append(a.scratch, id)
	}
	defer a.truncate(mark)
	if n.flags&flagApart != 0 && !a.apart && !a.exact {
		return a.rejoined(n, a.scratch[mark:])
	}
	if n.kind == KindUnion && !a.apart {
		a.sortAtoms(a.scratch[mark:], 0)
	}
	return a.withIDs(n, a.scratch[mark:])
}
