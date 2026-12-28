package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) functionReturnType(fn codex.Member) types.Type {
	if a.cb.Builtin(fn.File()) {
		return a.arena.Import(fn.Type())
	}
	return a.described(a.arena.Import(fn.Native()), a.arena.Import(fn.DocType()))
}

func (a *Analyzer) memberType(look codex.Lookup) types.Type {
	m := look.Member()
	if a.cb.Builtin(m.File()) {
		return look.Type(a.arena)
	}
	if m.Native().Kind() == types.KindVoid && codex.ImpliesReturn(m.Name()) {
		return a.arena.Void()
	}
	return look.Decided(a.arena, a.described)
}

func (a *Analyzer) decided(native, doc, def types.Type) types.Type {
	t := a.described(native, doc)
	if def.Kind() == types.KindNull && settled(t) && a.neverNull(t) {
		return a.arena.Union(t, a.arena.Null())
	}
	return t
}

func isNull(t types.Type) bool { return t.Kind() == types.KindNull }

func (a *Analyzer) described(native, doc types.Type) types.Type {
	switch {
	case doc.IsNil() || doc == native:
		return native
	case isUnknown(native) || !settled(native):
		return doc
	}
	nullable := a.anyOf(native, isNull)
	if !settled(doc) {
		if a.anyOf(doc, unbounded) {
			return native
		}
		if nullable && a.neverNull(a.expand(a.branches(doc))) {
			return a.arena.Union(doc, a.arena.Null())
		}
		return doc
	}
	if !nullable && a.anyOf(doc, isNull) {
		doc = a.without(doc, types.KindNull)
	}
	if a.without(native, types.KindNull).Kind() == types.KindIterable {
		doc = a.arena.Map(doc, func(atom types.Type) (types.Type, bool) {
			if atom.Kind() != types.KindArray {
				return atom, true
			}
			return a.arena.Iterable(atom.Key(), atom.Value()), true
		})
	}
	if !a.check.Contains(native, doc) {
		doc = a.expand(doc)
		if !a.check.Contains(native, doc) {
			return native
		}
	}
	if !native.IsUnion() {
		if nullable && !a.anyOf(doc, isNull) {
			return a.arena.Union(doc, a.arena.Null())
		}
		return doc
	}
	var described uint64
	for i := range doc.NumAtoms() {
		d := doc.Atom(i)
		var containing, overlapping uint64
		for j := range native.NumAtoms() {
			n := native.Atom(j)
			switch {
			case a.check.Contains(n, d):
				containing |= 1 << j
			case a.check.Intersect(a.arena, n, d).Kind() != types.KindNever:
				overlapping |= 1 << j
			}
		}
		if containing != 0 {
			described |= containing
		} else {
			described |= overlapping
		}
	}
	mark := len(a.typeBuf)
	a.typeBuf = append(a.typeBuf, doc)
	for j := range native.NumAtoms() {
		if described&(1<<j) == 0 {
			a.typeBuf = append(a.typeBuf, native.Atom(j))
		}
	}
	t := a.arena.Union(a.typeBuf[mark:]...)
	a.typeBuf = a.typeBuf[:mark]
	return t
}

func unbounded(atom types.Type) bool {
	return isUnknown(atom) || atom.Kind() == types.KindTemplate && isUnknown(atom.Bound())
}
