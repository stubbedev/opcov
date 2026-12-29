package ast

import (
	"runtime"
	"sort"
)

// Covering visits the nodes that a span lies in from the program down, until visit gives false. The
// nodes of a list stand in the order of the source, so that the one to go down to is searched and
// not sought among all: a declaration is found in a long file as fast as in a short one.
func Covering(f *File, at Span, visit func(Node) bool) {
	for n := f.Program().Node(); !n.IsNil() && visit(n); {
		n = f.childCovering(n, at)
	}
}

func (f *File) childCovering(n Node, at Span) Node {
	r := n.rec()
	lay, word := &kindLayouts[r.kind], r.data
	runtime.KeepAlive(f)
	for _, s := range lay.slots {
		if s == slotSpan {
			word += 2
			continue
		}
		w := word
		if !lay.inline {
			w = f.word(word)
			word++
		}
		if s == slotNodes {
			w = f.itemCovering(w, at)
		}
		if child := (Node{node: node{f, NodeID(w)}}); w != 0 && child.Span().Covers(at) {
			return child
		}
	}
	return Node{}
}

// itemCovering gives the ID of the first node of a list that ends no earlier than a span, or 0.
func (f *File) itemCovering(list uint32, at Span) uint32 {
	id := func(i int) NodeID { return NodeID(f.word(list + 1 + uint32(i))) }
	i, ok := firstEnding(int(f.word(list)), at.End, func(i int) (uint32, bool) {
		if id(i) == 0 {
			return 0, false
		}
		return node{f, id(i)}.Span().End, true
	})
	if !ok {
		return 0
	}
	return uint32(id(i))
}

// firstEnding searches the first item that ends no earlier than a place. An item that is left out
// has no end, and stands for the next one that has.
func firstEnding(count int, at uint32, end func(i int) (uint32, bool)) (int, bool) {
	next := func(i int) (ends uint32, item int) {
		for ; i < count; i++ {
			if ends, ok := end(i); ok {
				return ends, i
			}
		}
		return 0, count
	}
	first := sort.Search(count, func(i int) bool {
		ends, item := next(i)
		return item == count || ends >= at
	})
	_, item := next(first)
	return item, item < count
}
