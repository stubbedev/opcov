package types

import (
	"math"
	"slices"
)

const (
	maxWeight  = 1 << 14
	lightShare = 2
)

func (a *Arena) weigh(n node) int {
	f, weight := layouts[n.kind], 1
	if f.has(typeA) {
		weight += int(a.nodes[n.a].weight)
	}
	if f.has(typeB) {
		weight += int(a.nodes[n.b].weight)
	}
	if f.has(typeE) {
		weight += int(a.nodes[n.e].weight)
	}
	if f.has(listCD) {
		for _, id := range a.list(n) {
			weight += int(a.nodes[id].weight)
		}
	}
	return weight
}

func (a *Arena) withinWeight(n node) Type {
	n = a.lightened(n, shareOfWeight(children(n)))
	if n.kind == KindUnion && n.d == 1 {
		return a.Type(a.lists[n.c])
	}
	return a.weighed(n, min(a.weigh(n), math.MaxUint16))
}

// shareOfWeight is how much each of the parts of a type may weigh, which is never
// less than the lightest types do.
func shareOfWeight(parts int) uint16 { return uint16(max(1, maxWeight/(lightShare*parts))) }

func children(n node) int {
	f, count := layouts[n.kind], 0
	for _, has := range [...]fields{typeA, typeB, typeE} {
		if f.has(has) {
			count++
		}
	}
	if f.has(listCD) {
		count += int(n.d)
	}
	return count
}

func (a *Arena) lightened(n node, light uint16) node {
	f := layouts[n.kind]
	if f.has(typeA) {
		n.a = uint32(a.lighten(ID(n.a), light))
	}
	if f.has(typeB) {
		n.b = uint32(a.lighten(ID(n.b), light))
	}
	if f.has(typeE) {
		n.e = uint32(a.lighten(ID(n.e), light))
	}
	if !f.has(listCD) {
		return n
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	for i := range n.d {
		id := a.lighten(a.lists[n.c+i], light)
		a.scratch = append(a.scratch, id)
	}
	if n.kind == KindUnion {
		a.sortAtoms(a.scratch[mark:], 0)
		a.scratch = a.scratch[:mark+len(slices.Compact(a.scratch[mark:]))]
	}
	n.c, n.d = uint32(len(a.lists)), uint32(len(a.scratch)-mark)
	a.lists = append(a.lists, a.scratch[mark:]...)
	return n
}

func (a *Arena) lighten(id ID, light uint16) ID {
	n := a.nodes[id]
	if n.weight <= light {
		return id
	}
	unknown := uint32(a.ExplicitMixed().id)
	switch n.kind {
	case KindShape, KindArray, KindList:
		return a.add(anyItems(a.Type(id), uint32(a.ArrayKey().id), unknown)).id
	case KindIterable:
		n.a, n.b = unknown, unknown
	case KindCallable:
		n.aux &^= uint8(callableSignature)
		n.a, n.b, n.c, n.d, n.e = 0, 0, 0, 0, 0
	case KindNamed:
		n.flags, n.c, n.d = 0, 0, 0
	case KindTemplate:
		n.e = unknown
	case KindShapeItem, KindParam, KindUnion:
		n = a.lightened(n, light)
	default:
		return ID(unknown)
	}
	return a.add(n).id
}

func anyItems(t Type, key, value uint32) node {
	n := node{kind: KindArray, flags: sizeFlag(size(t.NonEmpty())), a: key, b: value}
	if t.IsList() {
		n.kind, n.a = KindList, 0
	}
	return n
}

// weightOf gives what some types weigh together.
func weightOf(ts []Type) int {
	weight := 0
	for _, t := range ts {
		if !t.IsNil() {
			weight += int(t.n().weight)
		}
	}
	return weight
}
