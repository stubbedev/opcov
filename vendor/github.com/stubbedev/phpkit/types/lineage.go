package types

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
)

type lineage uint8

const (
	heldClass lineage = 1 << iota
	heldBelow
)

// lineages tells by hash which classes are held, and which ones have a held
// class below them. It is asked about a class, or an intersection of classes,
// that was traced: own are the hashes of its classes, and above those of what
// they extend. Of is the type whose classes are held, and maybe more, or 0. Those of the held
// classes that may share objects with a class that is neither above nor below them are shared.
type lineages struct {
	of         ID
	known      map[uint64]lineage
	own, above []uint64
	shared     []ID
}

func newLineages() *lineages { return &lineages{known: map[uint64]lineage{}} }

func (l *lineages) reset() {
	clear(l.known)
	l.of, l.shared = 0, l.shared[:0]
}

func (l *lineages) forget() {
	if l != nil {
		l.reset()
	}
}

// holdAll holds the classes of a type that has some atoms. Those of the type that
// was joined last are held already, as adding to it one by one asks for them again.
func (l *lineages) holdAll(a *Arena, of ID, atoms []ID) {
	if l.of == of {
		return
	}
	l.reset()
	for _, id := range atoms {
		if t := a.Type(id); classesOnly(t) {
			l.trace(a.normalizer().h, t)
			l.holdOwn(a.normalizer().h, t)
		}
	}
}

func classHash(class string) uint64 {
	h := uint64(0)
	for _, c := range []byte(class) {
		h = mix(h, uint64(token.LowerASCII(c)))
	}
	return h
}

// classesOnly tells whether t is a class, or an intersection of classes and
// nothing else.
func classesOnly(t Type) bool {
	if t.Kind() != KindIntersection {
		return t.Kind() == KindNamed
	}
	for part := range t.Elems() {
		if part.Kind() != KindNamed {
			return false
		}
	}
	return true
}

func (l *lineages) trace(h Hierarchy, t Type) {
	l.own, l.above = l.own[:0], l.above[:0]
	if t.Kind() == KindNamed {
		l.traceClass(h, t.Class())
		return
	}
	for part := range t.Elems() {
		l.traceClass(h, part.Class())
	}
}

func (l *lineages) traceClass(h Hierarchy, class string) {
	l.own = append(l.own, classHash(class))
	for ancestor := range h.Ancestors(class) {
		l.above = append(l.above, classHash(ancestor))
	}
}

// hold adds what was traced. An intersection is held as one of its classes, and
// lies below all of them: what extends it extends that one, and one of its
// classes extends whatever it extends.
func (l *lineages) hold() {
	as := l.heldAs()
	for _, class := range l.own {
		l.known[class] |= heldBelow
	}
	for _, ancestor := range l.above {
		l.known[ancestor] |= heldBelow
	}
	l.known[as] |= heldClass
}

// holdOwn adds a type of the arena that was traced.
func (l *lineages) holdOwn(h Hierarchy, t Type) {
	l.hold()
	if t.Kind() == KindNamed && !onlyRelated(h, t) {
		l.shared = append(l.shared, t.id)
	}
}

// meets tells whether what was traced may extend a class that is held, or the
// other way around.
func (l *lineages) meets() bool {
	held := func(class uint64) bool { return l.known[class]&heldClass != 0 }
	return l.known[l.heldAs()] != 0 || slices.ContainsFunc(l.own, held) || slices.ContainsFunc(l.above, held)
}

// heldAs gives which class of an intersection to hold it as: one that is not
// known yet, if there is any, for it meets the fewest others.
func (l *lineages) heldAs() uint64 {
	for _, class := range l.own {
		if l.known[class] == 0 {
			return class
		}
	}
	return l.own[0]
}
