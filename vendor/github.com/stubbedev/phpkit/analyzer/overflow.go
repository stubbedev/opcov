package analyzer

import (
	"iter"
	"math"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// overflow tells what a value may be for PHP beside what its types say: a float where an integer
// left its range, or an int where a string such as "5" was the key of an array.
type overflow uint8

const (
	overflowsTyped overflow = 1 << iota
	overflowsNatively
	readAsKey
	// takenFromKey tells that a test found the integers of a value in a string that is noted
	// readAsKey.
	takenFromKey
	// leftOfKey tells that a test found that such a string is no integer.
	leftOfKey
	// takenFromDoubt tells that a doubted value was found to be null or falsy against what is known
	// of it. Unlike a test for another type that tells nothing of what it holds.
	takenFromDoubt
	// integerOfItsOwn tells, while notes are gathered, that a value has integers that were not.
	integerOfItsOwn
	// keyedByTaken tells that all integers that an array has for keys are such integers, or
	// where it has none those of the arrays in it, as far down as the first are.
	keyedByTaken

	inRange       overflow = 0
	testedKey              = takenFromKey | leftOfKey
	testNotes              = testedKey | keyedByTaken | takenFromDoubt
	overflowsBoth          = overflowsTyped | overflowsNatively
	besideTyped            = overflowsTyped | readAsKey
	besideNative           = overflowsNatively | readAsKey
)

func holdsInt(t types.Type) bool {
	for atom := range t.Atoms() {
		if isInt(atom) || isArrayKey(atom) {
			return true
		}
	}
	return false
}

func mayOverflow(t types.Type) bool { return holdsWithin(t, holdsAnyInteger) }

// holdsAnyInteger tells of a type that holds what an operation gives where its result is an integer.
func holdsAnyInteger(atom types.Type) bool { return atom.Kind() == types.KindInt || isArrayKey(atom) }

func holdsWithin(t types.Type, wanted func(types.Type) bool) bool {
	found := false
	t.WalkValues(func(part types.Type) bool {
		found = found || wanted(part) || isGenerator(part) && part.Len() > generatorValue && holdsWithin(part.At(generatorValue), wanted)
		return !found
	})
	return found
}

func holdsKeyText(t types.Type) bool {
	for atom := range t.Atoms() {
		if mayBecomeInteger(atom) {
			return true
		}
	}
	return false
}

// mayBeBeside tells whether a value of a type, or an item in it, may be what the type does not say.
func mayBeBeside(t types.Type) bool {
	return holdsWithin(t, func(part types.Type) bool { return holdsAnyInteger(part) || mayBecomeInteger(part) })
}

// accepted leaves out what a declared type refuses or converts.
func (o overflow) accepted(native types.Type) overflow {
	if !letsOverflowIn(native) {
		return inRange
	}
	if o&readAsKey != 0 && !letsKeyIn(native) {
		o &^= readAsKey
	}
	return o
}

func letsKeyIn(native types.Type) bool {
	if native.IsNil() {
		return true
	}
	for atom := range native.Atoms() {
		if !isString(atom) && !isNull(atom) {
			return true
		}
	}
	return false
}

func (o overflow) returnedAs(native types.Type, documented bool) overflow {
	if documented {
		o &= overflowsNatively
	}
	return o.accepted(native)
}

var givesCallbackResult = map[string]bool{
	functionArrayMap: true, functionArrayReduce: true, functionCallUserFunc: true, functionCallUserFuncArray: true,
	functionForwardStaticCall: true, functionForwardStaticCallArray: true,
}

func returnsFromCallback(c callee) bool {
	return c.subject.class == token.TextNone && givesCallbackResult[c.subject.name] || types.HasTemplate(c.returns)
}

func calledOverflow(args []argument) overflow {
	called := inRange
	for i := range args {
		if anyCallable(args[i].typ) {
			called |= args[i].overflows
		}
	}
	return called
}

func anyCallable(t types.Type) bool {
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindCallable {
			return true
		}
	}
	return false
}

func (o overflow) of(typ, native types.Type) overflow {
	if o == inRange {
		return o
	}
	if !mayOverflow(typ) {
		o &^= overflowsTyped
	}
	if !mayOverflow(native) {
		o &^= overflowsNatively
	}
	if o&(readAsKey|leftOfKey) != 0 && !holdsWithin(typ, mayBecomeInteger) {
		o &^= readAsKey | leftOfKey
	}
	if o&takenFromKey != 0 && !holdsInt(typ) {
		o &^= takenFromKey
	}
	if o&keyedByTaken != 0 && !keyedByInteger(typ) {
		o &^= keyedByTaken
	}
	return o
}

var passesOverflow = map[string]bool{
	functionAbs: true, functionArraySum: true, functionArrayProduct: true, functionMax: true, functionMin: true,
}

// givesKeysOf tells of which argument a function gives keys.
var givesKeysOf = map[string]int{
	functionArrayKeyFirst: 0, functionArrayKeyLast: 0, functionKey: 0, functionArrayKeys: 0, functionArrayFlip: 0,
	functionArrayRand: 0, functionArrayFindKey: 0, functionArraySearch: 1,
}

func (a *Analyzer) orOverflown(t types.Type, beside overflow) types.Type {
	if beside == inRange {
		return t
	}
	float, integer := beside&overflowsBoth != 0 && holdsInt(t), beside&readAsKey != 0 && holdsKeyText(t)
	if float {
		t = a.arena.Union(t, a.arena.Float())
	}
	if integer {
		t = a.arena.Union(t, a.arena.Int())
	}
	return t
}

const (
	firstAboveIntegers = -float64(math.MinInt64)
	maxArrayItems      = 1 << 31
)

func (a *Analyzer) whichever(t types.Type, beside overflow, missable bool) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		if !yield(t) || missable && !yield(a.arena.Null()) ||
			beside&readAsKey != 0 && holdsKeyText(t) && !yield(a.arena.Int()) ||
			beside&overflowsBoth == 0 || !holdsInt(t) {
			return
		}
		if yield(a.arena.FloatRange(types.FloatRange{Min: math.Inf(-1), Max: -firstAboveIntegers})) {
			yield(a.arena.FloatRange(types.FloatRange{Min: firstAboveIntegers, Max: math.Inf(1)}))
		}
	}
}

func (a *Analyzer) related(l, r valued, natively bool, relation func(l, r types.Type) types.Truth) types.Truth {
	left, right, beside := l.typ, r.typ, besideTyped
	if natively {
		left, right, beside = a.orMixed(l.native), a.orMixed(r.native), besideNative
	}
	truth := relation(left, right)
	if truth == types.MaybeTruthy || (l.overflows|r.overflows)&beside == 0 && !l.missable && !r.missable {
		return truth
	}
	for x := range a.whichever(left, l.overflows&beside, l.missable) {
		for y := range a.whichever(right, r.overflows&beside, r.missable) {
			if relation(x, y) != truth {
				return types.MaybeTruthy
			}
		}
	}
	return truth
}

func (a *Analyzer) withOverflow(v valued) types.Type {
	return a.orOverflown(v.typ, v.overflows&besideTyped)
}

func (a *Analyzer) withNativeOverflow(v valued) types.Type {
	return a.orOverflown(v.native, v.overflows&besideNative)
}

func (a *Analyzer) refinedBy(v valued, typed, natively func(types.Type) types.Type) valued {
	t, typedOverflow := a.refinedOverflown(v.typ, v.overflows&besideTyped, typed)
	native, nativeOverflow := a.refinedOverflown(v.native, v.overflows&besideNative, natively)
	return normalized(t, native).overflowing(typedOverflow | nativeOverflow | v.overflows&testNotes).doubting(v.doubted).missing(v.missable && typed(a.arena.Null()).Kind() != types.KindNever)
}

func (a *Analyzer) refinedOverflown(t types.Type, overflows overflow, derive func(types.Type) types.Type) (types.Type, overflow) {
	derived := derive(t)
	if overflows == inRange || derived.IsNil() {
		return derived, inRange
	}
	derived, float := a.refinedBeside(t, derived, overflows&overflowsBoth, holdsInt, a.arena.Float(), derive)
	left, integer := a.refinedBeside(t, derived, overflows&readAsKey, holdsKeyText, a.arena.Int(), derive)
	switch {
	case overflows&readAsKey == 0:
	case holdsKeyText(t) && integer == inRange:
		integer = keyTested(t, left)
	case !holdsKeyText(t) && holdsKeyText(left):
		integer = leftOfKey
	}
	return left, float | integer
}

// refinedBeside adds to what is left of a type what is left of that which a value may be beside
// it, where nothing is left that tells of that.
func (a *Analyzer) refinedBeside(t, derived types.Type, beside overflow, tells func(types.Type) bool, other types.Type, derive func(types.Type) types.Type) (types.Type, overflow) {
	if beside == inRange || !tells(t) {
		return derived, beside
	}
	left := a.check.Intersect(a.arena, derive(other), other)
	switch {
	case left.Kind() == types.KindNever:
		return derived, inRange
	case tells(derived):
		return derived, beside
	}
	return a.arena.Union(derived, left), inRange
}

func (a *Analyzer) intersected(v, known valued) valued {
	t, beside := a.check.Intersect(a.arena, v.typ, known.typ), v.overflows|known.overflows
	if beside&besideTyped == 0 {
		return v.learned(t)
	}
	both := a.check.Intersect(a.arena, a.withOverflow(v), a.withOverflow(known))
	if beside&overflowsTyped != 0 && holdsInt(v.typ) {
		narrowed := overflowsTyped
		if v.certain() {
			narrowed |= overflowsNatively
		}
		t, v.overflows = a.intersectedBeside(t, both, v.overflows, narrowed, holdsInt, isFloat)
	}
	if beside&readAsKey != 0 && holdsKeyText(v.typ) {
		t, v.overflows = a.intersectedBeside(t, both, v.overflows, readAsKey, holdsKeyText, isInt)
		if v.overflows&readAsKey == 0 {
			v.overflows |= keyTested(v.typ, t)
		}
	}
	return v.learned(t)
}

func (a *Analyzer) intersectedBeside(t, both types.Type, held, narrowed overflow, tells, other func(types.Type) bool) (types.Type, overflow) {
	held &^= narrowed
	left := a.filter(both, other)
	switch {
	case left.Kind() == types.KindNever, a.anyOf(t, other):
	case tells(t):
		held |= narrowed
	default:
		t = a.arena.Union(t, left)
	}
	return t, held
}

func beyondFloat(integer, float types.Type) bool {
	floats, ranged := float.FloatRange()
	ints := intFloats(integer.Range())
	return ranged && float.Kind() == types.KindFloat && (ints.max < floats.Min || floats.Max < ints.min)
}

func (a *Analyzer) staysInteger(op token.Kind, l, r types.Type) bool {
	if isUnknown(l) || isUnknown(r) {
		return true
	}
	left, right := a.filter(a.asNumber(l), isInt), a.filter(a.asNumber(r), isInt)
	if left.Kind() == types.KindNever || right.Kind() == types.KindNever {
		return true
	}
	if left.NumAtoms()*right.NumAtoms() > types.ScalarsLimit {
		left, right = a.arena.IntRange(bounds(left)), a.arena.IntRange(bounds(right))
	}
	for x := range left.Atoms() {
		for y := range right.Atoms() {
			if !rangesStayInteger(op, extent(x), extent(y)) {
				return false
			}
		}
	}
	return true
}

func extent(integer types.Type) types.Range {
	r := integer.Range()
	if !r.HasMin {
		r.Min = math.MinInt64
	}
	if !r.HasMax {
		r.Max = math.MaxInt64
	}
	return r
}

func rangesStayInteger(op token.Kind, x, y types.Range) bool {
	fits := func(l, r int64) bool {
		_, ok := checkedIntOp(op, l, r)
		return ok
	}
	switch op {
	case token.Plus:
		return fits(x.Min, y.Min) && fits(x.Max, y.Max)
	case token.Minus:
		return fits(x.Min, y.Max) && fits(x.Max, y.Min)
	case token.Asterisk:
		return fits(x.Min, y.Min) && fits(x.Min, y.Max) && fits(x.Max, y.Min) && fits(x.Max, y.Max)
	case token.Pow:
		_, low := powChecked(x.Min, y.Max)
		_, high := powChecked(x.Max, y.Max)
		return y.Min >= 0 && low && high
	case token.Slash:
		return x.Min > math.MinInt64 || y.Min > -1 || y.Max < -1
	}
	return true
}

func (a *Analyzer) operationOverflows(op token.Kind, l, r valued) overflow {
	switch op {
	case token.Plus, token.Minus, token.Asterisk, token.Pow, token.Slash:
	default:
		return inRange
	}
	overflows := (l.overflows | r.overflows) &^ testNotes
	if overflows&overflowsTyped == 0 && !a.staysInteger(op, l.typ, r.typ) {
		overflows |= overflowsTyped
	}
	switch {
	case overflows&overflowsNatively != 0:
	case l.certain() && r.certain():
		if overflows&overflowsTyped != 0 {
			overflows |= overflowsNatively
		}
	case !a.staysInteger(op, l.native, r.native):
		overflows |= overflowsNatively
	}
	return overflows
}

func (a *Analyzer) stepOverflows(op token.Kind, v valued) overflow {
	return a.operationOverflows(stepOperator(op), v, certain(a.arena.IntLit(1)))
}

func (a *Analyzer) overflowsOf(e ast.Expr, mark int) overflow {
	switch e.Kind() {
	case ast.KindAssign:
		return a.evaluated(ast.Narrow[ast.Assign](e).Value(), mark).overflows
	case ast.KindPostfix:
		return a.evaluated(ast.Narrow[ast.Postfix](e).Operand(), mark).overflows
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		operand := a.evaluated(u.Operand(), mark)
		switch u.Op() {
		case token.Plus:
			return operand.overflows
		case token.Minus:
			return a.operationOverflows(token.Minus, certain(a.arena.IntLit(0)), operand)
		case token.Increment, token.Decrement:
			return a.stepOverflows(u.Op(), operand)
		}
	case ast.KindArrayDimFetch:
		return a.evaluated(ast.Narrow[ast.ArrayDimFetch](e).Array(), mark).withinItem()
	case ast.KindArray:
		items, evaluated := inRange, a.evaluationsInTurn(mark)
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() {
				ev, _ := evaluated(item.Value())
				items |= ev.overflows &^ (takenFromKey | keyedByTaken)
			}
		}
		return items
	case ast.KindCall:
		if callee := ast.Narrow[ast.Call](e).Callee(); callee.Kind() != ast.KindConstFetch {
			return a.evaluated(callee, mark).overflows
		}
		return a.calledOverflows(e, mark)
	case ast.KindMethodCall:
		return a.evaluated(ast.Narrow[ast.MethodCall](e).Object(), mark).overflows
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		l, r := a.evaluated(b.Left(), mark), a.evaluated(b.Right(), mark)
		if b.Op().Canonical() == token.Coalesce {
			return l.overflows | r.overflows
		}
		return a.operationOverflows(b.Op().Canonical(), l, r)
	}
	return inRange
}

func (a *Analyzer) calledOverflows(call ast.Expr, mark int) overflow {
	name, args, ok := a.calledFunction(call)
	if !ok {
		return inRange
	}
	passed := args.Args()
	given := func(i int) valued { return a.evaluated(passed.At(i).Value(), mark) }
	if keyed, gives := givesKeysOf[name]; gives && keyed < passed.Len() {
		key, _ := a.iterateValue(given(keyed))
		return key.overflows & readAsKey
	}
	items := inRange
	for i, end := itemsHandedOn(name, passed.Len()); i < end; i++ {
		items |= given(i).overflows & readAsKey
	}
	if !passesOverflow[name] {
		return items
	}
	for i := range passed.Len() {
		items |= given(i).overflows &^ testNotes
	}
	if passed.Len() != 1 || a.resultStaysInteger(name, given(0).typ) {
		return items
	}
	return items | overflowsBoth
}

func (a *Analyzer) resultStaysInteger(name string, given types.Type) bool {
	switch name {
	case functionAbs:
		return a.staysInteger(token.Minus, a.arena.IntLit(0), given)
	case functionArraySum:
		return a.foldStaysInteger(token.Plus, a.arena.IntLit(0), given)
	case functionArrayProduct:
		return a.foldStaysInteger(token.Asterisk, a.arena.IntLit(1), given)
	}
	return true
}

func (a *Analyzer) provenResultInteger(name string, args []argument, at ast.Span) {
	if !passesOverflow[name] || len(args) != 1 || args[firstArg].unpack || !a.reports(codes(PossibleIntegerOverflow)) || isUnknown(args[firstArg].typ) {
		return
	}
	given := args[firstArg].typ
	items := a.itemTypes(given)
	if items.IsNil() {
		items = given
	}
	if !a.anyOf(a.asNumber(items), isFloat) && !a.resultStaysInteger(name, given) {
		a.breach(PossibleIntegerOverflow, at, msgCalledOverflow, name, given)
	}
}

func (a *Analyzer) foldStaysInteger(op token.Kind, identity, array types.Type) bool {
	if array.Kind() != types.KindShape || array.Unsealed() {
		_, value := a.iterate(array)
		return a.repeatStaysInteger(op, value)
	}
	folded := identity
	for item := range array.Elems() {
		value := a.filter(a.asNumber(item.Value()), isInt)
		if item.Optional() {
			value = a.arena.Union(value, identity)
		}
		if !a.staysInteger(op, folded, value) {
			return false
		}
		folded = a.integerArithmetic(op, folded, value)
	}
	return true
}

func (a *Analyzer) repeatStaysInteger(op token.Kind, value types.Type) bool {
	if op == token.Asterisk {
		return a.check.Contains(a.arena.IntRange(types.Range{Min: -1, Max: 1, HasMin: true, HasMax: true}), value)
	}
	return a.staysInteger(token.Asterisk, value, a.arena.IntRange(types.Range{Max: maxArrayItems, HasMin: true, HasMax: true}))
}

func letsOverflowIn(native types.Type) bool {
	if native.IsNil() {
		return true
	}
	for atom := range native.Atoms() {
		if !isInt(atom) {
			return true
		}
	}
	return false
}

func (a *Analyzer) testedArgument(conditional types.Type, name string, s conditionSubjects) types.Type {
	given := a.argumentOf(name, s.c, s.matched)
	if !a.allOf(conditional.Then(), isBoolean) || !a.allOf(conditional.Else(), isBoolean) {
		return given
	}
	for i := range s.matched {
		if m := &s.matched[i]; m.param.name == name {
			return a.orMissed(a.orOverflown(given, m.arg.overflows.accepted(m.param.native)&besideTyped), m.arg.missable)
		}
	}
	return given
}
