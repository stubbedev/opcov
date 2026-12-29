package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	pairedAtomsLimit    = 16
	combinedKeysArg     = 0
	combinedValuesArg   = 1
	fillStartArg        = 0
	fillCountArg        = 1
	fillValueArg        = 2
	filledKeysArg       = 0
	keyFillingArg       = 1
	chunkedArg          = 0
	chunkLengthArg      = 1
	chunkPreserveArg    = 2
	searchedNeedleArg   = 0
	searchedHaystackArg = 1
	searchedStrictlyArg = 2
)

func (c Call) refused(before80 types.Type) types.Type {
	if c.from.cb.Version() >= token.PHP80 {
		return c.Arena.Never()
	}
	return before80
}

func arrayCombine(c Call) (types.Type, bool) {
	keys, okKeys := c.arrayAt(combinedKeysArg)
	values, okValues := c.arrayAt(combinedValuesArg)
	if !okKeys || !okValues {
		return types.Type{}, false
	}
	if combined, ok := c.combinedShapes(); ok {
		return combined, true
	}
	combined := c.Arena.Array(c.printedKey(keys.value), values.value, sizeOf(keys.nonEmpty && values.nonEmpty))
	return c.withFalse(combined), true
}

func (c Call) combinedShapes() (types.Type, bool) {
	keys, okKeys := c.arg(combinedKeysArg)
	values, okValues := c.arg(combinedValuesArg)
	if !okKeys || !okValues || keys.NumAtoms()*values.NumAtoms() > pairedAtomsLimit {
		return types.Type{}, false
	}
	var buf [pairedAtomsLimit]types.Type
	combined := buf[:0]
	for k := range keys.Atoms() {
		for v := range values.Atoms() {
			shape, ok := c.combinedShape(k, v)
			if !ok {
				return types.Type{}, false
			}
			combined = append(combined, shape)
		}
	}
	return c.Arena.Union(combined...), true
}

func unequalCounts(keys, values types.Type) bool {
	count, other := itemCount(keys), itemCount(values)
	return count.HasMax && count.Max < other.Min || other.HasMax && other.Max < count.Min
}

func (c Call) combinedShape(keys, values types.Type) (types.Type, bool) {
	if unequalCounts(keys, values) {
		return c.refused(c.Arena.False()), true
	}
	if !orderedShape(keys) || !types.IsSealedShape(values) {
		return types.Type{}, false
	}
	_, value := c.from.keyValue(values)
	fewestKeys, fewestValues := requiredItems(keys), requiredItems(values)
	if keys.Len() != values.Len() || fewestKeys < keys.Len() && fewestValues < values.Len() {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range keys.Len() {
		key := c.printedKey(keys.At(i).Value())
		if values.KeyOrderKnown() {
			value = values.At(i).Value()
		}
		if !literalKey(key) {
			return types.Type{}, false
		}
		a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(key, value, false), key, value)
	}
	shape := a.entriesShape(mark)
	if fewestKeys < keys.Len() || fewestValues < values.Len() {
		shape = c.withFalse(shape)
	}
	return shape, true
}

func arrayFill(c Call) (types.Type, bool) {
	value, ok := c.arg(fillValueArg)
	if !ok {
		return types.Type{}, false
	}
	count, _ := c.arg(fillCountArg)
	if negativeCount(count) {
		return c.refused(c.Arena.False()), true
	}
	size, bounded := intBounds(count)
	start, literal := c.intArg(fillStartArg)
	if literal && bounded && size.HasMin && size.HasMax && size.Min == size.Max && c.fills(size.Max, value) && start <= math.MaxInt64-size.Max {
		return c.filledShape(start, size.Max, value), true
	}
	nonEmpty := sizeOf(bounded && size.HasMin && size.Min > 0)
	if literal && start == 0 {
		return c.Arena.List(value, nonEmpty), true
	}
	return c.Arena.Array(c.Arena.Int(), value, nonEmpty), true
}

func (c Call) fills(count int64, value types.Type) bool {
	return count <= arrayCountLimit && count*int64(1+c.Arena.ShapeItems(value)) <= arrayCountLimit
}

func (c Call) filledShape(start, count int64, value types.Type) types.Type {
	items := make([]types.Type, count)
	key := start
	for i := range items {
		items[i] = c.Arena.ShapeItem(c.Arena.IntLit(key), value, false)
		if i == 0 && start < 0 && c.from.cb.Version() < token.PHP83 {
			key = 0
			continue
		}
		key++
	}
	return c.Arena.Shape(types.ShapeSpec{Items: items, List: start == 0 && count > 0})
}

func arrayFillKeys(c Call) (types.Type, bool) {
	keys, ok := c.arrayAt(filledKeysArg)
	value, okValue := c.arg(keyFillingArg)
	if !ok || !okValue {
		return types.Type{}, false
	}
	given, _ := c.arg(filledKeysArg)
	exact := true
	filled := c.Arena.Map(given, func(atom types.Type) (types.Type, bool) {
		shape, ok := c.filledKeys(atom, value)
		exact = exact && ok
		return shape, ok
	})
	if exact {
		return filled, true
	}
	return c.Arena.Array(c.printedKey(keys.value), value, sizeOf(keys.nonEmpty)), true
}

func (c Call) filledKeys(keys, value types.Type) (types.Type, bool) {
	if !orderedShape(keys) || !c.fills(int64(keys.Len()), value) {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	optional := false
	for item := range keys.Elems() {
		key := c.printedKey(item.Value())
		if !literalKey(key) {
			return types.Type{}, false
		}
		optional = optional || item.Optional()
		a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(key, value, item.Optional()), key, value)
	}
	shape := a.entriesShape(mark)
	return shape, !optional || shape.Len() == keys.Len()
}

func arrayChunk(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(chunkedArg)
	if !ok {
		return types.Type{}, false
	}
	length, known := c.arg(chunkLengthArg)
	if known && nonPositiveInt(length) {
		return c.refused(c.Arena.Null()), true
	}
	preserve, certain := c.flagAt(chunkPreserveArg)
	if known && certain {
		if chunks, ok := c.chunkedShapes(length, preserve); ok {
			return chunks, true
		}
	}
	chunk := c.Arena.List(a.value, types.NonEmptySize)
	switch {
	case preserve:
		chunk = c.kept(a, true)
	case !certain:
		chunk = c.Arena.Union(chunk, c.kept(a, true))
	}
	return c.Arena.List(chunk, sizeOf(a.nonEmpty)), true
}

func (c Call) chunkedShapes(length types.Type, preserve bool) (types.Type, bool) {
	given, _ := c.arg(chunkedArg)
	if given.NumAtoms()*length.NumAtoms() > pairedAtomsLimit || !allAtoms(given, slicesInOrder) || !allAtoms(length, positiveInt) || !allAtoms(length, isIntLit) {
		return types.Type{}, false
	}
	var buf [pairedAtomsLimit]types.Type
	chunked := buf[:0]
	for shape := range given.Atoms() {
		for size := range length.Atoms() {
			chunked = append(chunked, c.chunkedShape(shape, sliceSpan{length: size, preserve: preserve}))
		}
	}
	return c.Arena.Union(chunked...), true
}

func (c Call) chunkedShape(shape types.Type, chunk sliceSpan) types.Type {
	step := max(int(min(chunk.length.IntValue(), int64(shape.Len()))), 1)
	chunks := make([]types.Type, 0, (shape.Len()+step-1)/step)
	values := make([]types.Type, 0, step)
	for from := 0; from < shape.Len(); from += step {
		if chunk.preserve {
			chunk.offset = c.Arena.IntLit(int64(from))
			chunks = append(chunks, c.slicedShape(shape, chunk))
			continue
		}
		values = values[:0]
		for at := from; at < min(from+step, shape.Len()); at++ {
			values = append(values, shape.At(at).Value())
		}
		chunks = append(chunks, constantList(c.Arena, values))
	}
	return fixedList(c.Arena, chunks)
}

func (c Call) zipped() (types.Type, bool) {
	arrays := c.Args[mapperArg+1:]
	counts := make([]types.Range, len(arrays))
	nonEmpty, ordered, items := false, true, 0
	for i, array := range arrays {
		if isUnknown(array) || !c.from.allOf(array, isArray) {
			return types.Type{}, false
		}
		counts[i] = itemCounts(array)
		nonEmpty = nonEmpty || counts[i].Min > 0
		ordered = ordered && slicesInOrder(array)
		items = max(items, array.Len())
	}
	if ordered && items*len(arrays) <= arrayCountLimit {
		rows := make([]types.Type, items)
		for at := range rows {
			rows[at] = c.zippedRow(arrays, at)
		}
		return fixedList(c.Arena, rows), true
	}
	row := make([]types.Type, len(arrays))
	for i, array := range arrays {
		_, value := c.from.keyValue(array)
		row[i] = c.from.orMixed(value)
		if mayRunOut(counts, i) {
			row[i] = c.Arena.Union(row[i], c.Arena.Null())
		}
	}
	return c.Arena.List(constantList(c.Arena, row), sizeOf(nonEmpty)), true
}

func (c Call) zippedRow(shapes []types.Type, at int) types.Type {
	row := make([]types.Type, len(shapes))
	for i, shape := range shapes {
		if at < shape.Len() {
			row[i] = c.from.orMixed(shape.At(at).Value())
		} else {
			row[i] = c.Arena.Null()
		}
	}
	return constantList(c.Arena, row)
}

func mayRunOut(counts []types.Range, at int) bool {
	for i, other := range counts {
		if i != at && (!other.HasMax || other.Max > counts[at].Min) {
			return true
		}
	}
	return false
}

func itemCounts(arrays types.Type) types.Range {
	counts := itemCount(arrays.Atom(0))
	for atom := range arrays.Atoms() {
		count := itemCount(atom)
		counts.Min, counts.Max, counts.HasMax = min(counts.Min, count.Min), max(counts.Max, count.Max), counts.HasMax && count.HasMax
	}
	return counts
}

func fixedList(ar *types.Arena, values []types.Type) types.Type {
	if len(values) == 0 {
		return ar.Shape(types.ShapeSpec{})
	}
	return constantList(ar, values)
}

func arraySearch(c Call) (types.Type, bool) {
	haystack, ok := c.arg(searchedHaystackArg)
	if !ok || !c.from.allOf(haystack, isArray) {
		return types.Type{}, false
	}
	equal := c.searchedEquality()
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	always := true
	for atom := range haystack.Atoms() {
		always = c.searchedKeys(atom, equal) && always
	}
	if !always {
		a.typeBuf = append(a.typeBuf, c.Arena.False())
	}
	return c.Arena.Union(a.typeBuf[mark:]...), true
}

func (c Call) searchedEquality() func(value types.Type) types.Truth {
	a := c.from
	needle, ok := c.arg(searchedNeedleArg)
	strict, known := c.flagAt(searchedStrictlyArg)
	return func(value types.Type) types.Truth {
		if !ok || isUnknown(value) {
			return types.MaybeTruthy
		}
		truth := a.looseRelation(needle, value)
		if strict && truth != types.AlwaysFalsy {
			return a.identical(needle, value)
		}
		if !known && truth == types.AlwaysTruthy {
			return types.MaybeTruthy
		}
		return truth
	}
}

func (c Call) searchedKeys(haystack types.Type, equal func(types.Type) types.Truth) (found bool) {
	a := c.from
	if haystack.Kind() != types.KindShape {
		key, value := a.keyValue(haystack)
		if equal(value) != types.AlwaysFalsy {
			a.typeBuf = append(a.typeBuf, a.searchedKey(key))
		}
		return false
	}
	for item := range haystack.Elems() {
		truth := equal(item.Value())
		if truth == types.AlwaysFalsy {
			continue
		}
		a.typeBuf = append(a.typeBuf, item.Key())
		found = found || truth == types.AlwaysTruthy && !item.Optional()
		if found && haystack.KeyOrderKnown() {
			return true
		}
	}
	if !found && haystack.Unsealed() && equal(haystack.Value()) != types.AlwaysFalsy {
		a.typeBuf = append(a.typeBuf, a.searchedKey(haystack.Key()))
	}
	return found
}

// searchedKey is the key of an item that was looked for, and that may not be there. PHPStan
// takes one of which nothing is known to be a string as well, unlike the key that an iteration
// gives. PHP keeps text that is a decimal integer as an int.
func (a *Analyzer) searchedKey(key types.Type) types.Type {
	if key = a.orMixed(key); key.Kind() == types.KindArrayKey && !a.infersAsPsalm() {
		return a.arena.Union(a.arena.Int(), a.arena.String(types.NonDecimalInt))
	}
	return key
}

type accumulated struct {
	op      token.Kind
	initial int64
}

func (o accumulated) returns(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	given, _ := c.arg(0)
	if total, ok := o.folded(c, given); ok {
		return total, true
	}
	var total types.Type
	switch {
	case c.from.allOf(a.value, isInt):
		return c.Arena.Int(), true
	case c.from.allOf(a.value, isFloat):
		total = c.Arena.Float()
	default:
		return types.Type{}, false
	}
	if a.nonEmpty {
		return total, true
	}
	return c.Arena.Union(c.Arena.IntLit(o.initial), total), true
}

func (o accumulated) folded(c Call, arrays types.Type) (types.Type, bool) {
	if arrays.NumAtoms() > pairedAtomsLimit || !allAtoms(arrays, slicesInOrder) {
		return types.Type{}, false
	}
	var buf [pairedAtomsLimit]types.Type
	totals := buf[:0]
	for shape := range arrays.Atoms() {
		total := c.Arena.IntLit(o.initial)
		for item := range shape.Elems() {
			if !c.from.allOf(item.Value(), accumulates) {
				return types.Type{}, false
			}
			total = c.from.arithmetic(o.op, total, item.Value())
		}
		totals = append(totals, total)
	}
	return c.Arena.Union(totals...), true
}

func accumulates(atom types.Type) bool {
	return isNumber(atom) || isBooleanOrNull(atom) || atom.Kind() == types.KindStringLit && numericText(atom)
}
