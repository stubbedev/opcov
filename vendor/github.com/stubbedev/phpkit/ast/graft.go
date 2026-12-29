package ast

import (
	"fmt"
	"runtime"
	"slices"
)

type Mark struct {
	nodes uint32
	extra uint32
}

// Mark gives how far the tree is built. A Subtree lies between two of them.
func (b *Builder) Mark() Mark {
	return Mark{nodes: uint32(len(b.nodes)), extra: uint32(len(b.extra))}
}

// Subtree is a part of an old tree that a new one takes over.
type Subtree struct {
	From  *File
	Start Mark
	End   Mark
	Root  NodeID
	Shift int32
}

// Relocation tells where the nodes of a part that was taken over are now.
type Relocation struct {
	from, to Mark
	count    uint32
}

type IDRange struct {
	Start, End NodeID
}

// From gives the IDs that the copied nodes had in the tree they come from.
func (r Relocation) From() IDRange {
	return IDRange{Start: NodeID(r.from.nodes), End: NodeID(r.from.nodes + r.count)}
}

// To gives the IDs of the copied nodes in the tree being built.
func (r Relocation) To() IDRange {
	return IDRange{Start: NodeID(r.to.nodes), End: NodeID(r.to.nodes + r.count)}
}

// Mark gives the place in the new tree of a mark that was within the copied nodes.
func (r Relocation) Mark(m Mark) Mark {
	return Mark{nodes: m.nodes - r.from.nodes + r.to.nodes, extra: m.extra - r.from.extra + r.to.extra}
}

// ID gives the new ID of a copied node.
func (r Relocation) ID(id NodeID) NodeID {
	if id == 0 {
		return 0
	}
	return id - NodeID(r.from.nodes) + NodeID(r.to.nodes)
}

// Graft copies a subtree of a finished tree into the one being built, with its spans moved
// by Shift, and gives its root there.
func Graft[T View[T]](b *Builder, t Subtree) (T, Relocation) {
	var root T
	t.From.checkOpen()
	defer runtime.KeepAlive(t.From)
	to := b.Mark()
	moved := Relocation{from: t.Start, to: to, count: t.End.nodes - t.Start.nodes}
	count := int(moved.count)
	if len(b.nodes)+count > cap(b.nodes) && !b.growNodes(count) {
		return root, moved
	}
	words, _ := b.reserve(int(t.End.extra - t.Start.extra))
	if b.err != nil {
		return root, moved
	}
	copy(words, t.From.extra[t.Start.extra:t.End.extra])
	records := b.nodes[len(b.nodes) : len(b.nodes)+count]
	b.nodes = b.nodes[:len(b.nodes)+count]
	copy(records, t.From.nodes[t.Start.nodes:t.End.nodes])
	g := grafter{
		words:   words,
		ids:     remap{from: t.Start.nodes, to: to.nodes, end: t.End.nodes},
		offsets: remap{from: t.Start.extra, to: to.extra, end: t.End.extra},
		shift:   t.Shift,
	}
	if !g.unmoved() {
		b.seen = slices.Grow(b.seen[:0], len(words))[:len(words)]
		clear(b.seen)
		g.seen = b.seen
		for i := range records {
			r := &records[i]
			r.span = g.movedSpan(r.span)
			r.data = g.data(*r)
		}
	}
	b.graftParens(t, moved, &g)
	return root.wrap(node{b.file, moved.ID(t.Root)}), moved
}

func (b *Builder) graftParens(t Subtree, moved Relocation, g *grafter) {
	from := moved.From()
	parens := t.From.parenSpans()
	first, _ := slices.BinarySearchFunc(parens, from.Start, parenOf)
	end, _ := slices.BinarySearchFunc(parens, from.End, parenOf)
	at := len(b.parens)
	b.addParens(at, parens[first:end]...)
	if b.err != nil {
		return
	}
	for i := range b.parens[at:] {
		p := &b.parens[at+i]
		p.id, p.span = moved.ID(p.id), g.movedSpan(p.span)
	}
}

type remap struct {
	from, to, end uint32
}

func (m remap) apply(w uint32) uint32 {
	if w == 0 {
		return 0
	}
	if w < m.from || w >= m.end {
		panic(fmt.Sprintf(msgGraftOutside, w, m.from, m.end))
	}
	return w - m.from + m.to
}

type grafter struct {
	words        []uint32
	seen         []bool
	ids, offsets remap
	shift        int32
}

func (g *grafter) unmoved() bool {
	return g.shift == 0 && g.ids.from == g.ids.to && g.offsets.from == g.offsets.to
}

func (g *grafter) moved(at uint32) uint32 { return uint32(int64(at) + int64(g.shift)) }

func (g *grafter) movedSpan(s Span) Span { return Span{Start: g.moved(s.Start), End: g.moved(s.End)} }

func (g *grafter) data(r record) uint32 {
	lay := kindLayouts[r.kind]
	switch {
	case len(lay.slots) == 0:
		return r.data
	case lay.inline && lay.slots[0] == slotChild:
		return g.ids.apply(r.data)
	case lay.inline:
		list := g.offsets.apply(r.data)
		g.list(list)
		return list
	}
	data := g.offsets.apply(r.data)
	words := g.words[data-g.offsets.to:]
	at := 0
	for _, s := range lay.slots {
		switch s {
		case slotChild:
			words[at] = g.ids.apply(words[at])
		case slotNodes:
			words[at] = g.offsets.apply(words[at])
			g.list(words[at])
		case slotSpan:
			if words[at] != 0 || words[at+1] != 0 {
				words[at], words[at+1] = g.moved(words[at]), g.moved(words[at+1])
			}
			at++
		}
		at++
	}
	return data
}

func (g *grafter) list(at uint32) {
	if at == 0 || g.seen[at-g.offsets.to] {
		return
	}
	g.seen[at-g.offsets.to] = true
	block := g.words[at-g.offsets.to:]
	for i := range block[0] {
		block[1+i] = g.ids.apply(block[1+i])
	}
}
