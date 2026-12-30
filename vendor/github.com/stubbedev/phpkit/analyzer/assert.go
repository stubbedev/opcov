package analyzer

import (
	"iter"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type asserting struct {
	declared declared
	// tags is the declaration that has the assertions, which the called one may override.
	tags    codex.Member
	look    codex.Lookup
	asserts bool
	guarded bool
	held    bool
	specs   noted
}

type assertingCalls struct {
	places map[ast.NodeID]uint32
	calls  []asserting
}

func newAssertingCalls() assertingCalls {
	return assertingCalls{places: map[ast.NodeID]uint32{}}
}

func (c *assertingCalls) at(n ast.NodeID) (asserting, bool) {
	i, ok := c.places[n]
	if !ok {
		return asserting{}, false
	}
	return c.calls[i], true
}

func (c *assertingCalls) put(n ast.NodeID, call asserting) {
	if i, ok := c.places[n]; ok {
		c.calls[i] = call
		return
	}
	c.places[n] = uint32(len(c.calls))
	c.calls = append(c.calls, call)
}

func (c *assertingCalls) clear() {
	clear(c.places)
	c.calls = c.calls[:0]
}

type noted [2]uint32

func (n noted) empty() bool { return n[0] == n[1] }

func note[E Targeted](h *hooks, t *targets[E], list *[]E, d declared) noted {
	from := uint32(len(*list))
	if t.hooked(d.kind) {
		*list = t.appendCalled(*list, d.kind, d.class, h.lowered(d.name))
	}
	return noted{from, uint32(len(*list))}
}

func (a *Analyzer) noteCall(e ast.Expr, d declared) {
	if !d.ok {
		return
	}
	a.resultUse(e, d)
	h := &a.hooks
	tags, look := d.member, d.look
	if tags.NumAssertions() == 0 && d.kind != FunctionCall && look != (codex.Lookup{}) && !constructor(tags) {
		look = look.Asserting()
		tags = look.Member()
	}
	asserts := tags.NumAssertions() > 0
	specs, guards := note(h, &h.specifiers, &h.noted, d), note(h, &h.guards, &h.guarding, d)
	h.guarding = h.guarding[:guards[0]]
	if !asserts && specs.empty() && guards.empty() {
		return
	}
	a.asserting.put(e.ID(), asserting{declared: d, tags: tags, look: look, asserts: asserts, guarded: !guards.empty(), specs: specs})
}

type callSite struct {
	args   ast.ArgList
	object ast.Expr
}

func callSiteOf(e ast.Expr) callSite {
	switch e.Kind() {
	case ast.KindCall:
		return callSite{args: ast.Narrow[ast.Call](e).Args()}
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		return callSite{args: m.Args(), object: m.Object()}
	case ast.KindStaticCall:
		return callSite{args: ast.Narrow[ast.StaticCall](e).Args()}
	}
	return callSite{}
}

func (a *Analyzer) target(site callSite, n Narrowing, s *scope) ast.Expr {
	if n.Link > 0 {
		e, ok := a.linkedCall(site.object, n.Link, s)
		if !ok {
			return ast.Expr{}
		}
		site = callSiteOf(e)
	}
	if n.Arg == Receiver {
		return site.object
	}
	if n.Arg < 0 || n.Arg >= site.args.Args().Len() {
		return ast.Expr{}
	}
	return site.args.Args().At(n.Arg).Value()
}

func (a *Analyzer) linkedCall(object ast.Expr, k int, s *scope) (ast.Expr, bool) {
	e := a.held(object, s)
	for ; k > 1 && !e.IsNil() && e.Kind() == ast.KindMethodCall; k-- {
		e = a.held(ast.Narrow[ast.MethodCall](e).Object(), s)
	}
	if k > 1 || e.IsNil() || !isCall(e) {
		return ast.Expr{}, false
	}
	return e, true
}

func isCall(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return true
	}
	return false
}

func (a *Analyzer) held(e ast.Expr, s *scope) ast.Expr {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return e
	}
	if held, ok := s.get(ast.VariableName(a.src.Text, v)); ok && !held.origin.IsNil() {
		return held.origin
	}
	return e
}

// mostHeldThrough is how many variables one after the other are followed to the call that the first
// was assigned from.
const mostHeldThrough = 32

// heldThrough tells whether the call that a variable is assigned leads back to it through what
// others were assigned, or through too many of them to follow.
func (a *Analyzer) heldThrough(origin ast.Expr, name string, s *scope) bool {
	e := origin
	for range mostHeldThrough {
		for e.Kind() == ast.KindMethodCall {
			e = ast.Narrow[ast.MethodCall](e).Object()
		}
		v, ok := ast.As[ast.Variable](e)
		if !ok {
			return false
		}
		root := ast.VariableName(a.src.Text, v)
		if root == name {
			return true
		}
		held, ok := s.get(root)
		if !ok || held.origin.IsNil() {
			return false
		}
		e = held.origin
	}
	return true
}

func (a *Analyzer) linkOf(object ast.Expr, k int, s *scope) (Link, bool) {
	e, ok := a.linkedCall(object, k, s)
	if !ok {
		return Link{}, false
	}
	probe := a.clone(s)
	a.quiet++
	defer func() {
		a.quiet--
		a.release(probe)
	}()
	l, ok := a.linkCallee(e, probe)
	if !ok {
		return Link{}, false
	}
	mark := len(a.hooks.linked)
	for _, arg := range callSiteOf(e).args.Args().All() {
		a.hooks.linked = append(a.hooks.linked, a.expr(arg.Value(), probe))
	}
	l.Args = a.hooks.linked[mark:len(a.hooks.linked):len(a.hooks.linked)]
	return l, true
}

func (a *Analyzer) linkCallee(e ast.Expr, s *scope) (Link, bool) {
	switch e.Kind() {
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		name, ok := codex.MemberName(m.Name(), a.src.Text)
		if !ok {
			return Link{}, false
		}
		d := a.methodDeclared(MethodCall, a.expr(m.Object(), s), name, m.Span())
		if d.class == (codex.Class{}) {
			return Link{}, false
		}
		return Link{Kind: MethodCall, Callee: d.callee()}, true
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](e)
		target, ok := a.class(c.Class(), s)
		name, named := codex.MemberName(c.Name(), a.src.Text)
		if !ok || !named {
			return Link{}, false
		}
		return Link{Kind: StaticCall, Callee: Callee{Class: target.class.Name(), Name: name}}, true
	}
	fetch, ok := ast.As[ast.ConstFetch](ast.Narrow[ast.Call](e).Callee())
	if !ok {
		return Link{}, false
	}
	fn, _, found := a.function(fetch.Name())
	if !found {
		return Link{}, false
	}
	return Link{Kind: FunctionCall, Callee: Callee{Name: fn.Name()}}, true
}

// asserts tells whether a statement may say something of the variables it leaves.
func (a *Analyzer) asserts(e ast.Expr) bool {
	if b, ok := ast.As[ast.Binary](e); ok && (b.Op() == token.BooleanOr || b.Op() == token.Or) {
		return a.asserts(b.Left()) || a.asserts(b.Right())
	}
	_, known := a.asserting.at(e.ID())
	_, tested := a.assertedTest(e)
	return known || tested
}

func (a *Analyzer) assertedBy(e ast.Expr, s *scope) {
	if b, ok := ast.As[ast.Binary](e); ok && (b.Op() == token.BooleanOr || b.Op() == token.Or) {
		a.assertedBy(b.Left(), s)
		a.assertedBy(b.Right(), s)
		return
	}
	a.applyAssertions(e, s, codex.Asserts)
}

func (a *Analyzer) assertedTest(e ast.Expr) (ast.Expr, bool) {
	name, args, ok := a.calledFunction(e)
	if !ok || name != token.TextAssert || args.Args().Len() == 0 {
		return ast.Expr{}, false
	}
	return args.Args().At(0).Value(), true
}

func (a *Analyzer) applyAssertions(e ast.Expr, s *scope, want codex.AssertKind) {
	a.withCallTypes(e, s, func(call asserting, site callSite, argTypes []types.Type, receiver types.Type) {
		told := (!call.specs.empty() || call.guarded) && a.specify(call, site, argTypes, receiver, s, want)
		if call.asserts && !told {
			a.assertions(call, site, argTypes, s, want)
		}
	})
}

func (a *Analyzer) applyDeclaredAssertions(e ast.Expr, s *scope, want codex.AssertKind) {
	if call, ok := a.asserting.at(e.ID()); !ok || !call.asserts {
		return
	}
	a.withCallTypes(e, s, func(call asserting, site callSite, argTypes []types.Type, _ types.Type) {
		a.assertions(call, site, argTypes, s, want)
	})
}

func (a *Analyzer) withCallTypes(e ast.Expr, s *scope, apply func(call asserting, site callSite, argTypes []types.Type, receiver types.Type)) {
	call, ok := a.asserting.at(e.ID())
	if !ok {
		return
	}
	site := callSiteOf(e)
	probe := a.clone(s)
	a.quiet++
	mark := len(a.typeBuf)
	for _, arg := range site.args.Args().All() {
		a.typeBuf = append(a.typeBuf, a.expr(arg.Value(), probe))
	}
	for _, param := range a.passedOn(site.args) {
		a.typeBuf = append(a.typeBuf, a.quietly(param.Var().Expr(), probe).typ)
	}
	var receiver types.Type
	if !site.object.IsNil() {
		receiver = a.expr(site.object, probe)
	}
	a.quiet--
	a.release(probe)
	apply(call, site, a.typeBuf[mark:len(a.typeBuf):len(a.typeBuf)], receiver)
	a.typeBuf = a.typeBuf[:mark]
}

// passedOn gives the parameters that the last argument of a call, ...func_get_args(), passes on
// with what they hold: up to the first one that the caller may have left out.
func (a *Analyzer) passedOn(args ast.ArgList) []ast.Param {
	n := args.Args().Len()
	if n == 0 || a.inClosure() || !args.Args().At(n-1).Unpack() {
		return nil
	}
	if name, _, ok := a.calledFunction(args.Args().At(n - 1).Value()); !ok || name != token.TextFuncGetArgs {
		return nil
	}
	params := make([]ast.Param, 0, a.fn.head.params.Len())
	for _, p := range a.fn.head.params.All() {
		if !p.Default().IsNil() || p.Variadic() {
			break
		}
		params = append(params, p)
	}
	return params
}

func (a *Analyzer) assertions(call asserting, site callSite, argTypes []types.Type, s *scope, want codex.AssertKind) {
	mark := len(a.flow.asserted)
	for _, target := range a.asserted(call, site, argTypes, want) {
		r := assertedRefinement(target.typ, target.negated)
		if a.excludesNull(r) {
			a.nullsafeReached(target.arg, s, r)
		}
		a.refine(target.arg, s, r)
	}
	a.flow.asserted = a.flow.asserted[:mark]
	a.memberAssertions(call, site, argTypes, s, want)
}

func assertedRefinement(t types.Type, negated bool) refinement {
	if negated {
		return refinement{removed: t}
	}
	return refinement{to: t}
}

func (a *Analyzer) excludesNull(r refinement) bool {
	null := a.arena.Null()
	if !r.removed.IsNil() {
		return a.check.Contains(r.removed, null)
	}
	return a.check.Disjoint(r.to, null)
}

func memberTarget(assertion codex.Assertion) bool {
	return assertion.Member() != token.TextNone || assertion.Target() == token.TextThis
}

func (a *Analyzer) applying(m codex.Member, assertion codex.Assertion, want codex.AssertKind) (negated, applies bool) {
	if assertion.Kind() == want {
		return assertion.Negated(), true
	}
	if !a.implies(assertion, want) {
		return false, false
	}
	alone := 0
	for n := range m.NumAssertions() {
		if a.implies(m.Assertion(n), want) {
			alone++
		}
	}
	return !assertion.Negated(), alone == 1
}

func (a *Analyzer) implies(assertion codex.Assertion, want codex.AssertKind) bool {
	return opposite(assertion.Kind(), want) && (!assertion.Equality() || a.features&FeatureFollowResources != 0 && assertion.Type().Kind() == types.KindResource)
}

func (a *Analyzer) memberAssertions(call asserting, site callSite, argTypes []types.Type, s *scope, want codex.AssertKind) {
	for target := range a.memberTargets(call, site, argTypes, want) {
		r := assertedRefinement(target.typ, target.negated)
		if target.member.name == token.TextNone {
			a.refine(target.arg, s, r)
			continue
		}
		a.refineMember(target.arg, target.member, s, r)
	}
}

func (a *Analyzer) memberTargets(call asserting, site callSite, argTypes []types.Type, want codex.AssertKind) iter.Seq[assertedArg] {
	return func(yield func(assertedArg) bool) {
		m := call.tags
		mark := len(a.pairs)
		defer func() { a.pairs = a.pairs[:mark] }()
		var given assertionArguments
		for n := range m.NumAssertions() {
			assertion := m.Assertion(n)
			negated, applies := a.applying(m, assertion, want)
			if !applies || !memberTarget(assertion) {
				continue
			}
			if given.c.params == nil {
				given = a.assertionArguments(call, site, argTypes)
			}
			object := site.object
			if assertion.Target() != token.TextThis {
				object = given.argumentFor(call.parameter(assertion.Target()))
			}
			if object.IsNil() {
				continue
			}
			target := a.assertedType(call, assertion, given)
			target.arg, target.negated = object, negated
			target.member = access{kind: propertyAccess, name: assertion.Member(), at: object.Span()}
			if assertion.Call() {
				target.member.kind = methodAccess
			}
			if !yield(target) {
				return
			}
		}
	}
}

// parameter gives the name that a parameter of the declaration with the assertions has in the
// called one.
func (c asserting) parameter(asserted string) string {
	if c.tags == c.declared.member {
		return asserted
	}
	if at, ok := paramPosition(c.tags, asserted); ok && at < c.declared.member.NumParams() {
		return c.declared.member.Param(at).Name()
	}
	return token.TextNone
}

func (a *Analyzer) assertedType(call asserting, assertion codex.Assertion, given assertionArguments) assertedArg {
	declared, unresolved := assertion.Type(), false
	if d := call.declared; d.kind != FunctionCall && types.HasTemplate(declared) {
		declared = call.look.InClass(a.arena, declared)
		unresolved = d.class.Decl().NumTemplates() > 0 && ownPart(d.receiver, d.class).Len() == 0
	}
	return assertedArg{typ: a.expand(a.resolvedAssertion(declared, given)), kind: assertion.Kind(), equality: assertion.Equality(), unresolved: unresolved}
}

func (a *Analyzer) memberKey(base string, member access) string {
	a.keyBuf = appendMemberNamed(append(append(a.keyBuf[:0], base...), pathSeparator...), member.name)
	if member.kind == methodAccess {
		a.keyBuf = append(a.keyBuf, calledSuffix...)
	}
	return a.heldKey(token.TextNone)
}

func (a *Analyzer) heldMember(object ast.Expr, member access, s *scope) (current valued, narrowed bool) {
	if base, ok := a.objectPath(object); ok {
		if i := s.find(a.memberKey(base, member)); i >= 0 && !s.vars.at(i).typ.IsNil() {
			return s.vars.at(i).valued, true
		}
	}
	if member.name == token.TextNone {
		return a.quietly(object, s), false
	}
	return a.accessed(object, member, s), false
}

func (a *Analyzer) refineMember(object ast.Expr, member access, s *scope, r refinement) {
	base, ok := a.objectPath(object)
	if !ok {
		return
	}
	held, _ := a.heldMember(object, member, s)
	if changed := a.refined(held, r); !changed.typ.IsNil() {
		s.narrowPath(a.memberKey(base, member), changed)
	}
}

type assertedArg struct {
	arg        ast.Expr
	given      types.Type
	native     types.Type
	typ        types.Type
	kind       codex.AssertKind
	member     access
	negated    bool
	equality   bool
	unresolved bool
}

type assertionArguments struct {
	c       callee
	matched []pairing
	binds   []bound
}

func (a *Analyzer) assertionArguments(call asserting, site callSite, argTypes []types.Type) assertionArguments {
	given := assertionArguments{c: callee{params: a.declaredParams(call.declared), receiver: call.declared.receiver, class: call.declared.class}}
	mark := len(a.pairs)
	pair := func(i int, name string, value ast.Expr, held int) {
		if p, ok := given.c.paramFor(i, name); ok && held < len(argTypes) {
			a.pairs = append(a.pairs, pairing{param: p, arg: argument{value: value, typ: argTypes[held]}, position: i + 1})
			a.infer(p.typ, argTypes[held], &given.binds)
		}
	}
	for i, arg := range site.args.Args().All() {
		if arg.Unpack() {
			for j, param := range a.passedOn(site.args) {
				pair(i+j, token.TextNone, param.Var().Expr(), i+j+1)
			}
			break
		}
		pair(i, a.argumentName(arg), arg.Value(), i)
	}
	given.matched = a.pairs[mark:]
	return given
}

func (g assertionArguments) argumentFor(param string) ast.Expr {
	for i := range g.matched {
		if g.matched[i].param.name == param {
			return g.matched[i].arg.value
		}
	}
	return ast.Expr{}
}

func (a *Analyzer) resolvedAssertion(asserted types.Type, given assertionArguments) types.Type {
	t := a.bind(asserted, given.binds, given.c)
	if !a.anyOf(t, isConditional) {
		return t
	}
	return a.conditionals(t, given.c, given.matched, given.binds)
}

func (a *Analyzer) asserted(call asserting, site callSite, argTypes []types.Type, want codex.AssertKind) []assertedArg {
	mark, pairMark := len(a.flow.asserted), len(a.pairs)
	defer func() { a.pairs = a.pairs[:pairMark] }()
	var given assertionArguments
	_, autoload := classExistsKinds[token.ToLowerASCII(call.declared.member.Name())]
	m := call.tags
	for n := range m.NumAssertions() {
		assertion := m.Assertion(n)
		negated, applies := a.applying(m, assertion, want)
		if !applies || memberTarget(assertion) {
			continue
		}
		if given.c.params == nil {
			given = a.assertionArguments(call, site, argTypes)
		}
		for i := range given.matched {
			matched := &given.matched[i]
			if matched.param.name != call.parameter(assertion.Target()) || autoload && (constantText(matched.arg.typ) || negated && isUnknown(matched.arg.typ)) {
				continue
			}
			if a.infersAsPsalm() && assertion.Type().Kind() == types.KindString && assertion.Equality() && isUnknown(matched.arg.typ) && a.cb.Builtin(m.File()) {
				continue
			}
			target := a.assertedType(call, assertion, given)
			target.arg, target.given, target.native, target.negated = matched.arg.value, matched.arg.typ, matched.param.native, negated
			a.flow.asserted = append(a.flow.asserted, target)
		}
	}
	return a.flow.asserted[mark:len(a.flow.asserted):len(a.flow.asserted)]
}

func opposite(x, y codex.AssertKind) bool {
	return x == codex.AssertsIfTrue && y == codex.AssertsIfFalse || x == codex.AssertsIfFalse && y == codex.AssertsIfTrue
}

// specify narrows by what the extensions know, and tells whether they know
// anything: that stands for what the tags of the method say.
func (a *Analyzer) specify(call asserting, site callSite, argTypes []types.Type, receiver types.Type, s *scope, want codex.AssertKind) bool {
	d := call.declared
	mark := len(a.argBuf)
	for i, arg := range site.args.Args().All() {
		a.argBuf = append(a.argBuf, argument{typ: argTypes[i], name: a.argumentName(arg), unpack: arg.Unpack(), span: arg.Span()})
	}
	args := a.argBuf[mark:len(a.argBuf):len(a.argBuf)]
	defer a.dropArguments(args)
	defer a.leaveCall(a.enterCall(site.object, s))
	c := a.hookCall(Call{Kind: d.kind, Callee: d.callee(), Receiver: receiver}, args, d.at)
	defer a.dropCall(c)
	told := false
	apply := func(e TypeSpecifyingExtension) {
		for _, n := range e.Specify(c, want) {
			target := a.target(site, n, s)
			if target.IsNil() {
				continue
			}
			told = true
			if n.Negated {
				a.refine(target, s, refinement{removed: n.Type})
			} else {
				a.refine(target, s, refinement{to: n.Type})
			}
		}
	}
	for _, e := range a.hooks.noted[call.specs[0]:call.specs[1]] {
		apply(e)
	}
	if !call.guarded {
		return told
	}
	h := &a.hooks
	guards := note(h, &h.guards, &h.guarding, d)
	defer func() { h.guarding = h.guarding[:guards[0]] }()
	var buf [foldBuffer]byte
	for _, e := range h.guarding[guards[0]:guards[1]] {
		for _, g := range e.Guards(c, want) {
			s.narrowPath(string(appendGuardKey(buf[:0], g)), valued{})
		}
	}
	return told
}
