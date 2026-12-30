package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

// keyTested tells what a test made of a string that was a key and may have been an integer. Where
// an integer that was taken from it meets the string again, the string tells of it as before.
func keyTested(before, left types.Type) overflow {
	switch {
	case holdsInt(left) && !holdsInt(before):
		return takenFromKey
	case holdsKeyText(left) && !holdsInt(left):
		return leftOfKey
	}
	return inRange
}

// beforeTest gives the one of two values from which a test took the other. The test opens a
// condition, and tells nothing of the value behind it.
func (v valued) beforeTest(other valued) (valued, bool) {
	taken := v.overflows&takenFromDoubt != 0
	if !v.doubted || !other.doubted || taken == (other.overflows&takenFromDoubt != 0) {
		return valued{}, false
	}
	if taken {
		return other, true
	}
	return v, true
}

// gathered gives what a value may be beside its type, to be put together with that of others.
func (v valued) gathered() overflow {
	o := v.overflows &^ (takenFromDoubt | keyedByTaken)
	if o&takenFromKey == 0 && holdsInt(v.typ) {
		o |= integerOfItsOwn
	}
	return o
}

// met gives what is left of the notes of values that were put together, and whether the integers
// among them are all told of by a string.
func (o overflow) met() (left overflow, told bool) {
	if o&integerOfItsOwn != 0 {
		return o &^ (integerOfItsOwn | takenFromKey), false
	}
	if o&takenFromKey != 0 && o&(readAsKey|leftOfKey) != 0 {
		return o&^testedKey | readAsKey, true
	}
	return o, false
}

// gatheredFrom notes on a value what was gathered from those that it is put together from.
func (a *Analyzer) gatheredFrom(v valued, notes overflow) valued {
	left, told := notes.met()
	if told {
		text := a.onlyText(v.typ)
		if v.certain() {
			v.native = text
		}
		v.typ = text
	}
	return v.overflowing(left)
}

func (a *Analyzer) onlyText(t types.Type) types.Type {
	if !holdsInt(t) || !holdsKeyText(t) {
		return t
	}
	return a.filter(t, func(atom types.Type) bool { return !isInt(atom) })
}

// joinedKeys combines two values of which one has an integer that a test took from a key.
func (v valued) joinedKeys(other valued, combine func(x, y types.Type) types.Type) (joined valued, notes overflow) {
	notes, told := (v.gathered() | other.gathered()).met()
	if !told {
		return normalized(combine(v.typ, other.typ), combinedKnown(v.native, other.native, combine)), notes
	}
	toldBy := func(x, y types.Type) types.Type { return combinedTold(x, y, combine) }
	return normalized(toldBy(v.typ, other.typ), combinedKnown(v.native, other.native, toldBy)), notes
}

// combinedKnown combines two native types, unless one is not known.
func combinedKnown(x, y types.Type, combine func(x, y types.Type) types.Type) types.Type {
	if x.IsNil() || y.IsNil() {
		return types.Type{}
	}
	return combine(x, y)
}

func combinedTold(x, y types.Type, combine func(x, y types.Type) types.Type) types.Type {
	switch {
	case holdsKeyText(x) && !holdsInt(x):
		return combinedText(x, y, func(text, atom types.Type) types.Type { return combine(text, atom) })
	case holdsKeyText(y) && !holdsInt(y):
		return combinedText(y, x, func(text, atom types.Type) types.Type { return combine(atom, text) })
	}
	return combine(x, y)
}

func combinedText(text, other types.Type, combine func(text, atom types.Type) types.Type) types.Type {
	for atom := range other.Atoms() {
		if !isInt(atom) {
			text = combine(text, atom)
		}
	}
	return text
}

// keyAmong gives a key as the text that it is one of, where a test took it as an integer from such
// a key and the array is told to have no others.
func (a *Analyzer) keyAmong(key valued, array types.Type) valued {
	if key.overflows&takenFromKey == 0 || array.IsNil() || !a.allOf(array, isArray) {
		return key
	}
	among, _ := a.iterate(array)
	if !onlyKeyText(among) {
		return key
	}
	return normalized(among, key.native).overflowing(readAsKey)
}

// together combines two values of one place as with does, and the keys of the arrays that they
// are too: the integers that a test took from the keys of an array are the text of those keys
// again where they meet it.
func (a *Analyzer) together(x, y valued, combine func(x, y types.Type) types.Type) valued {
	if !x.keyedAlikeBy(y) {
		return x.with(y, combine)
	}
	x, y = a.toldKeysBy(x, y.typ), a.toldKeysBy(y, x.typ)
	joined := x.with(y, combine)
	return joined.overflowing(joined.overflows | keyedBy(keysOf(x), keysOf(y)))
}

// keyedAlikeBy tells whether the keys of two arrays may differ for PHP in no more than what a test
// told of them, so that neither array tells what else holds.
func (v valued) keyedAlikeBy(other valued) bool {
	return (v.overflows|other.overflows)&keyedByTaken != 0
}

// toldKeysBy gives an array that has integers from tested keys with the keys that another has in
// their place, where those are all text.
func (a *Analyzer) toldKeysBy(v valued, other types.Type) valued {
	if v.overflows&keyedByTaken == 0 || other.IsNil() {
		return v
	}
	depth := integerDepth(v.typ, keyedDepthLimit)
	keyed := a.withTextKeys(v.typ, other, depth)
	if integerDepth(keyed, keyedDepthLimit) != depth {
		v.overflows &^= keyedByTaken
	}
	if v.certain() {
		v.native = keyed
	}
	v.typ = keyed
	return v
}

// withTextKeys gives an array whose integer keys are so many arrays down with the keys that
// another has there.
func (a *Analyzer) withTextKeys(array, other types.Type, depth int) types.Type {
	text := types.Type{}
	if depth == outermostKeys {
		if text, _ = a.iterate(other); !onlyKeyText(text) {
			return array
		}
	}
	return a.arena.Map(array, func(atom types.Type) (types.Type, bool) {
		switch {
		case !isArray(atom):
			return atom, true
		case depth != outermostKeys:
			return a.revaluedByKey(atom, func(key, value types.Type) types.Type {
				if beside := a.keptAt(other, key); !beside.IsNil() {
					return a.withTextKeys(value, beside, depth-1)
				}
				return value
			}), true
		case !atomKeyedByInteger(atom):
			return atom, true
		}
		key := a.arena.Union(a.filter(atom.Key(), func(key types.Type) bool { return !isInt(key) }), text)
		if atom.Kind() == types.KindArray {
			return a.arena.Array(key, atom.Value(), sizeOf(atom.NonEmpty())), true
		}
		spec := atom.Spec()
		spec.RestKey = key
		return a.arena.Shape(spec), true
	})
}

// revaluedByKey gives an array with other values, each as told by its key.
func (a *Analyzer) revaluedByKey(array types.Type, revalue func(key, value types.Type) types.Type) types.Type {
	if array.Kind() != types.KindShape {
		key, value := a.keyValue(array)
		return a.revalued(array, key, func(types.Type) types.Type { return revalue(key, value) })
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for item := range array.Elems() {
		a.typeBuf = append(a.typeBuf, a.arena.ShapeItem(item.Key(), revalue(item.Key(), item.Value()), item.Optional()))
	}
	spec := array.SpecWith(a.typeBuf[mark:])
	if array.Unsealed() {
		spec.RestValue = revalue(spec.RestKey, spec.RestValue)
	}
	return a.arena.Shape(spec)
}

// keyedInLiteral tells whether all integers among the keys that an array is written with are taken
// from others.
func (a *Analyzer) keyedInLiteral(array ast.Array, mark int) overflow {
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Key().IsNil() || item.Key().Kind() == ast.KindLiteral {
			return inRange
		}
	}
	keys, evaluated := inRange, a.evaluationsInTurn(mark)
	for _, item := range array.Items().All() {
		key, _ := evaluated(item.Key())
		keys |= key.gathered()
	}
	if keys&(takenFromKey|integerOfItsOwn) != takenFromKey {
		return inRange
	}
	return keyedByTaken
}

// keyedFor gives an array as a value is to be written to it under a key, and whether all integers
// among the outermost keys that have any are then taken from others.
func (a *Analyzer) keyedFor(array, key, value valued) (valued, overflow) {
	if ((array.overflows|value.overflows)&keyedByTaken|key.overflows&takenFromKey) == 0 || key.typ.IsNil() {
		return array, inRange
	}
	if array.overflows&keyedByTaken != 0 {
		array = a.toldKeysBy(array, a.arena.Array(key.typ, a.orMixed(value.typ), types.MaybeEmpty))
	}
	under := keysOf(value)
	if under.depth != noIntegerKeys {
		under.depth++
	}
	at := integerKeys{taken: key.overflows&takenFromKey != 0}
	if holdsInt(key.typ) {
		at.depth = outermostKeys
	}
	return array, keyedBy(keysOf(array), at, under)
}

// integerKeys tells how many arrays down the outermost integer keys of an array are, and whether
// all of them there are taken from others.
type integerKeys struct {
	depth int
	taken bool
}

const (
	noIntegerKeys   = 0
	outermostKeys   = 1
	keyedDepthLimit = 3
)

func keysOf(v valued) integerKeys {
	return integerKeys{integerDepth(v.typ, keyedDepthLimit), v.overflows&keyedByTaken != 0}
}

// keyedBy gives what is noted of an array that is put together from others.
func keyedBy(all ...integerKeys) overflow {
	outermost := integerKeys{taken: true}
	for _, keys := range all {
		switch {
		case keys.depth == noIntegerKeys || outermost.depth != noIntegerKeys && keys.depth > outermost.depth:
		case keys.depth == outermost.depth:
			outermost.taken = outermost.taken && keys.taken
		default:
			outermost = keys
		}
	}
	if outermost.depth == noIntegerKeys || !outermost.taken {
		return inRange
	}
	return keyedByTaken
}

// integerDepth tells how many arrays down the outermost integer keys are, up to a limit.
func integerDepth(t types.Type, limit int) int {
	if limit == noIntegerKeys || t.IsNil() {
		return noIntegerKeys
	}
	depth := noIntegerKeys
	for atom := range t.Atoms() {
		if !isArray(atom) {
			continue
		}
		if atom.Kind() == types.KindList || atomKeyedByInteger(atom) || hasIntegerItem(atom) {
			return outermostKeys
		}
		depth = outermostOf(depth, integerDepth(atom.Value(), limit-1))
		if atom.Kind() == types.KindShape {
			for item := range atom.Elems() {
				depth = outermostOf(depth, integerDepth(item.Value(), limit-1))
			}
		}
	}
	return depth
}

// outermostOf gives which is further out, a depth or one in an item.
func outermostOf(depth, within int) int {
	if within == noIntegerKeys || depth != noIntegerKeys && depth <= within {
		return depth
	}
	return within + 1
}

// withinItem gives what is noted of an array that its items take over.
func (v valued) withinItem() overflow {
	if v.overflows&keyedByTaken != 0 && integerDepth(v.typ, outermostKeys) != noIntegerKeys {
		return v.overflows &^ keyedByTaken
	}
	return v.overflows
}

func hasIntegerItem(atom types.Type) bool {
	if atom.Kind() != types.KindShape {
		return false
	}
	for item := range atom.Elems() {
		if isInt(item.Key()) {
			return true
		}
	}
	return false
}

func keyedByInteger(t types.Type) bool { return integerDepth(t, keyedDepthLimit) != noIntegerKeys }

// atomKeyedByInteger tells of an array with any number of items under integers.
func atomKeyedByInteger(atom types.Type) bool {
	return (atom.Kind() == types.KindArray || atom.Kind() == types.KindShape) && holdsInt(atom.Key())
}
