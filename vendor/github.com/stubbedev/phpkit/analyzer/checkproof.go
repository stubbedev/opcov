package analyzer

import (
	"math"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	belowKey = "\\below\\"
	aboveKey = "\\above\\"
	unsetKey = "\\unset\\"

	msgIntegerOverflow = "%s %s %s can leave the integer range and become a float"
	msgUnprovenOffset  = "nothing shows that the offset %s exists on %s"
	msgNumericKey      = "the key %s may be a decimal integer, which PHP stores as an int"
	msgUnprovenVarTag  = "nothing shows that %s has the type %s of its @var: it is %s"
	msgUnprovenReturn  = "nothing shows that %s returns %s in the case where it returns %s"
	msgUncaughtError   = "%s can be thrown here, and nothing catches or declares it"
	msgUnprovenCall    = "nothing shows that %s accepts these arguments"
	msgUnprovenPassed  = "nothing shows that %s can be called the way %s calls $%s, which is %s"
	msgUnprovenMember  = "nothing shows that %s names %s that exists"
	msgUnprovenNew     = "nothing shows that a class %s names can be created with these arguments"
	msgUnprovenSetter  = "%s::__set() does not have to make $%s a property that can be read"
	msgUnprovenText    = "%s is converted to a string, which warns for NAN"
	msgUnprovenCast    = "%s turns %s into an int, which can leave the integer range"
	msgUnprovenOperand = "nothing shows that %s can be applied to %s and %s"
	msgUnprovenWrite   = "nothing shows that the readonly property %s::$%s is not set yet"
)

var provenByOthers = codes(MismatchedVarTag, UninitializedProperty, UnsetProperty, UninitializedRead, UnprovenArgument, MissingThrowsDocblock)

func (c *Config) EnableProofRules() {
	c.Strict |= StrictNulls | StrictMixed | StrictImplicitMixed | StrictFloats | StrictMaybes | StrictBuiltins | StrictAliases
	c.enableGroup(proofRules)
	for code := range registeredCodes() {
		if provenByOthers.has(code) {
			c.Severities[code] = Error
		}
	}
}

func (a *Analyzer) provenRange(op token.Kind, l, r types.Type, at ast.Span) {
	if !a.reports(codes(PossibleIntegerOverflow)) || isUnknown(l) || isUnknown(r) {
		return
	}
	left, right := a.filter(a.asNumber(l), isInt), a.filter(a.asNumber(r), isInt)
	if left.Kind() == types.KindNever || right.Kind() == types.KindNever {
		return
	}
	for x := range left.Atoms() {
		for y := range right.Atoms() {
			if !staysInteger(op, extent(x), extent(y)) {
				a.breach(PossibleIntegerOverflow, at, msgIntegerOverflow, l, op.Text(), r)
				return
			}
		}
	}
}

func (a *Analyzer) provenOperation(op token.Kind, left, right ast.Expr, l, r types.Type, s *scope) {
	if !a.reports(codes(PossibleIntegerOverflow)) {
		return
	}
	switch {
	case op == token.Plus && (isOneLit(r) && a.holdsLimit(belowKey, left, s) || isOneLit(l) && a.holdsLimit(belowKey, right, s)),
		op == token.Minus && isOneLit(r) && a.holdsLimit(aboveKey, left, s):
		return
	}
	a.provenRange(op, l, r, ast.Span{Start: left.Span().Start, End: right.Span().End})
}

func (a *Analyzer) provenStep(op token.Kind, operand ast.Expr, held types.Type, s *scope) {
	by, limit := token.Plus, belowKey
	if op == token.Decrement {
		by, limit = token.Minus, aboveKey
	}
	if a.reports(codes(PossibleIntegerOverflow)) && !a.holdsLimit(limit, operand, s) {
		a.provenRange(by, held, a.arena.IntLit(1), operand.Span())
	}
}

func isOneLit(t types.Type) bool { return t.Kind() == types.KindIntLit && t.IntValue() == 1 }

func (a *Analyzer) limitKey(limit string, e ast.Expr) (string, bool) {
	if v, ok := ast.As[ast.Variable](e); ok {
		return limit + token.TextVariablePrefix + ast.VariableName(a.src.Text, v), true
	}
	path, ok := a.pathOf(e)
	return limit + token.TextVariablePrefix + path, ok
}

func (a *Analyzer) holdsLimit(limit string, e ast.Expr, s *scope) bool {
	key, ok := a.limitKey(limit, e)
	return ok && s.find(key) >= 0
}

func (a *Analyzer) limitApart(b ast.Binary, s *scope, truthy bool) {
	if !a.enabled.has(PossibleIntegerOverflow) {
		return
	}
	left, right, op := assigned(b.Left()), assigned(b.Right()), b.Op()
	if !truthy {
		op = negated[op]
	}
	if !a.allOf(a.quietly(left, s).typ, isInt) || !a.allOf(a.quietly(right, s).typ, isInt) {
		return
	}
	switch op {
	case token.LessThan:
		a.limitTo(belowKey, left, s)
		a.limitTo(aboveKey, right, s)
	case token.GreaterThan:
		a.limitTo(aboveKey, left, s)
		a.limitTo(belowKey, right, s)
	}
}

func (a *Analyzer) limitTo(limit string, e ast.Expr, s *scope) {
	if key, ok := a.limitKey(limit, e); ok {
		s.narrowPath(key, documented(a.arena.True()))
	}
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

func staysInteger(op token.Kind, x, y types.Range) bool {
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

func (a *Analyzer) provenOffsets(l offsetLookup) {
	if a.undefinedRead != definedRead || !a.reports(codes(UnprovenOffset)) {
		return
	}
	key := a.arena.CastKey(l.key)
	for _, atom := range l.atoms {
		if !a.provesOffset(atom, key) {
			a.breach(UnprovenOffset, l.at, msgUnprovenOffset, l.key, l.array)
			return
		}
	}
}

func (a *Analyzer) provesOffset(atom, key types.Type) bool {
	switch atom.Kind() {
	case types.KindShape:
		return a.offsetExists(atom, key)
	case types.KindList, types.KindString:
		return atom.NonEmpty() && isZeroLit(key)
	case types.KindArray:
		return atom.NonEmpty() && literalKey(key) && types.Equal(atom.Key(), key)
	case types.KindStringLit:
		within := extent(key)
		length := int64(len(atom.Literal()))
		return isInt(key) && within.Min >= -length && within.Max < length
	}
	return true
}

func (a *Analyzer) provenKey(key types.Type, at ast.Span) {
	if a.reports(codes(PossiblyNumericKey)) && !key.IsNil() && a.anyOf(key, mayBecomeInteger) && !a.reportedWithin(at, codes(PossiblyNumericKey), at) {
		a.breach(PossiblyNumericKey, at, msgNumericKey, key)
	}
}

func mayBecomeInteger(key types.Type) bool {
	return key.Kind() == types.KindString && key.StringFlags()&types.NonDecimalInt == 0
}

func (a *Analyzer) provenVarTag(v taggedValue, annotated types.Type) {
	if !a.reports(codes(UnprovenVarTag)) {
		return
	}
	held := a.expand(v.held.typ)
	if isUnknown(held) {
		held = a.arena.ExplicitMixed()
	}
	if !a.check.Contains(annotated, held) {
		a.breach(UnprovenVarTag, v.at, msgUnprovenVarTag, v.of, annotated, held)
	}
}

func (a *Analyzer) provenReturn(t types.Type, at ast.Span, s *scope) {
	if !a.reports(codes(UnprovenReturn)) || a.fn.returns.IsNil() || !a.anyOf(a.fn.returns, isConditional) || a.returnsInEveryCase(a.fn.returns, t, s) {
		return
	}
	a.breach(UnprovenReturn, at, msgUnprovenReturn, a.fn.subject, a.fn.returns, t)
}

func (a *Analyzer) returnsInEveryCase(declared, t types.Type, s *scope) bool {
	if declared.Kind() != types.KindConditional {
		return !isUnknown(t) && a.check.Contains(a.expand(declared), t) || isUnknown(declared) || !a.allOf(declared, isConditional) && a.anyOf(declared, func(atom types.Type) bool {
			return isConditional(atom) && a.returnsInEveryCase(atom, t, s)
		})
	}
	truth := types.MaybeTruthy
	if subject := declared.Subject(); subject.Kind() == types.KindParamRef && s.holdsBinding(subject.Name(), boundByParameter) {
		held, _ := s.get(subject.Name())
		truth = a.relation(a.orMixed(held.typ), a.expand(declared.Target()))
	}
	if declared.Negated() {
		truth = negate(truth)
	}
	return (truth == types.AlwaysFalsy || a.returnsInEveryCase(declared.Then(), t, s)) &&
		(truth == types.AlwaysTruthy || a.returnsInEveryCase(declared.Else(), t, s))
}

// provenResult takes the leniency from a result that may be a failure nobody checks for.
func (a *Analyzer) provenResult(result types.Type) types.Type {
	if a.strict&StrictBuiltins == 0 || !result.Benevolent() {
		return result
	}
	return a.withoutLeniency(result)
}

// declaredResult adds the null and false that PHP declares for a builtin and
// its documentation leaves out.
func (a *Analyzer) declaredResult(c callee, result types.Type) types.Type {
	if a.strict&StrictBuiltins == 0 || isUnknown(result) {
		return result
	}
	result = a.provenResult(result)
	if readsPosition(c) {
		return a.arena.Union(result, a.arena.Null())
	}
	hooked := c.subject.class == token.TextNone && len(a.hooks.returns.functions[string(a.hooks.lowered(c.subject.name))]) > 0
	if hooked || c.returns.Kind() == types.KindNever ||
		a.anyOf(c.returns, func(atom types.Type) bool { return isConditional(atom) || isTemplate(atom) }) {
		return result
	}
	native := a.arena.Import(c.member.Native())
	for _, absent := range [...]types.Type{a.arena.Null(), a.arena.False()} {
		if !native.IsNil() && !isUnknown(native) && a.check.Contains(native, absent) {
			result = a.arena.Union(result, absent)
		}
	}
	return result
}

func (a *Analyzer) provenCaught(thrown types.Type, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	failure, asserted := a.arena.Named(token.TextError, types.Exact), a.arena.Named(token.TextAssertionError, types.Exact)
	for atom := range thrown.Atoms() {
		if a.check.Contains(failure, atom) && !a.check.Contains(asserted, atom) && !a.handles(atom) && !a.reportedWithin(at, codes(UncaughtError), at) {
			a.breach(UncaughtError, at, msgUncaughtError, atom)
		}
	}
}

func (a *Analyzer) provenCall(c callee, args []argument, matched []pairing, at ast.Span) {
	if !a.reports(codes(UnprovenCall)) {
		return
	}
	before, silent := len(a.issues), a.silent
	a.silent = codeSet{}
	a.checkPassed(c, args, matched, at)
	a.silent = silent
	if len(a.issues) > before {
		a.issues = a.issues[:before]
		a.unprovenCall(c.subject.String(), at)
	}
}

func (a *Analyzer) unprovenCall(called string, at ast.Span) {
	if !a.reportedWithin(at, codes(UnprovenCall), at) {
		a.breach(UnprovenCall, at, msgUnprovenCall, called)
	}
}

func signatureless(atom types.Type) bool {
	return plainClosure(atom) || atom.Kind() == types.KindCallable && !atom.HasSignature()
}

func (a *Analyzer) provenName(names types.Type, name ast.Expr, accessed string) {
	if names.IsNil() && a.enabled.has(UnprovenMember) {
		a.breach(UnprovenMember, name.Span(), msgUnprovenMember, name.Span().Text(a.src.Text), accessed)
	}
}

// provenNew reports the creation of a class that a string names, which may be
// no class, and of a class-string, which may name an abstract class or one
// whose constructor takes other arguments.
func (a *Analyzer) provenNew(target classTarget, class ast.Expr) {
	if target.source.IsNil() || !a.reports(codes(UnprovenMember)) {
		return
	}
	for atom := range target.source.Atoms() {
		object, literal := a.classObject(atom)
		if literal || isObject(atom) || atom.Kind() == types.KindNamed {
			continue
		}
		if object.Kind() == types.KindNamed {
			k, ok := a.classNamed(object.Class())
			if ctor, hasCtor := k.Method(token.TextConstructor); ok && k.Decl().Kind() == symbols.Class &&
				k.Decl().Flags()&symbols.Abstract == 0 && a.consistentConstructor(k, ctor, hasCtor) {
				continue
			}
		}
		a.breach(UnprovenMember, class.Span(), msgUnprovenNew, atom)
		return
	}
}

// provenShift reports shifts by what may be a negative number.
func (a *Analyzer) provenShift(by types.Type, at ast.Span) {
	if !isUnknown(by) && a.anyOf(a.filter(a.asNumber(by), isInt), func(atom types.Type) bool { return !nonNegative(atom) }) {
		a.provenCaught(a.arena.Named(token.TextArithmeticError, types.Exact), at)
	}
}

func (a *Analyzer) provenInteger(by string, t types.Type, at ast.Span) {
	if !t.IsNil() && a.reports(codes(UnprovenCast)) && a.anyOf(t, leavesIntegers) {
		a.breach(UnprovenCast, at, msgUnprovenCast, by, t)
	}
}

// provenRead reports the read of a property that only __set was given.
func (a *Analyzer) provenRead(object types.Type, name string, at ast.Span) {
	if !a.reports(codes(UnprovenMember)) {
		return
	}
	for atom := range object.Atoms() {
		k, ok := a.cb.Class(atom.Class())
		if !ok {
			continue
		}
		_, declared := k.Property(name)
		_, reads := k.Method(token.TextGet)
		if _, writes := k.Method(token.TextSet); writes && !reads && !declared {
			a.breach(UnprovenMember, at, msgUnprovenSetter, k.Name(), name)
		}
	}
}

// provenText reports floats that can be NAN, which PHP warns about when it
// makes them a string.
func (a *Analyzer) provenText(t types.Type, at ast.Span) {
	if !t.IsNil() && a.cb.Version() >= token.PHP85 && a.reports(codes(UnprovenCast)) && a.anyOf(t, canBeNaN) {
		a.breach(UnprovenCast, at, msgUnprovenText, t)
	}
}

func canBeNaN(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindFloatLit:
		return math.IsNaN(atom.FloatValue())
	case types.KindFloat:
		_, bounded := atom.FloatRange()
		return !bounded
	}
	return false
}

func leavesIntegers(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindFloatLit:
		return !withinIntegers(atom.FloatValue())
	case types.KindFloat:
		r, bounded := atom.FloatRange()
		return !bounded || !withinIntegers(r.Min) || !withinIntegers(r.Max)
	}
	return false
}

func withinIntegers(f float64) bool { return f >= math.MinInt64 && f < -math.MinInt64 }

func (a *Analyzer) awaitWrites(f function, s *scope) {
	if !a.enabled.has(UnprovenWrite) || f.static || !settlesReadonly(f.subject.name) {
		return
	}
	for m := range f.class.Decl().Members() {
		if m.Kind() == symbols.Property && m.Flags()&symbols.Readonly != 0 && m.Flags()&(symbols.Promoted|symbols.Static) == 0 {
			s.narrowPath(unsetKey+m.Name(), documented(a.arena.True()))
		}
	}
}

func settlesReadonly(method string) bool {
	return strings.EqualFold(method, token.TextConstructor) || strings.EqualFold(method, token.TextCloneMethod) || strings.EqualFold(method, token.TextUnserializeMethod)
}

func (a *Analyzer) provenWrite(p ast.PropertyFetch, name string, s *scope) {
	if !a.reports(codes(UnprovenWrite)) || !codex.IsThis(p.Object(), a.src.Text) || !a.fn.inClass || a.reportedWithin(p.Span(), codes(ReadonlyPropertyWrite), p.Span()) {
		return
	}
	look, ok := a.fn.class.Property(name)
	if !ok || look.Member().Flags()&symbols.Readonly == 0 {
		return
	}
	if a.inClosure() || a.inLoop() || s.find(unsetKey+name) < 0 {
		a.breach(UnprovenWrite, p.Span(), msgUnprovenWrite, look.Declaring().Name(), name)
	}
	s.dropPath(unsetKey + name)
}

func (a *Analyzer) provenPower(base, exponent types.Type, at ast.Span) {
	if !a.reports(codes(UnprovenOperand)) || a.allOf(base, a.arithmeticOperand) && a.allOf(exponent, a.arithmeticOperand) {
		return
	}
	if _, _, overloaded := a.numberObjectOperation(token.Pow, base, exponent); !overloaded {
		a.breach(UnprovenOperand, at, msgUnprovenOperand, token.Pow.Text(), base, exponent)
	}
}

func (a *Analyzer) provenCallable(c callee, passed Issue) {
	want, given := passed.types[0], passed.types[1]
	if given.IsNil() || !a.reports(codes(UnprovenCall)) || !a.anyOf(want, func(atom types.Type) bool { return atom.Kind() == types.KindCallable }) {
		return
	}
	signed := a.anyOf(want, func(atom types.Type) bool { return atom.Kind() == types.KindCallable && atom.HasSignature() })
	if signed && a.anyOf(given, signatureless) || a.anyOf(given, func(atom types.Type) bool { return a.hiddenFrom(c, atom) }) {
		a.breach(UnprovenCall, passed.Span, msgUnprovenPassed, given, c.subject, passed.name, want)
	}
}

func (a *Analyzer) hiddenFrom(c callee, pair types.Type) bool {
	if pair.Kind() != types.KindShape || c.member == (codex.Member{}) || a.cb.Builtin(c.member.File()) {
		return false
	}
	named, ok := a.namedCallee(pair)
	return ok && named.class != (codex.Class{}) && named.look.Visibility() != symbols.Public && (c.class == (codex.Class{}) || !c.class.Extends(named.look.Declaring().Name()))
}
