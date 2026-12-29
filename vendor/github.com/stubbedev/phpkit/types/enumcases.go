package types

import (
	"slices"
	"strings"
)

var casesOrNull = kinds(KindEnumCase, KindNull)

func sameCase(x, y Type) bool {
	return x.Name() == y.Name() && strings.EqualFold(x.Class(), y.Class())
}

type caseWalk struct {
	cases Type
	at    int
}

func (w *caseWalk) reaches(x Type) bool {
	for ; w.at < w.cases.NumAtoms(); w.at++ {
		y := w.cases.Atom(w.at)
		if y.id == x.id {
			return true
		}
		if Compare(y, x) > 0 {
			return false
		}
	}
	return false
}

// casesOfOneEnum tells whether two types, one of them a union, hold nothing but
// cases of the same enum, and null, which comes after all cases.
func casesOfOneEnum(x, y Type) bool {
	return x.a == y.a && (x.IsUnion() || y.IsUnion()) && startsWithCase(x) && x.a.holdCasesLike(x, x, y)
}

// hasCase tells whether a union holds nothing but cases, and null, of which t is one.
func hasCase(union, t Type) bool {
	return union.a == t.a && t.Kind() == KindEnumCase && union.IsUnion() && !union.Benevolent() && onlyOf(union, casesOrNull) && holdsAtom(union, t)
}

func startsWithCase(t Type) bool { return t.Atom(0).n().kind == KindEnumCase }

// holdCasesLike tells whether types hold only cases of the enum of which another
// one starts with a case, and null.
func (a *Arena) holdCasesLike(of Type, ts ...Type) bool {
	first := of.Atom(0).n()
	for _, t := range ts {
		if t.a != a || t.Benevolent() {
			return false
		}
		for at := range t.NumAtoms() {
			switch n := t.Atom(at).n(); n.kind {
			case KindNull:
			case KindEnumCase:
				if n.a != first.a || n.b != first.b {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

// joinedCases joins cases of one enum, and null, which never meet each other.
func (a *Arena) joinedCases(ts []Type) Type {
	mark := len(a.scratch)
	defer a.truncate(mark)
	for _, t := range ts {
		a.takeAtoms(t)
	}
	a.arrange(a.scratch[mark:])
	a.scratch = a.scratch[:mark+len(slices.Compact(a.scratch[mark:]))]
	return a.casesFrom(mark)
}

func holdsCases(container, input Type) bool {
	in := caseWalk{cases: container}
	for at := range input.NumAtoms() {
		if !in.reaches(input.Atom(at)) {
			return false
		}
	}
	return true
}

func (a *Arena) casesBesides(from, remove Type) Type {
	mark := len(a.scratch)
	defer a.truncate(mark)
	removed := caseWalk{cases: remove}
	for at := range from.NumAtoms() {
		if x := from.Atom(at); !removed.reaches(x) {
			a.scratch = append(a.scratch, x.id)
		}
	}
	return a.casesFrom(mark)
}

func (a *Arena) sharedCases(x, y Type) Type {
	mark := len(a.scratch)
	defer a.truncate(mark)
	in := caseWalk{cases: y}
	for at := range x.NumAtoms() {
		if atom := x.Atom(at); in.reaches(atom) {
			a.scratch = append(a.scratch, atom.id)
		}
	}
	return a.casesFrom(mark)
}

func (a *Arena) casesFrom(mark int) Type {
	switch ids := a.scratch[mark:]; len(ids) {
	case 0:
		return a.Never()
	case 1:
		return a.Type(ids[0])
	default:
		return a.withIDs(node{kind: KindUnion}, ids)
	}
}
