package types

// Mapping gives what takes the place of a type, or false to go on within it.
type Mapping func(atom Type) (Type, bool)

type mapping struct {
	replace     Mapping
	renormalize bool
	lenient     bool
	strict      bool
	decimalKeys bool
	widens      bool
	shared      *shared
}

// Map replaces the types that replace knows, also inside others.
func (a *Arena) Map(t Type, replace Mapping) Type {
	defer a.Relate().Done()
	return a.mapped(t, mapping{replace: replace, shared: &shared{}})
}

// MapWider is Map for a replace that gives types that hold more. It leaves what a type is known
// not to be as it is, as a type that excludes more holds less.
func (a *Arena) MapWider(t Type, replace Mapping) Type {
	defer a.Relate().Done()
	return a.mapped(t, mapping{replace: replace, widens: true, shared: &shared{}})
}

// Strict takes the leniency from every union in a type.
func (a *Arena) Strict(t Type) Type {
	defer a.Relate().Done()
	return a.mapped(t, mapping{replace: unreplaced, strict: true, shared: &shared{}})
}

// Normalize builds the type again from its parts, for another setting of the arena.
func (a *Arena) Normalize(t Type) Type {
	defer a.Relate().Done()
	return a.mapped(t, mapping{replace: unreplaced, renormalize: true, shared: &shared{}})
}

func unreplaced(Type) (Type, bool) { return Type{}, false }

func (a *Arena) mapped(t Type, m mapping) Type {
	if t.IsNil() {
		return t
	}
	if done, ok := m.shared.seen(t); ok {
		return done
	}
	out := a.mappedOnce(t, m)
	m.shared.keep(t, out)
	return out
}

func (a *Arena) mappedOnce(t Type, m mapping) Type {
	if !t.IsUnion() {
		if replaced, ok := m.replace(t); ok {
			return a.Import(replaced)
		}
	}
	if t.IsUnion() {
		mark := len(a.parts)
		changed := t.a != a
		for at := range t.Len() {
			atom := t.At(at)
			sub := a.mapped(atom, m)
			changed = changed || sub.a != atom.a || sub.id != atom.id
			a.parts = append(a.parts, sub)
		}
		out := t
		switch {
		case m.lenient, (changed || m.renormalize) && t.Benevolent() && !m.strict:
			out = a.Benevolent(a.parts[mark:]...)
		case changed || m.renormalize || m.strict && t.Benevolent():
			out = a.UnionInMixed(a.parts[mark:]...)
		}
		a.drop(mark)
		return out
	}
	src := *t.n()
	n := src
	f := layouts[n.kind]
	changed := t.a != a
	for _, field := range [...]struct {
		has fields
		at  *uint32
	}{{typeA, &n.a}, {typeB, &n.b}, {typeE, &n.e}} {
		if !f.has(field.has) || *field.at == 0 {
			continue
		}
		child := t.child(*field.at)
		sub := a.mappedChild(n.kind, child, m)
		if m.decimalKeys && field.at == &n.a && holdsKeys(n.kind) {
			sub = a.withDecimalKeys(child, sub)
		}
		changed = changed || sub.a != child.a || sub.id != child.id
		*field.at = uint32(a.own(sub))
	}
	if f.has(originE) && n.e != 0 {
		n.e = uint32(a.own(t.child(n.e)))
	}
	if !f.has(listCD) {
		if !changed {
			return t
		}
		return a.rebuilt(t, n)
	}
	mark := len(a.parts)
	for _, id := range t.all() {
		child := Type{t.a, id}
		sub := a.mappedMember(src.kind, child, m)
		changed = changed || sub.a != child.a || sub.id != child.id
		a.parts = append(a.parts, sub)
	}
	out := t
	if changed {
		if f.has(textAB) {
			n.a, n.b = a.intern(t.text())
		}
		if f.has(textCD) {
			n.c, n.d = a.intern(t.a.str(src.c, src.d))
		}
		out = a.withList(n, a.parts[mark:])
	}
	a.drop(mark)
	return out
}

func (a *Arena) mappedChild(of Kind, child Type, m mapping) Type {
	if !subtractingKinds.has(of) {
		return a.mapped(child, m)
	}
	if m.widens {
		return child
	}
	m.shared = &shared{}
	return a.exactly(func() Type { return a.mapped(child, m) })
}

func (a *Arena) mappedMember(of Kind, member Type, m mapping) Type {
	if of != KindObjectShape {
		return a.mapped(member, m)
	}
	return a.withValue(member, a.mapped(member.Value(), m))
}

func (a *Arena) withValue(item, value Type) Type {
	if item.a == a && value == item.Value() {
		return item
	}
	return a.ShapeItem(item.Key(), value, item.Optional())
}

// MapProperties replaces the types of the items of a shape.
func (a *Arena) MapProperties(shape Type, value func(name string, held Type) Type) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	changed := false
	for item := range shape.Elems() {
		name, _ := item.Key().StringValue()
		mapped := a.withValue(item, value(name, item.Value()))
		changed = changed || mapped != item
		a.parts = append(a.parts, mapped)
	}
	if !changed {
		return shape
	}
	return a.ObjectShape(a.parts[mark:], shape.Unsealed())
}

func (a *Arena) drop(mark int) { a.parts = a.parts[:mark] }

func (a *Arena) rebuilt(from Type, n node) Type {
	if n.kind == KindList {
		n.a = a.listBound(a.Type(ID(n.a)))
	}
	f := layouts[n.kind]
	if f.has(textAB) {
		n.a, n.b = a.intern(from.text())
	}
	if f.has(textCD) {
		held := from.n()
		n.c, n.d = a.intern(from.a.str(held.c, held.d))
	}
	return a.add(n)
}

// MapSignature replaces the parameters and the result of a callable.
func (a *Arena) MapSignature(callable Type, params, returns func(Type) Type) Type {
	return a.rebuildSignature(callable, CallableSpec{Form: callable.Form(), Purity: callable.Purity(), Static: callable.Static(), NoDiscard: callable.NoDiscard()}, params, returns)
}

func (a *Arena) Instantiate(callable Type, value func(Type) Type) Type {
	return a.signature(callable, nil, CallableSpec{Form: callable.Form(), Purity: callable.Purity(), Static: callable.Static(), NoDiscard: callable.NoDiscard()}, value, value)
}

func (a *Arena) rebuildSignature(callable Type, as CallableSpec, params, returns func(Type) Type) Type {
	return a.signature(callable, callable.templateIDs(), as, params, returns)
}

func (a *Arena) signature(callable Type, own []ID, as CallableSpec, params, returns func(Type) Type) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for _, id := range own {
		a.parts = append(a.parts, Type{callable.a, id})
	}
	templates := len(a.parts)
	for p := range callable.Elems() {
		param := a.Param(ParamSpec{
			Type: params(p.ParamType()), Default: p.ParamDefault(), Name: p.Name(), ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: p.Optional(),
		})
		a.parts = append(a.parts, param)
	}
	as.Signature = callable.HasSignature()
	as.Templates, as.Params, as.Return = a.parts[mark:templates], a.parts[templates:], returns(callable.Return())
	as.Origin, _ = callable.Origin()
	return a.Callable(as)
}
