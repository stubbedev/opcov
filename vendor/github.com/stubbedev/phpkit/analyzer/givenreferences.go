package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// givenItems is an array that is taken apart: the slot it is in, or the references that
// it may hold where it is in none.
type givenItems struct {
	from   slot
	placed bool
	loose  []slotReference
}

func (g givenItems) within(key types.Type) givenItems {
	if g.placed {
		g.from = g.from.within(key)
	}
	return g
}

func (a *Analyzer) itemsGiven(value ast.Expr, s *scope) givenItems {
	if a.peeking() || s.references.live() == 0 {
		return givenItems{}
	}
	if from := a.placesOf(value, s); len(from) == 1 {
		return givenItems{from: from[0].slot, placed: true}
	}
	return givenItems{loose: a.referencesGiven(value, s)}
}

func (a *Analyzer) placesOf(value ast.Expr, s *scope) []slotReference {
	a.quiet++
	defer func() { a.quiet-- }()
	return a.referencedSlots(token.TextNone, value, s)
}

// copyParts makes what refers into the parts of an array refer into the copies that
// destructuring makes of them.
func (a *Analyzer) copyParts(target ast.Expr, from givenItems, s *scope) {
	if !from.placed && len(from.loose) == 0 {
		return
	}
	for i, item := range codex.Destructured(target).All() {
		if item.IsNil() || item.ByRef() {
			continue
		}
		key := a.arena.IntLit(int64(i))
		if !item.Key().IsNil() {
			key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
		}
		a.copyGiven(item.Value(), from.within(key), s)
	}
}

func (a *Analyzer) copyGiven(target ast.Expr, from givenItems, s *scope) {
	if destructures(target) {
		a.copyParts(target, from, s)
		return
	}
	at := a.placesOf(target, s)
	switch {
	case len(at) != 1:
	case from.placed:
		a.copySlot(from.from, at[0], s)
	default:
		a.referLoosely(from.loose, at[0], s)
	}
}

// referencesGiven gives the references to items of the arrays that an expression reads and
// may hand on in what it gives.
func (a *Analyzer) referencesGiven(value ast.Expr, s *scope) []slotReference {
	var given []slotReference
	ast.Walk(value.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl:
			return false
		case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindArrayDimFetch:
			from := a.placesOf(ast.Narrow[ast.Expr](n), s)
			for _, at := range from {
				given = append(given, a.referencesInside(at.slot, s)...)
			}
			return len(from) == 0
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindBinary, ast.KindIsset, ast.KindCast, ast.KindUnary:
			if n.ID() != value.ID() {
				if ev, ok := a.evaluation(ast.Narrow[ast.Expr](n), 0); !ok || a.anyOf(ev.typ, mayHoldItems) {
					given = append(given, a.referencesGiven(ast.Narrow[ast.Expr](n), s)...)
				}
				return false
			}
			if call, ok := ast.As[ast.Call](n); ok && a.callsNamed(call, token.TextCompact) {
				names, _ := a.compactedNames(call.Args())
				for _, name := range names {
					given = append(given, a.referencesInside(slot{variable: name}, s)...)
				}
			}
		}
		return true
	})
	return given
}

// heldInItself gives what an assignment leaves where the value holds a reference to what it
// is assigned to. PHP makes an array then that is an item of itself.
func (a *Analyzer) heldInItself(as ast.Assign, value valued, s *scope) valued {
	if s.references.live() == 0 || a.peeking() || value.typ.IsNil() || !a.anyOf(value.typ, isArray) {
		return value
	}
	given := a.referencesGiven(as.Value(), s)
	if len(given) == 0 {
		return value
	}
	for _, at := range a.placesOf(as.Target(), s) {
		if slices.ContainsFunc(given, func(r slotReference) bool {
			return r.name == at.base() || r.covers(at.slot, false) != absent
		}) {
			return value.each(a.withUnknownItems)
		}
	}
	return value
}

// withUnknownItems leaves of an array its keys only.
func (a *Analyzer) withUnknownItems(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) {
			return atom, true
		}
		size := sizeOf(atom.NonEmpty())
		if atom.IsList() {
			return a.arena.List(a.arena.Mixed(types.MixedAny), size), true
		}
		key, _ := a.keyValue(atom)
		return a.arena.Array(key, a.arena.Mixed(types.MixedAny), size), true
	})
}

// referLoosely makes the variables of references that something handed on refer to the
// outermost items of what it was put in that may hold what they do, and without
// StrictAliases, which forgets all that is below those, to the ones further down as well.
func (a *Analyzer) referLoosely(given []slotReference, at slotReference, s *scope) {
	if len(given) > 0 {
		a.referBelow(given, a.slotValue(at.slot, s).typ, at, s)
	}
}

// referReturned is referLoosely for what an expression gives. The items that array_map() makes
// are what a function returned, so that only what is in them may be a reference.
func (a *Analyzer) referReturned(value ast.Expr, at slotReference, s *scope) {
	mapper, maps := a.mapperOf(value)
	from := value
	if maps && a.takesNoItems(mapper) {
		from = mapper
	}
	given := a.referencesGiven(from, s)
	if len(given) == 0 {
		return
	}
	put := a.slotValue(at.slot, s).typ
	if maps {
		at.keys = append(slices.Clip(at.keys), a.arena.ArrayKey())
		put = a.itemTypes(put)
	}
	a.referBelow(given, put, at, s)
}

// mapperOf gives the function written in a call of array_map().
func (a *Analyzer) mapperOf(value ast.Expr) (mapper ast.Expr, ok bool) {
	c, called := ast.As[ast.Call](value)
	if !called || !a.callsNamed(c, functionArrayMap) || c.Args().Args().Len() == 0 {
		return mapper, false
	}
	mapper = c.Args().Args().At(mapperArg).Value()
	return mapper, isWrittenLambda(mapper)
}

// takesNoItems tells whether the native types of what a lambda takes leave out arrays and
// objects, so that nothing it is given can hold a reference.
func (a *Analyzer) takesNoItems(lambda ast.Expr) bool {
	for _, p := range lambdaParams(lambda).All() {
		if native := a.native(p.Type()); native.IsNil() || a.anyOf(native, mayHoldItems) {
			return false
		}
	}
	return true
}

func (a *Analyzer) referBelow(given []slotReference, put types.Type, at slotReference, s *scope) {
	for _, r := range given {
		held, ok := s.get(r.name)
		if !ok {
			continue
		}
		loose, items := at, put
		loose.name, loose.maybe, loose.loose, loose.path = r.name, true, true, token.TextNone
		loose.keys = slices.Clone(at.keys)
		for len(loose.keys) < slotDepthLimit-1 && !items.IsNil() {
			if items = a.itemTypes(items); items.IsNil() {
				break
			}
			loose.keys = append(loose.keys, a.arena.ArrayKey())
			if a.mayBeSame(items, held.typ) || len(loose.keys) == slotDepthLimit-1 && a.anyOf(items, mayHoldItems) {
				a.register(loose, s)
				if a.forgetsAliases() {
					break
				}
			}
		}
	}
}

// syncLoosely lets a write to a variable or to the array that a loose reference is to
// reach the other one, and tells whether it did. Which item it is of is not known: what
// is held is forgotten with StrictAliases, and may else be what was written.
func (a *Analyzer) syncLoosely(at int, r slotReference, stored valued, s *scope) bool {
	held, _ := s.get(r.name)
	toSlot := r.owed || a.replacedValue(r.written, held.valued)
	toVariable := r.stored == (valued{}) || a.replacedValue(r.stored, stored)
	toSlot = toSlot && !a.forgotten(at, stored)
	toVariable = toVariable && !a.forgotten(at, held.valued)
	if toSlot {
		a.itemsWritten = true
		unknown := r
		unknown.deep = a.forgetsAliases()
		a.fill(unknown, held.valued, s)
		s.slotWritten(r.slot)
	}
	if toVariable {
		if a.forgetsAliases() {
			held.valued = a.anyWritten()
		} else {
			held.valued = held.with(stored, a.either)
		}
		s.assignCell(r.name, held.valued)
		s.doubtBeneath(r.name)
	}
	r.maybe, r.moved = true, false
	held, _ = s.get(r.name)
	r.written, r.stored = held.valued, a.slotValue(r.slot, s)
	a.noteReference(at, r, s)
	return toSlot || toVariable
}

// forgotten tells whether what one side of a loose reference holds was forgotten since a
// write is followed, which doing so once more would not change.
func (a *Analyzer) forgotten(at int, held valued) bool {
	return isUnknown(held.typ) && (held.native.IsNil() || isUnknown(held.native)) && slices.Contains(a.synced, int32(at))
}

// replacedValue tells whether a value is another one than what was held, and not the same
// of which more is known.
func (a *Analyzer) replacedValue(before, now valued) bool {
	return now.doubted && !before.doubted || before.typ != now.typ && (before.typ.IsNil() || now.typ.IsNil() || !a.check.Contains(before.typ, now.typ))
}

// referencesCarried gives the references in what a target holds that the new value of it may
// keep, as after $all = array_values($all).
func (a *Analyzer) referencesCarried(as ast.Assign, s *scope) []slotReference {
	if as.ByRef() || destructures(as.Target()) || a.peeking() || s.references.live() == 0 {
		return nil
	}
	at := a.placesOf(as.Target(), s)
	if len(at) != 1 {
		return nil
	}
	carried := a.referencesGiven(as.Value(), s)
	if as.Op() == token.PlusEqual {
		carried = append(carried, a.referencesInside(at[0].slot, s)...)
	}
	return slices.DeleteFunc(carried, func(r slotReference) bool { return r.base() != at[0].base() })
}

func (a *Analyzer) carryReferences(as ast.Assign, carried []slotReference, s *scope) {
	if len(carried) == 0 {
		return
	}
	if at := a.placesOf(as.Target(), s); len(at) == 1 {
		a.referLoosely(carried, at[0], s)
	}
}

// addReferences makes what refers into the array that += or ??= may take items of refer to
// those items in the target too.
func (a *Analyzer) addReferences(as ast.Assign, s *scope) {
	if as.Op() != token.PlusEqual && as.Op() != token.CoalesceEqual || a.peeking() || s.references.live() == 0 {
		return
	}
	if at := a.placesOf(as.Target(), s); len(at) == 1 {
		a.referReturned(as.Value(), at[0], s)
	}
}
