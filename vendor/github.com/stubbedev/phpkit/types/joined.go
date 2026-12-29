package types

const joinedOrigin = flagJoined | flagJoinedNull | flagJoinedItems

var itemless = kinds(KindNamed, KindObject, KindObjectShape, KindCallable, KindIntersection, KindTemplate, KindVoid, KindNever)

func (a *Arena) MarkJoinedMixed(mark bool) { a.joins = mark }

func (t Type) Joined() bool {
	return t.Kind() == KindMixed && t.n().flags&(flagJoined|flagJoinedNull) != 0
}

// Union gives the type of the values of any of ts, joined where one holds another.
func (a *Arena) Union(ts ...Type) Type { return a.joinedFrom(a.union(ts), ts...) }

func (a *Arena) joinedFrom(u Type, ts ...Type) Type {
	if !a.apart && !a.joins || u.Kind() != KindMixed {
		return u
	}
	var beside flag
	for _, t := range ts {
		if !a.everyFalsy(t) {
			beside |= besideMixed(t)
		}
	}
	return a.joinedMixed(u, beside, ts...)
}

func (a *Arena) besideUntyped(items, value Type) Type {
	if !a.apart || value.Kind() != KindMixed {
		return items
	}
	n := *items.n()
	n.flags |= flagBesideUntyped
	return a.add(n)
}

func (a *Arena) withUntyped(items Type) Type {
	n := *items.n()
	n.flags &^= flagBesideUntyped
	n.a = uint32(a.own(items.Key()))
	n.b = uint32(a.own(a.Union(a.ExplicitMixed(), a.Import(items.Value()))))
	return a.add(n)
}

func (a *Arena) UnionInMixed(ts ...Type) Type { return a.union(ts) }

func (a *Arena) Unjoined(t Type) Type {
	if !t.Joined() {
		return t
	}
	return a.add(node{kind: KindMixed, aux: uint8(t.Mixed()), flags: t.n().flags & mixedOrigin &^ joinedOrigin, a: t.n().a})
}

func (a *Arena) MixedItem(item, container Type) Type {
	if !container.Joined() || !container.has(flagJoinedItems) {
		return item
	}
	return a.joinedMixed(item, flagJoined, item)
}

func (a *Arena) joinedMixed(m Type, joined flag, with ...Type) Type {
	joined = joinedIn(m.Mixed(), joined)
	known := a.knownParts(with...)
	if m.n().flags|joined == m.n().flags && m.n().e == known {
		return m
	}
	return a.add(node{kind: KindMixed, aux: uint8(m.Mixed()), flags: m.n().flags&mixedOrigin | joined, a: m.n().a, e: known})
}

func joinedIn(m MixedKind, origin flag) flag {
	if m == MixedNonNull || m == MixedTruthy {
		return origin &^ flagJoinedNull
	}
	return origin
}

func (t Type) KnownParts() Type {
	if !t.Joined() {
		return Type{}
	}
	return t.child(t.n().e)
}

func (a *Arena) knowing(m, parts Type) Type {
	n := *m.n()
	n.e = a.knownParts(parts)
	return a.add(n)
}

func (a *Arena) knownParts(ts ...Type) uint32 {
	mark := len(a.parts)
	defer a.drop(mark)
	for _, t := range ts {
		if known := t.KnownParts(); !known.IsNil() {
			a.parts = append(a.parts, known)
		}
		for atom := range t.Atoms() {
			switch {
			case atom.Kind() == KindNamed && atom.Len() == 0:
				a.parts = append(a.parts, a.Named(atom.Class(), Exact))
			case a.signed && atom.Kind() == KindCallable && atom.HasSignature():
				a.parts = append(a.parts, atom)
			}
		}
	}
	if len(a.parts) == mark {
		return 0
	}
	return uint32(a.own(a.union(a.parts[mark:])))
}

func (a *Arena) everyFalsy(t Type) bool {
	return t.IsUnion() && t.NumAtoms() == a.normalizer().known.falsy.NumAtoms() && Truthiness(t) == AlwaysFalsy
}

func besideMixed(t Type) flag {
	var beside flag
	for atom := range t.Atoms() {
		switch {
		case atom.Kind() == KindMixed:
			beside |= atom.n().flags & joinedOrigin
		case atom.Kind() == KindNever:
		case atom.Kind() == KindNull:
			beside |= flagJoinedNull | flagJoinedItems
		case typedItems(atom):
			beside |= joinedOrigin
		default:
			beside |= flagJoined
		}
	}
	return beside
}

func typedItems(atom Type) bool {
	switch {
	case atom.Kind() == KindShape:
		for item := range atom.Elems() {
			if !unknownValue(item.Value()) {
				return true
			}
		}
		return false
	case elementKinds.has(atom.Kind()):
		return !unknownValue(atom.Value())
	}
	return !itemless.has(atom.Kind())
}

func purelyMixed(arrays ...Type) bool {
	shapes, unknown := 0, false
	for _, t := range arrays {
		if t.Kind() == KindShape {
			shapes++
		} else {
			unknown = unknownValue(t.Value())
		}
	}
	return shapes == len(arrays) || shapes > 0 && unknown
}

func unknownValue(t Type) bool { return t.IsNil() || t.Kind() == KindMixed && !t.Joined() }
