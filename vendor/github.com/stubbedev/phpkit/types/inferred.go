package types

import "github.com/stubbedev/phpkit/token"

// Inferred is the type to keep of what a body gives: what code writes as one
// value is not taken as the only one, and a union accepts what any member of it
// accepts, as nobody declared the others. What a type lacks stays as it is, since
// it would lack more if that were widened.
func (a *Arena) Inferred(t Type) Type { return a.unliteral(t, mapping{lenient: true}) }

// Passed is the type to keep of what a call passes: like Inferred, but a union accepts no more
// than it did, as somebody may have declared it.
func (a *Arena) Passed(t Type) Type { return a.unliteral(t, mapping{}) }

func (a *Arena) unliteral(t Type, m mapping) Type {
	if t.Kind() == KindTrue || t.Kind() == KindFalse {
		return a.Bool()
	}
	defer a.Relate().Done()
	return a.unliteralPart(t, m)
}

func (a *Arena) unliteralPart(t Type, m mapping) Type {
	m.replace = func(atom Type) (Type, bool) { return a.unliteralAtom(atom, m) }
	m.decimalKeys, m.shared = true, &shared{}
	return a.mapped(t, m)
}

func (a *Arena) unliteralAtom(atom Type, m mapping) (Type, bool) {
	if !atom.Subtracted().IsNil() {
		return atom, true
	}
	switch atom.Kind() {
	case KindIntLit:
		return a.Int(), true
	case KindFloatLit:
		return a.Float(), true
	case KindStringLit:
		if atom.Literal() == token.TextNone {
			return a.String(Literal), true
		}
		return a.String(literalFlags(atom.Literal()) &^ decimalFlags), true
	case KindShapeItem:
		return a.withValue(atom, a.unliteralPart(atom.Value(), m)), true
	case KindCallable:
		return atom, true
	}
	return Type{}, false
}

// ArrayDepth tells how deep a type holds arrays in arrays.
func ArrayDepth(t Type) int { return arrayDepth(t, map[ID]int{}) }

func arrayDepth(t Type, known map[ID]int) int {
	if t.IsNil() {
		return 0
	}
	if depth, ok := known[t.id]; ok {
		return depth
	}
	depth := 0
	switch {
	case generalArrays.has(t.Kind()):
		depth = 1 + arrayDepth(t.Value(), known)
	case t.Kind() == KindShapeItem:
		depth = arrayDepth(t.Value(), known)
	case t.IsUnion(), t.Kind() == KindShape, t.Kind() == KindNamed, t.Kind() == KindIntersection:
		for part := range t.Elems() {
			depth = max(depth, arrayDepth(part, known))
		}
		if t.Kind() == KindShape {
			depth++
		}
	}
	known[t.id] = depth
	return depth
}

// Flattened gives up what arrays hold in arrays beyond a depth.
func (a *Arena) Flattened(t Type, depth int) Type {
	return a.Map(t, func(atom Type) (Type, bool) {
		switch {
		case atom.Kind() == KindShapeItem:
			return a.withValue(atom, a.Flattened(atom.Value(), depth-1)), true
		case !holdsKeys(atom.Kind()) && !generalArrays.has(atom.Kind()):
			return Type{}, false
		case depth == 0:
			return a.Mixed(MixedAny), true
		case atom.Kind() == KindShape || atom.Value().IsNil():
			return Type{}, false
		}
		return a.withArrayValue(atom, a.Flattened(atom.Value(), depth-1)), true
	})
}

func holdsKeys(k Kind) bool { return k == KindArray || k == KindShape }

// withDecimalKeys adds the integers that PHP makes of strings like '1' when they
// are keys, which only code that declares the key a string can leave out.
func (a *Arena) withDecimalKeys(written, key Type) Type {
	for atom := range written.Atoms() {
		if atom.Kind() == KindString && atom.StringFlags()&NonDecimalInt == 0 {
			return a.Benevolent(key, a.Int())
		}
	}
	return key
}
