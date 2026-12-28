package types

import (
	"slices"

	"github.com/stubbedev/phpkit/internal/intern"
	"github.com/stubbedev/phpkit/internal/packed"
)

type ID uint32

type node struct {
	kind  Kind
	aux   uint8
	_     uint16
	flags flag
	a     uint32
	b     uint32
	c     uint32
	d     uint32
	e     uint32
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
	KindMixed:          typeA,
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

type Arena struct {
	nodes []node
	lists []ID
	text  []byte
	*builder
}

type builder struct {
	texts     intern.Set
	seen      []slot
	scratch   []ID
	hierarchy Hierarchy
	norm      *Checker
	parts     []Type
	keyIndex  map[ID]keySlots
	apart     bool
	valueIDs  map[uint64]ID
	lineages  map[uint64]lineage
	outlines  map[ID]shapeOutline
	places    []int
	constants [2][]string
	watch     *Watch
	copying   copying
	capped    map[ID]ID
}

func NewArena() *Arena {
	return &Arena{nodes: []node{{}}, builder: &builder{texts: intern.New()}}
}

func (a *Arena) Reset() {
	if a.nodes = packed.Emptied(a.nodes); a.nodes == nil {
		a.seen = nil
	}
	a.nodes, a.lists, a.text = append(a.nodes, node{}), packed.Emptied(a.lists), packed.Emptied(a.text)
	a.texts.Reset()
	clear(a.seen)
	clear(a.outlines)
	a.copying = copying{}
	clear(a.capped)
}

func (a *Arena) Empty() bool { return a.Len() == 0 && len(a.lists) == 0 && len(a.text) == 0 }

func (a *Arena) Adopt(from *Arena) {
	a.nodes, a.lists, a.text = append(a.nodes[:0], from.nodes...), append(a.lists[:0], from.lists...), append(a.text[:0], from.text...)
	a.seen = nil
	a.texts.Reset()
	clear(a.outlines)
}

func (a *Arena) Freeze() {
	a.nodes, a.lists, a.text = slices.Clip(a.nodes), slices.Clip(a.lists), slices.Clip(a.text)
	a.builder = nil
}

func (a *Arena) Len() int { return len(a.nodes) - 1 }

func (a *Arena) Type(id ID) Type { return Type{a, id} }

func (a *Arena) str(at, length uint32) string { return packed.Text(a.text[at : at+length]) }

func (a *Arena) Text(parts ...string) string { return a.str(a.intern(parts...)) }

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

func (a *Arena) hash(n node) uint64 {
	c, listed := n.c, layouts[n.kind].has(listCD)
	if listed {
		c = 0
	}
	h := mix(0, uint64(n.kind)|uint64(n.aux)<<auxShift|uint64(n.flags)<<flagsShift)
	h = mix(h, uint64(n.a)|uint64(n.b)<<halfWord)
	h = mix(h, uint64(c)|uint64(n.d)<<halfWord)
	h = mix(h, uint64(n.e))
	if listed {
		for _, id := range a.list(n) {
			h = mix(h, uint64(id))
		}
	}
	return h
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
	if n.kind == KindTemplate {
		return flagTemplate
	}
	f := layouts[n.kind]
	if f&(typeA|typeB|typeE|listCD) == 0 {
		return 0
	}
	var held flag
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
	return held & derivedFlags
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
	n.flags = n.flags&^flagTemplate | a.inherited(n)
	if loadDenom*len(a.nodes) >= loadNumer*len(a.seen) {
		a.rehash()
	}
	h := uint32(a.hash(n))
	mask := uint32(len(a.seen) - 1)
	for i := h & mask; ; i = (i + 1) & mask {
		s := a.seen[i]
		if s.id == 0 {
			id := ID(len(a.nodes))
			a.nodes = append(a.nodes, n)
			a.seen[i] = slot{h, id}
			return a.Type(id)
		}
		if s.hash != h || !a.same(a.nodes[s.id], n) {
			continue
		}
		if layouts[n.kind].has(listCD) && n.c+n.d == uint32(len(a.lists)) {
			a.lists = a.lists[:n.c]
		}
		return a.Type(s.id)
	}
}

func (a *Arena) rehash() {
	size := max(minSlots, growthFactor*len(a.seen))
	for loadDenom*len(a.nodes) >= loadNumer*size {
		size *= growthFactor
	}
	a.seen = make([]slot, size)
	mask := uint32(len(a.seen) - 1)
	for id := 1; id < len(a.nodes); id++ {
		h := uint32(a.hash(a.nodes[id]))
		i := h & mask
		for a.seen[i].id != 0 {
			i = (i + 1) & mask
		}
		a.seen[i] = slot{h, ID(id)}
	}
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
	return a.add(n)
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
	if f.has(typeA) {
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
	if n.flags&flagApart != 0 && !a.apart {
		return a.rejoined(n, a.scratch[mark:])
	}
	if n.kind == KindUnion && !a.apart {
		a.sortAtoms(a.scratch[mark:], 0)
	}
	return a.withIDs(n, a.scratch[mark:])
}
