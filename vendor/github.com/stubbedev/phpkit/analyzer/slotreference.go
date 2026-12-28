package analyzer

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	slotDepthLimit = 3
	sharedCellKey  = "\\cell\\"
)

type slot struct {
	variable string
	property ast.Expr
	root     string
	keys     []types.Type
}

type slotReference struct {
	name string
	slot
	existing bool
	path     string
	beyond   []types.Type
	written  valued
	stored   valued
	holder   types.Type
	maybe    bool
}

func (x slot) equal(y slot) bool {
	return x.variable == y.variable && x.root == y.root && slices.EqualFunc(x.keys, y.keys, types.Equal)
}

func (r slotReference) refersAs(o slotReference) bool {
	return r.name == o.name && r.equal(o.slot)
}

func (x slot) within(key types.Type) slot {
	x.keys = append(slices.Clip(x.keys), key)
	return x
}

func (a *Analyzer) referencedSlots(target string, source ast.Expr, s *scope) []slotReference {
	switch source.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](source))
		if name != target {
			return []slotReference{{name: target, variable: name}}
		}
		return s.slotsOf(target)
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		if path, ok := a.pathOf(source); ok {
			return []slotReference{{name: target, root: path, property: source}}
		}
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](source)
		var key types.Type
		if !d.Dim().IsNil() {
			given := a.quietly(d.Dim(), s).typ
			a.provenKey(given, d.Dim().Span())
			key = a.arena.CastKey(given)
		}
		path, pathed := a.pathOf(source)
		slots := a.referencedSlots(target, d.Array(), s)
		for i := range slots {
			slots[i].slot = slots[i].within(key)
			if pathed {
				slots[i].path, slots[i].beyond = path, nil
			} else {
				slots[i].beyond = append(slices.Clip(slots[i].beyond), key)
			}
		}
		return slots
	}
	return nil
}

func (s *scope) slotsOf(name string) []slotReference {
	var slots []slotReference
	for _, r := range s.references {
		if r.name == name {
			slots = append(slots, r)
		}
	}
	i := s.find(name)
	if i < 0 || s.vars[i].alias == 0 {
		return slots
	}
	for _, v := range s.vars {
		if v.name != name && v.alias == s.vars[i].alias {
			slots = append(slots, slotReference{name: name, variable: v.name})
		}
	}
	return slots
}

func (s *scope) detach(name string) {
	var moved []slotReference
	for _, r := range s.references {
		if r.name == name || r.variable != name {
			continue
		}
		for _, through := range s.slotsOf(name) {
			if through.variable != r.name {
				through.name, through.maybe = r.name, through.maybe || r.maybe
				through.keys = append(slices.Clip(through.keys), r.keys...)
				through.written, through.stored = r.written, r.stored
				moved = append(moved, through)
			}
		}
	}
	s.references = slices.DeleteFunc(s.references, func(r slotReference) bool { return r.name == name || r.variable == name })
	s.references = append(s.references, moved...)
	if i := s.find(name); i >= 0 {
		s.vars[i].alias = 0
	}
	s.letGo(name)
}

func (s *scope) replaceSlots(variable string) {
	s.references = slices.DeleteFunc(s.references, func(r slotReference) bool {
		return r.variable == variable && len(r.keys) > 0 || !r.property.IsNil() && isFetchedFrom(r.root, variable)
	})
}

func isFetchedFrom(key, object string) bool {
	_, ok := fetchedFrom(key, object)
	return ok
}

func (a *Analyzer) refer(slots []slotReference, s *scope) {
	for _, r := range slots {
		if len(r.keys) == 0 && r.property.IsNil() && !r.maybe {
			continue
		}
		held, ok := s.get(r.name)
		if !ok {
			return
		}
		if len(r.keys) > slotDepthLimit {
			a.register(r, s)
			continue
		}
		if a.opens(r.slot, s) {
			s.assignCell(r.name, certain(a.arena.Null()))
			held, _ = s.get(r.name)
		}
		r.written = held.valued
		a.fill(r, r.written, s)
		if r.path != token.TextNone && len(r.beyond) == 0 && !r.maybe {
			s.narrowPath(r.path, r.written)
		}
		a.register(r, s)
	}
}

// referToItem makes a variable refer to an item the array of source holds
// already, under a key of the given type.
func (a *Analyzer) referToItem(name string, source ast.Expr, key types.Type, s *scope) {
	if a.peeking() || !a.allOf(a.quietly(source, s).typ, a.holdsItems) {
		return
	}
	for _, r := range a.referencedSlots(name, source, s) {
		r.slot, r.existing, r.path = r.within(a.orArrayKey(key)), true, token.TextNone
		a.register(r, s)
	}
}

func (s *scope) doubtItems(variable string) {
	for i, r := range s.references {
		if r.existing && r.variable == variable {
			s.references[i].maybe = true
		}
	}
}

// replacedItem gives what every item of an array holds after a loop whose
// variable referred to nothing but the item at hand.
func (s *scope) replacedItem(name string) valued {
	held, ok := s.get(name)
	at := slices.IndexFunc(s.references, func(r slotReference) bool { return r.name == name })
	if !ok || held.maybe || at < 0 || !s.references[at].existing || !s.references[at].property.IsNil() || s.references[at].maybe {
		return valued{}
	}
	return held.valued
}

func (a *Analyzer) holdsItems(atom types.Type) bool {
	return isArray(atom) || isTemplate(atom) && a.allOf(a.unbound(atom), isArray)
}

func (a *Analyzer) opens(at slot, s *scope) bool {
	container, _ := a.slotContainer(at, s)
	t := container.typ
	for _, key := range at.keys {
		switch {
		case t.IsNil():
			return false
		case key.IsNil(), a.allOf(t, vivifies):
			return true
		case !a.allOf(t, isArray):
			return false
		case a.offsetPresence(t, key) == absent:
			return true
		}
		t = a.keptAt(t, key)
	}
	return false
}

func (a *Analyzer) slotContainer(at slot, s *scope) (valued, bool) {
	if at.property.IsNil() {
		held, ok := s.get(at.variable)
		return held.valued, ok
	}
	return a.quietly(at.property, s), true
}

func (a *Analyzer) slotValue(at slot, s *scope) valued {
	container, _ := a.slotContainer(at, s)
	return container.each(func(t types.Type) types.Type {
		for _, key := range at.keys {
			t = a.keptAt(t, key)
		}
		return t
	})
}

func (a *Analyzer) keptAt(container, key types.Type) types.Type {
	switch {
	case container.IsNil() || container.Kind() == types.KindNull:
		return types.Type{}
	case !a.allOf(container, isArray):
		return a.arena.ExplicitMixed()
	}
	if literalKey(key) && a.allOf(container, isShape) {
		if a.offsetPresence(container, key) == absent {
			return types.Type{}
		}
		return a.shapeValues(container, key)
	}
	_, value := a.keyValue(container)
	return value
}

func (a *Analyzer) fill(r slotReference, value valued, s *scope) {
	container, ok := a.slotContainer(r.slot, s)
	if !ok {
		return
	}
	exact, kept := s.get(r.path)
	kept = kept && r.path != token.TextNone && !exact.maybe
	defer func() {
		if kept && !r.maybe {
			s.narrowPath(r.path, exact.with(value, func(held, value types.Type) types.Type { return a.filled(held, r.beyond, value) }))
		}
	}()
	filled := container.with(value, func(held, value types.Type) types.Type {
		held = a.unbound(held)
		if r.existing {
			return a.withItemReplaced(held, r.keys, value)
		}
		return a.filled(held, r.keys, value)
	})
	if r.maybe {
		filled = container.with(filled, a.either)
	}
	if r.property.IsNil() {
		s.set(r.variable, filled)
		return
	}
	if isUnknown(filled.typ) {
		s.forgetPath(r.root)
		return
	}
	a.provenReferencedWrite(r.property, filled.typ, s)
	a.quiet++
	a.overwrite(r.property, filled, s)
	a.quiet--
}

func (a *Analyzer) filled(container types.Type, keys []types.Type, value types.Type) types.Type {
	if len(keys) == 0 {
		return value
	}
	if !container.IsNil() && !a.allOf(container, func(atom types.Type) bool { return isArray(atom) || vivifies(atom) }) {
		return container
	}
	if value.IsNil() {
		value = a.arena.Mixed(types.MixedAny)
	}
	if keys[0].IsNil() {
		return a.appended(container, a.filled(types.Type{}, keys[1:], value))
	}
	return a.withElement(container, keys[0], a.filled(a.keptAt(container, keys[0]), keys[1:], value))
}

func (a *Analyzer) withItemReplaced(container types.Type, keys []types.Type, value types.Type) types.Type {
	if len(keys) != 1 || literalKey(keys[0]) || !a.allOf(container, types.Type.IsList) {
		return a.filled(container, keys, value)
	}
	return a.arena.List(a.either(a.keptAt(container, keys[0]), a.orMixed(value)), types.NonEmptySize)
}

func (a *Analyzer) followReferences(s *scope) {
	if len(s.references) == 0 || a.peeking() {
		return
	}
	for range len(s.references) {
		if !a.syncReferences(s) {
			break
		}
	}
	for i, r := range s.references {
		s.references[i].holder = a.holderOf(r.slot, s)
	}
}

func (a *Analyzer) syncReferences(s *scope) bool {
	changed := false
	kept := s.references[:0]
	for _, r := range s.references {
		held, ok := s.get(r.name)
		if _, contained := a.slotContainer(r.slot, s); !ok || !contained {
			continue
		}
		stored := a.slotValue(r.slot, s)
		switch {
		case held.valued != r.written && (!r.existing || held.bound != boundByForeach):
			a.fill(r, held.valued, s)
			changed = true
		case stored.typ.IsNil():
			continue
		case stored != r.stored:
			if r.maybe || !a.fixedSlot(r.slot) {
				stored = stored.with(held.valued, a.either)
			}
			s.assignCell(r.name, stored)
			s.doubtBeneath(r.name)
			changed = true
		}
		r.maybe = r.maybe || !a.slotHeld(r.slot, s)
		held, _ = s.get(r.name)
		r.written, r.stored = held.valued, a.slotValue(r.slot, s)
		kept = append(kept, r)
	}
	s.references = kept
	return changed
}

func (s *scope) doubtBeneath(variable string) {
	for i, r := range s.references {
		if r.variable == variable && len(r.keys) > 0 {
			s.references[i].maybe = true
		}
	}
}

func (a *Analyzer) holderOf(at slot, s *scope) types.Type {
	container, _ := a.slotContainer(at, s)
	return container.typ
}

func (a *Analyzer) rearrangedReferences(s *scope) {
	if a.peeking() {
		return
	}
	for i, r := range s.references {
		if len(r.keys) == 0 || a.holderOf(r.slot, s) == r.holder {
			continue
		}
		r.keys = slices.Clone(r.keys)
		r.keys[0] = a.arena.ArrayKey()
		r.path, r.maybe = token.TextNone, true
		s.references[i] = r
	}
}

func (a *Analyzer) slotHeld(at slot, s *scope) bool {
	t := a.holderOf(at, s)
	for _, key := range at.keys {
		if t.IsNil() || literalKey(key) && a.allOf(t, isShape) && a.offsetPresence(t, key) != present {
			return false
		}
		t = a.keptAt(t, key)
	}
	return true
}

func (a *Analyzer) storeReferences(as ast.Assign, s *scope) {
	byRef := as.ByRef() && as.Target().Kind() != ast.KindVariable
	array, literal := ast.As[ast.Array](as.Value())
	if a.peeking() || len(s.references) == 0 && !byRef && (!literal || !holdsReference(array)) {
		return
	}
	placed := a.referencedSlots(token.TextNone, as.Target(), s)
	if len(placed) != 1 {
		return
	}
	at := placed[0]
	if as.Target().Kind() != ast.KindVariable {
		s.replaceBeneath(at.slot, byRef)
	}
	if byRef {
		a.referTo(as.Value(), at, s)
		return
	}
	a.referWithin(as.Value(), at, s)
}

func (s *scope) replaceBeneath(at slot, itself bool) {
	kept := s.references[:0]
	for _, r := range s.references {
		switch at.covers(r.slot, itself) {
		case present:
			continue
		case maybePresent:
			r.maybe = true
		}
		kept = append(kept, r)
	}
	s.references = kept
}

func (x slot) covers(y slot, itself bool) presence {
	if x.variable != y.variable || x.root != y.root || len(x.keys) > len(y.keys) || !itself && len(x.keys) == len(y.keys) {
		return absent
	}
	covered := present
	for i, key := range x.keys {
		switch {
		case key.IsNil():
			return absent
		case !literalKey(key) || !literalKey(y.keys[i]):
			covered = maybePresent
		case !types.Equal(key, y.keys[i]):
			return absent
		}
	}
	return covered
}

func (a *Analyzer) referTo(source ast.Expr, at slotReference, s *scope) {
	if v, ok := ast.As[ast.Variable](source); ok {
		at.name = ast.VariableName(a.src.Text, v)
		a.register(at, s)
		return
	}
	cell := sharedCellKey + strconv.FormatUint(uint64(source.Span().Start), decimalBase)
	at = at.settled(a.arena.Int())
	slots := a.referencedSlots(cell, source, s)
	if len(slots) == 0 {
		a.fill(at, documented(a.arena.Mixed(types.MixedAny)), s)
		return
	}
	s.detach(cell)
	s.assignCell(cell, a.quietly(source, s))
	a.refer(slots, s)
	held, _ := s.get(cell)
	a.fill(at, held.valued, s)
	at.name = cell
	a.register(at, s)
}

func isSharedCellKey(name string) bool { return strings.HasPrefix(name, sharedCellKey) }

func (s *scope) assignCell(name string, value valued) {
	if isSharedCellKey(name) {
		s.rewritePath(name, value)
		return
	}
	s.set(name, value)
}

func (a *Analyzer) referWithin(value ast.Expr, at slotReference, s *scope) {
	array, ok := ast.As[ast.Array](value)
	if !ok {
		a.copyReferences(value, at, s)
		return
	}
	var keys autoKeys
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		key := a.arena.Int()
		switch {
		case item.Unpack():
			keys.most++
			continue
		case !item.Key().IsNil():
			key = a.arena.CastKey(a.quietly(item.Key(), s).typ)
			if key.Kind() == types.KindIntLit {
				keys.taken(key.IntValue())
			}
		case keys.least == keys.most:
			key = a.arena.IntLit(keys.most)
			keys.taken(keys.most)
		}
		inner := at
		inner.slot, inner.path = at.within(key), token.TextNone
		if item.ByRef() {
			a.referTo(item.Value(), inner, s)
			continue
		}
		a.referWithin(item.Value(), inner, s)
	}
}

func (a *Analyzer) copyReferences(value ast.Expr, at slotReference, s *scope) {
	if len(s.references) == 0 {
		return
	}
	copied := a.referencedSlots(token.TextNone, value, s)
	if len(copied) != 1 {
		return
	}
	from := copied[0].slot
	for _, r := range slices.Clone(s.references) {
		covered := from.covers(r.slot, false)
		if covered == absent {
			continue
		}
		r.maybe = r.maybe || covered == maybePresent
		keys := append(slices.Clip(at.keys), r.keys[len(from.keys):]...)
		r.slot, r.keys = at.slot, keys
		r.path = token.TextNone
		a.register(r, s)
	}
}

func (r slotReference) settled(appended types.Type) slotReference {
	r.keys, r.beyond = slices.Clone(r.keys), slices.Clone(r.beyond)
	for _, keys := range [...][]types.Type{r.keys, r.beyond} {
		for i, key := range keys {
			if key.IsNil() {
				keys[i] = appended
			}
		}
	}
	return r
}

func (a *Analyzer) register(r slotReference, s *scope) {
	if len(r.keys) > slotDepthLimit {
		r.keys = r.keys[:1]
		a.fill(r.settled(a.arena.Int()), documented(a.arena.ExplicitMixed()), s)
		return
	}
	held, ok := s.get(r.name)
	if !ok || r.name == r.variable {
		return
	}
	r = r.settled(a.arena.Int())
	r.written, r.stored, r.holder = held.valued, a.slotValue(r.slot, s), a.holderOf(r.slot, s)
	if !slices.ContainsFunc(s.references, r.refersAs) {
		s.references = append(s.references, r)
	}
}

func (a *Analyzer) fixedSlot(at slot) bool {
	return !slices.ContainsFunc(at.keys, func(key types.Type) bool { return !literalKey(key) })
}

func (a *Analyzer) joinReferences(dst, src *scope) {
	joinInto := func(into, from *scope) {
		for _, v := range from.vars {
			if v.alias == 0 || v.path {
				continue
			}
			i := into.find(v.name)
			if i < 0 || into.vars[i].alias == v.alias {
				continue
			}
			for _, r := range from.slotsOf(v.name) {
				if len(r.keys) == 0 && r.property.IsNil() {
					r.maybe, r.written = true, v.valued
					r.stored = a.slotValue(r.slot, from)
					from.references = append(from.references, r)
				}
			}
		}
	}
	joinInto(dst, src)
	joinInto(src, dst)
	for i, r := range dst.references {
		at := slices.IndexFunc(src.references, r.refersAs)
		dst.references[i].maybe = r.maybe || at < 0 || src.references[at].maybe
	}
	for _, r := range src.references {
		if !slices.ContainsFunc(dst.references, r.refersAs) {
			r.maybe = true
			dst.references = append(dst.references, r)
		}
	}
}

func (a *Analyzer) settleReferences(s *scope) {
	for i, r := range s.references {
		held, _ := s.get(r.name)
		s.references[i].written, s.references[i].stored = held.valued, a.slotValue(r.slot, s)
	}
}

func sameReferences(x, y []slotReference) bool {
	return len(x) == len(y) && !slices.ContainsFunc(x, func(r slotReference) bool {
		return !slices.ContainsFunc(y, func(o slotReference) bool { return r.refersAs(o) && r.maybe == o.maybe })
	})
}

func (a *Analyzer) followChanges(e ast.Expr, s *scope) {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		a.rearrangedReferences(s)
	case ast.KindAssign, ast.KindPostfix, ast.KindUnary:
	default:
		return
	}
	a.followReferences(s)
}

func (a *Analyzer) referenceTarget(as ast.Assign) (string, bool) {
	if !as.ByRef() {
		return token.TextNone, false
	}
	v, ok := ast.As[ast.Variable](as.Target())
	if !ok {
		return token.TextNone, false
	}
	return ast.VariableName(a.src.Text, v), true
}
