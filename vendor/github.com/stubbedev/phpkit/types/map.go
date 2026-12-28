package types

type Mapping func(atom Type) (Type, bool)

type mapping struct {
	replace     Mapping
	renormalize bool
	shared      *shared
}

func (a *Arena) Map(t Type, replace Mapping) Type {
	return a.mapped(t, mapping{replace: replace, shared: &shared{}})
}

func (a *Arena) Normalize(t Type) Type {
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
		case (changed || m.renormalize) && t.Benevolent():
			out = a.Benevolent(a.parts[mark:]...)
		case changed || m.renormalize:
			out = a.Union(a.parts[mark:]...)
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
		sub := a.mapped(child, m)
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

// mappedMember keeps the names of the properties of an object shape.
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

// MapProperties gives an object shape with other values for its properties.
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

func (a *Arena) MapSignature(callable Type, params, returns func(Type) Type) Type {
	return a.rebuildSignature(callable, CallableSpec{Form: callable.Form(), Pure: callable.Pure(), Static: callable.Static(), NoDiscard: callable.NoDiscard()}, params, returns)
}

func (a *Arena) rebuildSignature(callable Type, as CallableSpec, params, returns func(Type) Type) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for tpl := range callable.Templates() {
		a.parts = append(a.parts, tpl)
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
