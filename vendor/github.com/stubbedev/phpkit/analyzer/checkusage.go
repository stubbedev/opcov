package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const anonymousConstruction = "new class"

var (
	usageCodes      = codes(DeprecatedUsage, InternalUsage, LaterDeprecated)
	deprecatedUsage = codes(DeprecatedUsage, LaterDeprecated)
)

type usage struct {
	doc   codex.DocFlags
	file  *codex.File
	owner string
	kind  string
	what  subject
}

func (a *Analyzer) used(u usage, at ast.Span) {
	if !a.reports(usageCodes) {
		return
	}
	if u.doc&codex.Deprecated == 0 {
		a.laterDeprecated(u, at)
	} else if !a.deprecatedOnlyHere(u.file) {
		a.report(named(DeprecatedUsage, at, u.what.String()))
	}
	if u.doc&codex.Internal != 0 && !strings.EqualFold(rootNamespace(u.owner), a.rootNamespaceAt(at)) {
		a.report(named(InternalUsage, at, u.what.String()))
	}
}

func (a *Analyzer) laterDeprecated(u usage, at ast.Span) {
	if !a.enabled.has(LaterDeprecated) || !a.cb.Builtin(u.file) {
		return
	}
	declared := u.what
	if declared.class != token.TextNone {
		declared.class = u.owner
	}
	if since, ok := builtins.DeprecatedSince(u.kind, declared.String()); ok {
		a.deprecatedLater(at, u.what.String(), since)
	}
}

// deprecatedLater leaves out code that asks for the version of PHP, which may
// never run in the one that deprecates it.
func (a *Analyzer) deprecatedLater(at ast.Span, written string, since token.Version) {
	if !a.fn.asksVersion {
		a.reportFormatted(LaterDeprecated, at, []any{written, since})
	}
}

func (a *Analyzer) deprecatedOnlyHere(file *codex.File) bool {
	return a.elsewhere.only && a.cb.Builtin(file)
}

func (a *Analyzer) rootNamespaceAt(at ast.Span) string {
	root, _, _ := strings.Cut(a.src.Names.Namespace(at.Start), token.TextNamespaceSeparator)
	return root
}

func rootNamespace(name string) string {
	root, _, nested := strings.Cut(lexer.TrimLeadingSeparator(name), token.TextNamespaceSeparator)
	if !nested {
		return token.TextNone
	}
	return root
}

func (a *Analyzer) classUsed(k codex.Class, at ast.Span) {
	a.used(usage{doc: k.Decl().Doc(), file: k.Decl().File(), owner: k.Name(), kind: builtins.KindClass, what: subject{name: k.Name()}}, at)
}

func (a *Analyzer) deprecatedClass(target classTarget, ref ast.Expr) {
	if !codex.ClassKeyword(ref, a.src.Text) {
		a.deprecatedClassNamed(target.class, ref.Span())
	}
}

func (a *Analyzer) deprecatedClassNamed(k codex.Class, at ast.Span) {
	if k != (codex.Class{}) {
		a.deprecatedNamed(k.Decl(), at)
	}
}

func (a *Analyzer) deprecatedNamed(decl codex.ClassLike, at ast.Span) {
	if decl.Kind() == symbols.Trait || strings.EqualFold(decl.Name(), a.src.In.Self) {
		return
	}
	a.used(usage{doc: decl.Doc() & codex.Deprecated, file: decl.File(), owner: decl.Name(), kind: builtins.KindClass, what: subject{name: decl.Name()}}, at)
}

// deprecatedInTypes reports the deprecated classes that the types of a declaration name, which
// Psalm takes for a use of them.
func (a *Analyzer) deprecatedInTypes(native, doc types.Type, at ast.Span) {
	if !a.infersAsPsalm() || !a.reports(deprecatedUsage) {
		return
	}
	if doc.IsNil() {
		doc = native
	}
	doc.Walk(func(part types.Type) bool {
		if part.Kind() == types.KindNamed {
			k, _ := a.classNamed(part.Class())
			a.deprecatedClassNamed(k, at)
		}
		return true
	})
}

func (a *Analyzer) memberUsed(k codex.Class, look codex.Lookup, at ast.Span) {
	a.used(usage{doc: look.Member().Doc(), file: look.Member().File(), owner: look.Declaring().Name(), kind: look.Member().Kind().String(), what: subject{class: k.Name(), name: look.Name()}}, at)
}

func (a *Analyzer) deprecatedCallbacks(m codex.Member, args []argument) {
	if !a.reports(deprecatedUsage) {
		return
	}
	for i, arg := range args {
		if a.handsCallback(m, i, arg) {
			a.deprecatedCallback(arg.typ, arg.span)
		}
	}
}

func (a *Analyzer) deprecatedCallback(callable types.Type, at ast.Span) {
	if !a.reports(deprecatedUsage) || callable.IsNil() {
		return
	}
	c, ok := a.namedCallee(callable)
	if !ok {
		return
	}
	if pairsClassName(callable) {
		a.deprecatedClassNamed(c.class, at)
	}
	u := usage{doc: c.member.Doc() & codex.Deprecated, file: c.member.File(), owner: c.member.Name(), kind: builtins.KindFunction, what: subject{class: c.origin().Class, name: c.member.Name()}}
	if c.class != (codex.Class{}) {
		u.owner, u.kind = c.look.Declaring().Name(), c.member.Kind().String()
	}
	a.used(u, at)
}

func pairsClassName(callable types.Type) bool {
	target, _, ok := callableParts(callable)
	return !ok || isTextLiteral(target)
}

func (a *Analyzer) deprecatedFunctionCall(fn codex.Member, args []argument, at ast.Span) {
	if a.reports(deprecatedUsage) && a.cb.Builtin(fn.File()) && !a.elsewhere.only {
		a.deprecatedCall(FunctionCall, codex.DeprecatedCalls(token.TextNone, fn.Name()), args, at)
		a.deprecatedArguments(fn, args, at)
	}
}

func (a *Analyzer) deprecatedMethodCall(kind CallKind, look codex.Lookup, receiver types.Type, args []argument, at ast.Span) {
	if a.reports(deprecatedUsage) && a.cb.Builtin(look.Member().File()) && !a.elsewhere.only {
		a.deprecatedCall(kind, codex.DeprecatedCalls(look.Declaring().Name(), look.Name()), args, at)
		a.missingConstantRead(look, receiver, args, at)
		a.serializedFetch(look, args, at)
	}
}

func (a *Analyzer) deprecatedCall(kind CallKind, ways []codex.DeprecatedCall, args []argument, at ast.Span) {
	for _, way := range ways {
		if kind != StaticCall && way.Takes.Flags()&symbols.Static != 0 || !a.surelyCalls(way.Takes, args) {
			continue
		}
		if a.cb.Version() >= way.Since {
			a.report(named(DeprecatedUsage, at, way.Written))
		} else {
			a.deprecatedLater(at, way.Written, way.Since)
		}
	}
}

func (a *Analyzer) surelyCalls(way codex.Member, args []argument) bool {
	for i, arg := range args {
		p, ok := memberParam(way, i, arg.name)
		if !ok || arg.unpack {
			return false
		}
		if taken := a.arena.Import(p.DocType()); !taken.IsNil() && !a.surelyWithin(taken, arg.typ) {
			return false
		}
	}
	for i := range way.NumParams() {
		if p := way.Param(i); p.Default().IsNil() && !givenFor(args, i, p.Name()) {
			return false
		}
	}
	return true
}

func (a *Analyzer) surelyWithin(taken, given types.Type) bool {
	return !isUnknown(given) && given.Kind() != types.KindNever &&
		a.allOf(a.expand(given), func(atom types.Type) bool { return a.check.Contains(taken, atom) })
}

func givenFor(args []argument, i int, name string) bool {
	return i < len(args) && args[i].name == token.TextNone || slices.ContainsFunc(args, func(arg argument) bool { return arg.name == name })
}

func (a *Analyzer) unusedResult(e ast.Expr, d declared, args []argument, s *scope) {
	if !d.ok || e.ID() != a.flow.statement || a.throwingCall == e.ID() || !a.enabled.has(UnusedPureResult) || referencesCallee(e) {
		return
	}
	if m := d.member; a.callImpurity(m, args)&noticeable != 0 || !onlyReturns(m) || !a.sideEffectFree(argumentsOf(e), args) || a.anyOf(a.expand(m.Type()), a.destructible) {
		return
	}
	if a.lendsReferences(callArgs(e), s) && !a.leavesItems(d, args) {
		return
	}
	a.report(named(UnusedPureResult, e.Span(), d.name))
}

// impurity is what a call does besides returning a value. One that leaves an
// error behind is pure to its caller, but does something on its own line.
type impurity uint8

const (
	readsState impurity = 1 << iota
	leavesError
	effectful

	effectless impurity = 0
	noticeable          = leavesError | effectful
)

type pureCall struct {
	id       ast.NodeID
	impurity impurity
}

func onlyReturns(m codex.Member) bool {
	returns := m.Type().Kind()
	return m.Doc()&codex.Impure == 0 && m.NumAssertions() == 0 && returns != types.KindNever && returns != types.KindVoid
}

func (a *Analyzer) unusedExpression(e ast.Expr) {
	if !a.reports(codes(UnusedExpression)) {
		return
	}
	writable, reference := func(ast.Expr) bool { return false }, ast.NodeID(0)
	switch e.Kind() {
	case ast.KindAssign, ast.KindPostfix, ast.KindNew, ast.KindMethodCall, ast.KindStaticCall, ast.KindClosure:
		return
	case ast.KindCall:
		if _, _, named := a.calledFunction(e); named {
			return
		}
		if callee := ast.Narrow[ast.Call](e).Callee(); referencesCallee(callee) {
			reference = callee.ID()
		}
	case ast.KindBinary:
		switch ast.Narrow[ast.Binary](e).Op() {
		case token.And, token.Or, token.Xor:
			writable = a.ownTarget
		}
	}
	effective := false
	ast.Walk(e, func(n ast.Node) bool {
		effective = effective || n.ID() != reference && !a.possiblyPureNode(n, writable)
		return !effective && n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
	})
	if !effective {
		a.report(named(UnusedExpression, e.Span(), msgUnusedExpression))
	}
}

func (a *Analyzer) ownTarget(e ast.Expr) bool {
	p, ok := ast.As[ast.PropertyFetch](e)
	return a.localTarget(e) || ok && a.localTarget(p.Object()) || a.thisProperty(e)
}

func (a *Analyzer) unusedConstruction(n ast.New, k codex.Class, args []argument) {
	if !a.discardedConstruction(n, args) || !a.pureConstructor(k, args) || destructs(k) {
		return
	}
	a.report(named(UnusedPureResult, n.Span(), constructed(k)))
}

func (a *Analyzer) unusedDynamicConstruction(n ast.New, k codex.Class, args []argument) {
	_, hasCtor := k.Method(token.TextConstructor)
	if !a.discardedConstruction(n, args) || !a.sideEffectFree(n.Class().Node(), nil) || !hasCtor && k.Decl().Flags()&symbols.Final == 0 || !a.pureConstructor(k, args) || destructs(k) {
		return
	}
	a.report(named(UnusedPureResult, n.Span(), constructed(k)))
}

func constructed(k codex.Class) string {
	if _, _, anonymous := codex.ParseAnonymousClassName(k.Name()); anonymous {
		return anonymousConstruction
	}
	return k.Name()
}

func (a *Analyzer) discardedConstruction(n ast.New, args []argument) bool {
	return n.ID() == a.flow.statement && a.throwingCall != n.ID() && a.enabled.has(UnusedPureResult) && a.sideEffectFree(n.Args().Node(), args)
}

func (a *Analyzer) pureConstructor(k codex.Class, args []argument) bool {
	ctor, ok := k.Method(token.TextConstructor)
	if !ok {
		return true
	}
	m := ctor.Member()
	return a.pureCall(m, args) && m.Doc()&codex.Impure == 0 && m.NumAssertions() == 0 && !declaresThrows(m)
}

func (a *Analyzer) receiverMethods(kind CallKind, object types.Type, name string) (nullable, resolved bool) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	found := len(a.targetBuf)
	for _, atom := range a.typeBuf[mark:] {
		if atom.Kind() == types.KindNull {
			nullable = true
			continue
		}
		if atom.Kind() != types.KindNamed {
			return nullable, false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return nullable, false
		}
		look, ok := k.Method(name)
		if !ok {
			return nullable, false
		}
		a.targetBuf = append(a.targetBuf, declared{member: look.Member(), look: look, class: k, receiver: atom, name: name, kind: kind, ok: true})
	}
	return nullable, len(a.targetBuf) > found
}

func (a *Analyzer) purePerReceiver(methods []declared, args []argument) bool {
	for _, d := range methods {
		if !a.pureCall(d.member, args) {
			return false
		}
	}
	return true
}

const conditionallyPure = codex.PureUnlessCallableIsImpure | codex.PureUnlessParameterPassed

func (a *Analyzer) pureCall(m codex.Member, args []argument) bool {
	if m.Doc()&codex.Pure != 0 {
		return a.filtersPurely(m, args)
	}
	if !conditional(m) {
		return false
	}
	for i, arg := range args {
		p, ok := memberParam(m, i, arg.name)
		switch {
		case arg.unpack:
			return false
		case !ok:
		case p.Doc()&codex.PureUnlessParameterPassed != 0:
			return false
		case p.Doc()&codex.PureUnlessCallableIsImpure != 0 && !a.allOf(arg.typ, a.pureCallback):
			return false
		}
	}
	return true
}

func (a *Analyzer) pureCalled(e ast.Expr, d declared, args []argument) {
	if !d.ok {
		return
	}
	if impurity := a.callImpurity(d.member, args); impurity&effectful == 0 {
		a.pureCallee = pureCall{id: e.ID(), impurity: impurity}
	}
}

func (a *Analyzer) callImpurity(m codex.Member, args []argument) impurity {
	switch {
	case a.pureCall(m, args):
		if m.Stated()&codex.WeaklyPure != 0 {
			return leavesError
		}
		return effectless
	case m.Doc()&(codex.ReadsStateOnly|codex.Impure) == codex.ReadsStateOnly:
		return readsState
	}
	return effectful
}

func (a *Analyzer) callEffect(e ast.Expr, t types.Type, s *scope) types.Type {
	if a.pureCallee.id != e.ID() {
		a.impurity |= effectful
		if a.checksResources {
			s.forgetWhere(checksResource)
		}
	} else {
		a.impurity |= a.pureCallee.impurity
	}
	a.pureCallee = pureCall{}
	return t
}

func (a *Analyzer) impureSyntax(params ast.Nodes[ast.Param], body ast.Node) bool {
	for _, p := range params.All() {
		if p.ByRef() {
			return true
		}
	}
	impure := false
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl, ast.KindClassDecl:
			return false
		case ast.KindEcho, ast.KindInlineHTML, ast.KindGlobal, ast.KindStatic, ast.KindPrint, ast.KindExit, ast.KindEval,
			ast.KindInclude, ast.KindYield, ast.KindYieldFrom, ast.KindStaticPropertyFetch:
			impure = true
		case ast.KindInterpolatedString:
			impure = impure || ast.Narrow[ast.InterpolatedString](n).Token() == token.Backtick
		case ast.KindVariable:
			impure = impure || superglobals[ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n))]
		case ast.KindAssign:
			impure = impure || writesProperty(ast.Narrow[ast.Assign](n).Target())
		case ast.KindUnary:
			u := ast.Narrow[ast.Unary](n)
			impure = impure || (u.Op() == token.Increment || u.Op() == token.Decrement) && writesProperty(u.Operand())
		case ast.KindPostfix:
			impure = impure || writesProperty(ast.Narrow[ast.Postfix](n).Operand())
		case ast.KindForeach:
			f := ast.Narrow[ast.Foreach](n)
			impure = impure || writesProperty(f.Key()) || writesProperty(f.Value())
		case ast.KindUnset:
			for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
				impure = impure || writesProperty(v)
			}
		}
		return !impure
	})
	return impure
}

func writesProperty(target ast.Expr) bool {
	if target.IsNil() {
		return false
	}
	found := false
	ast.Walk(target, func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindPropertyFetch
		return !found
	})
	return found
}

func (a *Analyzer) pureCallback(t types.Type) bool {
	if t.Kind() == types.KindNull || pureCallable(t) {
		return true
	}
	c, ok := a.knownCallee(t)
	if !ok {
		return false
	}
	pure, _ := a.purityOf(c.member, c.class)
	return pure
}

func pureCallable(t types.Type) bool { return t.Kind() == types.KindCallable && t.Pure() }

func argumentsOf(e ast.Expr) ast.Node {
	switch e.Kind() {
	case ast.KindCall:
		return ast.Narrow[ast.Call](e).Args().Node()
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](e).Args().Node()
	case ast.KindStaticCall:
		return ast.Narrow[ast.StaticCall](e).Args().Node()
	}
	return e.Node()
}

func (a *Analyzer) sideEffectFree(n ast.Node, args []argument) bool {
	free := true
	ast.Walk(n, func(c ast.Node) bool {
		switch c.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			free = free && slices.ContainsFunc(args, func(arg argument) bool { return arg.value.ID() == c.ID() && arg.typ.Pure() })
			return false
		case ast.KindNew:
			free = a.inertConstruction(ast.Narrow[ast.New](c))
		case ast.KindAssign, ast.KindPostfix, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall,
			ast.KindInclude, ast.KindEval, ast.KindExit, ast.KindThrow, ast.KindYield, ast.KindYieldFrom:
			free = false
		case ast.KindUnary:
			if op := ast.Narrow[ast.Unary](c).Op(); op == token.Increment || op == token.Decrement {
				free = false
			}
		}
		return free
	})
	return free
}

func (a *Analyzer) inertConstruction(n ast.New) bool {
	r, named := codex.ClassOf(n.Class(), a.src)
	if !named || r.Late != types.Exact {
		return false
	}
	k, ok := a.classNamed(r.Name)
	if !ok || destructs(k) {
		return false
	}
	ctor, hasCtor := k.Method(token.TextConstructor)
	return !hasCtor || ctor.Member().Doc()&codex.Pure != 0 && a.pureConstructor(k, nil)
}

func referencesCallee(e ast.Expr) bool {
	args, ok := ast.As[ast.ArgList](argumentsOf(e))
	return ok && args.RestPlaceholder()
}

func (a *Analyzer) marksNoDiscard(groups ast.Nodes[ast.AttributeGroup]) bool {
	for _, group := range groups.All() {
		for _, attr := range group.Attrs().All() {
			if ref, ok := codex.ClassNamed(attr.Name(), a.src); ok && isNoDiscard(lexer.TrimLeadingSeparator(ref.Name)) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) discardedCallable(c ast.Call, callable types.Type) {
	if c.ID() == a.flow.statement && a.allOf(callable, types.Type.NoDiscard) {
		a.report(named(DiscardedResult, c.Span(), callable.Describe()))
	}
}

func (a *Analyzer) namesPureFunction(t types.Type, args []argument) bool {
	if !a.functionName(t) {
		return false
	}
	fn, ok := a.functionSeen(t.Literal())
	return ok && a.pureCall(fn, args) && onlyReturns(fn)
}

func (a *Analyzer) inertReference(e ast.Expr) bool {
	callee := calledOn(e)
	return isLambda(callee) || a.sideEffectFree(callee.Node(), nil)
}

func (a *Analyzer) unusedReference(e ast.Expr, closure types.Type) {
	if !referencesCallee(e) || !a.allOf(closure, types.Type.HasSignature) || callsValue(e) || !a.inertReference(e) {
		return
	}
	a.report(named(UnusedPureResult, e.Span(), e.Span().Text(a.src.Text)))
}

func (a *Analyzer) unusedValueReference(c ast.Call, callable types.Type) {
	if c.ID() != a.flow.statement || a.anyOf(callable, func(atom types.Type) bool { return a.callability(atom) == types.AlwaysFalsy }) || !a.inertReference(c.Expr()) {
		return
	}
	a.report(named(UnusedExpression, c.Span(), msgUnusedExpression))
}

func callsValue(e ast.Expr) bool {
	c, ok := ast.As[ast.Call](e)
	return ok && c.Callee().Kind() != ast.KindConstFetch
}

func calledOn(e ast.Expr) ast.Expr {
	switch e.Kind() {
	case ast.KindCall:
		return ast.Narrow[ast.Call](e).Callee()
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](e).Object()
	}
	return ast.Narrow[ast.StaticCall](e).Class()
}

func (a *Analyzer) resultUse(e ast.Expr, d declared) {
	if referencesCallee(e) {
		return
	}
	noDiscard := d.member.Doc()&codex.NoDiscard != 0
	switch {
	case noDiscard && e.ID() == a.flow.statement:
		a.report(named(DiscardedResult, e.Span(), d.name))
	case !noDiscard && e.ID() == a.flow.voided:
		a.report(named(UselessVoidCast, e.Span(), d.name))
	}
}

func (a *Analyzer) scopeBoundClosure(fn codex.Member, c ast.Call) {
	args := c.Args()
	since := token.PHP86
	if args.Args().Len() == 0 {
		since = token.PHP81
	}
	if a.cb.Version() >= since && args.CreatesClosure() && namedIn(scopeBoundFunctions[:], fn.Name()) {
		a.breach(ForbiddenDynamicCall, c.Span(), msgScopeBoundClosure, fn.Name())
	}
}

func (a *Analyzer) noDiscardTarget(m codex.Member, returns ast.Type, target subject) {
	if m.Doc()&codex.NoDiscard == 0 || returns.IsNil() {
		return
	}
	switch m.Native().Kind() {
	case types.KindVoid, types.KindNever:
		a.report(named(InvalidNoDiscard, returns.Span(), target.String()))
	}
}
