package analyzer

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	encodingParameter = "encoding"
	returnParameter   = "return"

	msgImpurePoint           = "pure %s %s"
	msgPureUnlessPureAlready = "%s is pure unless $%s is impure, but $%s is always pure"
	msgPureUnlessRequired    = "%s is pure unless $%s is passed, but $%s is not optional"
	msgPureUnlessByValue     = "%s is pure unless $%s is passed, but $%s is not taken by reference"
	msgPureByReference       = "%s is marked as pure but takes $%s by reference"
	msgPureVoid              = "%s is marked as pure but returns nothing"
	msgImpureWithoutEffects  = "%s is marked as impure but has no effects"
	msgVoidWithoutEffects    = "%s returns nothing and has no effects"

	msgImpureOverride = "%s is marked as impure but overrides %s, which is pure"

	writesOutput      = "writes output"
	runsCode          = "runs other code or stops the program"
	usesSharedState   = "uses state it shares with other code"
	writesToProperty  = "writes to a property"
	yieldsToTheCaller = "is a generator"
)

var (
	impurePointCodes = codes(ImpureOutput, ImpureExecution, ImpureStateAccess, ImpurePropertyWrite, ImpureGenerator)
	idleCodes        = codes(ImpureWithoutEffects, VoidWithoutEffects)
)

func (a *Analyzer) impurePoints(n ast.Node) {
	if !a.reports(impurePointCodes) {
		return
	}
	switch n.Kind() {
	case ast.KindEcho, ast.KindPrint, ast.KindInlineHTML:
		a.impurePoint(ImpureOutput, n.Span(), writesOutput)
	case ast.KindEval, ast.KindInclude, ast.KindExit:
		a.impurePoint(ImpureExecution, n.Span(), runsCode)
	case ast.KindInterpolatedString:
		if ast.Narrow[ast.InterpolatedString](n).Token() == token.Backtick {
			a.impurePoint(ImpureExecution, n.Span(), runsCode)
		}
	case ast.KindGlobal, ast.KindStatic, ast.KindStaticPropertyFetch:
		a.impurePoint(ImpureStateAccess, n.Span(), usesSharedState)
	case ast.KindVariable:
		if a.superglobal(ast.Narrow[ast.Expr](n)) {
			a.impurePoint(ImpureStateAccess, n.Span(), usesSharedState)
		}
	case ast.KindYield, ast.KindYieldFrom:
		a.impurePoint(ImpureGenerator, n.Span(), yieldsToTheCaller)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		a.impureTarget(as.Target())
		if written := offsetBase(as.Target()); as.Op() == token.Equals && a.superglobal(written) {
			a.impurePoint(ImpureStateAccess, as.Target().Span(), usesSharedState)
		}
		if as.ByRef() && isProperty(offsetBase(as.Value())) {
			a.impurePoint(ImpurePropertyWrite, n.Span(), writesToProperty)
		}
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](n); u.Op() == token.Increment || u.Op() == token.Decrement {
			a.impureTarget(u.Operand())
		}
	case ast.KindPostfix:
		a.impureTarget(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		a.impureTarget(f.Key())
		a.impureTarget(f.Value())
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			if v.Kind() == ast.KindPropertyFetch {
				a.impurePoint(ImpurePropertyWrite, v.Span(), writesToProperty)
			} else {
				a.impureTarget(v)
			}
		}
	}
}

func (a *Analyzer) impurePoint(code Code, at ast.Span, what string) {
	a.breach(code, at, msgImpurePoint, a.fn.subject, what)
}

func (a *Analyzer) impureTarget(target ast.Expr) {
	if target.IsNil() {
		return
	}
	if target.Kind() == ast.KindList || target.Kind() == ast.KindArray {
		for _, item := range codex.Destructured(target).All() {
			if !item.IsNil() {
				a.impureTarget(ast.Narrow[ast.ArrayItem](item).Value())
			}
		}
		return
	}
	written := offsetBase(target)
	if isProperty(written) && (!constructing(a.fn.member) || !a.thisProperty(written)) {
		a.impurePoint(ImpurePropertyWrite, target.Span(), writesToProperty)
	}
}

func (a *Analyzer) superglobal(e ast.Expr) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && superglobals[ast.VariableName(a.src.Text, v)]
}

func offsetBase(e ast.Expr) ast.Expr {
	for e.Kind() == ast.KindArrayDimFetch {
		e = ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	return e
}

func isProperty(e ast.Expr) bool {
	return e.Kind() == ast.KindPropertyFetch || e.Kind() == ast.KindStaticPropertyFetch
}

func (a *Analyzer) impure(callee codex.Member, class codex.Class, args []argument, at ast.Span) {
	impurity := a.callImpurity(callee, args)
	if impurity == effectless {
		return
	}
	a.impurity |= impurity
	if (a.fn.pure || a.mutates(callee, class)) && a.enabled.has(ImpureFunctionCall) && !a.weaklyPure(callee, class, args) {
		a.report(named(ImpureFunctionCall, at, a.fn.subject.String()))
	}
}

func (a *Analyzer) mutates(callee codex.Member, class codex.Class) bool {
	if a.inheritsPurity() || a.fn.member == (codex.Member{}) || a.fn.lambda != noLambda || a.fn.member.Doc()&codex.MutationFree == 0 || class == (codex.Class{}) || a.cb.Builtin(callee.File()) {
		return false
	}
	return contractOf(callee, class.Decl()).Allowed()&^codex.ReadsProperties != 0 && (!constructor(callee) || !a.setsOnlyThis(callee))
}

func (a *Analyzer) setsOnlyThis(m codex.Member) bool {
	if m.Body(a).Flags()&(codex.RunsOutside|codex.WritesUnnamed) != 0 {
		return false
	}
	for range m.Body(a).Calls() {
		return false
	}
	for range m.Body(a).ParentCalls() {
		return false
	}
	return true
}

func (a *Analyzer) unknownCallee(at ast.Span) {
	a.runForeign()
	if a.fn.pure && a.enabled.has(ImpureFunctionCall) {
		a.report(named(ImpureFunctionCall, at, a.fn.subject.String()))
	}
}

func (a *Analyzer) impureConversion(t types.Type, at ast.Span) {
	if !a.fn.pure || !a.enabled.has(ImpureFunctionCall) {
		return
	}
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindMixed && atom.Explicit() && !a.check.Disjoint(atom, a.arena.Object()) {
			a.unknownCallee(at)
			return
		}
		if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			continue
		}
		if look, ok := k.Method(token.TextToString); ok && !a.weaklyPure(look.Member(), k, nil) {
			a.unknownCallee(at)
			return
		}
	}
}

func (a *Analyzer) weaklyPure(m codex.Member, class codex.Class, args []argument) bool {
	if pure, _ := a.purityOf(m, class); pure || m.Stated()&codex.WeaklyPure != 0 || a.meetsConditions(m, args) {
		return true
	}
	if !a.inheritsPurity() && m.Body(a).Flags()&codex.ReturnsProperty != 0 {
		return true
	}
	if !a.cb.Builtin(m.File()) {
		return false
	}
	for i, arg := range args {
		if p, ok := memberParam(m, i, arg.name); ok && (p.Name() == encodingParameter || p.Name() == returnParameter) {
			return true
		}
	}
	return false
}

func documentedPurity(m codex.Member) types.Purity {
	switch {
	case m.Doc()&codex.Pure != 0:
		return types.Pure
	case m.Doc()&codex.Impure != 0:
		return types.Impure
	}
	return types.UnknownPurity
}

func (a *Analyzer) purityOf(m codex.Member, class codex.Class) (pure, known bool) {
	if class == (codex.Class{}) {
		return declaredPurity(m.Doc(), 0, false)
	}
	doc, owner := m.Doc(), class.Decl().Doc()
	if look, ok := class.Method(m.Name()); ok {
		owner = look.Declaring().Doc()
	}
	for _, overridden := range class.DeclaredAbove(m.Name()) {
		if doc&(codex.Pure|codex.Impure) != 0 || !a.inheritsPurity() {
			break
		}
		if overridden.Visibility() != symbols.Private && !a.cb.Builtin(overridden.File()) {
			doc |= overridden.Doc()
		}
	}
	return declaredPurity(doc, owner, constructor(m) || m.Type().Kind() != types.KindVoid)
}

func (a *Analyzer) inheritsPurity() bool { return !a.infersAsPsalm() }

func (a *Analyzer) checkedPure(m codex.Member, class codex.Class) bool {
	pure, known := a.purityOf(m, class)
	return pure || !known && conditional(m)
}

func conditional(m codex.Member) bool {
	return anyParam(m, func(p codex.Param) bool { return p.Doc()&conditionallyPure != 0 })
}

func (a *Analyzer) meetsConditions(m codex.Member, args []argument) bool {
	if !conditional(m) {
		return false
	}
	for i, arg := range args {
		p, ok := memberParam(m, i, arg.name)
		switch {
		case !ok || arg.unpack:
			return false
		case p.Doc()&codex.PureUnlessParameterPassed != 0 && p.Flags()&symbols.ByRef == 0:
			return false
		case p.Doc()&codex.PureUnlessCallableIsImpure != 0 && !a.conditionalCallable(arg.value) && !a.allOf(arg.typ, a.pureCallback):
			return false
		}
	}
	return true
}

func (a *Analyzer) conditionalCallable(e ast.Expr) bool {
	p, ok := a.ownParam(e)
	return ok && p.Doc()&codex.PureUnlessCallableIsImpure != 0
}

func (a *Analyzer) ownParam(e ast.Expr) (codex.Param, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok || a.fn.member == (codex.Member{}) {
		return codex.Param{}, false
	}
	name := ast.VariableName(a.src.Text, v)
	for p := range a.fn.member.Params() {
		if p.Name() == name {
			return p, true
		}
	}
	return codex.Param{}, false
}

func (a *Analyzer) impureInvocation(callee ast.Expr, callable types.Type, at ast.Span) {
	if a.allOf(callable, isPlainString) {
		a.unknownCallee(at)
		return
	}
	if !a.fn.pure || !a.enabled.has(ImpureFunctionCall) || !a.anyOf(callable, isCallable) || a.allOf(callable, pureCallable) {
		return
	}
	if p, ok := a.ownParam(callee); ok && p.Doc()&codex.PureUnlessCallableIsImpure == 0 && types.Equal(a.arena.Import(p.Type()), callable) {
		a.report(named(ImpureFunctionCall, at, a.fn.subject.String()))
	}
}

func (a *Analyzer) purityTags(m codex.Member, class codex.Class) {
	if !a.enabled.has(InvalidPurityTag) {
		return
	}
	who, head := subject{class: className(class), name: m.Name()}, memberHead(m)
	pure, _ := a.purityOf(m, class)
	for p := range m.Params() {
		byRef := p.Flags()&symbols.ByRef != 0
		if p.Doc()&codex.PureUnlessCallableIsImpure != 0 {
			if t := a.arena.Import(p.Type()); a.anyOf(t, isCallable) && a.allOf(a.without(t, types.KindNull), pureCallable) {
				a.breach(InvalidPurityTag, head, msgPureUnlessPureAlready, who, p.Name(), p.Name())
			}
		}
		if p.Doc()&codex.PureUnlessParameterPassed != 0 {
			if p.Flags()&(symbols.Optional|symbols.Variadic) == 0 {
				a.breach(InvalidPurityTag, head, msgPureUnlessRequired, who, p.Name(), p.Name())
			}
			if !byRef {
				a.breach(InvalidPurityTag, head, msgPureUnlessByValue, who, p.Name(), p.Name())
			}
		}
		if pure && byRef {
			a.breach(InvalidPurityTag, head, msgPureByReference, who, p.Name())
		}
	}
	if pure && !constructor(m) && m.Type().Kind() == types.KindVoid && !declaresThrows(m) && m.NumAssertions() == 0 {
		a.breach(InvalidPurityTag, head, msgPureVoid, who)
	}
}

func className(k codex.Class) string {
	if k == (codex.Class{}) {
		return token.TextNone
	}
	return k.Name()
}

func (a *Analyzer) overridePurity(o *overriding) {
	if a.features&FeatureReportPurityOverrides == 0 || !a.enabled.has(ImpureOverride) || constructor(o.look.Member()) {
		return
	}
	if pure, known := a.purityOf(o.look.Member(), o.k); pure || !known {
		return
	}
	for k, look := range a.overridden(o.k, o.look.Name()) {
		if pure, _ := a.purityOf(look.Member(), k); pure || conditional(look.Member()) {
			who := subject{class: o.k.Name(), name: o.look.Name()}
			a.breach(ImpureOverride, o.head, msgImpureOverride, who, calledMethod(look))
			return
		}
	}
}

func (a *Analyzer) overridden(in codex.Class, method string) iter.Seq2[codex.Class, codex.Lookup] {
	return func(yield func(codex.Class, codex.Lookup) bool) {
		parent := in.Decl().Parent()
		for ancestor := range in.Ancestors() {
			if ancestor.Kind() != symbols.Interface && !strings.EqualFold(ancestor.Name(), parent) {
				continue
			}
			k, ok := a.classNamed(ancestor.Name())
			if !ok {
				continue
			}
			if look, ok := k.Method(method); ok && look.Visibility() != symbols.Private && !yield(k, look) {
				return
			}
		}
	}
}

func (a *Analyzer) mayBeIdle(m codex.Member, class codex.Class, body ast.Block) bool {
	if !a.reports(idleCodes) || m.NumAssertions() > 0 {
		return false
	}
	method := class != (codex.Class{})
	switch pure, known := a.purityOf(m, class); {
	case pure:
		return false
	case known:
		return !method || m.Flags()&symbols.Final != 0 || final(class.Decl())
	}
	return m.Type().Kind() == types.KindVoid && (!method || m.Visibility() == symbols.Private && !constructor(m)) && !takesReference(m) && !conditional(m) && hasStatements(body)
}

func (a *Analyzer) idleEffects(m codex.Member, body ast.Block) *effects {
	if constructing(m) {
		return a.bodyEffects(body, a.constructorTarget)
	}
	return a.bodyEffects(body, a.localTarget)
}

func constructing(m codex.Member) bool { return m.Kind() == symbols.Method && constructor(m) }

func (a *Analyzer) constructorTarget(e ast.Expr) bool { return a.localTarget(e) || a.thisProperty(e) }

func hasStatements(body ast.Block) bool {
	for _, st := range body.Stmts().All() {
		if st.Kind() != ast.KindNop {
			return true
		}
	}
	return false
}

func (a *Analyzer) idle(f function) {
	if e := f.effects; e == nil || e.impure || e.threw || e.calls > 0 {
		return
	}
	who := f.subject.String()
	if _, known := a.purityOf(f.member, f.class); known {
		a.breach(ImpureWithoutEffects, memberHead(f.member), msgImpureWithoutEffects, who)
		return
	}
	a.breach(VoidWithoutEffects, memberHead(f.member), msgVoidWithoutEffects, who)
}

func (a *Analyzer) watched(f function, body ast.Block, s *scope) *effects {
	declared, idle := f.effects, a.mayBeIdle(f.member, f.class, body)
	if idle && declared == nil {
		f.effects = a.idleEffects(f.member, body)
	}
	a.body(f, body, s)
	if idle {
		a.idle(f)
		if f.effects != declared {
			a.dropEffects(f.effects)
		}
	}
	return declared
}
