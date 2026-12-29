package analyzer

import (
	"iter"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var conditionCodes = codes(RedundantCondition, ImpossibleCondition)

const undecided = types.AlwaysFalsy + 1

var undecidable = decision{types.MaybeTruthy, types.MaybeTruthy}

var openDecision = decision{undecided, undecided}

// concludeWithKeys decides a comparison or a call with each key that a foreach reads as
// a string taken for an int too.
func (a *Analyzer) concludeWithKeys(e ast.Expr, t types.Type, mark int, s *scope) (types.Type, decision) {
	if e.Kind() != ast.KindBinary && e.Kind() != ast.KindCall {
		return a.conclude(e, t, mark, s)
	}
	operands := a.flow.evaluated[mark:]
	var read []evaluation
	for i, operand := range operands {
		e, ok := ast.As[ast.Expr](a.tree.Node(operand.id))
		if !ok {
			continue
		}
		if key := a.keyRead(e, operand.valued, s); key != operand.valued {
			if read == nil {
				read = slices.Clone(operands)
			}
			operands[i].valued = key
		}
	}
	t, truth := a.conclude(e, t, mark, s)
	copy(a.flow.evaluated[mark:], read)
	if read != nil && (truth.truth == types.MaybeTruthy || truth.truth == undecided) && a.allOf(t, isBoolean) {
		t = a.arena.Bool()
	}
	return t, truth
}

// keyRead adds int to a string that is read as a key.
func (a *Analyzer) keyRead(e ast.Expr, held valued, s *scope) valued {
	if !a.mayBeIntKey(e, held.typ, s) {
		return held
	}
	return held.each(func(t types.Type) types.Type { return a.arena.Union(a.arena.Int(), t) })
}

func (a *Analyzer) conclude(e ast.Expr, t types.Type, mark int, s *scope) (types.Type, decision) {
	var truth decision
	switch e.Kind() {
	case ast.KindInstanceOf:
		i := ast.Narrow[ast.InstanceOf](e)
		truth = a.decide(mark, func() types.Truth { return a.instanceTruth(i, mark) })
		if truth.truth == types.MaybeTruthy && a.excluded(i, s) {
			truth = certainly(types.AlwaysFalsy)
		}
		if a.traitScope() && isThis(i.Operand(), a.src.Text) {
			a.fn.asksUser = a.fn.asksUser || truth.truth != types.MaybeTruthy
		} else {
			a.condition(e, truth)
		}
	case ast.KindBinary:
		truth = a.binaryTruth(ast.Narrow[ast.Binary](e), t, mark, s)
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		if u.Op() != token.Bang {
			return t, openDecision
		}
		if a.ruledOutKey(u.Operand(), s) {
			truth = certainly(types.AlwaysTruthy)
			a.condition(e, truth)
			break
		}
		a.condition(e, a.ownTruth(u.Operand(), mark).negated())
		truth = a.sideTruth(u.Operand(), mark).negated()
		t = a.arena.Bool()
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		if test, ok := a.assertedTest(e); ok {
			a.condition(e, a.ownTruth(test, mark))
			return t, openDecision
		}
		truth = a.decide(mark, func() types.Truth { return a.callTruth(e, mark, s) })
		if truth.truth == types.MaybeTruthy && a.assertsEquality(e) {
			switch t.Kind() {
			case types.KindTrue:
				truth = certainly(types.AlwaysTruthy)
			case types.KindFalse:
				truth = decision{types.AlwaysFalsy, types.MaybeTruthy}
			}
		}
		if truth.truth == types.MaybeTruthy {
			return t, openDecision
		}
		if a.checked(e) {
			a.condition(e, truth)
		}
		if a.asksVersion(e) || t.Kind() == types.KindVoid {
			return t, openDecision
		}
	case ast.KindTernary:
		a.condition(e, a.ownTruth(ast.Narrow[ast.Ternary](e).Cond(), mark))
		return t, openDecision
	case ast.KindMatch:
		a.exhaustive(ast.Narrow[ast.Match](e), mark)
		return t, openDecision
	case ast.KindThrow:
		return t, undecidable
	default:
		return t, openDecision
	}
	return a.truthType(t, truth.truth), truth
}

func (a *Analyzer) asksVersion(e ast.Expr) bool {
	name, _, ok := a.calledFunction(e)
	return ok && (name == functionMethodExists || name == functionPropertyExists || name == functionIsA)
}

func (a *Analyzer) truthOf(t types.Type) types.Truth {
	if !settled(t) || a.anyOf(t, unknownClassString) || a.anyOf(t, a.holdsXML) {
		return types.MaybeTruthy
	}
	return types.Truthiness(t)
}

func (a *Analyzer) holdsXML(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	return ok && k.Extends(token.TextSimpleXMLElement)
}

func unknownClassString(t types.Type) bool { return t.Kind() == types.KindClassString }

func (a *Analyzer) truthType(t types.Type, truth types.Truth) types.Type {
	switch truth {
	case types.AlwaysTruthy:
		return a.arena.True()
	case types.AlwaysFalsy:
		return a.arena.False()
	}
	return t
}

func (a *Analyzer) condition(e ast.Expr, d decision) {
	code := ImpossibleCondition
	switch {
	case d.truth == types.MaybeTruthy || !a.reports(conditionCodes) || a.inTrait() || a.otherVersion:
		return
	case d.truth == types.AlwaysTruthy:
		if e.ID() == a.flow.last || a.checksOverflow(e) {
			return
		}
		code = RedundantCondition
	}
	issue := named(code, e.Span(), e.Span().Text(a.src.Text))
	issue.documented = d.truth != d.natively
	a.report(issue)
}

func (a *Analyzer) checksOverflow(e ast.Expr) bool {
	_, args, ok := a.calledFunction(e)
	return ok && a.infersAsPsalm() && args.Args().Len() == 1 && a.assignedFrom(args.Args().At(0).Value(), isArithmetic)
}

func (a *Analyzer) inTrait() bool {
	return a.fn.inClass && a.fn.class.Decl().Kind() == symbols.Trait
}

func (a *Analyzer) traitScope() bool {
	return a.fn.trait != (codex.Class{}) || a.inTrait()
}

func (a *Analyzer) ownTruth(e ast.Expr, mark int) decision {
	if a.checked(e) {
		return undecidable
	}
	return a.sideTruth(e, mark)
}

func checkedApart(e ast.Expr) bool { return e.Kind() == ast.KindTernary || tests(e) }

func tests(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindInstanceOf, ast.KindIsset, ast.KindEmpty:
		return true
	case ast.KindUnary:
		return ast.Narrow[ast.Unary](e).Op() == token.Bang
	case ast.KindBinary:
		switch ast.Narrow[ast.Binary](e).Op() {
		case token.IsEqual, token.IsNotEqual, token.IsIdentical, token.IsNotIdentical, token.LessThan, token.GreaterThan,
			token.IsSmallerOrEqual, token.IsGreaterOrEqual, token.BooleanAnd, token.BooleanOr, token.And, token.Or:
			return true
		}
	}
	return false
}

func (a *Analyzer) checked(e ast.Expr) bool {
	if !isCall(e) {
		return checkedApart(e)
	}
	call, _ := a.asserting.at(e.ID())
	if call.held {
		return false
	}
	_, _, member := a.membershipCall(e)
	return member || call.asserts && !testsChain(e)
}

func testsChain(call ast.Expr) bool {
	args := callSiteOf(call).args.Args()
	return args.Len() > 0 && shortCircuits(assigned(args.At(0).Value()))
}

func settled(t types.Type) bool {
	if t.IsNil() {
		return false
	}
	for i := range t.NumAtoms() {
		switch atom := t.Atom(i); atom.Kind() {
		case types.KindMixed:
			if atom.Subtracted().IsNil() && atom.Mixed() != types.MixedTruthy {
				return false
			}
		case types.KindTemplate:
			if !settled(atom.Bound()) {
				return false
			}
		case types.KindNone, types.KindNever, types.KindVoid, types.KindParamRef,
			types.KindConditional, types.KindOperator, types.KindClassConst, types.KindAlias:
			return false
		}
	}
	return true
}

func (a *Analyzer) known(t types.Type) bool {
	if !settled(t) {
		return false
	}
	for i := range t.NumAtoms() {
		switch atom := t.Atom(i); atom.Kind() {
		case types.KindNamed:
			if _, ok := a.classNamed(atom.Class()); !ok {
				return false
			}
		case types.KindTemplate:
			if !a.known(atom.Bound()) {
				return false
			}
		}
	}
	return true
}

func (a *Analyzer) exact(t types.Type) types.Type {
	if !a.anyOf(t, late) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNamed || atom.Late() == types.Exact {
			return types.Type{}, false
		}
		return a.withElems(atom, func(args []types.Type) types.Type { return a.arena.Named(atom.Class(), types.Exact, args...) }), true
	})
}

func late(t types.Type) bool { return t.Kind() == types.KindNamed && t.Late() != types.Exact }

func isPropertyFetch(e ast.Expr) bool {
	return e.Kind() == ast.KindPropertyFetch || e.Kind() == ast.KindStaticPropertyFetch
}

func (a *Analyzer) instanceTruth(i ast.InstanceOf, mark int) types.Truth {
	tested := a.evaluated(i.Operand(), mark)
	if operand := a.followedType(evaluation{valued: tested}); !a.known(operand) {
		return types.MaybeTruthy
	}
	if ref, ok := codex.ClassOf(i.Class(), a.src); ok {
		if _, ok := a.classNamed(ref.Name); !ok {
			return types.MaybeTruthy
		}
		return a.related(tested, certain(a.referred(ref)), a.flow.natively, a.relation)
	}
	class, _ := a.evaluatedType(i.Class(), mark)
	object, sure := a.classObject(class)
	if object.IsNil() {
		return types.MaybeTruthy
	}
	if truth := a.related(tested, certain(object), a.flow.natively, a.relation); truth != types.AlwaysTruthy || sure {
		return truth
	}
	return types.MaybeTruthy
}

func (a *Analyzer) relation(t, against types.Type) types.Truth {
	t = a.exact(t)
	switch {
	case a.check.Contains(against, t):
		return types.AlwaysTruthy
	case a.check.Disjoint(t, against):
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) binaryTruth(b ast.Binary, held types.Type, mark int, s *scope) decision {
	var truth decision
	switch b.Op() {
	case token.IsIdentical:
		truth = a.decide(mark, func() types.Truth { return a.identity(b, mark, s) })
		a.condition(b.Expr(), truth)
	case token.IsNotIdentical:
		truth = a.decide(mark, func() types.Truth { return negate(a.identity(b, mark, s)) })
		a.condition(b.Expr(), truth)
	case token.IsEqual:
		truth = a.decide(mark, func() types.Truth { return a.looseEquality(b, mark, s) })
		a.condition(b.Expr(), truth)
	case token.IsNotEqual:
		truth = a.decide(mark, func() types.Truth { return negate(a.looseEquality(b, mark, s)) })
		a.condition(b.Expr(), truth)
	case token.LessThan, token.IsSmallerOrEqual, token.GreaterThan, token.IsGreaterOrEqual:
		truth = certainly(types.Truthiness(held))
		if truth.truth == types.MaybeTruthy || a.missableSince(mark) {
			truth = a.decide(mark, func() types.Truth { return a.comparison(b, mark) })
		}
		a.condition(b.Expr(), truth)
	case token.BooleanAnd, token.And:
		truth = a.logical(b, mark, types.AlwaysFalsy)
	case token.BooleanOr, token.Or:
		truth = a.logical(b, mark, types.AlwaysTruthy)
	case token.Xor:
		truth = a.exclusive(b, mark)
	default:
		return openDecision
	}
	return truth
}

func (a *Analyzer) comparison(b ast.Binary, mark int) types.Truth {
	l, lok := a.evaluatedType(b.Left(), mark)
	r, rok := a.evaluatedType(b.Right(), mark)
	if !lok || !rok || a.dynamic(b.Left()) || a.dynamic(b.Right()) {
		return types.MaybeTruthy
	}
	l, r = a.orMissed(l, a.evaluated(b.Left(), mark).missable), a.orMissed(r, a.evaluated(b.Right(), mark).missable)
	switch b.Op() {
	case token.GreaterThan:
		return a.less(r, l)
	case token.IsGreaterOrEqual:
		return negate(a.less(l, r))
	case token.IsSmallerOrEqual:
		return negate(a.less(r, l))
	}
	return a.less(l, r)
}

func (a *Analyzer) less(l, r types.Type) types.Truth {
	if a.allOf(l, isTextLiteral) && a.allOf(r, isTextLiteral) || a.allOf(l, isNumberLiteral) && a.allOf(r, isNumberLiteral) {
		return lessAsConstants(l, r)
	}
	ls, okLeft := a.splitOrdered(l)
	rs, okRight := a.splitOrdered(r)
	if !okLeft || !okRight {
		return types.MaybeTruthy
	}
	always, never := true, true
	for _, left := range ls {
		for _, right := range rs {
			if left.IsNil() || right.IsNil() {
				continue
			}
			truth := lessAsInts
			if a.anyOf(left, isBooleanOrNull) || a.anyOf(right, isBooleanOrNull) {
				truth = lessAsBooleans
			}
			of := truth(left, right)
			always, never = always && of == types.AlwaysTruthy, never && of == types.AlwaysFalsy
		}
	}
	return ordered(always, never)
}

func isNumberLiteral(atom types.Type) bool {
	return isIntLit(atom) || atom.Kind() == types.KindFloatLit && !math.IsNaN(atom.FloatValue())
}

func lessAsConstants(l, r types.Type) types.Truth {
	always, never := true, true
	for left := range l.Atoms() {
		x, _ := left.ScalarValue()
		for right := range r.Atoms() {
			y, _ := right.ScalarValue()
			order, _ := consteval.LooseOrder(x, y)
			always, never = always && order < 0, never && order >= 0
		}
	}
	return ordered(always, never)
}

func lessAsBooleans(l, r types.Type) types.Truth {
	left, right := types.Truthiness(l), types.Truthiness(r)
	return ordered(left == types.AlwaysFalsy && right == types.AlwaysTruthy, left == types.AlwaysTruthy || right == types.AlwaysFalsy)
}

func lessAsInts(l, r types.Type) types.Truth {
	lr, _ := intBounds(l)
	rr, _ := intBounds(r)
	return ordered(lr.HasMax && rr.HasMin && lr.Max < rr.Min, lr.HasMin && rr.HasMax && lr.Min >= rr.Max)
}

func isBooleanOrNull(t types.Type) bool { return isBoolean(t) || isNull(t) }

func (a *Analyzer) splitOrdered(t types.Type) ([2]types.Type, bool) {
	if _, ok := intBounds(t); ok {
		return [2]types.Type{t}, true
	}
	if t.IsNil() || !a.anyOf(t, isInt) || !a.allOf(t, func(atom types.Type) bool { return isInt(atom) || isBooleanOrNull(atom) }) {
		return [2]types.Type{}, false
	}
	return [2]types.Type{a.filter(t, isInt), a.filter(t, isBooleanOrNull)}, true
}

func ordered(always, never bool) types.Truth {
	switch {
	case always:
		return types.AlwaysTruthy
	case never:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func intBounds(t types.Type) (types.Range, bool) {
	var out types.Range
	for i := range t.NumAtoms() {
		atom := t.Atom(i)
		if !isInt(atom) {
			return types.Range{}, false
		}
		r := atom.Range()
		if i == 0 {
			out = r
			continue
		}
		out = hull(out, r)
	}
	return out, !t.IsNil()
}

// hull gives the smallest range that holds two.
func hull(x, y types.Range) types.Range {
	return types.Range{Min: min(x.Min, y.Min), Max: max(x.Max, y.Max), HasMin: x.HasMin && y.HasMin, HasMax: x.HasMax && y.HasMax}
}

func isBoolean(t types.Type) bool {
	switch t.Kind() {
	case types.KindBool, types.KindTrue, types.KindFalse:
		return true
	}
	return false
}

func negate(t types.Truth) types.Truth {
	switch t {
	case types.AlwaysTruthy:
		return types.AlwaysFalsy
	case types.AlwaysFalsy:
		return types.AlwaysTruthy
	}
	return t
}

func (a *Analyzer) identity(b ast.Binary, mark int, s *scope) types.Truth {
	l, lok := a.evaluatedType(b.Left(), mark)
	r, rok := a.evaluatedType(b.Right(), mark)
	if !lok || !rok || a.dynamic(b.Left()) || a.dynamic(b.Right()) {
		return types.MaybeTruthy
	}
	if a.allOf(r, isNull) && a.maybeUnset(b.Left(), mark) || a.allOf(l, isNull) && a.maybeUnset(b.Right(), mark) {
		return types.MaybeTruthy
	}
	return a.related(a.evaluated(b.Left(), mark), a.evaluated(b.Right(), mark), a.flow.natively, func(l, r types.Type) types.Truth {
		truth := a.identical(l, r)
		if truth == types.MaybeTruthy && (a.identityRuledOut(b.Left(), l, r, s) || a.identityRuledOut(b.Right(), r, l, s)) {
			return types.AlwaysFalsy
		}
		return truth
	})
}

func (a *Analyzer) identityRuledOut(e ast.Expr, held, with types.Type, s *scope) bool {
	return a.namesRuledOutClass(e, with, s) || a.excludesAll(s, assigned(e), held, with, a.identical)
}

func (a *Analyzer) namesRuledOutClass(probing ast.Expr, names types.Type, s *scope) bool {
	object, p, ok := a.probed(probing)
	if !ok || p != probeClass {
		return false
	}
	path, ok := a.objectPath(object)
	if !ok {
		return false
	}
	for atom := range names.Atoms() {
		class, named := a.classObject(atom)
		if !named || !a.ruledOut(s, path, class) {
			return false
		}
	}
	return true
}

func (a *Analyzer) identical(l, r types.Type) types.Truth {
	if isNull(l) && nonNullMixed(r) || isNull(r) && nonNullMixed(l) {
		return types.AlwaysFalsy
	}
	if l == r && !constantValue(l) || shares(l, r) || shares(r, l) || !a.known(l) || !a.known(r) {
		return types.MaybeTruthy
	}
	if constantValue(l) && types.Equal(l, r) {
		return types.AlwaysTruthy
	}
	if a.check.Disjoint(l, r) && !a.mayNameSameClass(l, r) {
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func nonNullMixed(t types.Type) bool {
	return t.Kind() == types.KindMixed && (t.Mixed() == types.MixedNonNull || t.Mixed() == types.MixedTruthy)
}

func (a *Analyzer) mayNameSameClass(l, r types.Type) bool {
	if !unknownClassString(l) && !unknownClassString(r) || !a.allOf(l, a.mayNameClass) || !a.allOf(r, a.mayNameClass) {
		return false
	}
	left, _ := a.classObject(l)
	right, _ := a.classObject(r)
	if left.IsNil() || right.IsNil() || !a.known(left) || !a.known(right) {
		return true
	}
	return !a.check.Disjoint(a.exact(left), a.exact(right))
}

// mayNameClass tells whether code may give a class the name. PHP refuses reserved words, also
// behind a namespace and as an alias, but no other text.
func (a *Analyzer) mayNameClass(t types.Type) bool {
	if !stringLike(t) || types.Truthiness(t) == types.AlwaysFalsy {
		return false
	}
	return t.Kind() != types.KindStringLit || !token.IsReservedClassName(lexer.LastSegment(t.Literal()), a.cb.Version())
}

func constantValue(t types.Type) bool { return literal(t) || t.Kind() == types.KindClassStringLit }

func (a *Analyzer) maybeUnset(e ast.Expr, mark int) bool {
	ev, ok := a.evaluation(e, mark)
	return ok && ev.undeclared
}

func (a *Analyzer) undeclaredProperty(e ast.Expr, mark int) bool {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		name, ok := codex.PropertyName(p, a.src.Text)
		object, evaluated := a.evaluatedType(p.Object(), mark)
		return ok && evaluated && a.anyOf(object, func(atom types.Type) bool {
			return atom.Kind() == types.KindNamed && a.withoutNativeType(atom.Class(), name)
		})
	case ast.KindStaticPropertyFetch:
		p := ast.Narrow[ast.StaticPropertyFetch](e)
		ref, ok := codex.ClassOf(p.Class(), a.src)
		v, named := ast.As[ast.Variable](p.Name())
		return ok && named && a.withoutNativeType(ref.Name, ast.VariableName(a.src.Text, v))
	}
	return false
}

func (a *Analyzer) withoutNativeType(class, property string) bool {
	k, ok := a.classNamed(class)
	if !ok {
		return false
	}
	look, ok := k.Property(property)
	return ok && look.Member().Native().IsNil()
}

func (a *Analyzer) looseEquality(b ast.Binary, mark int, s *scope) types.Truth {
	if a.dynamic(b.Left()) || a.dynamic(b.Right()) {
		return types.MaybeTruthy
	}
	return a.related(a.evaluated(b.Left(), mark), a.evaluated(b.Right(), mark), a.flow.natively, func(l, r types.Type) types.Truth {
		truth := a.looseRelation(l, r)
		if truth == types.MaybeTruthy && (a.excludesText(s, assigned(b.Left()), l, r) || a.excludesText(s, assigned(b.Right()), r, l)) {
			return types.AlwaysFalsy
		}
		return truth
	})
}

func (a *Analyzer) looseRelation(l, r types.Type) types.Truth {
	switch {
	case !a.known(l) || !a.known(r):
		return types.MaybeTruthy
	case a.allOf(l, isNaN) || a.allOf(r, isNaN):
		return types.AlwaysFalsy
	}
	return a.looselyEqual(l, r)
}

func (a *Analyzer) looselyEqual(l, r types.Type) types.Truth {
	var truth types.Truth
	first := true
	for x := range l.Atoms() {
		for y := range r.Atoms() {
			pair := a.atomsLooselyEqual(x, y)
			if pair == types.MaybeTruthy || !first && pair != truth {
				return types.MaybeTruthy
			}
			truth, first = pair, false
		}
	}
	return truth
}

func (a *Analyzer) atomsLooselyEqual(x, y types.Type) types.Truth {
	if xv, ok := comparedValue(x); ok {
		if yv, ok := comparedValue(y); ok {
			if a.castsToNumber(x, y) || a.castsToNumber(y, x) {
				equal := xv.FloatCast() == yv.FloatCast()
				return ordered(equal, !equal)
			}
			if equal, known := consteval.LooselyEqual(xv, yv); known {
				return ordered(equal, !equal)
			}
		}
	}
	if isInt(x) && isInt(y) {
		return ordered(false, a.check.Disjoint(x, y))
	}
	if isInt(x) && isFloat(y) && beyondFloat(x, y) || isInt(y) && isFloat(x) && beyondFloat(y, x) {
		return types.AlwaysFalsy
	}
	switch enumX, enumY := a.isEnum(x), a.isEnum(y); {
	case unknownClassString(x) && isBoolean(y):
		return types.Truthiness(y)
	case unknownClassString(y) && isBoolean(x):
		return types.Truthiness(x)
	case enumX && enumY && x.Kind() == types.KindEnumCase && types.Equal(x, y):
		return types.AlwaysTruthy
	case enumX && isBoolean(y):
		return types.Truthiness(y)
	case enumY && isBoolean(x):
		return types.Truthiness(x)
	case isBoolean(y) && a.alwaysTrueObject(x):
		return types.Truthiness(y)
	case isBoolean(x) && a.alwaysTrueObject(y):
		return types.Truthiness(x)
	case equalsEmptyArray(x, y), equalsEmptyArray(y, x):
		return types.AlwaysTruthy
	case enumX && (scalarOrNull(y) || isArray(y)), enumY && (scalarOrNull(x) || isArray(x)),
		(enumX || enumY || comparedAsText(x, y)) && a.check.Disjoint(x, y),
		a.neverLooselyEqual(x, y), a.neverLooselyEqual(y, x), a.neverNamesClass(x, y), a.neverNamesClass(y, x):
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func equalsEmptyArray(t, array types.Type) bool {
	return types.IsEmptyShape(array) && (t.Kind() == types.KindNull || t.Kind() == types.KindFalse)
}

func comparedValue(t types.Type) (consteval.Value, bool) {
	if t.Kind() == types.KindClassStringLit {
		return consteval.StringValue(t.Class()), true
	}
	return t.ScalarValue()
}

func (a *Analyzer) isEnum(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return atom.Kind() == types.KindEnumCase
	}
	k, ok := a.classNamed(atom.Class())
	return ok && k.Decl().Kind() == symbols.Enum
}

func comparedAsText(x, y types.Type) bool {
	return isString(x) && isString(y) && (nonNumericText(x) || nonNumericText(y))
}

func (a *Analyzer) castsToNumber(text, number types.Type) bool {
	return a.cb.Version() < token.PHP80 && isNumber(number) && nonNumericText(text)
}

func (a *Analyzer) neverLooselyEqual(t, other types.Type) bool {
	return a.cb.Version() >= token.PHP80 && isInt(t) && (nonNumericText(other) || fractional(other)) || isObject(t) && isString(other) && a.equalToText(t).Kind() == types.KindNever || numberOrString(t) && isArray(other) || isObject(t) && other.Kind() == types.KindNull || isObject(t) && isArray(other) && !refusesArrays(t) || isNumber(other) && a.alwaysTrueObject(t) && !a.holdsOne(other)
}

func refusesArrays(object types.Type) bool {
	return isNamed(object) && token.EqualFoldASCII(object.Class(), token.TextGMP)
}

func (a *Analyzer) alwaysTrueObject(atom types.Type) bool {
	if !isNamed(atom) {
		return false
	}
	_, ok := a.classNamed(atom.Class())
	return ok && !a.check.MaybeFalsyObject(atom.Class())
}

func (a *Analyzer) holdsOne(number types.Type) bool {
	return a.check.Contains(number, a.arena.IntLit(1)) || a.check.Contains(number, a.arena.FloatLit(1))
}

func fractional(t types.Type) bool {
	n, ok := t.ScalarValue()
	return ok && (isNumber(t) || numericText(t)) && !math.IsInf(n.FloatCast(), 0) && n.FloatCast() != math.Trunc(n.FloatCast())
}

func (a *Analyzer) equalToText(object types.Type) types.Type {
	if a.cb.Version() < token.PHP80 || !a.refusesText(object) {
		return object
	}
	return a.check.Intersect(a.arena, object, a.arena.Named(token.TextStringable, types.Exact))
}

func (a *Analyzer) neverNamesClass(class, other types.Type) bool {
	if !unknownClassString(class) {
		return false
	}
	switch other.Kind() {
	case types.KindNull:
		return true
	case types.KindStringLit:
		return other.Literal() == token.TextNone || lexer.IsNumeric(other.Literal())
	}
	return isArray(other) || a.cb.Version() >= token.PHP80 && isNumber(other)
}

func isNaN(t types.Type) bool { return t.Kind() == types.KindFloatLit && math.IsNaN(t.FloatValue()) }

func numberOrString(t types.Type) bool { return isNumber(t) || isString(t) }

func shares(t, value types.Type) bool {
	if !t.IsUnion() || !literal(value) {
		return false
	}
	for i := range t.NumAtoms() {
		if types.Equal(t.Atom(i), value) {
			return true
		}
	}
	return false
}

func (a *Analyzer) dynamic(e ast.Expr) bool {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return false
	}
	ref, ok := codex.ClassOf(fetch.Class(), a.src)
	if !ok {
		return !strings.EqualFold(fetch.Name().Span().Text(a.src.Text), token.TextClass)
	}
	return ref.Late != types.Exact && !a.lateClassName(e)
}

func (a *Analyzer) logical(b ast.Binary, mark int, decisive types.Truth) decision {
	left, right := a.sideTruth(b.Left(), mark), a.sideTruth(b.Right(), mark)
	a.sideCondition(b, b.Left(), left)
	used := !a.discards(b.Expr())
	if used {
		a.sideCondition(b, b.Right(), right)
	}
	truth := decision{joined(left.truth, right.truth, decisive), joined(left.natively, right.natively, decisive)}
	if used && !a.reportedSide(b.Left(), left.truth) && !a.reportedSide(b.Right(), right.truth) {
		a.condition(b.Expr(), truth)
	}
	return truth
}

func joined(left, right, decisive types.Truth) types.Truth {
	switch {
	case left == decisive || right == decisive:
		return decisive
	case left != types.MaybeTruthy && right != types.MaybeTruthy:
		return negate(decisive)
	}
	return types.MaybeTruthy
}

func (a *Analyzer) exclusive(b ast.Binary, mark int) decision {
	left, right := a.sideTruth(b.Left(), mark), a.sideTruth(b.Right(), mark)
	a.sideCondition(b, b.Left(), left)
	a.sideCondition(b, b.Right(), right)
	return decision{differing(left.truth, right.truth), differing(left.natively, right.natively)}
}

func differing(left, right types.Truth) types.Truth {
	if left == types.MaybeTruthy || right == types.MaybeTruthy {
		return types.MaybeTruthy
	}
	return ordered(left != right, left == right)
}

func (a *Analyzer) sideCondition(b ast.Binary, side ast.Expr, truth decision) {
	if a.checked(side) || truth.truth == types.AlwaysTruthy && b.ID() == a.flow.last {
		return
	}
	a.condition(side, truth)
}

func (a *Analyzer) sideTruth(e ast.Expr, mark int) decision {
	if ev, ok := a.evaluation(e, mark); ok {
		return a.evaluatedTruth(ev)
	}
	return undecidable
}

func (a *Analyzer) evaluatedTruth(ev evaluation) decision {
	if ev.doubted {
		return undecidable
	}
	if ev.truth != undecided {
		return ev.decision
	}
	truth := a.truthOfValue(ev.valued, ev.typ)
	if ev.certain() {
		return decision{truth, truth}
	}
	return decision{truth, a.truthOfValue(ev.valued, ev.native)}
}

func (a *Analyzer) truthOfValue(v valued, t types.Type) types.Truth {
	truth := a.truthOf(t)
	if v.missable && truth == types.AlwaysTruthy {
		return types.MaybeTruthy
	}
	return truth
}

func (a *Analyzer) reportedSide(e ast.Expr, truth types.Truth) bool {
	return truth != types.MaybeTruthy && (!a.checked(e) || isCall(e) || a.features&FeatureReportConditionsOnce != 0)
}

func (a *Analyzer) listTruth(args ast.ArgList, mark int) types.Truth {
	if args.Args().Len() == 0 {
		return types.MaybeTruthy
	}
	tested := a.evaluated(args.Args().At(0).Value(), mark)
	if !a.known(tested.typ) {
		return types.MaybeTruthy
	}
	return a.related(tested, certain(a.anyList()), a.flow.natively, a.relation)
}

func (a *Analyzer) callTruth(e ast.Expr, mark int, s *scope) types.Truth {
	if name, args, ok := a.calledFunction(e); ok {
		switch name {
		case functionInArray:
			return a.membershipTruth(args, mark)
		case functionArrayKeyExists, functionKeyExists:
			return a.unlessMissed(a.keyTruth(args, mark, s), args, mark)
		case functionMethodExists:
			return a.existsTruth(args, mark, (*Analyzer).hasMethod)
		case functionPropertyExists:
			return a.propertyTruth(args, mark)
		case functionIsA:
			return a.unlessMissed(a.isATruth(args, mark), args, mark)
		case functionIsSubclassOf:
			return a.unlessMissed(a.isSubclassTruth(args, mark), args, mark)
		case functionArrayIsList:
			return a.listTruth(args, mark)
		}
		if name == functionIsCallable && args.Args().Len() > 0 && args.Args().At(0).Value().Kind() == ast.KindArray {
			return a.pairTruth(args.Args().At(0).Value(), mark, s)
		}
	}
	call, ok := a.asserting.at(e.ID())
	if !ok || !call.asserts {
		return types.MaybeTruthy
	}
	want, tells := a.toldBy(call.declared.member.Type())
	if !tells {
		return types.MaybeTruthy
	}
	site := callSiteOf(e)
	typeMark := len(a.typeBuf)
	for _, arg := range site.args.Args().All() {
		t, _ := a.evaluatedType(arg.Value(), mark)
		a.typeBuf = append(a.typeBuf, t)
	}
	argTypes := a.typeBuf[typeMark:len(a.typeBuf):len(a.typeBuf)]
	assertedMark := len(a.flow.asserted)
	truth, seen := types.AlwaysTruthy, false
	kindExists, autoloads := classExistsKinds[token.ToLowerASCII(call.declared.member.Name())]
	for _, target := range a.asserted(call, site, argTypes, want) {
		if target.kind != want || target.equality && !autoloads {
			continue
		}
		seen = true
		if target.unresolved || !a.known(target.given) || !a.testable(assigned(target.arg), call.declared.member) {
			truth = types.MaybeTruthy
			continue
		}
		if tested := target.arg; !call.held && (tested.Kind() == ast.KindArrayDimFetch || isPropertyFetch(tested)) {
			_, call.held = a.pathType(tested, s)
			a.asserting.put(e.ID(), call)
		}
		tested := a.evaluated(target.arg, mark)
		if !letsOverflowIn(target.native) {
			tested.overflows = inRange
		}
		relation := a.related(tested, certain(target.typ), a.flow.natively, a.relation)
		if relation == types.MaybeTruthy && a.excludesAll(s, assigned(target.arg), a.orMissed(a.withOverflow(tested), tested.missable), target.typ, a.relation) {
			relation = types.AlwaysFalsy
		}
		if target.negated {
			relation = negate(relation)
		}
		if as, ok := ast.As[ast.Assign](target.arg); ok && !call.held {
			call.held = a.assignmentDecides(as, relation, s)
			a.asserting.put(e.ID(), call)
		}
		if relation == types.AlwaysFalsy {
			truth = types.AlwaysFalsy
			break
		}
		if relation == types.MaybeTruthy {
			truth = types.MaybeTruthy
		}
	}
	a.flow.asserted = a.flow.asserted[:assertedMark]
	member, membered := a.memberTruth(call, site, argTypes, s, want)
	truth, seen = both(truth, member), seen || membered
	a.typeBuf = a.typeBuf[:typeMark]
	if autoloads && len(argTypes) > 0 && a.namesOtherKind(argTypes[0], kindExists) {
		return types.AlwaysFalsy
	}
	if !seen || truth == types.AlwaysTruthy && autoloads {
		return types.MaybeTruthy
	}
	return truth
}

func (a *Analyzer) testable(e ast.Expr, test codex.Member) bool {
	switch {
	case a.narrowable(e) || shortCircuits(e):
		return true
	case throughCall(e) || a.infersAsPsalm() && strings.EqualFold(test.Name(), functionIsCallable):
		return false
	}
	switch e.Kind() {
	case ast.KindClassConstFetch:
		return !a.infersAsPsalm()
	case ast.KindInclude, ast.KindEval, ast.KindYield, ast.KindYieldFrom:
		return false
	}
	return true
}

func (a *Analyzer) toldBy(returned types.Type) (want codex.AssertKind, tells bool) {
	if !returned.IsNil() && returned.Kind() == types.KindVoid {
		return codex.Asserts, true
	}
	return codex.AssertsIfTrue, a.allOf(a.branches(returned), isBoolean)
}

// assertsEquality tells whether the outcome of a call narrows its argument only
// when it holds, so that only the outcome of the same call decides it.
func (a *Analyzer) assertsEquality(e ast.Expr) bool {
	call, ok := a.asserting.at(e.ID())
	if !ok || !call.asserts {
		return false
	}
	m := call.tags
	for n := range m.NumAssertions() {
		if assertion := m.Assertion(n); assertion.Kind() != codex.AssertsIfTrue || !assertion.Equality() {
			return false
		}
	}
	return m.NumAssertions() > 0
}

func both(x, y types.Truth) types.Truth {
	switch {
	case x == types.AlwaysFalsy || y == types.AlwaysFalsy:
		return types.AlwaysFalsy
	case x == types.AlwaysTruthy:
		return y
	}
	return x
}

func (a *Analyzer) memberTruth(call asserting, site callSite, argTypes []types.Type, s *scope, want codex.AssertKind) (truth types.Truth, seen bool) {
	truth = types.AlwaysTruthy
	for target := range a.memberTargets(call, site, argTypes, want) {
		if target.equality {
			continue
		}
		seen = true
		relation := types.MaybeTruthy
		if current, narrowed := a.heldMember(target.arg, target.member, s); !target.unresolved && !narrowed && a.known(current.typ) {
			relation = a.relation(current.typ, target.typ)
		}
		if target.negated {
			relation = negate(relation)
		}
		truth = both(truth, relation)
	}
	return truth, seen
}

func (a *Analyzer) membershipTruth(args ast.ArgList, mark int) types.Truth {
	list := args.Args()
	if list.Len() <= strictArgument {
		return types.MaybeTruthy
	}
	for _, arg := range list.All() {
		if arg.Unpack() {
			return types.MaybeTruthy
		}
	}
	strict, _ := a.evaluatedType(list.At(strictArgument).Value(), mark)
	needle, _ := a.evaluatedType(list.At(0).Value(), mark)
	haystack, _ := a.evaluatedType(list.At(1).Value(), mark)
	if strict.Kind() != types.KindTrue || !a.known(needle) || !a.known(haystack) || !a.allOf(haystack, isArray) {
		return types.MaybeTruthy
	}
	_, values := a.keyValue(haystack)
	if !settled(values) && values.Kind() != types.KindNever {
		return types.MaybeTruthy
	}
	if !a.membershipDecidable(needle, haystack, values) {
		return types.MaybeTruthy
	}
	items, literal := ast.As[ast.Array](list.At(1).Value())
	if literal && a.itemComparisonsUndecided(list.At(0).Value(), items) {
		return types.MaybeTruthy
	}
	switch a.related(a.evaluated(list.At(0).Value(), mark), certain(values), a.flow.natively, a.membershipRelation) {
	case types.AlwaysFalsy:
		return types.AlwaysFalsy
	case types.AlwaysTruthy:
		if literal || a.allOf(haystack, types.Type.NonEmpty) {
			return types.AlwaysTruthy
		}
	}
	return types.MaybeTruthy
}

func (a *Analyzer) holdsKey(array, index ast.Expr, held, offset types.Type, s *scope) bool {
	if a.infersAsPsalm() || !pure(index) || !a.narrowable(array) || !a.known(held) || !a.allOf(held, generalArray) {
		return false
	}
	path, ok := s.get(a.dimKey(array, index))
	return ok && !path.maybe && (path.bound == boundByKeyTest || literalKey(offset) && a.neverNull(path.typ))
}

func (a *Analyzer) keyTruth(args ast.ArgList, mark int, s *scope) types.Truth {
	list := args.Args()
	if list.Len() != 2 || list.At(0).Unpack() || list.At(1).Unpack() {
		return types.MaybeTruthy
	}
	offset, _ := a.evaluatedType(list.At(0).Value(), mark)
	array, _ := a.evaluatedType(list.At(1).Value(), mark)
	if a.holdsKey(list.At(1).Value(), list.At(0).Value(), array, offset, s) {
		return types.AlwaysTruthy
	}
	if offset.IsNil() || !a.allOf(offset, literalKey) || !a.known(array) || !a.allOf(array, isArray) {
		return types.MaybeTruthy
	}
	key := a.arena.CastKey(offset)
	switch {
	case a.offsetExists(array, key) && !a.infersAsPsalm():
		return types.AlwaysTruthy
	case a.allOf(array, func(atom types.Type) bool { return a.lacksEvery(atom, key) }):
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) lacksEvery(array, keys types.Type) bool {
	if a.infersAsPsalm() && (generalArray(array) || array.Len() == 0) {
		return false
	}
	return a.allOf(keys, func(key types.Type) bool {
		return a.shapeLacks(array, key) || generalArray(array) && a.generalArrayLacks(array, key)
	})
}

func (a *Analyzer) itemComparisonsUndecided(needle ast.Expr, haystack ast.Array) bool {
	booleanItems := false
	for _, item := range haystack.Items().All() {
		if item.Unpack() {
			return true
		}
		if kind, ok := a.keywordConstant(item.Value()); ok && kind != types.KindNull {
			booleanItems = true
		}
	}
	if _, ok := a.keywordConstant(needle); ok {
		return haystack.Items().Len() > 1
	}
	return booleanItems && needle.Kind() != ast.KindLiteral
}

func (a *Analyzer) keywordConstant(e ast.Expr) (types.Kind, bool) {
	c, ok := ast.As[ast.ConstFetch](e)
	if !ok {
		return 0, false
	}
	t, keyword := codex.KeywordConstant(a.arena, c.Name().Span().Text(a.src.Text))
	if !keyword || t.Kind() == types.KindFloatLit {
		return 0, false
	}
	return t.Kind(), true
}

func (a *Analyzer) membershipRelation(needle, values types.Type) types.Truth {
	if finiteCount(needle) == 0 {
		return a.relation(needle, values)
	}
	contained, disjoint := true, true
	for value := range finiteValues(a.arena, needle) {
		switch a.relation(value, values) {
		case types.AlwaysTruthy:
			disjoint = false
		case types.AlwaysFalsy:
			contained = false
		default:
			contained, disjoint = false, false
		}
	}
	switch {
	case contained:
		return types.AlwaysTruthy
	case disjoint:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) membershipDecidable(needle, haystack, values types.Type) bool {
	covers := a.relation(values, needle)
	needles, haystackValues := finiteCount(needle), finiteCount(values)
	if !a.anyOf(haystack, isShape) {
		if a.allOf(haystack, types.Type.NonEmpty) {
			return needles == 1 && haystackValues == 1 && covers != types.MaybeTruthy
		}
		if covers != types.AlwaysFalsy {
			return false
		}
	}
	if haystack.Kind() == types.KindShape && haystack.Len() == 0 {
		return true
	}
	if haystack.NumAtoms() == 1 && values.Kind() == types.KindNever {
		return false
	}
	if covers != types.AlwaysFalsy && !a.guaranteedNeedles(needle, haystack) {
		return false
	}
	return covers != types.AlwaysTruthy || needles > 0 && haystackValues > 0
}

func (a *Analyzer) guaranteedNeedles(needle, haystack types.Type) bool {
	if finiteCount(needle) == 0 {
		return false
	}
	for array := range haystack.Atoms() {
		if array.Kind() != types.KindShape {
			return false
		}
		for value := range finiteValues(a.arena, needle) {
			found := false
			for item := range array.Elems() {
				if !item.Optional() && finiteCount(item.Value()) == 1 && a.check.Contains(item.Value(), value) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func finiteCount(t types.Type) int {
	n := 0
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindIntLit, types.KindFloatLit, types.KindStringLit, types.KindClassStringLit, types.KindTrue, types.KindFalse, types.KindNull, types.KindEnumCase:
			n++
		case types.KindBool:
			n += 2
		case types.KindInt:
			r := atom.Range()
			if !r.HasMin || !r.HasMax || uint64(r.Max-r.Min) > types.ScalarsLimit {
				return 0
			}
			n += int(r.Max-r.Min) + 1
		default:
			return 0
		}
	}
	if n > types.ScalarsLimit {
		return 0
	}
	return n
}

func finiteValues(ar *types.Arena, t types.Type) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		for atom := range t.Atoms() {
			switch atom.Kind() {
			case types.KindBool:
				if !yield(ar.True()) || !yield(ar.False()) {
					return
				}
			case types.KindInt:
				r := atom.Range()
				for v := r.Min; ; v++ {
					if !yield(ar.IntLit(v)) {
						return
					}
					if v == r.Max {
						break
					}
				}
			default:
				if !yield(atom) {
					return
				}
			}
		}
	}
}

var classExistsKinds = map[string]func(symbols.ClassKind) bool{
	token.TextClassExists:     func(k symbols.ClassKind) bool { return k != symbols.Interface && k != symbols.Trait },
	token.TextInterfaceExists: func(k symbols.ClassKind) bool { return k == symbols.Interface },
	token.TextTraitExists:     func(k symbols.ClassKind) bool { return k == symbols.Trait },
	token.TextEnumExists:      func(k symbols.ClassKind) bool { return k == symbols.Enum },
}

func (a *Analyzer) namesOtherKind(t types.Type, exists func(symbols.ClassKind) bool) bool {
	return a.allOf(t, func(atom types.Type) bool {
		name, ok := atom.StringValue()
		if !ok {
			return false
		}
		k, ok := a.classNamed(name)
		return ok && !exists(k.Decl().Kind())
	})
}

func constantText(t types.Type) bool {
	return t.Kind() == types.KindStringLit || t.Kind() == types.KindClassStringLit
}

func nameIn(text types.Type) string {
	if text.Kind() == types.KindClassStringLit {
		return text.Class()
	}
	return text.Literal()
}

func (a *Analyzer) assignmentDecides(as ast.Assign, relation types.Truth, s *scope) bool {
	if as.Op() != token.Equals {
		return true
	}
	introduced := as.ID() == a.flow.introduced
	_, remembered := a.pathType(assigned(as.Value()), s)
	return relation == types.AlwaysTruthy && (introduced || remembered) || relation == types.AlwaysFalsy && introduced && remembered
}
