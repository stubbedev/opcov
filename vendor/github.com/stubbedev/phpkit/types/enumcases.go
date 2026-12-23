package types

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

func casesOfOneEnum(x, y Type) bool {
	if x.a != y.a || !x.IsUnion() && !y.IsUnion() || x.Benevolent() || y.Benevolent() {
		return false
	}
	first := x.Atom(0).n()
	if first.kind != KindEnumCase {
		return false
	}
	for _, t := range [...]Type{x, y} {
		for at := range t.NumAtoms() {
			if n := t.Atom(at).n(); n.kind != KindEnumCase || n.a != first.a || n.b != first.b {
				return false
			}
		}
	}
	return true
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
