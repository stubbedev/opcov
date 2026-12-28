package analyzer

import (
	"math/bits"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type closureSite struct {
	name      string
	marked    uint32
	recursive bool
	resolved  bool
	span      ast.Span
	params    []types.Type
	captures  []written
}

const (
	closureOwner   = token.TextFunction
	maxClosureArgs = 32
)

func (s *closureSite) arity() int { return bits.Len32(s.marked) }

type closureSites struct {
	a       *Analyzer
	sites   []closureSite
	written []string
	called  []string
	byRef   []string
	open    bool
}

func (a *Analyzer) closureSites(body ast.Block) []closureSite {
	if a.features&FeatureClosureSignaturesFromUsages == 0 {
		return nil
	}
	c := closureSites{a: a}
	ast.Walk(body.Node(), c.visit)
	if len(c.sites) == 0 || !c.closed(body) {
		return nil
	}
	for i := range c.sites {
		if site := &c.sites[i]; !c.calledOnly(site.name) {
			site.captures = nil
		}
	}
	return slices.DeleteFunc(c.sites, func(site closureSite) bool { return site.arity() == 0 && len(site.captures) == 0 })
}

func (c *closureSites) calledOnly(name string) bool {
	first := slices.Index(c.written, name)
	return first >= 0 && !slices.Contains(c.written[first+1:], name) && slices.Contains(c.called, name)
}

func (c *closureSites) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindExprStmt:
		if as, ok := ast.As[ast.Assign](ast.Narrow[ast.ExprStmt](n).Expr()); ok {
			c.assigned(as)
		}
	case ast.KindForeach:
		c.hold(ast.Narrow[ast.Foreach](n).Subject(), token.TextNone)
	case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	}
	return !isDeclaration(n)
}

func (c *closureSites) assigned(as ast.Assign) {
	v, variable := ast.As[ast.Variable](as.Target())
	switch {
	case as.ByRef() || as.Op() != token.Equals && (as.Op() != token.CoalesceEqual || !variable):
	case variable:
		c.hold(as.Value(), ast.VariableName(c.a.src.Text, v))
	default:
		c.hold(as.Value(), token.TextNone)
	}
}

func (c *closureSites) hold(value ast.Expr, self string) {
	switch value.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		c.site(value, self)
	case ast.KindAssign:
		c.assigned(ast.Narrow[ast.Assign](value))
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](value).Items().All() {
			if !item.IsNil() {
				c.hold(item.Value(), token.TextNone)
			}
		}
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		if !t.Then().IsNil() {
			c.hold(t.Then(), token.TextNone)
		}
		c.hold(t.Else(), token.TextNone)
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](value).Arms().All() {
			c.hold(arm.Body(), token.TextNone)
		}
	case ast.KindCast:
		c.hold(ast.Narrow[ast.Cast](value).Operand(), token.TextNone)
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](value); b.Op() == token.Coalesce {
			c.hold(b.Left(), token.TextNone)
			c.hold(b.Right(), token.TextNone)
		}
	}
}

func (c *closureSites) site(value ast.Expr, self string) {
	params := lambdaParams(value)
	site := closureSite{name: self, span: value.Span()}
	for i, p := range params.All() {
		if i < maxClosureArgs && p.Type().IsNil() && !p.ByRef() && !p.Variadic() {
			site.marked |= 1 << i
		}
	}
	if closure, ok := ast.As[ast.Closure](value); ok && self != token.TextNone {
		for _, use := range closure.Uses().All() {
			name := ast.VariableName(c.a.src.Text, use.Var())
			switch {
			case !use.ByRef():
			case name == self:
				site.recursive = true
			default:
				site.captures = append(site.captures, written{variable: name})
			}
		}
	}
	if site.arity() == 0 && len(site.captures) == 0 {
		return
	}
	c.sites = append(c.sites, site)
}

func (c *closureSites) closed(body ast.Block) bool {
	c.referenced(c.a.fn.head.params)
	c.captured(c.a.fn.head.uses)
	ast.Walk(body.Node(), c.scan)
	return !c.open && !slices.ContainsFunc(c.written, func(name string) bool { return slices.Contains(c.byRef, name) })
}

func (c *closureSites) referenced(params ast.Nodes[ast.Param]) {
	for _, p := range params.All() {
		if p.ByRef() {
			c.byRef = append(c.byRef, ast.VariableName(c.a.src.Text, p.Var()))
		}
	}
}

func (c *closureSites) captured(uses ast.Nodes[ast.ClosureUse]) {
	for _, use := range uses.All() {
		if use.ByRef() {
			c.byRef = append(c.byRef, ast.VariableName(c.a.src.Text, use.Var()))
		}
	}
}

func (c *closureSites) scan(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindInclude, ast.KindEval, ast.KindGlobal:
		c.open = true
	case ast.KindVariable:
		c.open = c.open || ast.VariableName(c.a.src.Text, ast.Narrow[ast.Variable](n)) == token.TextGlobals
	case ast.KindCall:
		call := ast.Narrow[ast.Call](n)
		if v, ok := ast.As[ast.Variable](call.Callee()); ok {
			c.called = append(c.called, ast.VariableName(c.a.src.Text, v))
		}
		c.open = c.open || c.a.callsNamed(call, functionCompact) || c.a.callsNamed(call, token.TextExtract) || c.a.callsNamed(call, functionGetDefinedVars)
	case ast.KindClosure, ast.KindArrowFunction:
		params := lambdaParams(ast.Narrow[ast.Expr](n))
		c.referenced(params)
	case ast.KindAssign:
		c.target(ast.Narrow[ast.Assign](n).Target())
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		c.target(loop.Key())
		c.target(loop.Value())
	case ast.KindFunctionDecl:
		return false
	}
	return !c.open && !isDeclaration(n)
}

func (c *closureSites) target(e ast.Expr) {
	switch e.Kind() {
	case ast.KindVariable:
		c.written = append(c.written, ast.VariableName(c.a.src.Text, ast.Narrow[ast.Variable](e)))
	case ast.KindArrayDimFetch:
		c.target(ast.Narrow[ast.ArrayDimFetch](e).Array())
	case ast.KindArray:
		c.targets(ast.Narrow[ast.Array](e).Items())
	case ast.KindList:
		c.targets(ast.Narrow[ast.List](e).Items())
	}
}

func (c *closureSites) targets(items ast.Nodes[ast.ArrayItem]) {
	for _, item := range items.All() {
		if !item.IsNil() {
			c.target(item.Value())
		}
	}
}

func lambdaParams(e ast.Expr) ast.Nodes[ast.Param] {
	switch e.Kind() {
	case ast.KindClosure:
		return ast.Narrow[ast.Closure](e).Params()
	case ast.KindArrowFunction:
		return ast.Narrow[ast.ArrowFunction](e).Params()
	}
	return ast.Nodes[ast.Param]{}
}

func (a *Analyzer) inferClosures(body ast.Block, s *scope, sites []closureSite) []closureSite {
	defer a.observing()()
	for i := range sites {
		sites[i].params = make([]types.Type, sites[i].arity())
	}
	f, inferring := a.fn, a.inferring
	a.fn.closures, a.inferring = sites, sites
	pass := a.clone(s)
	a.walkBody(body, pass)
	a.release(pass)
	a.fn, a.inferring = f, inferring
	for i := range sites {
		sites[i].resolved = true
	}
	return sites
}

func (a *Analyzer) observesClosures() bool { return len(a.inferring) > 0 && !a.inferring[0].resolved }

func (a *Analyzer) closureMarker(site *closureSite, i int) types.Type {
	if site == nil || i >= site.arity() || site.marked&(1<<i) == 0 {
		return types.Type{}
	}
	return a.arena.Template(strconv.Itoa(int(site.span.Start)), closureOwner, types.Type{})
}

func isClosureMarker(t types.Type) bool {
	return t.Kind() == types.KindTemplate && t.Owner() == closureOwner
}

func holdsClosureMarker(t types.Type) bool {
	if t.IsNil() || !types.HasTemplate(t) {
		return false
	}
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || isClosureMarker(atom)
		return !found
	})
	return found
}

func (a *Analyzer) markedClosure(t types.Type) *closureSite {
	if t.Kind() != types.KindCallable || !t.HasSignature() {
		return nil
	}
	for i := range t.Len() {
		param := t.At(i).ParamType()
		if !isClosureMarker(param) {
			continue
		}
		at, err := strconv.ParseUint(param.Name(), 10, 32)
		if err != nil {
			panic(err)
		}
		for j := range a.inferring {
			if a.inferring[j].span.Start == uint32(at) {
				return &a.inferring[j]
			}
		}
	}
	return nil
}

func (a *Analyzer) holdsClosure(t types.Type) bool {
	if t.IsNil() || !types.HasTemplate(t) {
		return false
	}
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || a.markedClosure(atom) != nil
		return !found
	})
	return found
}

func (a *Analyzer) releaseClosures(t types.Type) {
	if t.IsNil() || !types.HasTemplate(t) {
		return
	}
	t.Walk(func(atom types.Type) bool {
		if site := a.markedClosure(atom); site != nil {
			a.observe(site, nil)
		}
		return true
	})
}

func (a *Analyzer) sendClosures(declared, given types.Type) {
	switch {
	case !a.holdsClosure(given):
		return
	case a.anyOf(given, func(atom types.Type) bool {
		return callableKind(atom) && a.markedClosure(atom) == nil || plainClosure(atom)
	}):
		a.releaseClosures(given)
		return
	}
	for atom := range given.Atoms() {
		site := a.markedClosure(atom)
		switch {
		case site != nil:
			params, _ := a.sentSignature(declared)
			a.observe(site, params)
		case isArray(atom) || atom.Kind() == types.KindIterable:
			_, value := a.keyValue(atom)
			a.sendClosures(a.sentValue(declared), value)
		default:
			a.releaseClosures(atom)
		}
	}
}

func (a *Analyzer) storeClosures(target ast.Expr, value types.Type, s *scope) {
	if !a.holdsClosure(value) {
		return
	}
	if isPropertyFetch(target) {
		a.sendClosures(a.targetPropertyType(target, s), value)
		return
	}
	if target.Kind() != ast.KindArrayDimFetch {
		return
	}
	v, ok := dimRoot(target)
	if ok {
		held, found := s.get(ast.VariableName(a.src.Text, v))
		ok = !found || a.allOf(held.typ, func(atom types.Type) bool { return isArray(atom) || isNull(atom) })
	}
	if !ok {
		a.releaseClosures(value)
	}
}

func (a *Analyzer) invoked(callee types.Type, args []argument) {
	if !a.observesClosures() || !a.holdsClosure(callee) {
		return
	}
	absorbed := a.anyOf(callee, func(atom types.Type) bool { return a.markedClosure(atom) == nil })
	for atom := range callee.Atoms() {
		site := a.markedClosure(atom)
		if site == nil || absorbed {
			a.releaseClosures(atom)
			continue
		}
		a.observe(site, a.passedParams(atom, args))
	}
}

func (a *Analyzer) passedParams(closure types.Type, args []argument) []types.Type {
	params := make([]types.Type, closure.Len())
	for i, arg := range args {
		if arg.unpack {
			break
		}
		for j := range params {
			if param := closure.At(j); arg.name == token.TextNone && i == j || arg.name != token.TextNone && param.Name() == arg.name {
				params[j] = arg.typ
			}
		}
	}
	for j := range params {
		if params[j].IsNil() && closure.At(j).Optional() {
			params[j] = a.arena.Never()
		}
	}
	return params
}

func (a *Analyzer) observeCaptures(callee ast.Expr, s *scope) {
	v, ok := ast.As[ast.Variable](callee)
	if !ok || a.pricing || !a.observesClosures() {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	for i := range a.inferring {
		site := &a.inferring[i]
		if site.name != name || site.arity() > 0 {
			continue
		}
		for j := range site.captures {
			if held, ok := s.get(site.captures[j].variable); ok {
				site.captures[j].typ = a.arena.Union(site.captures[j].typ, a.orMixed(held.typ))
			}
		}
	}
}

func (a *Analyzer) seedCaptures(closure ast.Closure, refs []written) bool {
	seeded := false
	for _, site := range a.fn.closures {
		if site.span.Start != closure.Span().Start || !site.resolved {
			continue
		}
		for _, capture := range site.captures {
			for i := range refs {
				if refs[i].variable == capture.variable && !refs[i].typ.IsNil() && !capture.typ.IsNil() {
					refs[i].valued = refs[i].learned(a.arena.Union(refs[i].typ, capture.typ))
					seeded = true
				}
			}
		}
	}
	return seeded
}

func (a *Analyzer) recursed(callee ast.Expr, args []argument) {
	v, ok := ast.As[ast.Variable](callee)
	if !ok || !a.fn.closure || !a.observesClosures() {
		return
	}
	name, body := ast.VariableName(a.src.Text, v), a.fn.body.Span()
	for i := range a.inferring {
		site := &a.inferring[i]
		if site.name != name || !site.recursive || site.span.Start > body.Start || body.End > site.span.End {
			continue
		}
		params := make([]types.Type, len(args))
		for j, arg := range args {
			params[j] = arg.typ
		}
		a.observe(site, params)
	}
}

func (a *Analyzer) sentSignature(target types.Type) ([]types.Type, types.Type) {
	var params, returns []types.Type
	for atom := range target.Atoms() {
		if atom.Kind() != types.KindCallable {
			continue
		}
		if !atom.HasSignature() {
			return nil, types.Type{}
		}
		returns = append(returns, atom.Return())
		for j := range atom.Len() {
			param := atom.At(j).ParamType()
			switch {
			case j == len(params):
				params = append(params, param)
			case holdsClosureMarker(params[j]):
				params[j] = param
			case !holdsClosureMarker(param):
				params[j] = a.arena.Union(params[j], param)
			}
		}
	}
	return params, a.arena.Union(returns...)
}

func (a *Analyzer) observe(site *closureSite, params []types.Type) {
	if a.pricing {
		return
	}
	for j := range site.arity() {
		if site.marked&(1<<j) == 0 {
			continue
		}
		t := a.arena.Mixed(types.MixedAny)
		if j < len(params) && !holdsClosureMarker(params[j]) {
			t = a.orMixed(params[j])
		}
		site.params[j] = a.joined(site.params[j], t)
	}
}

func (a *Analyzer) usageParams(lambda ast.Expr, params ast.Nodes[ast.Param]) {
	for i := range a.fn.closures {
		site := &a.fn.closures[i]
		switch {
		case site.span.Start != lambda.Span().Start || site.arity() == 0:
		case site.resolved:
			a.closureParams = a.withDefaults(site.params, params)
		default:
			a.closureSite = site
		}
	}
	for _, sent := range a.sends {
		if sent.lambda == lambda.ID() {
			a.closureParams, a.closureReturn, a.closureSite = sent.params, sent.returns, nil
		}
	}
}

func (a *Analyzer) withDefaults(sent []types.Type, params ast.Nodes[ast.Param]) []types.Type {
	var joined []types.Type
	for i, p := range params.All() {
		if i >= len(sent) || p.Default().IsNil() || sent[i].IsNil() {
			continue
		}
		if joined == nil {
			joined = slices.Clone(sent)
		}
		empty := a.fresh()
		a.quiet++
		joined[i] = a.arena.Union(sent[i], a.orMixed(a.expr(p.Default(), empty)))
		a.quiet--
		a.release(empty)
	}
	if joined == nil {
		return sent
	}
	return joined
}

type lambdaSend struct {
	lambda  ast.NodeID
	params  []types.Type
	returns types.Type
}

func (a *Analyzer) sendExpr(value ast.Expr, s *scope, target func() types.Type) types.Type {
	if a.features&FeatureClosureSignaturesFromUsages == 0 {
		return a.expr(value, s)
	}
	mark := len(a.sends)
	a.send(value, target, 0)
	t := a.expr(value, s)
	a.sends = a.sends[:mark]
	if a.observesClosures() && a.holdsClosure(t) {
		a.sendClosures(target(), t)
	}
	return t
}

func (a *Analyzer) send(value ast.Expr, target func() types.Type, nested int) {
	switch value.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		sent := target()
		for range nested {
			sent = a.sentValue(sent)
		}
		params, returns := a.sentSignature(sent)
		declared := lambdaParams(value)
		params = a.withDefaults(params, declared)
		a.sends = append(a.sends, lambdaSend{value.ID(), params, returns})
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](value).Items().All() {
			if !item.IsNil() && !item.Unpack() {
				a.send(item.Value(), target, nested+1)
			}
		}
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		if !t.Then().IsNil() {
			a.send(t.Then(), target, nested)
		}
		a.send(t.Else(), target, nested)
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](value).Arms().All() {
			a.send(arm.Body(), target, nested)
		}
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](value); as.Op() == token.Equals {
			a.send(as.Value(), target, nested)
		}
	}
}

func (a *Analyzer) sentValue(container types.Type) types.Type {
	if container.IsNil() || !a.allOf(container, a.iterable) {
		return types.Type{}
	}
	_, value := a.keyValue(container)
	return value
}

func (a *Analyzer) sentToReturn() types.Type {
	switch {
	case a.fn.closure:
		return a.fn.sentReturn
	case a.fn.returns.IsNil() || a.generator():
		return types.Type{}
	}
	return a.declaredReturn()
}

func (a *Analyzer) yieldTarget() types.Type {
	if a.fn.closure {
		return a.sentValue(a.fn.sentReturn)
	}
	return a.sentValue(a.expand(a.fn.returns))
}

func holdsLambda(e ast.Expr) bool {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return false
	}
	for _, item := range array.Items().All() {
		if !item.IsNil() && !item.Unpack() && (closureLiteral(item.Value()) || holdsLambda(item.Value())) {
			return true
		}
	}
	return false
}

func onlyLambdas(e ast.Expr) bool {
	array, ok := ast.As[ast.Array](e)
	if !ok || array.Items().Len() == 0 {
		return false
	}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() || item.ByRef() || !fixedKey(item.Key()) || !closureLiteral(item.Value()) && !onlyLambdas(item.Value()) {
			return false
		}
	}
	return true
}

func fixedKey(key ast.Expr) bool {
	return key.IsNil() || key.Kind() == ast.KindLiteral
}

func (a *Analyzer) lambdaLiteral(d declared, i int, args []argument, s *scope) {
	mark, params, reserved := len(a.sends), len(a.params), len(a.bindBuf)
	place := a.itemPlace
	a.itemPlace = a.unexpectedPlace()
	if c, want, binds, ok := a.expectation(d, i, args); ok {
		a.itemPlace = a.itemsPlace(want)
		a.expectItems(args[i].value, a.expand(a.bind(want, a.withUnbound(binds, want, c), c)), s)
	}
	a.params, a.bindBuf = a.params[:params], a.bindBuf[:reserved]
	handed := a.handed
	a.handed = handedInArray
	args[i].typ, args[i].lambda = a.expr(args[i].value, s), true
	a.handed, a.itemPlace = handed, place
	a.sends = a.sends[:mark]
}

func (a *Analyzer) withUnbound(binds []bound, t types.Type, c callee) []bound {
	t.Walk(func(atom types.Type) bool {
		if atom.Kind() != types.KindTemplate || slices.ContainsFunc(binds, func(b bound) bool { return sameTemplate(b.template, atom) }) {
			return true
		}
		if _, ok := a.classArg(c, atom); !ok && c.owns(atom) && c.defaultOf(atom).IsNil() {
			unknown := a.arena.Mixed(types.MixedAny)
			binds = append(binds, bound{template: atom, value: unknown, raw: unknown})
		}
		return true
	})
	return binds
}

func (a *Analyzer) expectItems(literal ast.Expr, container types.Type, s *scope) {
	next := int64(0)
	for _, item := range ast.Narrow[ast.Array](literal).Items().All() {
		if item.IsNil() || item.Unpack() {
			return
		}
		key := a.arena.IntLit(next)
		if !item.Key().IsNil() {
			a.quiet++
			key = a.arena.CastKey(a.expr(item.Key(), s))
			a.quiet--
		}
		if key.Kind() == types.KindIntLit {
			next = max(next, key.IntValue()+1)
		}
		value := a.expectedItem(container, key)
		switch {
		case value.IsNil():
		case holdsLambda(item.Value()):
			a.expectItems(item.Value(), value, s)
		case closureLiteral(item.Value()):
			if signature, ok := a.commonSignature(value); ok {
				a.sends = append(a.sends, lambdaSend{lambda: item.Value().ID(), params: a.boundParams(signature, nil, callee{})})
			}
		}
	}
}

func (a *Analyzer) expectedItem(container, key types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range container.Atoms() {
		if v, ok := a.arrayElement(atom, key); ok && a.iterable(atom) {
			a.typeBuf = append(a.typeBuf, v)
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}
