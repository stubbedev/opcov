package types

import (
	"iter"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	maxLiterals   = 64
	indexedMerge  = 16
	searchedAtoms = 8
)

type exact struct{}

func (exact) Extends(class, ancestor string) bool { return strings.EqualFold(class, ancestor) }
func (exact) Ancestors(string) iter.Seq[string]   { return func(func(string) bool) {} }
func (exact) Filter(string) ClassFilter           { return AnyClass }
func (exact) Final(string) bool                   { return false }
func (exact) Invokable(string) bool               { return false }
func (exact) NamesCallable(string) Truth          { return MaybeTruthy }
func (exact) Invoked(*Arena, Type) (Type, bool)   { return Type{}, false }
func (exact) Variance(string, int) Variance       { return Invariant }

func (exact) Lift(_ *Arena, named Type, ancestor string) (Type, bool) {
	return named, strings.EqualFold(named.Class(), ancestor)
}

func (exact) Property(*Arena, string, string) (Type, bool) { return Type{}, false }

func newNormalizer(h Hierarchy) *Checker {
	return &Checker{h: h, sameArity: true}
}

func (a *Arena) normalizer() *Checker {
	if a.norm == nil {
		h := a.hierarchy
		if h == nil {
			h = exact{}
		}
		a.norm = newNormalizer(h)
	}
	if a.norm.scratch == nil {
		a.norm.prepare()
	}
	return a.norm
}

func (a *Arena) NormalizeAgainst(h Hierarchy) {
	if a.hierarchy != h {
		a.hierarchy, a.norm = h, nil
	}
}

func (a *Arena) Union(ts ...Type) Type {
	for len(ts) > 0 && ts[0].IsNil() {
		ts = ts[1:]
	}
	if len(ts) == 0 {
		return Type{}
	}
	if i := slices.IndexFunc(ts, isImplicitMixed); i >= 0 {
		return a.Import(ts[i])
	}
	most := mostAtoms(ts)
	first := a.Import(ts[most])
	if !slices.ContainsFunc(ts, func(t Type) bool { return !t.IsNil() && (t.a != a || t.id != first.id) }) {
		return first
	}
	mark := len(a.scratch)
	defer a.truncate(mark)
	j := joining{mark: mark, emptyShape: slices.ContainsFunc(ts, holdsEmptyShape)}
	a.takeAtoms(first)
	if atomsOf(ts) > manyAtoms {
		a.insertMany(j, ts, most)
	} else {
		a.insertAll(j, ts, most)
	}
	a.capLiterals(j)
	return a.unionOf(a.scratch[mark:], first, ts...)
}

func (a *Arena) takeAtoms(t Type) {
	if t.IsUnion() {
		a.scratch = append(a.scratch, t.ids()...)
	} else {
		a.scratch = append(a.scratch, t.id)
	}
}

func (a *Arena) unionOf(atoms []ID, held Type, ts ...Type) Type {
	if len(atoms) == 1 {
		return a.Type(atoms[0])
	}
	a.sortAtoms(atoms, inOrder(held, atoms))
	for _, t := range ts {
		if t.Benevolent() && t.a == a && slices.Equal(t.ids(), atoms) {
			return t
		}
	}
	joined := node{kind: KindUnion}
	if a.apart && a.separated(atoms) {
		joined.flags = flagApart
	}
	u := a.withIDs(joined, atoms)
	if !a.absorbsBenevolent(u, ts) {
		return u
	}
	joined.flags |= flagBenevolent
	return a.withIDs(joined, u.ids())
}

func inOrder(held Type, atoms []ID) int {
	if !held.IsUnion() {
		return 0
	}
	kept := 0
	for _, id := range held.ids() {
		if kept < len(atoms) && atoms[kept] == id {
			kept++
		}
	}
	return kept
}

func (a *Arena) sortAtoms(atoms []ID, sorted int) {
	if len(atoms)-sorted > searchedAtoms {
		slices.SortFunc(atoms, func(x, y ID) int { return Compare(a.Type(x), a.Type(y)) })
		return
	}
	for i := sorted; i < len(atoms); i++ {
		x := atoms[i]
		at, _ := slices.BinarySearchFunc(atoms[:i], x, func(atom, x ID) int {
			if Compare(a.Type(atom), a.Type(x)) > 0 {
				return 1
			}
			return -1
		})
		copy(atoms[at+1:i+1], atoms[at:i])
		atoms[at] = x
	}
}

func atomsOf(ts []Type) int {
	n := 0
	for _, t := range ts {
		n += t.NumAtoms()
	}
	return n
}

// mostAtoms gives the first type of those with the most atoms. Its atoms are
// joined already, so only those of the others have to be inserted.
func mostAtoms(ts []Type) int {
	most := 0
	for i, t := range ts {
		if t.NumAtoms() > ts[most].NumAtoms() {
			most = i
		}
	}
	return most
}

func (a *Arena) insertAll(j joining, ts []Type, held int) {
	for i, t := range ts {
		if i == held {
			continue
		}
		for at := range t.NumAtoms() {
			atom := t.Atom(at)
			a.insert(j, a.Import(atom))
		}
	}
}

func (a *Arena) absorbsBenevolent(u Type, ts []Type) bool {
	if !slices.ContainsFunc(ts, Type.Benevolent) {
		return false
	}
	for atom := range u.NumAtoms() {
		absorbs := func(t Type) bool {
			if !t.Benevolent() {
				return false
			}
			for member := range t.NumAtoms() {
				if a.normalizer().Contains(u.Atom(atom), a.Import(t.Atom(member))) {
					return true
				}
			}
			return false
		}
		if !slices.ContainsFunc(ts, absorbs) {
			return false
		}
	}
	return true
}

func (a *Arena) Benevolent(ts ...Type) Type {
	u := a.Union(ts...)
	if !u.IsUnion() || u.Benevolent() {
		return u
	}
	n := *u.n()
	n.flags |= flagBenevolent
	return a.withIDs(n, u.ids())
}

func (a *Arena) truncate(mark int) { a.scratch = a.scratch[:mark] }

var (
	openKinds        = kinds(KindMixed, KindIntersection, KindConditional)
	generalArrays    = kinds(KindArray, KindList)
	opaqueKinds      = unresolved | kinds(KindNever)
	refinableStrings = kinds(KindString, KindStringLit)
	narrowable       = kinds(KindTemplate, KindNamed)
	equalOnly        = kinds(KindIntLit, KindFloatLit, KindStringLit, KindTrue, KindFalse, KindNull, KindVoid, KindRecursive)
	holds            = [numKinds]kindSet{
		KindBool:        boolKinds,
		KindInt:         intKinds,
		KindFloat:       floatKinds,
		KindString:      stringKinds,
		KindStringLit:   kinds(KindClassStringLit),
		KindClassString: kinds(KindClassStringLit),
		KindScalar:      scalarKinds,
		KindNumeric:     numericKinds | kinds(KindString, KindStringLit),
		KindArrayKey:    arrayKeyKinds,
		KindObject:      objectKinds | kinds(KindCallable),
		KindObjectShape: kinds(KindNamed),
		KindNamed:       kinds(KindEnumCase, KindCallable, KindIntersection),
		KindArray:       arrayKinds,
		KindList:        kinds(KindShape),
		KindShape:       kinds(KindArray, KindList),
		KindIterable:    arrayKinds | kinds(KindNamed),
		KindCallable:    kinds(KindNamed, KindString),
	}
	splits = [numKinds]kindSet{
		KindBool:     kinds(KindTrue, KindFalse),
		KindArrayKey: kinds(KindInt, KindString),
		KindScalar:   boolKinds | kinds(KindInt, KindFloat, KindString),
		KindNumeric:  kinds(KindInt, KindFloat, KindString),
	}
	merges = [numKinds]kindSet{
		KindTrue:         kinds(KindFalse),
		KindFalse:        kinds(KindTrue),
		KindInt:          intKinds,
		KindIntLit:       kinds(KindInt),
		KindFloat:        floatKinds,
		KindFloatLit:     kinds(KindFloat),
		KindString:       kinds(KindString, KindStringLit),
		KindStringLit:    kinds(KindString),
		KindMixed:        kinds(KindNull),
		KindNull:         kinds(KindMixed),
		KindArray:        arrayKinds,
		KindList:         arrayKinds,
		KindShape:        arrayKinds,
		KindIntersection: kinds(KindIntersection, KindTemplate, KindNamed),
		KindTemplate:     kinds(KindIntersection, KindTemplate),
		KindNamed:        kinds(KindNamed, KindObject, KindIntersection),
		KindEnumCase:     kinds(KindObject),
		KindObject:       kinds(KindNamed, KindEnumCase),
		KindClassString:  kinds(KindClassString),
		KindIterable:     kinds(KindIterable),
	}
)

func mayContain(y, x Kind) bool {
	switch {
	case openKinds.has(y), opaqueKinds.has(x):
		return true
	case y == x:
		return !equalOnly.has(x)
	}
	return holds[y]&(1<<x|splits[x]) != 0
}

func canonical() kindSet {
	var s kindSet
	for k := range numKinds {
		if layouts[k]&(typeA|typeB|typeE|listCD) == 0 && k != KindFloatLit {
			s |= 1 << k
		}
	}
	return s
}

var canonicalKinds = canonical()

type relation struct{ within, over kindSet }

var relations = relate()

func relate() [numKinds]relation {
	var r [numKinds]relation
	for x := range numKinds {
		for y := range numKinds {
			if mayContain(y, x) {
				r[x].within |= 1 << y
			}
			if mayContain(x, y) {
				r[x].over |= 1 << y
			}
		}
	}
	return r
}

func (a *Arena) contains(y, x ID) bool {
	return a.normalizer().Contains(a.Type(y), a.Type(x))
}

type joining struct {
	mark       int
	emptyShape bool
	outlined   bool
}

func holdsEmptyShape(t Type) bool {
	for i := range t.NumAtoms() {
		if atom := t.Atom(i); atom.Kind() == KindShape && atom.Len() == 0 && !atom.Unsealed() {
			return true
		}
	}
	return false
}

func (t Type) templateArray() Type {
	switch t.Kind() {
	case KindTemplate:
		if bound := t.Bound(); arrayKinds.has(bound.Kind()) {
			return bound
		}
	case KindIntersection:
		var array Type
		templated := false
		for i := range t.Len() {
			part := t.At(i)
			templated = templated || part.Kind() == KindTemplate
			if arrayKinds.has(part.Kind()) {
				array = part
			}
		}
		if templated {
			return array
		}
	}
	return Type{}
}

func (a *Arena) generalised(mark int, x Type) Type {
	array := x.templateArray()
	if array.IsNil() && !arrayKinds.has(x.Kind()) {
		return x
	}
	for i := mark; i < len(a.scratch); i++ {
		other := a.Type(a.scratch[i])
		if other.id == x.id {
			return x
		}
		held := other.templateArray()
		if held.IsNil() && (array.IsNil() || !arrayKinds.has(other.Kind())) {
			continue
		}
		if !array.IsNil() {
			x = array
		}
		if !held.IsNil() {
			a.scratch[i] = held.id
		}
		return x
	}
	return x
}

func everything(t Type) bool {
	return t.Kind() == KindMixed && t.Mixed() == MixedAny && t.Subtracted().IsNil()
}

func onlySizeApart(y, x Type) bool {
	if !arrayKinds.has(y.Kind()) || !arrayKinds.has(x.Kind()) {
		return false
	}
	return IsEmptyShape(y) || IsEmptyShape(x) || y.Kind() == x.Kind() && generalArrays.has(x.Kind()) && Equal(y.Key(), x.Key()) && Equal(y.Value(), x.Value())
}

func (a *Arena) insert(j joining, x Type) {
	mark := j.mark
	x = a.generalised(mark, x)
	nodes := a.nodes
	xk := nodes[x.id].kind
	generic := HasTemplate(x)
	var rel relation
	if !generic {
		rel = relations[xk]
	}
	if xk == KindNever && len(a.scratch) > mark {
		return
	}
	var same kindSet
	if !canonicalKinds.has(xk) {
		same = 1 << xk
	}
	for i, id := range a.scratch[mark:] {
		if id == x.id {
			return
		}
		ny := &nodes[id]
		k := ny.kind
		if (rel.within|same|1<<KindMixed)&(1<<k) == 0 || a.unlike(j, x.id, id) {
			continue
		}
		if k == KindMixed && everything(a.Type(id)) || k == xk && same != 0 && Compare(a.Type(id), x) == 0 || rel.within.has(k) && ny.flags&flagTemplate == 0 && a.contains(id, x.id) {
			a.scratch[mark+i] = a.absorbed(a.Type(id), x).id
			return
		}
	}
	kept := a.scratch[:mark]
	all := everything(x)
	for _, id := range a.scratch[mark:] {
		ny := &nodes[id]
		if !all && ny.kind != KindNever && (!rel.over.has(ny.kind) || ny.flags&flagTemplate != 0 || a.unlike(j, x.id, id) || !a.contains(x.id, id)) {
			kept = append(kept, id)
			continue
		}
		x = a.absorbed(x, a.Type(id))
	}
	a.scratch = kept
	for i := mark; i < len(a.scratch); i++ {
		ny := &a.nodes[a.scratch[i]]
		if !merges[ny.kind].has(xk) && ny.kind != KindMixed && xk != KindMixed || a.unlike(j, x.id, a.scratch[i]) {
			continue
		}
		at := a.scratch[i]
		if whole, ok := a.narrowedWhole(a.Type(at), x); ok {
			a.scratch = slices.Delete(a.scratch, i, i+1)
			a.insert(j, whole)
			return
		}
		if (generic || ny.flags&flagTemplate != 0) && !onlySizeApart(a.Type(at), x) {
			continue
		}
		merged, ok := a.merge(j, a.Type(at), x)
		if !ok {
			continue
		}
		a.scratch = slices.Delete(a.scratch, i, i+1)
		a.insert(j, a.sharedPrefix(merged, a.Type(at), x))
		return
	}
	a.scratch = append(a.scratch, x.id)
}

func (a *Arena) absorbed(container, x Type) Type {
	if container.Kind() == KindMixed && x.Kind() == KindMixed {
		return a.mixedBesides(container, x)
	}
	if container.has(flagPrefixed) && x.Kind() != KindNever {
		return a.sharedPrefix(container, container, x)
	}
	return a.absorbArray(container, x)
}

func (a *Arena) absorbArray(container, x Type) Type {
	if !generalArrays.has(container.Kind()) || !arrayKinds.has(x.Kind()) {
		return container
	}
	return a.mergeArrays(container, x)
}

func HasTemplate(t Type) bool { return t.has(flagTemplate) }

func (a *Arena) narrowedWhole(y, x Type) (Type, bool) {
	switch {
	case sameTemplate(y, x) && (y.has(flagNarrowed) || x.has(flagNarrowed)):
		return a.mergeTemplates(y, x), true
	case narrowable.has(y.Kind()) && narrows(x, y):
		return y, true
	case narrowable.has(x.Kind()) && narrows(y, x):
		return x, true
	}
	yWhole, yTruth := truthNarrowed(y)
	xWhole, xTruth := truthNarrowed(x)
	if yTruth == MaybeTruthy || xTruth == MaybeTruthy || yTruth == xTruth || !Equal(yWhole, xWhole) {
		return Type{}, false
	}
	return yWhole, true
}

func narrows(t, whole Type) bool {
	if t.Kind() != KindIntersection {
		return false
	}
	for part := range t.Elems() {
		if Equal(part, whole) {
			return true
		}
	}
	return false
}

func truthNarrowed(t Type) (Type, Truth) {
	if t.Kind() != KindIntersection || t.Len() != 2 {
		return Type{}, MaybeTruthy
	}
	for i := range t.Len() {
		if part, whole := t.At(i), t.At(1-i); part.Kind() == KindMixed && whole.Kind() == KindTemplate {
			return whole, Truthiness(part)
		}
	}
	return Type{}, MaybeTruthy
}

func (a *Arena) merge(j joining, y, x Type) (Type, bool) {
	ky, kx := y.Kind(), x.Kind()
	switch {
	case ky == KindTrue && kx == KindFalse, ky == KindFalse && kx == KindTrue:
		return a.Bool(), true
	case intKinds.has(ky) && intKinds.has(kx) && (ky == KindInt || kx == KindInt):
		r, ok := mergeRanges(y.Range(), x.Range())
		if !ok {
			return Type{}, false
		}
		return a.IntRange(r), true
	case floatKinds.has(ky) && floatKinds.has(kx) && (ky == KindFloat || kx == KindFloat):
		return a.mergeFloats(y, x)
	case refinableStrings.has(ky) && refinableStrings.has(kx):
		return a.mergeStrings(y, x)
	case truthyMixed(y) && besideTruthy(x):
		return a.truthyBeside(y, x), true
	case truthyMixed(x) && besideTruthy(y):
		return a.truthyBeside(x, y), true
	case ky == KindMixed && !y.Subtracted().IsNil():
		return a.mixedBeside(y, x)
	case kx == KindMixed && !x.Subtracted().IsNil():
		return a.mixedBeside(x, y)
	case ky == KindObject && !y.Subtracted().IsNil():
		return a.objectBeside(y, x)
	case kx == KindObject && !x.Subtracted().IsNil():
		return a.objectBeside(x, y)
	case ky == KindMixed && kx == KindNull:
		return a.keepOrigin(a.Mixed(MixedAny), y), true
	case ky == KindNull && kx == KindMixed:
		return a.keepOrigin(a.Mixed(MixedAny), x), true
	case ky == KindShape && kx == KindShape:
		return a.unionShapes(j, y, x)
	case arrayKinds.has(ky) && arrayKinds.has(kx):
		if a.apart && toldApart(y, x) {
			return Type{}, false
		}
		return a.mergeArrays(y, x), true
	case ky == KindNamed && kx == KindNamed:
		return a.mergeNamed(y, x)
	case ky == KindClassString && kx == KindClassString:
		if y.Filter() != x.Filter() || y.Of().IsNil() || x.Of().IsNil() {
			return Type{}, false
		}
		return a.ClassString(y.Filter(), a.Union(y.Of(), x.Of())), true
	case ky == KindIterable && kx == KindIterable:
		return a.Iterable(a.Union(y.Key(), x.Key()), a.Union(y.Value(), x.Value())), true
	}
	return Type{}, false
}

func (a *Arena) mergeTemplates(y, x Type) Type {
	switch {
	case !y.has(flagNarrowed):
		return y
	case !x.has(flagNarrowed):
		return x
	}
	return a.withBound(y, a.Union(y.Bound(), x.Bound()))
}

func (a *Arena) mixedBeside(m, other Type) (Type, bool) {
	if other.Kind() == KindMixed {
		m = a.mixedBesides(m, other)
	}
	left, ok := a.subtractedBeside(m, other)
	if !ok {
		return Type{}, false
	}
	return a.mixedWithout(m, left), true
}

func truthyMixed(t Type) bool {
	return t.Kind() == KindMixed && t.Mixed() == MixedTruthy && t.Subtracted().IsNil()
}

func besideTruthy(t Type) bool {
	return !deferred.has(t.Kind()) && t.Kind() != KindMixed && t.Kind() != KindVoid && atomTruth(t) != AlwaysTruthy
}

func (a *Arena) truthyBeside(truthy, other Type) Type {
	c := a.normalizer()
	mixed := a.keepOrigin(a.Mixed(MixedAny), truthy)
	left := c.subtract(c.scratch, c.known.falsy, other, nil)
	if left.Kind() == KindNever {
		return mixed
	}
	return a.mixedWithout(mixed, a.Import(left))
}

func (a *Arena) objectBeside(o, other Type) (Type, bool) {
	left, ok := a.subtractedBeside(o, other)
	if !ok {
		return Type{}, false
	}
	return a.objectWithout(left), true
}

func (a *Arena) subtractedBeside(t, other Type) (Type, bool) {
	c := a.normalizer()
	subtracted := t.Subtracted()
	if t.Kind() == KindMixed && !c.inMixed(t.Mixed(), other) {
		return Type{}, false
	}
	var still Type
	switch {
	case c.contains(subtracted, other):
		still = c.subtract(c.scratch, subtracted, other, nil)
		if c.intersect(c.scratch, still, other).Kind() != KindNever {
			return Type{}, true
		}
	case other.Kind() == t.Kind():
		if other.Subtracted().IsNil() {
			return Type{}, true
		}
		still = c.intersect(c.scratch, subtracted, other.Subtracted())
	case c.contains(other, subtracted):
		return Type{}, true
	default:
		still = c.subtract(c.scratch, subtracted, other, nil)
	}
	if still.Kind() == KindNever {
		return Type{}, true
	}
	return a.Import(still), true
}

func mergeRanges(y, x Range) (Range, bool) {
	lowY, lowX := y, x
	if !x.HasMin || y.HasMin && x.Min < y.Min {
		lowY, lowX = x, y
	}
	if lowY.HasMax && lowX.HasMin && lowX.Min > lowY.Max && lowX.Min-lowY.Max > 1 {
		return Range{}, false
	}
	return Range{Min: lowY.Min, HasMin: lowY.HasMin && lowX.HasMin, HasMax: y.HasMax && x.HasMax, Max: max(y.Max, x.Max)}, true
}

func (a *Arena) mergeFloats(y, x Type) (Type, bool) {
	ry, okY := y.floatOrdinals()
	rx, okX := x.floatOrdinals()
	switch {
	case okY && okX:
		r, ok := mergeRanges(ry, rx)
		if !ok {
			return Type{}, false
		}
		return a.floatOrdinals(r), true
	case okY && isNaN(x) && wholeFloats(ry), okX && isNaN(y) && wholeFloats(rx):
		return a.Float(), true
	}
	return Type{}, false
}

func isNaN(t Type) bool { return t.Kind() == KindFloatLit && math.IsNaN(t.FloatValue()) }

func wholeFloats(r Range) bool {
	return math.IsInf(ordinalFloat(r.Min), -1) && math.IsInf(ordinalFloat(r.Max), 1)
}

func (a *Arena) mergeNamed(y, x Type) (Type, bool) {
	if !sameGeneric(y, x) || y.Len() == 0 {
		return Type{}, false
	}
	h := a.normalizer().h
	for i := range y.Len() {
		if !Equal(y.At(i), x.At(i)) && h.Variance(y.Class(), i) != Covariant {
			return Type{}, false
		}
	}
	return a.mergeArguments(y, x, a.Union), true
}

func (a *Arena) mergeArguments(y, x Type, join func(...Type) Type) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for i := range y.Len() {
		a.parts = append(a.parts, join(y.At(i), x.At(i)))
	}
	return a.named(y.Class(), y.Late(), y.n().flags&x.n().flags&flagInstance, a.parts[mark:])
}

func size(nonEmpty bool) Size {
	if nonEmpty {
		return NonEmptySize
	}
	return MaybeEmpty
}

func (a *Arena) KnownKey(key Type) Type {
	if key.IsNil() || key.Kind() == KindMixed {
		return a.ArrayKey()
	}
	return key
}

func (a *Arena) arrayParams(t Type) (Type, Type) {
	switch t.Kind() {
	case KindArray:
		return a.KnownKey(t.Key()), t.Value()
	case KindList:
		return a.ListKey(t), t.Value()
	}
	return a.shapeParams(t)
}

func (a *Arena) listKey() Type { return a.IntRange(Range{HasMin: true}) }

func (a *Arena) ListKey(lists Type) Type {
	var key Type
	for i := range lists.NumAtoms() {
		bound := lists.Atom(i).KeyBound()
		if bound.IsNil() {
			return a.listKey()
		}
		key = a.Union(key, bound)
	}
	return key
}

func (a *Arena) shapeParams(shape Type) (Type, Type) {
	var key, value Type
	for at := range shape.Len() {
		item := shape.At(at)
		key, value = a.Union(key, item.Key()), a.Union(value, item.Value())
	}
	if shape.Unsealed() {
		restKey, restValue := a.RestParams(shape)
		key, value = a.Union(key, restKey), a.Union(value, restValue)
	}
	if key.IsNil() {
		return a.Never(), a.Never()
	}
	return key, value
}

func (a *Arena) mergeArrays(y, x Type) Type {
	if y.Kind() == KindShape && x.Kind() == KindShape {
		return a.mergeShapes(y, x)
	}
	ky, vy := a.arrayParams(y)
	kx, vx := a.arrayParams(x)
	s := size(y.NonEmpty() && x.NonEmpty())
	value := a.Union(vy, vx)
	if y.IsList() && x.IsList() {
		return a.BoundedList(a.Union(ky, kx), value, s)
	}
	return a.Array(a.Union(ky, kx), value, s)
}

func (a *Arena) mergeShapes(y, x Type) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	var absorbed restEntry
	if y.Len()+x.Len() > indexedMerge && a.ownsKeys(y) && a.ownsKeys(x) {
		a.mergeIndexed(y, x, &absorbed)
	} else {
		a.mergeItems(mark, y, x, &absorbed)
		a.mergeItems(mark, x, y, &absorbed)
	}
	spec := ShapeSpec{Items: a.parts[mark:], List: y.IsList() && x.IsList(), Unsealed: y.Unsealed() || x.Unsealed(), NonEmpty: y.NonEmpty() && x.NonEmpty(), UnorderedKeys: !sharesKeyOrder(y, x)}
	if !spec.UnorderedKeys && len(spec.Items) > y.Len() {
		inKeyOrder(spec.Items, interleavedKeys(y, x))
	}
	if spec.Unsealed && !restless(y) && !restless(x) {
		ky, vy := a.RestParams(y)
		kx, vx := a.RestParams(x)
		spec.RestValue = a.Union(vy, vx, absorbed.value)
		if !spec.List && !anyKey(y) && !anyKey(x) {
			spec.RestKey = a.Union(ky, kx, absorbed.key)
		}
	}
	return a.Shape(spec)
}

func anyKey(shape Type) bool { return shape.Unsealed() && shape.Key().IsNil() }

type restEntry struct{ key, value Type }

func (a *Arena) mergeItems(mark int, from, other Type, absorbed *restEntry) {
	for at := range from.Len() {
		item := from.At(at)
		if slices.ContainsFunc(a.parts[mark:], func(t Type) bool { return Equal(t.Key(), item.Key()) }) {
			continue
		}
		match, _ := findItem(other, item.Key(), at)
		a.mergeItem(item, match, other, absorbed)
	}
}

func (a *Arena) mergeItem(item, match, other Type, absorbed *restEntry) {
	value, optional := item.Value(), item.Optional()
	switch {
	case !match.IsNil():
		value, optional = a.Union(value, match.Value()), optional || match.Optional()
	case a.restTakes(other, item.Key(), value):
		absorbed.key, absorbed.value = a.Union(absorbed.key, item.Key()), a.Union(absorbed.value, value)
		return
	default:
		optional = true
	}
	a.parts = append(a.parts, a.ShapeItem(item.Key(), value, optional))
}

func (a *Arena) ownsKeys(shape Type) bool {
	if shape.a != a {
		return false
	}
	for at := range shape.Len() {
		if !interned.has(shape.At(at).Key().Kind()) {
			return false
		}
	}
	return true
}

type keySlots struct{ y, x int }

func (a *Arena) mergeIndexed(y, x Type, absorbed *restEntry) {
	index := a.keyIndex
	a.keyIndex = nil
	if index == nil {
		index = map[ID]keySlots{}
	}
	defer func() {
		clear(index)
		a.keyIndex = index
	}()
	for at := range y.Len() {
		key := y.At(at).Key().id
		if slots := index[key]; slots.y == 0 {
			slots.y = at + 1
			index[key] = slots
		}
	}
	for at := range x.Len() {
		key := x.At(at).Key().id
		if slots := index[key]; slots.x == 0 {
			slots.x = at + 1
			index[key] = slots
		}
	}
	for at := range y.Len() {
		item := y.At(at)
		slots := index[item.Key().id]
		if slots.y != at+1 {
			continue
		}
		var match Type
		if slots.x != 0 {
			match = x.At(slots.x - 1)
		}
		a.mergeItem(item, match, x, absorbed)
	}
	for at := range x.Len() {
		item := x.At(at)
		if slots := index[item.Key().id]; slots.y == 0 && slots.x == at+1 {
			a.mergeItem(item, Type{}, y, absorbed)
		}
	}
}

func restless(shape Type) bool { return shape.Unsealed() && shape.Value().IsNil() }

func (a *Arena) RestParams(shape Type) (Type, Type) {
	if !shape.Unsealed() {
		return Type{}, Type{}
	}
	key, value := shape.Key(), shape.Value()
	if key.IsNil() {
		key = a.ArrayKey()
		if shape.IsList() {
			key = a.listKey()
		}
	}
	if value.IsNil() {
		value = a.Mixed(MixedAny)
	}
	return key, value
}

func (a *Arena) capLiterals(j joining) {
	mark := j.mark
	var ints, floats, strs int
	for _, id := range a.scratch[mark:] {
		switch a.nodes[id].kind {
		case KindIntLit:
			ints++
		case KindFloatLit:
			floats++
		case KindStringLit:
			strs++
		}
	}
	if ints > maxLiterals {
		a.widen(j, KindIntLit, a.literalRange(mark))
	}
	if floats > maxLiterals {
		a.widen(j, KindFloatLit, a.Float())
	}
	if strs > maxLiterals {
		a.widen(j, KindStringLit, a.prefixedString(a.commonFlags(mark), a.commonLiteral(mark), token.TextNone))
	}
}

func (a *Arena) literalRange(mark int) Type {
	r := Range{HasMin: true, HasMax: true}
	first := true
	for _, id := range a.scratch[mark:] {
		t := a.Type(id)
		if t.Kind() != KindIntLit {
			continue
		}
		v := t.IntValue()
		if first {
			r.Min, r.Max, first = v, v, false
		}
		r.Min, r.Max = min(r.Min, v), max(r.Max, v)
	}
	return a.IntRange(r)
}

func (a *Arena) commonFlags(mark int) StringFlags {
	common := ^StringFlags(0)
	for _, id := range a.scratch[mark:] {
		if t := a.Type(id); t.Kind() == KindStringLit {
			common &= literalFlags(t.Literal())
		}
	}
	return common &^ (Lowercase | Uppercase | decimalFlags)
}

func (a *Arena) commonLiteral(mark int) string {
	common, first := token.TextNone, true
	for _, id := range a.scratch[mark:] {
		t := a.Type(id)
		switch {
		case t.Kind() != KindStringLit:
		case first:
			common, first = t.Literal(), false
		default:
			common = commonPrefix(common, t.Literal())
		}
	}
	return common
}

func (a *Arena) widen(j joining, k Kind, to Type) {
	rest := slices.DeleteFunc(a.scratch[j.mark:], func(id ID) bool { return a.nodes[id].kind == k })
	a.scratch = a.scratch[:j.mark+len(rest)]
	a.insert(j, to)
}

func HasTemplateNamed(t, template Type) bool {
	found := false
	t.Walk(func(atom Type) bool {
		found = found || atom.Kind() == KindTemplate && atom.Name() == template.Name() && atom.Owner() == template.Owner()
		return !found && atom.has(flagTemplate)
	})
	return found
}
