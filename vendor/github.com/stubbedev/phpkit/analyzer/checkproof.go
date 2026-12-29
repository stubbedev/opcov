package analyzer

import (
	"math"
	"slices"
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
	msgCalledOverflow  = "%s of %s can leave the integer range and become a float"
	msgUnprovenOffset  = "nothing shows that the offset %s exists on %s"
	msgNumericKey      = "the key %s may be a decimal integer, which PHP stores as an int"
	msgUnprovenVarTag  = "nothing shows that %s has the type %s of its @var: it is %s"
	msgUnprovenReturn  = "nothing shows that %s returns %s in the case where it returns %s"
	msgUncaughtError   = "%s can be thrown here, and nothing catches or declares it"
	msgUnprovenCall    = "nothing shows that %s accepts these arguments"
	msgUnprovenPassed  = "nothing shows that %s can be called the way %s calls %s, which is %s"
	msgUnprovenMember  = "nothing shows that %s names %s that exists"
	msgUnprovenTag     = "only a tag names %s: nothing shows that %s answers for it"
	msgUnprovenNew     = "nothing shows that a class %s names can be created with these arguments"
	msgUnprovenSetter  = "%s::__set() does not have to make $%s a property that can be read"
	msgUnprovenWritten = "%s cannot be written from everywhere, while %s can"
	msgUnprovenStatic  = "%s is not static, while %s declares it as static"
	msgUnprovenReplace = "%s has the type %s, while %s stands for it with the type %s"
	msgUnprovenText    = "%s is converted to a string, which warns for NAN"
	msgUnprovenCast    = "%s turns %s into an int, which can leave the integer range"
	msgUnprovenNumber  = "%s turns %s into a number, which PHP warns about for an object"
	msgUnprovenOperand = "nothing shows that %s can be applied to %s and %s"
	msgUnprovenUnary   = "nothing shows that %s can be applied to %s"
	msgUnprovenWrite   = "nothing shows that the readonly property %s::$%s is not set yet"
	msgReferencedWrite = "a write through a reference leaves %s holding %s, declared %s"
)

var provenByOthers = codes(MismatchedVarTag, UninitializedProperty, UnsetProperty, UninitializedRead, UnprovenArgument, MissingThrowsDocblock)

// EnableProofRules turns off FeatureInferUndeclared, since what a body gives is no
// declaration to prove anything from. Who wants both sets it afterwards.
func (c *Config) EnableProofRules() {
	c.Strict |= everyStrictness
	c.Features = c.Features&^FeatureInferUndeclared | FeatureCheckSpreadKeys
	c.enableGroup(proofRules)
	for code := range registeredCodes() {
		if provenByOthers.has(code) {
			c.Severities[code] = Error
		}
	}
}

func (a *Analyzer) provenRange(op token.Kind, l, r types.Type, at ast.Span) {
	if a.reports(codes(PossibleIntegerOverflow)) && !a.staysInteger(op, l, r) {
		a.breach(PossibleIntegerOverflow, at, msgIntegerOverflow, l, op.Text(), r)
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
	limit := belowKey
	if op == token.Decrement {
		limit = aboveKey
	}
	if a.reports(codes(PossibleIntegerOverflow)) && !a.holdsLimit(limit, operand, s) {
		a.provenRange(stepOperator(op), held, a.arena.IntLit(1), operand.Span())
	}
}

func isOneLit(t types.Type) bool { return t.Kind() == types.KindIntLit && t.IntValue() == 1 }

func (a *Analyzer) heldName(e ast.Expr) (string, bool) {
	if v, ok := ast.As[ast.Variable](e); ok {
		return ast.VariableName(a.src.Text, v), true
	}
	return a.pathOf(e)
}

func (a *Analyzer) holdsLimit(limit string, e ast.Expr, s *scope) bool {
	path, ok := a.heldName(e)
	return ok && s.findLabelled(limit, path) >= 0
}

func (a *Analyzer) limitApart(b ast.Binary, s *scope, truthy bool) {
	if !a.enabled.has(PossibleIntegerOverflow) {
		return
	}
	left, right, op := assigned(b.Left()), assigned(b.Right()), b.Op()
	if !truthy {
		op = negated[op]
	}
	if !a.allOf(a.quietlyApart(left, s).typ, isInt) || !a.allOf(a.quietlyApart(right, s).typ, isInt) {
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
	if path, ok := a.heldName(e); ok {
		s.narrowPath(a.arena.Text(limit, token.TextVariablePrefix, path), documented(a.arena.True()))
	}
}

func (a *Analyzer) provenOffsets(l offsetLookup) {
	if a.undefinedRead != definedRead || !a.reports(codes(UnprovenOffset)) {
		return
	}
	key := a.arena.CastKey(l.key)
	for _, atom := range l.atoms {
		if !a.provesOffset(atom, key) && !a.provesIndex(atom, key, l) {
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

// keyedByValues are the functions that make keys of the items of the array they are given first.
var keyedByValues = map[string]bool{
	functionArrayFlip: true, functionArrayFillKeys: true, functionArrayCombine: true, functionArrayCountValues: true,
}

func (a *Analyzer) provenKeysOf(name string, args []argument) {
	if !a.reports(codes(PossiblyNumericKey)) || len(args) == 0 || slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack }) {
		return
	}
	items := a.itemTypes(args[iteratedArg].typ)
	switch {
	case items.IsNil():
	case keyedByValues[name]:
		a.provenKey(a.expand(items), args[iteratedArg].span)
	case name == functionArrayColumn && len(args) > columnIndexArg:
		index := a.arena.CastKey(args[columnIndexArg].typ)
		for row := range a.expand(items).Atoms() {
			if !isArray(row) || index.IsNil() {
				continue
			}
			if key, held := a.arrayElement(row, index); held {
				a.provenKey(a.expand(key), args[columnIndexArg].span)
			}
		}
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
	if subject := declared.Subject(); subject.Kind() == types.KindParamRef && s.holdsPassed(subject.Name()) {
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
	a.noteLeaving(thrown)
	if a.flow.unreached || !a.reports(codes(UncaughtError)) {
		return
	}
	asserted := a.arena.Named(token.TextAssertionError, types.Exact)
	for atom := range thrown.Atoms() {
		if a.isError(atom) && !a.check.Contains(asserted, atom) && !a.catchesAround(atom) && !a.declaresThrown(atom) && !a.reportedWithin(at, codes(UncaughtError), at) {
			a.breach(UncaughtError, at, msgUncaughtError, atom)
		}
	}
}

func (a *Analyzer) isError(thrown types.Type) bool {
	return a.check.Contains(a.arena.Named(token.TextError, types.Exact), thrown)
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
		a.unprovenCall(c.subject, at)
	}
}

func (a *Analyzer) unprovenCall(called subject, at ast.Span) {
	if a.reports(codes(UnprovenCall)) && !a.reportedWithin(at, codes(UnprovenCall), at) {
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

var answersOf = [...]answers{MethodCall: (*Analyzer).answersCalls, StaticCall: (*Analyzer).answersStaticCalls}

// trustsTags reports whether a method that only a tag of the class names can be called.
func (a *Analyzer) trustsTags(kind CallKind, k codex.Class) bool {
	return !a.enabled.has(UnprovenMember) || answersOf[kind](a, k)
}

// provenMethod reports the call of a method that a tag names and that nothing declares or
// answers for.
func (a *Analyzer) provenMethod(kind CallKind, k codex.Class, receiver types.Type, name string, at ast.Span) {
	if a.enabled.has(UnprovenMember) {
		a.provenTagged(NonExistentMethod, MemberAccess{Class: k, Receiver: receiver, Name: name}, codex.Class.Method, answersOf[kind], at)
	}
}

func (a *Analyzer) provenProperty(k codex.Class, receiver types.Type, name string, at ast.Span) {
	if a.enabled.has(UnprovenMember) && a.undefinedRead == definedRead {
		a.provenTagged(NonExistentProperty, MemberAccess{Class: k, Receiver: receiver, Name: name}, codex.Class.Property, (*Analyzer).holdsUndeclared, at)
	}
}

func (a *Analyzer) provenTagged(missing Code, x MemberAccess, find findMember, answered answers, at ast.Span) {
	if open(x.Class) || answered(a, x.Class) {
		return
	}
	if _, ok := a.owned(x.Class, x.Name, find, answered); ok {
		return
	}
	if final(x.Class.Decl()) || x.Receiver.Instance() {
		a.report(member(missing, at, x.Class.Name(), x.Name))
		return
	}
	a.breach(UnprovenMember, at, msgUnprovenTag, subject{class: x.Class.Name(), name: x.Name}, x.Class.Name())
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
			if ok && k.Decl().Kind() == symbols.Class && k.Decl().Flags()&symbols.Abstract == 0 {
				if ctor, hasCtor := k.Method(token.TextConstructor); a.consistentConstructor(k, ctor, hasCtor) {
					continue
				}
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
	if !t.IsNil() && a.reports(codes(UnprovenCast)) && a.anyOf(t, leavesIntegers) && !a.reportedWithin(at, codes(UnprovenCast), at) {
		a.breach(UnprovenCast, at, msgUnprovenCast, by, t)
	}
}

// provenNumber reports what may be an object that PHP warns about when it makes it a
// number.
func (a *Analyzer) provenNumber(by string, to token.Kind, t types.Type, at ast.Span) {
	if t.IsNil() || !a.reports(codes(UnprovenCast)) || a.reportedWithin(at, codes(UnprovenCast), at) {
		return
	}
	if a.anyOf(a.unbound(t), func(atom types.Type) bool { return a.refusesNumber(atom, to) }) {
		a.breach(UnprovenCast, at, msgUnprovenNumber, by, t)
	}
}

func (a *Analyzer) refusesNumber(atom types.Type, to token.Kind) bool {
	if atom.Kind() != types.KindNamed {
		return isObject(atom) || atom.Kind() == types.KindCallable
	}
	identified := to == token.IntCast && (strings.EqualFold(atom.Class(), token.TextCurlHandle) || strings.EqualFold(atom.Class(), token.TextCurlMultiHandle))
	return !identified && !a.convertsToNumber(atom.Class())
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
	if !t.IsNil() && a.cb.Version() >= token.PHP85 && a.reports(codes(UnprovenCast)) && a.anyOf(t, canBeNaN) && !a.reportedWithin(at, codes(UnprovenCast), at) {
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
	set := symbols.Static
	if !strings.EqualFold(f.subject.name, token.TextCloneMethod) {
		set |= symbols.Promoted
	}
	for m := range f.class.Decl().Members(a) {
		if m.Kind() == symbols.Property && m.Flags()&symbols.Readonly != 0 && m.Flags()&set == 0 {
			s.narrowPath(unsetKey+m.Name(), documented(a.arena.True()))
		}
	}
}

func settlesReadonly(method string) bool {
	return strings.EqualFold(method, token.TextConstructor) || strings.EqualFold(method, token.TextCloneMethod) || strings.EqualFold(method, token.TextUnserializeMethod)
}

func (a *Analyzer) provenWrite(p ast.PropertyFetch, name string, s *scope) {
	look, ok := a.ownReadonly(p, name)
	if !ok {
		return
	}
	if _, named := codex.PropertyName(p, a.src.Text); named && a.flow.filled == p.ID() {
		return
	}
	if a.inClosure() || a.inLoop() || s.find(unsetKey+name) < 0 {
		a.breach(UnprovenWrite, p.Span(), msgUnprovenWrite, look.Declaring().Name(), name)
	}
	s.dropPath(unsetKey + name)
}

// ownReadonly gives the readonly property of $this that is written, where nothing was reported
// of the write yet.
func (a *Analyzer) ownReadonly(p ast.PropertyFetch, name string) (codex.Lookup, bool) {
	if !a.reports(codes(UnprovenWrite)) || !codex.IsThis(p.Object(), a.src.Text) || !a.fn.inClass || a.reportedWithin(p.Span(), codes(ReadonlyPropertyWrite), p.Span()) {
		return codex.Lookup{}, false
	}
	look, ok := a.fn.class.Property(name)
	return look, ok && look.Member().Flags()&symbols.Readonly != 0
}

// provenSettling reports a call of a method that sets readonly properties, like __clone(), where
// not PHP itself or the same method of a child calls it: PHP lets them be set once.
func (a *Analyzer) provenSettling(d declared, at ast.Span) {
	if !a.reports(codes(UnprovenWrite)) || !d.ok || !settlesReadonly(d.name) || d.kind == StaticCall && strings.EqualFold(d.name, a.fn.subject.name) {
		return
	}
	name, ok := a.readonlySet(d)
	if !ok {
		return
	}
	property, _ := d.class.Property(name)
	a.breach(UnprovenWrite, at, msgUnprovenWrite, property.Declaring().Name(), name)
}

func (a *Analyzer) readonlySet(d declared) (string, bool) {
	isReadonly := func(name string) bool {
		property, ok := d.class.Property(name)
		return ok && property.Member().Flags()&symbols.Readonly != 0 && !a.onlyFills(d.class, property)
	}
	for p := range d.member.Params() {
		if p.Flags()&symbols.Promoted != 0 && isReadonly(p.Name()) {
			return p.Name(), true
		}
	}
	look, ok := runBy(d.class, d.look)
	if !ok || !walkable(d.class, look) {
		return token.TextNone, false
	}
	for name := range a.methodUses.found[a.useOf(d.class, look, useAsk{kind: propertiesWritten})].properties.all() {
		if isReadonly(name) {
			return name, true
		}
	}
	return token.TextNone, false
}

// provenFill is provenWrite for a target of ??=, which leaves a property alone that is set to
// anything but null.
func (a *Analyzer) provenFill(target ast.Expr, s *scope) {
	p, ok := ast.As[ast.PropertyFetch](target)
	if !ok {
		return
	}
	name, ok := codex.PropertyName(p, a.src.Text)
	if !ok {
		return
	}
	if look, ok := a.ownReadonly(p, name); ok && a.fillsOnce(look) {
		s.dropPath(unsetKey + name)
		return
	}
	a.provenWrite(p, name, s)
}

// fillsOnce tells whether ??= never writes a property that is set: one that takes no null holds
// none once it was written.
func (a *Analyzer) fillsOnce(property codex.Lookup) bool {
	return a.neverNull(property.Native(a.arena))
}

// onlyFills tells whether all the code of a class that writes a property does so by ??=, which
// leaves it alone when it runs again.
func (a *Analyzer) onlyFills(k codex.Class, property codex.Lookup) bool {
	if !a.fillsOnce(property) {
		return false
	}
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Method || m.Origin() != codex.Declared || m.Flags()&symbols.Abstract != 0 || !slices.Contains(slices.Collect(m.Body(a).WritesAnywhere()), property.Name()) {
			continue
		}
		if site, ok := a.methodSite(k, look); !ok || !fillsOnly(site, property.Name()) {
			return false
		}
	}
	return true
}

func fillsOnly(site bodySite, property string) bool {
	fills := true
	ast.Walk(site.body, func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok && as.Op() == token.CoalesceEqual {
			return fills
		}
		codex.WriteTargets(n, func(target ast.Expr) {
			p, ok := ast.As[ast.PropertyFetch](itemRoot(target))
			if !ok {
				return
			}
			name, named := codex.PropertyName(p, site.src.Text)
			fills = fills && named && name != property
		})
		return fills
	})
	return fills
}

func (a *Analyzer) provenOperands(op token.Kind, l, r types.Type, at ast.Span) {
	if !a.reports(codes(UnprovenOperand)) || a.allOf(l, a.surelyNumeric) && a.allOf(r, a.surelyNumeric) || a.operatesOnItself(op, l, r) {
		return
	}
	if _, _, overloaded := a.numberObjectOperation(op, l, r); !overloaded {
		a.breach(UnprovenOperand, at, msgUnprovenOperand, op.Text(), l, r)
	}
}

func (a *Analyzer) operatesOnItself(op token.Kind, l, r types.Type) bool {
	switch op {
	case token.Plus:
		return a.allOf(l, isArray) && a.allOf(r, isArray)
	case token.Ampersand, token.BitwiseOr, token.BitwiseXor:
		return a.allOf(l, isString) && a.allOf(r, isString)
	}
	return false
}

func (a *Analyzer) surelyNumeric(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArrayKey:
		return false
	case types.KindTemplate:
		return a.allOf(a.expand(atom.Bound()), a.surelyNumeric)
	}
	return a.arithmeticOperand(atom)
}

func (a *Analyzer) provenOperand(op token.Kind, t types.Type, fits func(types.Type) bool, at ast.Span) {
	if a.reports(codes(UnprovenOperand)) && !a.allOf(t, fits) {
		a.breach(UnprovenOperand, at, msgUnprovenUnary, op.Text(), t)
	}
}

func (a *Analyzer) provenCallable(c callee, passed Issue) {
	want, given := passed.types[0], passed.types[1]
	if given.IsNil() || !a.reports(codes(UnprovenCall)) || !a.anyOf(want, func(atom types.Type) bool { return atom.Kind() == types.KindCallable }) {
		return
	}
	signed := a.anyOf(want, func(atom types.Type) bool { return atom.Kind() == types.KindCallable && atom.HasSignature() })
	if (signed || a.callsUnstated(c, passed.name)) && a.anyOf(given, signatureless) || a.anyOf(given, func(atom types.Type) bool { return a.hiddenFrom(c, atom) }) {
		a.breach(UnprovenCall, passed.Span, msgUnprovenPassed, given, c.subject, passed.parameter(), want)
	}
}

func (a *Analyzer) hiddenFrom(c callee, name types.Type) bool {
	if name.Kind() != types.KindShape && name.Kind() != types.KindStringLit || c.member == (codex.Member{}) {
		return false
	}
	named, ok := a.namedCallee(name)
	if !ok || named.class == (codex.Class{}) || named.look.Visibility() == symbols.Public {
		return false
	}
	owner := named.look.Declaring()
	if a.cb.Builtin(c.member.File()) {
		return !a.visible(named.class, named.look, named.look.Visibility())
	}
	return c.class == (codex.Class{}) || !c.class.Extends(owner.Name())
}

func (a *Analyzer) provenReferencedWrite(property ast.Expr, held types.Type, s *scope) {
	if !a.reports(codes(UnprovenWrite)) || a.reportedWithin(property.Span(), codes(UnprovenWrite), property.Span()) {
		return
	}
	declared := a.targetPropertyType(property, s)
	if !declared.IsNil() && a.accepts(declared, held) != acceptsAll {
		a.breach(UnprovenWrite, property.Span(), msgReferencedWrite, property.Span().Text(a.src.Text), held, declared)
	}
}

func (a *Analyzer) provenReplacement(in codex.Class, look codex.Lookup, magic string, at ast.Span) {
	if !a.reports(codes(UnprovenMember)) || look.Visibility() == symbols.Private {
		return
	}
	parent, ok := a.classNamed(in.Decl().Parent())
	if !ok || inheritsMember(parent, look.Member()) {
		return
	}
	handler, ok := parent.Method(magic)
	if !ok {
		return
	}
	given, promised := a.expand(a.memberType(look)), a.expand(a.memberType(handler))
	if a.accepts(promised, given) != acceptsAll {
		a.breach(UnprovenMember, at, msgUnprovenReplace, subject{class: in.Name(), name: look.Name()}, given, subject{class: handler.Declaring().Name(), name: handler.Name()}, promised)
	}
}

func (a *Analyzer) provenTags(k codex.Class, head ast.Span) {
	if !a.reports(codes(UnprovenMember)) {
		return
	}
	parent, extends := a.classNamed(k.Decl().Parent())
	if extends {
		a.tagsReplaced(k, parent, head)
	}
	for name := range k.Decl().Interfaces() {
		if of, ok := a.classNamed(name); ok && (!extends || !parent.Extends(of.Name())) {
			a.tagsReplaced(k, of, head)
		}
	}
}

func (a *Analyzer) tagsReplaced(k, of codex.Class, head ast.Span) {
	for _, tag := range a.handsDown(of, taggedInheritance) {
		origin := tag.Member().Origin()
		find := k.Property
		if origin == codex.PseudoMethod {
			find = k.Method
		}
		look, ok := find(tag.Name())
		if !ok || look.Member().Origin() != codex.Declared || look.Visibility() != symbols.Public {
			continue
		}
		at := head
		if look.Declaring() == k.Decl() {
			at = memberHead(look.Member())
		}
		own, tagged := subject{class: k.Name(), name: look.Name()}, subject{class: tag.Declaring().Name(), name: tag.Name()}
		given, promised := a.seenThrough(k, k, look), a.seenThrough(k, of, tag)
		reads, writes := origin != codex.PseudoPropertyWrite, origin == codex.PseudoProperty || origin == codex.PseudoPropertyWrite
		switch {
		case writes && restrictsWrites(look):
			a.breach(UnprovenMember, at, msgUnprovenWritten, own, tagged)
		case tag.Member().Flags()&symbols.Static != 0 && look.Member().Flags()&symbols.Static == 0:
			a.breach(UnprovenMember, at, msgUnprovenStatic, own, tagged)
		case reads && a.accepts(promised, given) != acceptsAll, writes && a.accepts(given, promised) != acceptsAll:
			a.breach(UnprovenMember, at, msgUnprovenReplace, own, given, tagged, promised)
		}
	}
}

func (a *Analyzer) seenThrough(k, of codex.Class, look codex.Lookup) types.Type {
	t := a.expand(a.inContext(k, of, a.memberType(look)))
	if look.Member().Kind() == symbols.Property {
		return t
	}
	params := slices.Clone(a.lookupParams(of, look))
	for i, p := range params {
		params[i].typ = a.expand(a.inContext(k, of, p.typ))
	}
	return a.callableFrom(types.CallableSpec{}, params, t)
}

func inheritsMember(k codex.Class, m codex.Member) (inherits bool) {
	if m.Kind() == symbols.Property {
		_, inherits = k.Property(m.Name())
	} else {
		_, inherits = k.Method(m.Name())
	}
	return inherits
}
