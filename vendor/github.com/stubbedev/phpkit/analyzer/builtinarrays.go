package analyzer

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionArraySlice          = "array_slice"
	functionArrayReverse        = "array_reverse"
	functionArraySplice         = "array_splice"
	functionArrayUnique         = "array_unique"
	functionArrayCombine        = "array_combine"
	functionArrayFill           = "array_fill"
	functionArrayFillKeys       = "array_fill_keys"
	functionArrayChunk          = "array_chunk"
	functionArrayColumn         = "array_column"
	functionArrayReplace        = "array_replace"
	functionArrayMerge          = "array_merge"
	functionArrayRand           = "array_rand"
	functionArrayChangeKeyCase  = "array_change_key_case"
	functionArrayCountValues    = "array_count_values"
	functionArraySum            = "array_sum"
	functionArrayProduct        = "array_product"
	functionArrayDiff           = "array_diff"
	functionArrayDiffKey        = "array_diff_key"
	functionArrayDiffAssoc      = "array_diff_assoc"
	functionArrayIntersect      = "array_intersect"
	functionArrayIntersectKey   = "array_intersect_key"
	functionArrayIntersectAssoc = "array_intersect_assoc"
	functionArrayFind           = "array_find"
	functionArrayFindKey        = "array_find_key"
	functionArrayReduce         = "array_reduce"
	functionArrayFirst          = "array_first"
	functionArrayLast           = "array_last"
	functionArrayPad            = "array_pad"
	functionArrayValues         = "array_values"
	functionArrayKeys           = "array_keys"
	functionArrayFlip           = "array_flip"
	functionArrayMap            = "array_map"
	functionCurrent             = "current"
	functionPos                 = "pos"
	functionReset               = "reset"
	functionEnd                 = "end"
	functionNext                = "next"
	functionPrev                = "prev"
	functionKey                 = "key"
	functionMin                 = "min"
	functionMax                 = "max"
	countNormal                 = 0
	columnIndexArg              = 2
	mappedItemsLimit            = 32
	mappedInAllLimit            = 256

	functionArrayDiffUkey         = "array_diff_ukey"
	functionArrayUdiff            = "array_udiff"
	functionArrayUdiffAssoc       = "array_udiff_assoc"
	functionArrayUdiffUassoc      = "array_udiff_uassoc"
	functionArrayIntersectUkey    = "array_intersect_ukey"
	functionArrayUintersect       = "array_uintersect"
	functionArrayUintersectAssoc  = "array_uintersect_assoc"
	functionArrayUintersectUassoc = "array_uintersect_uassoc"
)

const (
	caseLower = 0
)

type arrayArg struct {
	key, value, listKey types.Type
	list, nonEmpty      bool
}

func (c Call) arrayAt(i int) (arrayArg, bool) {
	t, ok := c.arg(i)
	switch {
	case !ok:
	case c.from.infersAsPsalm():
		t = c.from.filter(t, isArray)
	case c.from.infersUndeclared() && c.from.cb.Version() >= token.PHP80:
		t = c.from.withoutScalars(t)
	}
	if !ok || t.Kind() == types.KindNever || !c.from.allOf(t, isArray) {
		return arrayArg{}, false
	}
	key, value := c.from.keyValue(t)
	list := c.from.allOf(t, types.Type.IsList)
	a := arrayArg{key: key, value: value, list: list, nonEmpty: c.from.allOf(t, types.Type.NonEmpty)}
	if list {
		a.listKey = c.Arena.ListKey(t)
	}
	return a, true
}

func (c Call) flagAt(i int) (set, ok bool) {
	if i >= len(c.Args) {
		return false, true
	}
	switch c.Args[i].Kind() {
	case types.KindTrue:
		return true, true
	case types.KindFalse, types.KindNull:
		return false, true
	}
	return false, false
}

func sizeOf(nonEmpty bool) types.Size {
	if nonEmpty {
		return types.NonEmptySize
	}
	return types.MaybeEmpty
}

func (c Call) kept(a arrayArg, nonEmpty bool) types.Type {
	key := a.key
	if a.list {
		key = a.listKey
	}
	return c.Arena.Array(key, a.value, sizeOf(nonEmpty))
}

func (c Call) renumbered(a arrayArg, nonEmpty bool) types.Type {
	if a.list || c.from.allOf(a.key, isInt) {
		return c.Arena.List(a.value, sizeOf(nonEmpty))
	}
	key := c.Arena.Map(a.key, func(atom types.Type) (types.Type, bool) {
		if isInt(atom) {
			return c.Arena.Int(), true
		}
		return types.Type{}, false
	})
	return c.Arena.Array(key, a.value, sizeOf(nonEmpty))
}

type sliceSpan struct {
	offset, length types.Type
	preserve       bool
}

func (s sliceSpan) fromStart() bool {
	return s.offset.Kind() == types.KindIntLit && s.offset.IntValue() == 0
}

func (s sliceSpan) toEnd() bool { return s.length.IsNil() || s.length.Kind() == types.KindNull }

func (s sliceSpan) literal() bool {
	if s.offset.Kind() != types.KindIntLit {
		return false
	}
	if s.toEnd() {
		return true
	}
	if s.length.Kind() != types.KindIntLit {
		return false
	}
	offset, length := s.offset.IntValue(), s.length.IntValue()
	return offset >= 0 || length >= 0 || offset >= length
}

func (s sliceSpan) window(n int) (from, to int) {
	size := int64(n)
	start := s.offset.IntValue()
	if start < 0 {
		start = max(size+start, 0)
	}
	start = min(start, size)
	end := size
	switch {
	case s.toEnd():
	case s.length.IntValue() < 0:
		end = max(size+s.length.IntValue(), start)
	default:
		end = start + min(s.length.IntValue(), size-start)
	}
	return int(start), int(end)
}

func orderedShape(atom types.Type) bool { return types.IsSealedShape(atom) && atom.KeyOrderKnown() }

func slicesInOrder(atom types.Type) bool {
	return orderedShape(atom) && requiredItems(atom) == atom.Len()
}

func arraySlice(c Call) (types.Type, bool) {
	t, ok := c.arg(0)
	preserve, known := c.flagAt(3)
	if !ok || !known || len(c.Args) < 2 || !c.from.allOf(t, isArray) {
		return types.Type{}, false
	}
	s := sliceSpan{offset: c.Args[1], preserve: preserve}
	if len(c.Args) > 2 {
		s.length = c.Args[2]
	}
	if s.literal() && c.from.allOf(t, slicesInOrder) {
		return c.Arena.Map(t, func(shape types.Type) (types.Type, bool) { return c.slicedShape(shape, s), true }), true
	}
	a, _ := c.arrayAt(0)
	return c.slicedArray(a, s), true
}

func (c Call) slicedShape(shape types.Type, s sliceSpan) types.Type {
	from, to := s.window(shape.Len())
	items := make([]types.Type, 0, to-from)
	next := int64(0)
	for i := from; i < to; i++ {
		item := shape.At(i)
		key := item.Key()
		if !s.preserve && isInt(key) {
			key, next = c.Arena.IntLit(next), next+1
		}
		items = append(items, c.Arena.ShapeItem(key, item.Value(), false))
	}
	return c.Arena.Shape(types.ShapeSpec{Items: items})
}

func (c Call) slicedArray(a arrayArg, s sliceSpan) types.Type {
	if s.length.Kind() == types.KindIntLit && s.length.IntValue() == 0 {
		return c.Arena.Shape(types.ShapeSpec{})
	}
	nonEmpty := a.nonEmpty && s.fromStart() && (s.toEnd() || positiveInt(s.length))
	switch {
	case !s.preserve:
		return c.renumbered(a, nonEmpty)
	case a.list && s.fromStart():
		return c.Arena.BoundedList(a.listKey, a.value, sizeOf(nonEmpty))
	}
	return c.kept(a, nonEmpty)
}

func positiveInt(t types.Type) bool {
	r, ok := intBounds(t)
	return ok && r.HasMin && r.Min >= 1
}

func nonPositiveInt(t types.Type) bool {
	r, ok := intBounds(t)
	return ok && r.HasMax && r.Max <= 0
}

func arrayReverse(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	preserve, known := c.flagAt(1)
	if !ok || !known {
		return types.Type{}, false
	}
	if preserve {
		return c.kept(a, a.nonEmpty), true
	}
	if a.list {
		return c.Arena.BoundedList(a.listKey, a.value, sizeOf(a.nonEmpty)), true
	}
	return c.renumbered(a, a.nonEmpty), true
}

func arrayMap(c Call) (types.Type, bool) {
	if len(c.args) < 2 || slices.ContainsFunc(c.args[1:], func(arg argument) bool { return arg.unpack }) {
		return types.Type{}, false
	}
	a, ok := c.arrayAt(1)
	if !ok {
		return types.Type{}, false
	}
	if len(c.args) > 2 {
		if c.Args[mapperArg].Kind() == types.KindNull {
			return c.zipped()
		}
		if !c.from.allOf(c.Args[mapperArg], c.from.invokes) {
			return types.Type{}, false
		}
		_, value := c.from.keyValue(c.Returns)
		nonEmpty := slices.ContainsFunc(c.Args[mapperArg+1:], func(array types.Type) bool { return c.from.allOf(array, nonEmptyArray) })
		return c.Arena.List(value, sizeOf(nonEmpty)), true
	}
	if shape, ok := c.mappedShape(); ok {
		return shape, true
	}
	mapped := c.Returns
	if a.nonEmpty {
		mapped = c.from.check.Intersect(c.Arena, mapped, c.Arena.MixedArray(types.NonEmptySize))
	}
	if c.Args[mapperArg].Kind() == types.KindNull {
		return c.Args[1], true
	}
	if !a.list {
		return c.Arena.Map(mapped, func(atom types.Type) (types.Type, bool) {
			if !isArray(atom) {
				return atom, true
			}
			_, value := c.from.keyValue(atom)
			return c.Arena.Array(a.key, value, sizeOf(atom.NonEmpty())), true
		}), true
	}
	return c.Arena.Map(mapped, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindList {
			return types.Type{}, false
		}
		return c.Arena.BoundedList(a.listKey, atom.Value(), sizeOf(atom.NonEmpty())), true
	}), true
}

func (c Call) mappedShape() (types.Type, bool) {
	a, given, callback := c.from, c.Args[1], c.args[0].value
	if given.Kind() != types.KindShape || given.Unsealed() || c.Args[mapperArg].Kind() == types.KindNull {
		return types.Type{}, false
	}
	if !closureLiteral(callback) {
		_, value := a.keyValue(c.Returns)
		mapped, changed := a.withItems(given, func(item types.Type) types.Type { return c.Arena.ShapeItem(item.Key(), value, item.Optional()) })
		if !changed {
			return given, true
		}
		return mapped, true
	}
	outer, probes := a.mapped, given.Len()
	if outer == 0 {
		a.mappedInAll = 0
	}
	within := max(outer, 1) * probes
	if within > mappedItemsLimit || a.mappedInAll+probes > mappedInAllLimit {
		return types.Type{}, false
	}
	a.mapped, a.mappedInAll = within, a.mappedInAll+probes
	defer func() { a.mapped = outer }()
	missed := false
	shape, changed := a.withItems(given, func(item types.Type) types.Type {
		closure := a.probeClosure(callback, []types.Type{item.Value()}, c.scope)
		if closure.Kind() != types.KindCallable || !closure.HasSignature() {
			missed = true
			return item
		}
		return c.Arena.ShapeItem(item.Key(), closure.Return(), item.Optional())
	})
	if !changed {
		return given, !missed
	}
	return shape, !missed
}

func arraySplice(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	return c.renumbered(a, false), true
}

func arrayKeptFirst(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	return c.kept(a, false), true
}

func arrayUnique(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	return c.kept(a, a.nonEmpty), true
}

func (c Call) withFalse(t types.Type) types.Type {
	if c.from.anyOf(c.Returns, isFalseAtom) {
		return c.Arena.Union(t, c.Arena.False())
	}
	return t
}

func arrayColumn(c Call) (types.Type, bool) {
	rows, ok := c.arg(0)
	column, okColumn := c.arg(1)
	if !ok || !okColumn || !c.from.allOf(rows, isArray) {
		return types.Type{}, false
	}
	index := c.Arena.Null()
	if len(c.Args) > columnIndexArg {
		if index, ok = c.arg(columnIndexArg); !ok {
			return types.Type{}, false
		}
	}
	if shape, ok := c.shapeColumn(rows, column, index); ok {
		return shape, true
	}
	_, row := c.from.keyValue(rows)
	values, certain, ok := c.columnOf(row, column)
	if !ok {
		return types.Type{}, false
	}
	if values.Kind() == types.KindNever {
		return c.Arena.Shape(types.ShapeSpec{}), true
	}
	size := sizeOf(certain && c.from.allOf(rows, types.Type.NonEmpty))
	if index.Kind() == types.KindNull {
		return c.Arena.List(values, size), true
	}
	keys, certain, ok := c.columnOf(row, index)
	if !ok {
		return types.Type{}, false
	}
	if !certain || keys.Kind() == types.KindNever {
		keys = c.Arena.Union(keys, c.Arena.Int())
	}
	return c.Arena.Array(c.keyOf(keys), values, size), true
}

func (c Call) shapeColumn(rows, column, index types.Type) (types.Type, bool) {
	if rows.Kind() != types.KindShape || rows.Unsealed() || !rows.KeyOrderKnown() || rows.Len() > arrayCountLimit {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	keys := autoKeys{resumes: a.cb.Version() >= token.PHP83}
	for row := range rows.Elems() {
		value, certain, ok := c.columnOf(row.Value(), column)
		if !ok || !certain {
			return types.Type{}, false
		}
		if value.Kind() == types.KindNever {
			continue
		}
		var key types.Type
		if index.Kind() != types.KindNull {
			if key, certain, ok = c.columnOf(row.Value(), index); !ok || !certain {
				return types.Type{}, false
			}
			if key.Kind() != types.KindNever {
				key = c.keyOf(key)
			}
		}
		switch {
		case key.IsNil(), key.Kind() == types.KindNever:
			a.appendItem(value, row.Optional(), mark, &keys)
			continue
		case !literalKey(key), key.Kind() == types.KindIntLit && row.Optional():
			return types.Type{}, false
		case key.Kind() == types.KindIntLit:
			keys.taken(key.IntValue())
		}
		a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(key, value, row.Optional()), key, value)
	}
	return a.entriesShape(mark), true
}

func (c Call) columnOf(row, column types.Type) (value types.Type, certain, ok bool) {
	if column.Kind() == types.KindNull {
		return row, true, true
	}
	if column.Kind() == types.KindUnion && c.from.allOf(column, literalKey) {
		return c.eitherColumn(row, column)
	}
	key := c.keyOf(column)
	certain = true
	var buf [4]types.Type
	parts := buf[:0]
	for atom := range row.Atoms() {
		switch atom.Kind() {
		case types.KindShape:
			item, found := c.Arena.ItemOf(atom, key)
			switch {
			case found:
				parts, certain = append(parts, item.Value()), certain && !item.Optional()
			case !literalKey(key) || atom.Unsealed():
				_, v := c.from.keyValue(atom)
				parts, certain = append(parts, v), false
			}
		case types.KindArray, types.KindList:
			parts, certain = append(parts, atom.Value()), false
		case types.KindNamed, types.KindEnumCase:
			found, known := c.propertyColumn(atom, column)
			if !found.IsNil() {
				parts = append(parts, found)
			}
			certain = certain && known
		default:
			return types.Type{}, false, false
		}
		if len(parts) == len(buf) {
			return types.Type{}, false, false
		}
	}
	if len(parts) == 0 {
		return c.Arena.Never(), certain, true
	}
	return c.Arena.Union(parts...), certain, true
}

// Column is the item or property called name of the rows a value may be. It is
// certain when every row has one.
func (c Call) Column(row types.Type, name string) (value types.Type, certain, ok bool) {
	return c.columnOf(row, c.Arena.StringLit(name))
}

// Iterated is what a foreach over a value gives.
func (c Call) Iterated(t types.Type) (key, value types.Type) { return c.from.iterate(t) }

func (c Call) eitherColumn(row, columns types.Type) (value types.Type, certain, ok bool) {
	value, certain = c.Arena.Never(), true
	for column := range columns.Atoms() {
		held, known, ok := c.columnOf(row, column)
		if !ok {
			return types.Type{}, false, false
		}
		value, certain = c.Arena.Union(value, held), certain && known && held.Kind() != types.KindNever
	}
	return value, certain, true
}

func (c Call) propertyColumn(object, column types.Type) (t types.Type, known bool) {
	k, ok := c.from.classNamed(object.Class())
	if !ok || column.Kind() != types.KindStringLit {
		return c.Arena.Mixed(types.MixedAny), false
	}
	if t, ok = c.from.enumProperty(k, object, column.Literal()); ok {
		return t, true
	}
	if k.Decl().Kind() == symbols.Enum {
		return types.Type{}, true
	}
	look, ok := k.Property(column.Literal())
	if !ok {
		if t, ok := c.from.extensionProperty(accessOf(k, object, column.Literal())); ok {
			return t, true
		}
	}
	if !ok || look.Member().Visibility() != symbols.Public || look.Member().Flags()&symbols.Static != 0 {
		return c.Arena.Mixed(types.MixedAny), false
	}
	return c.from.orMixed(c.from.unwrapped(c.from.propertyType(k, look, object))), true
}

func arrayReplace(c Call) (types.Type, bool) {
	if replaced, ok := c.replacedShapes(); ok {
		return replaced, true
	}
	var keys, values [4]types.Type
	nonEmpty, list := false, true
	for i := range c.Args {
		if i == len(keys) {
			return types.Type{}, false
		}
		a, ok := c.arrayAt(i)
		if !ok {
			return types.Type{}, false
		}
		if a.list {
			a.key = a.listKey
		}
		keys[i], values[i] = a.key, a.value
		nonEmpty, list = nonEmpty || a.nonEmpty, list && a.list
	}
	n := len(c.Args)
	if n == 0 {
		return types.Type{}, false
	}
	if list {
		return c.Arena.List(c.Arena.Union(values[:n]...), sizeOf(nonEmpty)), true
	}
	return c.Arena.Array(c.Arena.Union(keys[:n]...), c.Arena.Union(values[:n]...), sizeOf(nonEmpty)), true
}

func (c Call) replacedShapes() (types.Type, bool) {
	if len(c.Args) == 0 || len(c.args) != len(c.Args) {
		return types.Type{}, false
	}
	var items []types.Type
	for i, t := range c.Args {
		if c.args[i].unpack || t.IsNil() || !types.IsSealedShape(t) {
			return types.Type{}, false
		}
		items = slices.AppendSeq(items, t.Elems())
	}
	if len(items) > arrayCountLimit {
		return types.Type{}, false
	}
	return c.from.lastByKey(items, slices.ContainsFunc(c.Args, func(t types.Type) bool { return !t.KeyOrderKnown() })), true
}

func arrayMerge(c Call) (types.Type, bool) {
	for _, t := range c.Args {
		if t.Kind() == types.KindMixed || !t.IsNil() && !c.from.allOf(t, mergeable) {
			return casts[token.ArrayCast](c.Arena), true
		}
	}
	if merged, ok := c.mergedShapes(); ok {
		return merged, true
	}
	if merged, ok := c.mergedBoundedLists(); ok {
		return merged, true
	}
	if c.Returns.IsNil() {
		return types.Type{}, false
	}
	merged := c.Returns
	if key, value := c.from.keyValue(merged); c.from.allOf(key, isInt) {
		merged = c.Arena.List(value, types.MaybeEmpty)
	} else {
		merged = c.Arena.Array(c.from.recountedKey(key), value, types.MaybeEmpty)
	}
	if len(c.args) != len(c.Args) {
		return merged, true
	}
	for i, arg := range c.args {
		if c.from.allOf(c.Args[i], nonEmptyArray) && (!arg.unpack || c.spreadsNonEmpty(i)) {
			return c.from.check.Intersect(c.Arena, merged, c.Arena.MixedArray(types.NonEmptySize)), true
		}
	}
	return merged, true
}

func (c Call) spreadsNonEmpty(i int) bool {
	_, spread := c.from.keyValue(c.Args[i])
	return c.from.allOf(spread, nonEmptyArray)
}

func (c Call) mergedShapes() (types.Type, bool) {
	if len(c.args) != len(c.Args) || slices.ContainsFunc(c.args, func(arg argument) bool { return arg.unpack }) {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	var keys autoKeys
	for _, t := range c.Args {
		if t.IsNil() || !a.spreadShape(t, mark, &keys) {
			return types.Type{}, false
		}
	}
	if (len(a.typeBuf)-mark)/arrayEntry > arrayCountLimit {
		return types.Type{}, false
	}
	return a.countedShape(mark, &keys), true
}

func (c Call) mergedBoundedLists() (types.Type, bool) {
	if len(c.args) != len(c.Args) || slices.ContainsFunc(c.args, func(arg argument) bool { return arg.unpack }) {
		return types.Type{}, false
	}
	keys := make([]types.Type, 0, len(c.Args))
	values := make([]types.Type, 0, len(c.Args))
	general, nonEmpty := false, false
	one := c.Arena.IntLit(1)
	last := c.Arena.IntLit(-1)
	for _, t := range c.Args {
		if t.IsNil() || !c.from.allOf(t, types.Type.IsList) {
			return types.Type{}, false
		}
		general = general || c.from.anyOf(t, func(atom types.Type) bool { return atom.Kind() == types.KindList })
		nonEmpty = nonEmpty || c.from.allOf(t, types.Type.NonEmpty)
		key, value := c.from.keyValue(t)
		keys, values = append(keys, key), append(values, value)
		last = c.from.arithmetic(token.Plus, c.from.arithmetic(token.Plus, last, key), one)
	}
	bound, ok := intBounds(c.Arena.Union(append(keys, last)...))
	if !general || !ok || !bound.HasMax {
		return types.Type{}, false
	}
	return c.Arena.BoundedList(c.Arena.IntRange(bound), c.Arena.Union(values...), sizeOf(nonEmpty)), true
}

func mergeable(atom types.Type) bool {
	return isArray(atom) || isTemplate(atom)
}

func (at edge) taken(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok && len(c.Args) > 0 {
		if read, ok := c.partlyRead(c.Args[0], c.Arena.Null()); ok && !c.from.allOf(read, isArray) {
			return read, true
		}
		return types.Type{}, !c.Args[0].Explicit()
	}
	value := c.edgeValue(c.from.filter(c.Args[0], isArray), at)
	if a.nonEmpty {
		return value, true
	}
	return c.Arena.Union(value, c.Arena.Null()), true
}

func arrayRand(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	key := a.key
	switch {
	case types.Truthiness(c.Args[0]) == types.AlwaysFalsy:
		key = c.Arena.Union(c.Arena.Int(), c.Arena.String(0))
	case a.list:
		key = a.listKey
	}
	if len(c.Args) < 2 {
		return key, true
	}
	keys := c.Arena.List(key, types.NonEmptySize)
	n := c.Args[1]
	switch {
	case n.Kind() == types.KindIntLit && n.IntValue() == 1:
		return key, true
	case !isUnknown(n) && c.from.allOf(n, pickedSeveral):
		return keys, true
	}
	return c.Arena.Union(key, keys), true
}

func pickedSeveral(t types.Type) bool {
	r := t.Range()
	return (t.Kind() == types.KindInt || t.Kind() == types.KindIntLit) && r.HasMin && r.Min >= 2
}

func arrayChangeKeyCase(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	flag := types.Lowercase
	if len(c.Args) > 1 {
		mode, ok := c.intArg(1)
		if !ok {
			return types.Type{}, false
		}
		if mode != caseLower {
			flag = types.Uppercase
		}
	}
	key := c.Arena.Map(a.key, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindString, types.KindStringLit, types.KindArrayKey:
			if atom.Kind() == types.KindArrayKey {
				return c.Arena.Union(c.Arena.Int(), c.Arena.String(flag)), true
			}
			return c.Arena.String(flag), true
		}
		return types.Type{}, false
	})
	if a.list {
		key = a.listKey
	}
	return c.Arena.Array(key, a.value, sizeOf(a.nonEmpty)), true
}

func arrayCountValues(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	counts := c.Arena.IntRange(types.Range{Min: 1, HasMin: true})
	return c.Arena.Array(c.keyOf(a.value), counts, sizeOf(a.nonEmpty)), true
}

func arrayFind(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	return c.Arena.Union(a.value, c.Arena.Null()), true
}

func arrayFindKey(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	key := a.key
	if a.list {
		key = a.listKey
	}
	return c.Arena.Union(key, c.Arena.Null()), true
}

type edge uint8

const (
	firstEdge edge = iota
	lastEdge
	anyEdge
)

func (c Call) edgeItem(t types.Type, at edge) (types.Type, bool) {
	if at == anyEdge || t.Kind() != types.KindShape || t.Unsealed() || t.Len() == 0 || !t.KeyOrderKnown() {
		return types.Type{}, false
	}
	item := t.At(0)
	if at == lastEdge {
		item = t.At(t.Len() - 1)
	}
	return item, !item.Optional()
}

func (c Call) edgeValue(t types.Type, at edge) types.Type {
	if at == anyEdge || !c.from.allOf(t, isShape) {
		_, value := c.from.keyValue(t)
		return value
	}
	return c.Arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if item, ok := c.edgeItem(atom, at); ok {
			return item.Value(), true
		}
		_, value := c.from.keyValue(atom)
		return value, true
	})
}

func (c Call) edgeKey(t types.Type, at edge) types.Type {
	if item, ok := c.edgeItem(t, at); ok {
		return item.Key()
	}
	if c.from.allOf(t, types.Type.IsList) {
		if at == firstEdge {
			return c.Arena.IntLit(0)
		}
		return c.Arena.ListKey(t)
	}
	key, _ := c.from.keyValue(t)
	return key
}

type edgeRead struct {
	at      edge
	key     bool
	missing func(*types.Arena) types.Type
	always  bool
}

func (c Call) partlyRead(t, missing types.Type) (types.Type, bool) {
	switch {
	case c.from.allOf(t, scalarOrNull):
		return missing, true
	case !c.from.allOf(t, func(atom types.Type) bool { return isArray(atom) || scalarOrNull(atom) }):
		return types.Type{}, false
	case t.Benevolent() || c.from.infersAsPsalm():
		return c.from.filter(t, isArray), true
	}
	return c.Arena.UnresolvedMixed(), true
}

func (r edgeRead) returns(c Call) (types.Type, bool) {
	t, ok := c.arg(0)
	if r.key && r.at == anyEdge && len(c.Args) > 0 && isUnknown(c.Args[0]) {
		key, _ := c.from.iterate(c.Args[0])
		return key, true
	}
	if !ok {
		return c.Arena.Mixed(types.MixedAny), len(c.Args) > 0 && isUnknown(c.Args[0]) && !c.Args[0].Explicit()
	}
	missing, nonEmpty := r.missing(c.Arena), c.from.allOf(t, types.Type.NonEmpty)
	if !c.from.allOf(t, isArray) {
		read, ok := c.partlyRead(t, missing)
		if !ok || !c.from.allOf(read, isArray) {
			return read, ok
		}
		t = read
		nonEmpty = c.from.infersAsPsalm() && c.from.allOf(t, types.Type.NonEmpty)
	}
	if t.Kind() == types.KindShape && t.Len() == 0 {
		return missing, true
	}
	found := c.edgeValue(t, r.at)
	if r.key {
		found = c.edgeKey(t, r.at)
	}
	switch {
	case !nonEmpty || r.always:
	case r.at == anyEdge:
		return c.Arena.Benevolent(found, missing), true
	default:
		return found, true
	}
	if r.key {
		found = c.from.searchedKey(found)
	}
	return c.Arena.Union(found, missing), true
}

// paddedItemsLimit is up to how many items array_pad() is taken to give by their positions.
const paddedItemsLimit = 8

func arrayPad(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	value, okValue := c.arg(2)
	if !ok || !okValue {
		return types.Type{}, false
	}
	length, known := c.intArg(1)
	nonEmpty := a.nonEmpty || known && length != 0
	padded := arrayArg{key: a.key, value: c.Arena.Union(a.value, value), list: a.list}
	if !a.list {
		return c.Arena.Array(c.Arena.Union(a.key, c.Arena.Int()), padded.value, sizeOf(nonEmpty)), true
	}
	list := c.renumbered(padded, nonEmpty)
	if !known || length == 0 || max(length, -length) > paddedItemsLimit {
		return list, true
	}
	list = c.from.holding(list, int(max(length, -length)))
	if length > 0 && a.nonEmpty {
		list = c.Arena.WithItem(list, c.Arena.IntLit(0), a.value)
	}
	return list, true
}

func arrayValues(c Call) (types.Type, bool) {
	if c.unknownArg(0) {
		return c.Arena.List(c.Arena.Mixed(types.MixedAny), types.MaybeEmpty), true
	}
	return c.positioned(c.itemsInOrder)
}

func (c Call) itemsInOrder(array types.Type) types.Type {
	if array.Kind() == types.KindShape {
		return c.shapePositions(array, types.Type.Value, array.Value())
	}
	_, value := c.from.keyValue(array)
	return c.Arena.List(value, sizeOf(array.NonEmpty()))
}

func arrayKeys(c Call) (types.Type, bool) {
	if len(c.Args) > 1 {
		return types.Type{}, false
	}
	if t, ok := c.arg(0); !ok || !c.from.allOf(t, isArray) {
		return c.Arena.List(c.Arena.Union(c.Arena.Int(), c.Arena.String(0)), types.MaybeEmpty), true
	}
	return c.positioned(func(atom types.Type) types.Type {
		switch atom.Kind() {
		case types.KindShape:
			return c.shapePositions(atom, types.Type.Key, atom.Key())
		case types.KindList:
			return c.Arena.List(c.Arena.ListKey(atom), sizeOf(atom.NonEmpty()))
		}
		key, _ := c.from.keyValue(atom)
		return c.Arena.List(key, sizeOf(atom.NonEmpty()))
	})
}

func (c Call) positioned(of func(atom types.Type) types.Type) (types.Type, bool) {
	t, ok := c.arg(0)
	if !ok || !c.from.allOf(t, isArray) {
		return types.Type{}, false
	}
	return c.Arena.Map(t, func(atom types.Type) (types.Type, bool) { return of(atom), true }), true
}

// placesKnown tells whether the items of a shape are at the places at which it lists them:
// what it does not list may be before them.
func placesKnown(shape types.Type) bool {
	return shape.IsList() || !shape.Unsealed() && (shape.KeyOrderKnown() || shape.Len() == 1)
}

func (c Call) shapePositions(shape types.Type, part func(types.Type) types.Type, rest types.Type) types.Type {
	ar, n := c.Arena, shape.Len()
	parts := make([]types.Type, n)
	for i := range n {
		parts[i] = part(shape.At(i))
	}
	spec := types.ShapeSpec{Items: make([]types.Type, n), List: true, Unsealed: shape.Unsealed()}
	if spec.Unsealed {
		spec.RestKey, spec.RestValue = listKey(ar), rest
	}
	if !placesKnown(shape) {
		if spec.Unsealed {
			parts = append(parts, c.from.orMixed(rest))
		}
		each := ar.Union(parts...)
		if spec.Unsealed {
			spec.RestValue = each
		}
		required := n
		for i := range n {
			if shape.At(i).Optional() {
				required--
			}
		}
		for i := range n {
			spec.Items[i] = ar.ShapeItem(ar.IntLit(int64(i)), each, i >= required)
		}
		return ar.Shape(spec)
	}
	if shape.IsList() {
		for i := range n {
			spec.Items[i] = ar.ShapeItem(ar.IntLit(int64(i)), parts[i], shape.At(i).Optional())
		}
		return ar.Shape(spec)
	}
	optional := func(i int) bool { return i < n && shape.At(i).Optional() }
	last := 0
	for i := range n {
		for optional(last) {
			last++
		}
		end := min(last, n-1)
		spec.Items[i] = ar.ShapeItem(ar.IntLit(int64(i)), ar.Union(parts[i:end+1]...), last >= n)
		last++
	}
	return ar.Shape(spec)
}

func arraySize(c Call) (types.Type, bool) {
	ar := c.Arena
	t, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	if c.from.allOf(t, isCallableArray) {
		return ar.IntLit(callableArrayLen), true
	}
	if !c.from.allOf(t, isArray) {
		countable := ar.Union(ar.MixedArray(types.MaybeEmpty), ar.Named(token.TextCountable, types.Exact))
		uncountable := func(atom types.Type) bool { return c.from.relation(atom, countable) == types.AlwaysFalsy }
		return ar.Mixed(types.MixedAny), !t.Benevolent() && !c.from.infersAsPsalm() && len(c.Args) == 1 && c.from.anyOf(t, uncountable)
	}
	if !c.countsTopLevel(t) {
		if c.from.allOf(t, types.Type.NonEmpty) {
			return ar.IntRange(types.Range{Min: 1, HasMin: true}), true
		}
		return types.Type{}, false
	}
	return ar.Map(t, func(atom types.Type) (types.Type, bool) {
		return ar.IntRange(itemCount(atom)), true
	}), true
}

func itemCount(array types.Type) types.Range {
	count := types.Range{HasMin: true}
	switch {
	case array.Kind() == types.KindShape:
		count.Min, count.Max, count.HasMax = int64(requiredItems(array)), int64(array.Len()), !array.Unsealed()
	case array.NonEmpty():
		count.Min = 1
	}
	return count
}

func (c Call) countsTopLevel(t types.Type) bool {
	if len(c.Args) < 2 {
		return true
	}
	if mode := c.Args[1]; mode.Kind() == types.KindIntLit && mode.IntValue() == countNormal {
		return true
	}
	_, value := c.from.keyValue(t)
	return !c.from.anyOf(value, func(atom types.Type) bool {
		return mayBeArray(atom) || atom.Kind() == types.KindMixed || isTemplate(atom)
	})
}

func requiredItems(shape types.Type) int {
	n := 0
	for item := range shape.Elems() {
		if !item.Optional() {
			n++
		}
	}
	return n
}

func arrayFlip(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(0)
	if !ok {
		return types.Type{}, false
	}
	if shape, ok := c.flippedShape(c.Args[0]); ok {
		return shape, true
	}
	key := a.key
	if a.list {
		key = listKey(c.Arena)
	}
	return c.Arena.Array(c.keyOf(a.value), key, sizeOf(a.nonEmpty)), true
}

func (c Call) flippedShape(t types.Type) (types.Type, bool) {
	if t.Kind() != types.KindShape || t.Unsealed() || !t.KeyOrderKnown() {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for item := range t.Elems() {
		key := c.keyOf(item.Value())
		if !literalKey(key) || item.Optional() {
			return types.Type{}, false
		}
		a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(key, item.Key(), false), key, item.Key())
	}
	return a.entriesShape(mark), true
}

func compactVariables(c Call) (types.Type, bool) {
	if c.scope == nil || len(c.Args) == 0 {
		return types.Type{}, false
	}
	a := c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, name := range c.Args {
		if name.Kind() != types.KindStringLit {
			return types.Type{}, false
		}
		if v, ok := c.scope.get(name.Literal()); ok && !v.path {
			value := a.itemHolding(&v)
			a.typeBuf = append(a.typeBuf, c.Arena.ShapeItem(name, value, v.maybe), name, value)
		}
	}
	return a.entriesShape(mark), true
}

func minMax(c Call) (types.Type, bool) {
	if len(c.Args) == 0 {
		return types.Type{}, false
	}
	if spreads(c.args) {
		return c.extremeOfSpread()
	}
	pick := extremeOf(c.Callee.Name)
	if len(c.Args) == 1 {
		a, ok := c.arrayAt(0)
		if !ok {
			return types.Type{}, false
		}
		if t, ok := c.extremeOfShapes(c.Args[0], pick); ok {
			return t, true
		}
		return a.value, true
	}
	if slices.ContainsFunc(c.Args, func(t types.Type) bool { return isUnknown(t) && !t.Explicit() }) {
		return types.Type{}, true
	}
	for i := range c.Args {
		if _, ok := c.arg(i); !ok {
			return types.Type{}, false
		}
	}
	if len(c.Args) == 2 {
		if t, ok := c.extremeOfPair(pick, c.Args[0], c.Args[1]); ok {
			return t, true
		}
	}
	if t, ok := c.extremeAmong(c.Args, pick); ok {
		return t, true
	}
	return c.Arena.Union(c.Args...), true
}

func (c Call) extremeOfSpread() (types.Type, bool) {
	values := make([]types.Type, len(c.Args), len(c.Args)+1)
	for i, given := range c.Args {
		values[i] = given
		if c.args[i].unpack {
			values[i] = c.from.spreadValue(given)
		}
		if isUnknown(values[i]) {
			return types.Type{}, !values[i].Explicit()
		}
	}
	passed := c.Arena.Union(values...)
	fewest, most := passedLengths(c.args)
	if fewest > 1 {
		return passed, true
	}
	switch items := c.from.itemTypes(passed); {
	case items.IsNil():
		return passed, true
	case isUnknown(items):
		return types.Type{}, false
	case most == 1:
		return items, true
	default:
		return c.Arena.Union(passed, items), true
	}
}

type extreme int

const (
	extremeMin extreme = iota
	extremeMax
)

func extremeOf(function string) extreme {
	if strings.EqualFold(function, functionMax) {
		return extremeMax
	}
	return extremeMin
}

// neverPicks tells whether an atom is the infinity that every int beats.
func (e extreme) neverPicks(atom types.Type) bool {
	if atom.Kind() != types.KindFloatLit {
		return false
	}
	sign := 1
	if e == extremeMax {
		sign = -1
	}
	return math.IsInf(atom.FloatValue(), sign)
}

func (c Call) extremeOfPair(pick extreme, x, y types.Type) (types.Type, bool) {
	order, ok := numberOrder(x, y)
	switch {
	case !ok:
		if t, ok := c.extremeBesideInfinity(x, y, pick); ok {
			return t, true
		}
		if t, ok := c.extremeOfInts(x, y, pick); ok {
			return t, true
		}
		return c.extremeWithNull(x, y, pick)
	case order < 0 && pick == extremeMax, order > 0 && pick == extremeMin:
		return y, true
	case order != 0, pick == extremeMax:
		return x, true
	}
	return c.Arena.Union(y, x), true
}

// extremeBesideInfinity drops the infinity that every int beats: min($int, INF) is always
// the int, and so is max($int, -INF).
func (c Call) extremeBesideInfinity(x, y types.Type, pick extreme) (types.Type, bool) {
	if c.from.allOf(y, isInt) {
		x, y = y, x
	}
	if !c.from.allOf(x, isInt) || !c.from.anyOf(y, pick.neverPicks) {
		return types.Type{}, false
	}
	y = c.from.filter(y, func(atom types.Type) bool { return !pick.neverPicks(atom) })
	if y.Kind() == types.KindNever {
		return x, true
	}
	if t, ok := c.extremeOfPair(pick, x, y); ok {
		y = t
	}
	return c.Arena.Union(x, y), true
}

func (c Call) extremeWithNull(x, y types.Type, pick extreme) (types.Type, bool) {
	numberOrNull := func(t types.Type) bool { return isNumber(t) || isNull(t) }
	if !c.from.anyOf(c.Arena.Union(x, y), isNull) || !c.from.allOf(x, numberOrNull) || !c.from.allOf(y, numberOrNull) {
		return types.Type{}, false
	}
	beyond := func(t types.Type, op token.Kind, other types.Type, truthy bool) types.Type {
		if fixedScalar(t) {
			return t
		}
		limit, ok := c.from.comparable(op, other, truthy)
		if !ok {
			return t
		}
		return c.from.check.Intersect(c.Arena, t, limit)
	}
	if pick == extremeMax {
		return c.Arena.Union(
			beyond(y, token.GreaterThan, x, true), beyond(x, token.IsGreaterOrEqual, y, false),
			beyond(x, token.IsGreaterOrEqual, y, true), beyond(y, token.GreaterThan, x, false),
		), true
	}
	return c.Arena.Union(
		beyond(x, token.LessThan, y, true), beyond(y, token.IsSmallerOrEqual, x, false),
		beyond(y, token.LessThan, x, true), beyond(x, token.IsSmallerOrEqual, y, false),
	), true
}

func fixedScalar(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindIntLit, types.KindFloatLit, types.KindStringLit, types.KindTrue, types.KindFalse:
		return true
	}
	return false
}

func (c Call) extremeOfInts(x, y types.Type, pick extreme) (types.Type, bool) {
	xs, xok := intBounds(x)
	ys, yok := intBounds(y)
	if !xok || !yok {
		return types.Type{}, false
	}
	beyond := func(t types.Type, other types.Range) types.Type {
		limit := types.Range{Max: other.Max, HasMax: other.HasMax}
		if pick == extremeMax {
			limit = types.Range{Min: other.Min, HasMin: other.HasMin}
		}
		return c.from.check.Intersect(c.Arena, t, c.Arena.IntRange(limit))
	}
	return c.Arena.Union(beyond(x, ys), beyond(y, xs)), true
}

func (c Call) extremeAmong(values []types.Type, pick extreme) (types.Type, bool) {
	result := values[0]
	for _, value := range values[1:] {
		order, ok := numberOrder(result, value)
		if !ok {
			return types.Type{}, false
		}
		if order == 0 {
			return c.Arena.Union(values...), true
		}
		if order < 0 == (pick == extremeMax) {
			result = value
		}
	}
	return result, true
}

func (c Call) extremeOfShapes(array types.Type, pick extreme) (types.Type, bool) {
	mark := len(c.from.typeBuf)
	defer func() { c.from.typeBuf = c.from.typeBuf[:mark] }()
	for shape := range array.Atoms() {
		if shape.Kind() != types.KindShape || shape.Unsealed() || shape.Len() == 0 {
			return types.Type{}, false
		}
		if !c.addShapeExtremes(shape, pick) {
			return types.Type{}, false
		}
	}
	return c.Arena.Union(c.from.typeBuf[mark:]...), true
}

func (c Call) addShapeExtremes(shape types.Type, pick extreme) bool {
	mark := len(c.from.typeBuf)
	for item := range shape.Elems() {
		if !item.Optional() {
			c.from.typeBuf = append(c.from.typeBuf, item.Value())
		}
	}
	var certain types.Type
	if required := c.from.typeBuf[mark:]; len(required) > 0 {
		held, ok := c.extremeAmong(required, pick)
		if !ok {
			return false
		}
		certain = held
		c.from.typeBuf = append(c.from.typeBuf[:mark], certain)
	}
	for item := range shape.Elems() {
		if !item.Optional() {
			continue
		}
		if !certain.IsNil() {
			order, ok := numberOrder(certain, item.Value())
			if !ok {
				return false
			}
			if order != 0 && order < 0 != (pick == extremeMax) {
				continue
			}
		}
		c.from.typeBuf = append(c.from.typeBuf, item.Value())
	}
	return true
}

func numberOrder(x, y types.Type) (int, bool) {
	if x.Kind() == types.KindIntLit && y.Kind() == types.KindIntLit {
		return cmp.Compare(x.IntValue(), y.IntValue()), true
	}
	if isNull(x) || isNull(y) {
		return truthOrder(x, y)
	}
	l, lok := literalFloat(x)
	r, rok := literalFloat(y)
	if !lok || !rok || math.IsNaN(l) || math.IsNaN(r) {
		return 0, false
	}
	return cmp.Compare(l, r), true
}

func truthOrder(x, y types.Type) (int, bool) {
	if !fixedScalar(x) || !fixedScalar(y) || x.Kind() == types.KindStringLit || y.Kind() == types.KindStringLit {
		return 0, false
	}
	truth := func(t types.Type) int {
		if types.Truthiness(t) == types.AlwaysTruthy {
			return 1
		}
		return 0
	}
	return cmp.Compare(truth(x), truth(y)), true
}

func literalFloat(t types.Type) (float64, bool) {
	switch t.Kind() {
	case types.KindIntLit:
		return float64(t.IntValue()), true
	case types.KindFloatLit:
		return t.FloatValue(), true
	}
	return 0, false
}

func (c Call) printedKey(t types.Type) types.Type {
	return c.Arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindFloat {
			return c.Arena.Union(c.Arena.Int(), c.Arena.String(types.NonFalsy)), true
		}
		if isScalarValue(atom) && !isInt(atom) {
			return c.Arena.CastKey(c.Arena.ToString(atom)), true
		}
		return c.keyOf(atom), true
	})
}

func (c Call) keyOf(t types.Type) types.Type {
	ar := c.Arena
	return ar.Map(t, func(atom types.Type) (types.Type, bool) {
		if isTemplate(atom) {
			return atom, true
		}
		if key := ar.CastKey(atom); !key.IsNil() {
			return key, true
		}
		if atom.Kind() == types.KindFloat || atom.Kind() == types.KindFloatLit {
			return ar.Int(), true
		}
		return ar.ArrayKey(), true
	})
}

type arrayValuesChecking struct{}

func (arrayValuesChecking) Callees() []Callee { return []Callee{{Name: functionArrayValues}} }

func (arrayValuesChecking) CheckCall(c Call) {
	if len(c.Args) == 0 || c.args[0].unpack || !c.from.allOf(c.Args[0], isArray) {
		return
	}
	if !c.reportWhere(ArrayValuesOfEmpty, 0, types.IsEmptyShape) {
		c.reportWhere(ArrayValuesOfList, 0, types.Type.IsList)
	}
}
