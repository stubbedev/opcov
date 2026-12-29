package types

import "strings"

const keyBits = 58

var (
	textLiterals = kinds(KindStringLit, KindClassStringLit)
	plainKinds   = textLiterals | kinds(KindIntLit, KindTrue, KindFalse, KindNull)
)

type shapeOutline struct {
	keys   uint64
	sealed bool
	plain  bool
}

func (a *Arena) outline(id ID) shapeOutline {
	o, known := a.outlines[id]
	if known {
		return o
	}
	if a.outlines == nil {
		a.outlines = map[ID]shapeOutline{}
	}
	o = a.outlineOf(id)
	a.outlines[id] = o
	return o
}

func (a *Arena) outlineOf(id ID) shapeOutline {
	n := a.nodes[id]
	if n.kind != KindShape || n.d == 0 || n.a != 0 || n.flags&(flagUnsealed|flagTemplate) != 0 {
		return shapeOutline{}
	}
	o := shapeOutline{sealed: true, plain: n.flags&flagUnorderedKeys == 0}
	for _, item := range a.list(n) {
		i := &a.nodes[item]
		if !interned.has(a.nodes[i.a].kind) {
			return shapeOutline{}
		}
		o.keys |= 1 << (mix(0, uint64(i.a)) >> keyBits)
		o.plain = o.plain && i.flags&flagOptional == 0 && a.plainValue(ID(i.b))
	}
	return o
}

func (a *Arena) plainValue(id ID) bool {
	if a.nodes[id].kind != KindShape {
		return plainKinds.has(a.nodes[id].kind)
	}
	if !a.outline(id).plain {
		return false
	}
	for _, item := range a.list(a.nodes[id]) {
		if a.nodes[a.nodes[item].b].kind == KindClassStringLit {
			return false
		}
	}
	return true
}

func (a *Arena) unlike(j joining, x, y ID) bool {
	if a.signed && a.losesSignature(x, y) {
		return true
	}
	if !j.outlined || a.nodes[x].kind != KindShape || a.nodes[y].kind != KindShape {
		return false
	}
	ox, oy := a.outline(x), a.outline(y)
	switch {
	case !ox.sealed || !oy.sealed:
		return false
	case ox.keys&^oy.keys != 0 && oy.keys&^ox.keys != 0:
		return true
	case !ox.plain || !oy.plain:
		return false
	}
	return a.plainUnlike(a.list(a.nodes[x]), a.list(a.nodes[y]))
}

func (a *Arena) plainUnlike(bigger, smaller []ID) bool {
	if len(bigger) < len(smaller) {
		bigger, smaller = smaller, bigger
	}
	extra := len(bigger) - len(smaller)
	if extra > 1 {
		return true
	}
	differing, skipped := extra, 0
	for i, id := range smaller {
		x, y := &a.nodes[id], &a.nodes[bigger[i+skipped]]
		if x.a != y.a && skipped < extra {
			skipped++
			y = &a.nodes[bigger[i+skipped]]
		}
		if x.a != y.a {
			return false
		}
		if a.valuesDiffer(ID(x.b), ID(y.b)) {
			differing++
		}
		if differing > 1 {
			return true
		}
	}
	return differing == 1 && len(bigger) == 1 && a.valuesStayApart(ID(a.nodes[bigger[0]].b), ID(a.nodes[smaller[0]].b))
}

func (a *Arena) valuesDiffer(x, y ID) bool {
	nx, ny := a.nodes[x], a.nodes[y]
	if x == y || !textLiterals.has(nx.kind) || !textLiterals.has(ny.kind) || nx.kind == KindStringLit && ny.kind == KindStringLit {
		return x != y
	}
	return !strings.EqualFold(a.str(nx.a, nx.b), a.str(ny.a, ny.b))
}

func (a *Arena) valuesStayApart(x, y ID) bool {
	kx, ky := a.nodes[x].kind, a.nodes[y].kind
	return kx != KindShape && ky != KindShape && (!boolKinds.has(kx) || !boolKinds.has(ky))
}
