package analyzer

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var untypedLambdaCodes = codes(MissingClosureParameterType, MissingClosureReturnType, MixedArrayOffset)

const (
	everyParameter = math.MaxUint32

	msgArrayKeyCoercion = "the key %s may not be one that %s holds"
)

type handing uint8

const (
	notHanded handing = iota
	handedOver
	handedInArray
	handedBack
)

type lambdaPlace struct {
	hinted   uint32
	assigned uint32
}

type lambdaHead struct {
	hinted    uint32
	doc       ast.Span
	read      bool
	templates []types.Type
}

func (a *Analyzer) argumentPlace(d declared, i int, args []argument) lambdaPlace {
	if !a.reports(untypedLambdaCodes) {
		return lambdaPlace{}
	}
	if known, ok := a.knownClosureParams(d, i, args); ok {
		return lambdaPlace{hinted: uint32(known)}
	}
	c, ok := a.expectingCallee(d, args)
	if !ok {
		return a.unexpectedPlace()
	}
	p, ok := c.paramFor(i, args[i].name)
	if !ok {
		return lambdaPlace{}
	}
	return a.typedPlace(a.decidedBy(args, p.typ, c, nil), !d.ok || d.member.File().Path() != builtins.Path)
}

func (a *Analyzer) returnedPlace(value ast.Expr) lambdaPlace {
	if !isLambda(value) || a.fn.returns.IsNil() || !a.reports(untypedLambdaCodes) {
		return lambdaPlace{}
	}
	return a.typedPlace(a.declaredReturn(), true)
}

func (a *Analyzer) returnedParams(value ast.Expr) []types.Type {
	if !isLambda(value) || a.fn.returns.IsNil() || !a.infersAsPsalm() {
		return nil
	}
	signature, ok := signatureOf(a.declaredReturn())
	if !ok {
		return nil
	}
	return a.boundParams(signature, nil, callee{})
}

func (a *Analyzer) returnedReturn(value ast.Expr) types.Type {
	if !closureLiteral(value) || a.fn.returns.IsNil() || !a.infersAsPsalm() || a.declaredReturn().IsUnion() {
		return types.Type{}
	}
	signature, _ := signatureOf(a.declaredReturn())
	return signature.Return()
}

func (a *Analyzer) typedPlace(t types.Type, complete bool) lambdaPlace {
	if signature, ok := signatureOf(t); ok {
		return lambdaPlace{hinted: uint32(signature.Len())}
	}
	callable := a.anyOf(t, isCallable)
	switch {
	case !complete && (callable && !a.anyOf(t, isClosure) || isUnknown(t) && !t.Explicit()):
		return lambdaPlace{hinted: everyParameter}
	case callable:
		return lambdaPlace{}
	}
	return a.unexpectedPlace()
}

func (a *Analyzer) unexpectedPlace() lambdaPlace {
	if a.flow.mixed.lost || !a.insideKnownClass() {
		return lambdaPlace{hinted: everyParameter}
	}
	return lambdaPlace{}
}

func (a *Analyzer) itemsPlace(array types.Type) lambdaPlace {
	place := a.unexpectedPlace()
	array.Walk(func(part types.Type) bool {
		if part.Kind() == types.KindCallable && part.HasSignature() {
			place.hinted = everyParameter
		}
		return place.hinted == 0
	})
	return place
}

func isCallable(t types.Type) bool { return t.Kind() == types.KindCallable }

func isClosure(t types.Type) bool { return isCallable(t) && t.Form() == types.Closure }

func isNoClosure(t types.Type) bool { return !isClosure(t) }

func (a *Analyzer) lambdaHead(lambda ast.Expr) lambdaHead {
	place := a.closurePlace
	a.closurePlace = lambdaPlace{}
	if !a.infersAsPsalm() && !a.reports(untypedLambdaCodes) {
		return lambdaHead{}
	}
	doc, ok := a.tree.DocBefore(lambda.Span().Start)
	if !ok {
		doc, _ = a.tree.DocBefore(place.assigned)
	}
	head := a.readLambdaDoc(doc)
	head.hinted = place.hinted
	if a.handed == handedInArray {
		head.hinted = a.itemPlace.hinted
		if slices.Contains(a.strays, lambda.ID()) {
			head.hinted = a.unexpectedPlace().hinted
		}
	}
	return head
}

func (a *Analyzer) lambdaParam(head lambdaHead, name string) types.Type {
	t, _ := a.lambdaTag(head, phpdoc.TagParam, name)
	return a.expand(t)
}

func (a *Analyzer) lambdaDocReturn(head lambdaHead) types.Type {
	t, _ := a.lambdaTag(head, phpdoc.TagReturn, codex.AnyName)
	return a.expand(t)
}

func (a *Analyzer) lambdaReturnSpan(native ast.Type, head lambdaHead, lambda ast.Span) ast.Span {
	if head.read {
		if t, ok := codex.BestTag(&a.lambdaDoc, phpdoc.TagReturn, a.src.Text, codex.AnyName); ok {
			return t.Span
		}
	}
	if !native.IsNil() {
		return native.Span()
	}
	return lambda
}

func (a *Analyzer) untypedLambdaParam(p ast.Param, head lambdaHead, i int) {
	if uint32(i) < head.hinted || !p.Type().IsNil() || !a.enabled.has(MissingClosureParameterType) {
		return
	}
	if name := ast.VariableName(a.src.Text, p.Var()); !a.documents(head.doc, token.TextVariablePrefix+name) {
		a.report(named(MissingClosureParameterType, p.Span(), name))
	}
}

func (a *Analyzer) whollyMixed(t types.Type) bool {
	return isUnknown(t) && !t.Joined() && !a.flow.mixed.lost && a.insideKnownClass()
}

func (a *Analyzer) untypedLambdaReturn(declared ast.Type, head lambdaHead, inferred types.Type, at ast.Span) {
	if declared.IsNil() && (a.handed == notHanded || a.flow.mixedResult) && a.reports(codes(MissingClosureReturnType)) && !a.documents(head.doc, phpdoc.TagReturn.String()) {
		a.report(named(MissingClosureReturnType, at, inferred.Describe()))
	}
}

func (a *Analyzer) documents(doc ast.Span, text string) bool {
	return strings.Contains(doc.Text(a.src.Text), text)
}

func (a *Analyzer) mixedKey(array, key types.Type, d ast.ArrayDimFetch, s *scope) {
	if d.Dim().IsNil() || !a.reports(codes(MixedArrayOffset)) || !isUnknown(array) && !a.anyOf(array, a.keyedByOffset) ||
		!isUnknown(key) && !a.sumsUntyped(d.Dim(), s) || a.passedBefore(d.Dim(), s) || a.flow.mixed.lost || !a.insideKnownClass() {
		return
	}
	a.report(named(MixedArrayOffset, d.Span(), d.Array().Span().Text(a.src.Text)))
}

func (a *Analyzer) keyedByOffset(atom types.Type) bool {
	return !isNull(atom) && a.offsetAccessible(atom)
}

func (a *Analyzer) mixedItemKey(key types.Type, array ast.Span) {
	if isUnknown(key) && a.reports(codes(MixedArrayOffset)) && !a.flow.mixed.lost && a.insideKnownClass() && !a.reportedWithin(array, codes(MixedArrayOffset), array) {
		a.report(named(MixedArrayOffset, array, token.TextArray))
	}
}

func (a *Analyzer) coercedKey(array, key types.Type, d ast.ArrayDimFetch, s *scope) {
	if a.quiet > 0 || !a.enabled.has(ArrayKeyCoercion) {
		return
	}
	if isUnknown(key) && !a.uncheckedMixed(key) && (a.undefinedRead == definedRead && isArray(array) && !holdsNarrowKeys(array) && a.partlyKeyed(d.Dim(), s) || a.joinedKey(array, key, d, s)) {
		a.breach(ArrayKeyCoercion, d.Span(), msgArrayKeyCoercion, key, array)
		return
	}
	if !a.openKey(key) || !a.allOf(a.filter(array, func(atom types.Type) bool { return !isFalseOrNull(atom) }), holdsNarrowKeys) {
		return
	}
	if _, held := a.pathHeld(d.Expr(), s); !held {
		a.breach(ArrayKeyCoercion, d.Span(), msgArrayKeyCoercion, key, array)
	}
}

func partlyKey(x, y *variable) bool {
	return x.mixed != y.mixed && (isUnknown(x.typ) && arrayKeyed(y.typ) || isUnknown(y.typ) && arrayKeyed(x.typ))
}

func arrayKeyed(t types.Type) bool {
	if t.IsNil() {
		return false
	}
	for atom := range t.Atoms() {
		if !isInt(atom) && !isString(atom) && !isArrayKey(atom) && !isNull(atom) {
			return false
		}
	}
	return true
}

func (a *Analyzer) joinedKey(array, key types.Type, d ast.ArrayDimFetch, s *scope) bool {
	if !key.Joined() || !key.Subtracted().IsNil() || !a.anyOf(array, func(atom types.Type) bool { return isArray(atom) && !types.IsEmptyShape(atom) }) {
		return false
	}
	_, held := a.pathHeld(d.Expr(), s)
	return !held
}

func (a *Analyzer) partlyKeyed(key ast.Expr, s *scope) bool {
	v, ok := ast.As[ast.Variable](key)
	if !ok {
		return false
	}
	held, ok := s.get(ast.VariableName(a.src.Text, v))
	return ok && held.partly && isUnknown(held.typ)
}

func isListed(array types.Type) bool {
	return array.Kind() == types.KindList || array.Kind() == types.KindShape && array.IsList() && array.Len() > 0
}

func holdsNarrowKeys(array types.Type) bool {
	switch array.Kind() {
	case types.KindList, types.KindShape:
		return isListed(array)
	case types.KindArray:
	default:
		return false
	}
	accepted := array.Key().Kind()
	return accepted == types.KindString || accepted == types.KindInt
}

func (a *Analyzer) sumsUntyped(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return arithmeticOperators[b.Op()] && (a.sumsUntyped(b.Left(), s) || a.sumsUntyped(b.Right(), s))
	case ast.KindVariable:
		held, ok := s.get(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)))
		return ok && a.untyped(&held)
	}
	return false
}

type decidability struct{ decided, open bool }

func (d decidability) wholly() bool { return d.decided && !d.open }

func (a *Analyzer) riskyOperand(e ast.Expr, t types.Type) {
	if !t.IsUnion() || !a.reports(codes(RiskyTruthyFalsyComparison)) || !a.insideKnownClass() || t.Benevolent() || a.untypedCall(e) {
		return
	}
	scalar := a.holdsEveryScalar(t)
	var others, ints, arrays decidability
	for atom := range t.Atoms() {
		if isUnknown(atom) || unresolved(atom) || atom.Kind() == types.KindTemplate {
			return
		}
		if scalar && isBoolean(atom) {
			continue
		}
		clear := isBoolean(atom) || atom.Kind() == types.KindClassString || a.truthOf(atom) != types.MaybeTruthy
		part := &others
		switch {
		case isInt(atom):
			part = &ints
		case isArray(atom):
			part = &arrays
		}
		part.decided, part.open = part.decided || clear, part.open || !clear
	}
	if (others.open || ints.open || arrays.open) && (others.decided || ints.wholly() || arrays.wholly()) && !a.assignedFrom(e, a.callsRebound) {
		a.report(named(RiskyTruthyFalsyComparison, e.Span(), t.Describe()))
	}
}

func (a *Analyzer) takenType(e ast.Expr, t types.Type, s *scope) types.Type {
	if !isUnknown(t) || !a.reports(codes(RiskyTruthyFalsyComparison)) {
		return t
	}
	if v, held := a.heldVariable(e, s); held && v.passed() {
		return a.arena.Type(v.taken)
	}
	return t
}

func (a *Analyzer) emptyOperand(e ast.Expr, s *scope) types.Type {
	t := a.expr(e, s)
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok || isUnknown(t) || !a.reports(codes(RiskyTruthyFalsyComparison)) || a.exists(e, s) || a.assignedFrom(d.Array(), buildsArray) {
		return a.takenType(e, t, s)
	}
	return a.arena.Union(t, a.arena.Null())
}

func buildsArray(e ast.Expr) bool { return e.Kind() == ast.KindArray }

func (a *Analyzer) assignedFrom(e ast.Expr, source func(ast.Expr) bool) bool {
	v, ok := ast.As[ast.Variable](e)
	if !ok || a.fn.body.IsNil() {
		return false
	}
	names, found := []string{ast.VariableName(a.src.Text, v)}, false
	ast.Walk(a.fn.body.Node(), func(n ast.Node) bool {
		if n.Kind() == ast.KindAssign {
			as := ast.Narrow[ast.Assign](n)
			found = found || source(as.Value()) && a.mentions(as.Target().Node(), names)
		}
		return !found
	})
	return found
}

func (a *Analyzer) callsRebound(e ast.Expr) bool {
	call, ok := ast.As[ast.Call](e)
	if !ok {
		return false
	}
	var name ast.Expr
	rebinding := token.TextBind
	switch callee := call.Callee(); callee.Kind() {
	case ast.KindStaticCall:
		name = ast.Narrow[ast.StaticCall](callee).Name()
	case ast.KindMethodCall:
		name, rebinding = ast.Narrow[ast.MethodCall](callee).Name(), token.TextBindTo
	default:
		return false
	}
	written, ok := codex.MemberName(name, a.src.Text)
	return ok && strings.EqualFold(written, rebinding)
}

func (a *Analyzer) insideKnownClass() bool {
	return !a.hidesAsPsalm() || a.fn.class == (codex.Class{}) || a.insideKnownClasses(a.fn.class.Decl())
}

func (a *Analyzer) insideKnownClasses(decl codex.ClassLike) bool {
	at := decl.Span()
	for c := range decl.File().Classes() {
		if c.Span().Start > at.Start || c.Span().End < at.End {
			continue
		}
		if c.Parent() != token.TextNone && a.undeclaredClass(c.Parent()) {
			return false
		}
		for name := range c.Interfaces() {
			if a.undeclaredClass(name) {
				return false
			}
		}
	}
	return true
}

func (a *Analyzer) untypedCall(e ast.Expr) bool {
	name, _, ok := a.calledFunction(e)
	if !ok {
		return false
	}
	fn, ok := a.functionSeen(name)
	return ok && fn.Type().IsNil()
}

func (a *Analyzer) holdsEveryScalar(t types.Type) bool {
	return a.anyOf(t, isString) && a.anyOf(t, isInt) && a.anyOf(t, isFloat) && a.anyOf(t, isBoolean)
}

func (a *Analyzer) overrideNames(o *overriding) {
	if !a.enabled.has(ParameterNameMismatch) || strings.HasPrefix(o.look.Name(), magicPrefix) {
		return
	}
	if strings.EqualFold(o.inherited(), token.TextArrayAccess) {
		return
	}
	for m := range (codex.Fitting{}).Renames(codex.Signature{Member: o.look.Member()}, codex.Signature{Member: o.prototype.look.Member()}) {
		if !a.inheritsParamName(o.k, o.look.Name(), m.At-1, m.Param.Name()) {
			a.reportFormatted(ParameterNameMismatch, m.Param.Span(), []any{subject{class: o.look.Declaring().Name(), name: o.look.Name()}, m.Param.Name(), m.Instead.Name()})
		}
	}
}

func (a *Analyzer) inheritsParamName(k codex.Class, method string, i int, name string) bool {
	for anc := range k.Ancestors() {
		if _, look, ok := a.ancestorMethod(anc, method); ok && i < look.Member().NumParams() && look.Member().Param(i).Name() == name {
			return true
		}
	}
	return false
}

func (a *Analyzer) undeclaredClass(name string) bool {
	_, ok := a.classNamed(name)
	return !ok
}
