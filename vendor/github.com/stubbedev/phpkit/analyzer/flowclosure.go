package analyzer

import (
	"cmp"
	"math/bits"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// closureSite is a closure or an arrow function in a function. One that is given to a callee may
// run before the function writes anything else to what it captures.
type closureSite struct {
	name      string
	marked    uint32
	recursive bool
	resolved  bool
	escapes   bool
	generates bool
	// atOnce tells that the closure is called where it is written, and nowhere else.
	atOnce bool
	given  bool
	// opened tells that such code as opens the scope can run before the closure is done with.
	opened   bool
	span     ast.Span
	params   []types.Type
	captures []written
	since    []int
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
	read    []string
	byRef   []string
	shared  []string
	// opens is where the first code starts that may use any variable without its name, if some does.
	opens uint32
	open  bool
}

func (a *Analyzer) closureSites(body ast.Node, stmts ast.Nodes[ast.Stmt]) []closureSite {
	c := closureSites{a: a}
	ast.Walk(body, c.visit)
	if len(c.sites) == 0 {
		return nil
	}
	slices.SortStableFunc(c.sites, func(x, y closureSite) int { return cmp.Compare(x.span.Start, y.span.Start) })
	c.sites = slices.CompactFunc(c.sites, func(x, y closureSite) bool { return x.span == y.span })
	c.referenced(a.fn.head.params)
	c.captured(a.fn.head.uses)
	c.shared = slices.Clone(c.byRef)
	ast.Walk(body, c.scan)
	since := writtenSince{a: a, body: body, stmts: stmts}
	if c.open {
		for i := range c.sites {
			c.sites[i].opened = since.lasts(c.sites[i].span) > c.opens
		}
	}
	c.escaping()
	if !a.listsCaptured() {
		c.dropUnwritten(&since)
	}
	return slices.DeleteFunc(c.sites, func(site closureSite) bool { return site.arity() == 0 && len(site.captures) == 0 })
}

// escaping marks the closures that are not just called through the one variable that holds
// them. Any later call may run those, and what they capture is unknown where the function
// does not list what is written to it. Where that is not listed code outside is trusted to write
// to what it shares with the function what that is declared to hold.
func (c *closureSites) escaping() {
	names := c.names(c.byRef)
	for i := range c.sites {
		if site := &c.sites[i]; site.opened || names.find(site.name) != missing {
			c.unlisted(site)
		}
	}
	if !slices.ContainsFunc(c.sites, func(site closureSite) bool { return !site.opened && len(site.captures) > 0 }) {
		return
	}
	names = c.names(c.called)
	writes, others := make([]int, len(names.names)), make([]int, len(names.names))
	count := func(counts []int, of []string, by int) {
		for _, name := range of {
			if i := names.find(name); i != missing {
				counts[i] += by
			}
		}
	}
	count(writes, c.written, 1)
	count(others, c.read, 1)
	count(others, c.called, -1)
	count(others, c.written, -1)
	for i := range c.sites {
		site := &c.sites[i]
		at := names.find(site.name)
		site.escapes = site.escapes || site.generates || at == missing || writes[at] != 1 || others[at] > 0
	}
	if !c.a.listsCaptured() {
		return
	}
	names = c.names(c.shared)
	for _, site := range c.sites {
		for j, capture := range site.captures {
			if site.escapes && names.find(capture.variable) != missing {
				site.captures[j].valued = c.a.anyWritten()
			}
		}
	}
}

// listsCaptured tells whether what is written to the variables that an escaped closure captures
// is listed, so that they are known at any time, and not only doubted.
func (a *Analyzer) listsCaptured() bool { return a.strict&(StrictCallees|StrictAliases) != 0 }

// justCalled tells whether a closure runs only where the variable that holds it is called.
func (a *Analyzer) justCalled(c ast.Closure) bool {
	site := siteAt(a.fn.closures, c.Span())
	return site != nil && !site.escapes
}

// capturesListed gives what may be in the variables that a closure captures by reference
// while it runs: what it starts with and what the function lists as written to them.
func (a *Analyzer) capturesListed(c ast.Closure, refs []written) []written {
	site := siteAt(a.fn.closures, c.Span())
	if site == nil || len(site.captures) == 0 {
		return nil
	}
	listed := slices.Clone(site.captures)
	for i, capture := range listed {
		for _, ref := range refs {
			if ref.variable != capture.variable {
				continue
			}
			if listed[i].valued = ref.valued; !capture.typ.IsNil() {
				listed[i].valued = ref.with(capture.valued, a.either)
			}
		}
	}
	return listed
}

func (c *closureSites) unlisted(site *closureSite) {
	site.escapes = true
	if !site.atOnce {
		site.marked, site.resolved = 0, site.opened
	}
	for j := range site.captures {
		site.captures[j].valued = c.a.anyWritten()
	}
}

func (c *closureSites) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindExprStmt:
		if as, ok := ast.As[ast.Assign](ast.Narrow[ast.ExprStmt](n).Expr()); ok {
			c.assigned(as)
		}
	case ast.KindForeach:
		c.hold(ast.Narrow[ast.Foreach](n).Subject(), token.TextNone)
	case ast.KindCall:
		c.calledAtOnce(ast.Narrow[ast.Call](n))
	case ast.KindClosure:
		c.capturing(ast.Narrow[ast.Closure](n))
		return false
	case ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	case ast.KindClassDecl:
		ast.Walk(ast.Narrow[ast.ClassDecl](n).Args().Node(), c.visit)
	}
	return !isDeclaration(n)
}

func (c *closureSites) calledAtOnce(call ast.Call) {
	if !c.a.infersUndeclared() || call.Args().RestPlaceholder() {
		return
	}
	called := call.Callee()
	if first := call.Args().Args(); first.Len() > 0 && closureLiteral(first.At(0).Value()) &&
		(c.a.callsNamed(call, functionCallUserFunc) || c.a.callsNamed(call, functionCallUserFuncArray)) {
		called = first.At(0).Value()
	}
	if !closureLiteral(called) {
		return
	}
	from := len(c.sites)
	c.site(called, token.TextNone)
	for i := range c.sites[from:] {
		c.sites[from+i].atOnce = true
	}
}

func (c *closureSites) capturing(closure ast.Closure) {
	if site := c.capturedBy(closure, token.TextNone); len(site.captures) > 0 {
		site.given = true
		c.sites = append(c.sites, site)
	}
}

func (c *closureSites) capturedBy(closure ast.Closure, self string) closureSite {
	site := closureSite{name: self, span: closure.Span(), generates: generates(closure.Node()) == generatorYes}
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
	return site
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
	site := closureSite{name: self, span: value.Span()}
	if closure, ok := ast.As[ast.Closure](value); ok {
		site = c.capturedBy(closure, self)
	}
	site.marked = c.a.untypedParams(value)
	if site.arity() == 0 && len(site.captures) == 0 {
		return
	}
	c.sites = append(c.sites, site)
}

func (a *Analyzer) typesClosuresByUse() bool {
	return a.features&(FeatureClosureSignaturesFromUsages|FeatureInferUndeclared) != 0
}

func (a *Analyzer) untypedParams(lambda ast.Expr) uint32 {
	if !a.typesClosuresByUse() {
		return 0
	}
	var untyped uint32
	params := lambdaParams(lambda)
	for i, p := range params.All() {
		if i < maxClosureArgs && p.Type().IsNil() && !p.ByRef() && !p.Variadic() {
			untyped |= 1 << i
		}
	}
	return untyped
}

func (c *closureSites) names(of []string) *numbering {
	names := &c.a.declaredNames
	names.reset()
	for _, name := range of {
		names.number(name)
	}
	return names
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

func (a *Analyzer) opensScope(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindInclude, ast.KindEval, ast.KindGlobal:
		return true
	case ast.KindVariable:
		return ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) == token.TextGlobals
	case ast.KindCall:
		call := ast.Narrow[ast.Call](n)
		return a.callsNamed(call, token.TextCompact) || a.writesByName(call) || a.callsNamed(call, token.TextGetDefinedVars)
	}
	return false
}

func (c *closureSites) scan(n ast.Node) bool {
	if at := n.Span().Start; (!c.open || at < c.opens) && c.a.opensScope(n) {
		c.open, c.opens = true, at
	}
	switch n.Kind() {
	case ast.KindVariable:
		c.read = append(c.read, ast.VariableName(c.a.src.Text, ast.Narrow[ast.Variable](n)))
	case ast.KindCall:
		if v, ok := ast.As[ast.Variable](ast.Narrow[ast.Call](n).Callee()); ok {
			c.called = append(c.called, ast.VariableName(c.a.src.Text, v))
		}
	case ast.KindClosure:
		c.referenced(ast.Narrow[ast.Closure](n).Params())
	case ast.KindArrowFunction:
		c.referenced(ast.Narrow[ast.ArrowFunction](n).Params())
		c.calledLater(ast.Narrow[ast.ArrowFunction](n))
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		if as.ByRef() && as.Value().Kind() != ast.KindVariable {
			c.shares(as.Target())
		}
		c.target(as.Target())
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		if loop.ByRef() {
			c.shares(loop.Value())
		}
		c.target(loop.Key())
		c.target(loop.Value())
	case ast.KindStaticVar:
		c.shares(ast.Narrow[ast.StaticVar](n).Var().Expr())
	case ast.KindClassDecl:
		ast.Walk(ast.Narrow[ast.ClassDecl](n).Args().Node(), c.scan)
	case ast.KindFunctionDecl:
		return false
	}
	return !isDeclaration(n)
}

// calledLater counts what an arrow function calls as read once more, as nothing tells when
// that is called.
func (c *closureSites) calledLater(f ast.ArrowFunction) {
	ast.Walk(f.Body().Node(), func(n ast.Node) bool {
		if call, ok := ast.As[ast.Call](n); ok {
			if v, ok := ast.As[ast.Variable](call.Callee()); ok {
				c.read = append(c.read, ast.VariableName(c.a.src.Text, v))
			}
		}
		return true
	})
}

func (c *closureSites) shares(e ast.Expr) {
	if v, ok := ast.As[ast.Variable](e); ok {
		c.shared = append(c.shared, ast.VariableName(c.a.src.Text, v))
	}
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
	return a.observedClosures(body.Node(), body.Stmts(), s, sites, func(pass *scope) { a.walkBody(body, pass) })
}

// closuresOfFile gives what the closures are called with that the code of a file outside of its
// functions makes, if no function can reach the variables that hold them.
func (a *Analyzer) closuresOfFile(program ast.Program, s *scope) []closureSite {
	if !a.infersUndeclared() {
		return nil
	}
	sites := a.closureSites(program.Node(), program.Stmts())
	if len(sites) == 0 {
		return nil
	}
	reached := a.globalsReached(program.Node())
	sites = slices.DeleteFunc(sites, func(site closureSite) bool {
		return site.arity() == 0 || !site.atOnce && reached.has(site.name)
	})
	if len(sites) == 0 {
		return nil
	}
	for i := range sites {
		sites[i].escapes, sites[i].captures = true, nil
	}
	return a.observedClosures(program.Node(), program.Stmts(), s, sites, func(pass *scope) {
		flowing := a.flow
		a.flow = a.innerFlow()
		a.fileCode(program, pass)
		a.flow = flowing
	})
}

// closuresOfArrow gives the closures that an arrow function may call: those of the code around it,
// and with what it calls the ones that it makes and calls at once.
func (a *Analyzer) closuresOfArrow(body ast.Expr, s *scope) []closureSite {
	if !a.infersUndeclared() {
		return a.fn.closures
	}
	sites := slices.DeleteFunc(a.closureSites(body.Node(), ast.Nodes[ast.Stmt]{}), func(site closureSite) bool { return !site.atOnce })
	if len(sites) == 0 {
		return a.fn.closures
	}
	own := a.observedClosures(body.Node(), ast.Nodes[ast.Stmt]{}, s, sites, func(pass *scope) { a.expr(body, pass) })
	sites = slices.Concat(a.fn.closures, own)
	slices.SortFunc(sites, func(x, y closureSite) int { return cmp.Compare(x.span.Start, y.span.Start) })
	return sites
}

// globalsReached gives the variables of a file that its functions may refer to.
func (a *Analyzer) globalsReached(program ast.Node) (reached aliasedNames) {
	ast.Walk(program, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindGlobal:
			for _, declared := range ast.Narrow[ast.Global](n).Vars().All() {
				if v, ok := ast.As[ast.Variable](declared); ok {
					reached.add(ast.VariableName(a.src.Text, v))
				} else {
					reached.every = true
				}
			}
		case ast.KindVariable:
			reached.every = reached.every || ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) == token.TextGlobals
		}
		return !reached.every
	})
	return reached
}

// fileCode follows the code of a file outside of its functions.
func (a *Analyzer) fileCode(program ast.Program, s *scope) {
	a.jumpsBack(program.Node(), program.Stmts(), s)
	a.block(program.Stmts(), s)
	a.dropJumps()
}

// observedClosures follows code once for what it calls its closures with and what it writes to
// what they capture.
func (a *Analyzer) observedClosures(code ast.Node, stmts ast.Nodes[ast.Stmt], s *scope, sites []closureSite, follow func(pass *scope)) []closureSite {
	reading := a.enterRereads(code.ID())
	defer a.leaveRereads()
	if resolved := a.rereads.keptClosures(reading); resolved != nil {
		a.givenAnything(resolved)
		return resolved
	}
	a.rereads.again(reading)
	defer a.observing()()
	for i := range sites {
		sites[i].params = make([]types.Type, sites[i].arity())
	}
	f, inferring := a.fn, a.inferring
	a.fn.closures, a.inferring = sites, sites
	watched := watchCaptures(sites, a.repeatsLabel(stmts))
	pass := a.clone(s)
	pass.watched.log = watched
	follow(pass)
	a.release(pass)
	watched.settle(a.join)
	a.fn, a.inferring = f, inferring
	for i := range sites {
		sites[i].resolved = true
	}
	if !a.pricing {
		a.rereads.keepClosures(reading, sites)
	}
	return sites
}

// givenAnything lets closures be called with anything, and anything be written to what
// they capture, as it is not read again how they are used.
func (a *Analyzer) givenAnything(sites []closureSite) {
	for _, site := range sites {
		for i := range site.params {
			site.params[i] = a.arena.Mixed(types.MixedAny)
		}
		for i := range site.captures {
			site.captures[i].typ = a.arena.Mixed(types.MixedAny)
		}
	}
}

func (a *Analyzer) observesClosures() bool { return !allResolved(a.inferring) }

func allResolved(sites []closureSite) bool {
	return !slices.ContainsFunc(sites, func(site closureSite) bool { return !site.resolved })
}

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
		case atom.Kind() == types.KindShape && !atom.Unsealed():
			for i := range atom.Len() {
				a.sendClosures(a.sentItem(declared, atom.At(i).Key()), atom.At(i).Value())
			}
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
		if site.name != name || site.escapes {
			continue
		}
		for j := range site.captures {
			if held, ok := s.get(site.captures[j].variable); ok && (site.arity() == 0 || a.startsWithThrown(site, j, held.typ)) {
				site.captures[j].typ = a.arena.Union(site.captures[j].typ, a.orMixed(held.typ))
			}
		}
	}
}

func (a *Analyzer) seedCaptures(closure ast.Closure, refs []written, atOnce bool) bool {
	site := siteAt(a.fn.closures, closure.Span())
	if site == nil || !site.resolved || site.escapes && !site.generates && atOnce {
		return false
	}
	seeded := false
	for _, capture := range site.captures {
		for i := range refs {
			if refs[i].variable == capture.variable && !refs[i].typ.IsNil() && !capture.typ.IsNil() {
				joined := a.writtenListed(refs[i].valued, capture.typ, site.given)
				seeded = seeded || joined != refs[i].valued
				refs[i].valued = joined
			}
		}
	}
	return seeded
}

// writtenListed gives what a captured variable holds that the function writes to since. Whether
// a closure that is given to a callee runs before that is not known.
func (a *Analyzer) writtenListed(held valued, since types.Type, given bool) valued {
	joined := a.arena.Union(held.typ, since)
	if isUnknown(since) || given && !a.listsCaptured() && !types.Equal(joined, held.typ) {
		return a.writtenUnlisted(held)
	}
	return held.learned(joined)
}

// writtenUnlisted gives what a captured variable holds where it is not known what is written
// to it. Unless that is listed the documented type is trusted to say so, and nothing is known
// of a variable that has none.
func (a *Analyzer) writtenUnlisted(held valued) valued {
	switch {
	case a.listsCaptured():
		return a.anyWritten()
	case held.certain() && !isUnknown(held.typ):
		return nothingKnown()
	}
	return held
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
	switch site := siteAt(a.fn.closures, lambda.Span()); {
	case site == nil || site.arity() == 0:
	case site.resolved:
		a.closureParams = a.inferredParams(a.withDefaults(site.params, params))
	default:
		a.closureSite = site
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
	if !a.typesClosuresByUse() || a.infersAsPsalm() {
		return a.expr(value, s)
	}
	mark := len(a.sends)
	a.send(value, target, len(a.typeBuf), s)
	t := a.expr(value, s)
	a.sends = a.sends[:mark]
	if a.observesClosures() && a.holdsClosure(t) {
		a.sendClosures(target(), t)
	}
	return t
}

// send notes for the lambdas written out in a value what the target of the value expects of
// them. The keys they are under in it are those from a place in typeBuf on.
func (a *Analyzer) send(value ast.Expr, target func() types.Type, from int, s *scope) {
	switch value.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		keys, sent := len(a.typeBuf), target()
		for at := from; at < keys; at++ {
			sent = a.sentItem(sent, a.typeBuf[at])
		}
		params, returns := a.sentSignature(sent)
		declared := lambdaParams(value)
		params = a.withDefaults(params, declared)
		a.sends = append(a.sends, lambdaSend{value.ID(), params, returns})
	case ast.KindArray:
		if !givesLambda(value) {
			return
		}
		a.eachKeyed(ast.Narrow[ast.Array](value), s, func(item ast.Expr, key types.Type) {
			a.typeBuf = append(a.typeBuf, key)
			a.send(item, target, from, s)
			a.typeBuf = a.typeBuf[:len(a.typeBuf)-1]
		})
	default:
		eachChosen(value, func(chosen ast.Expr) { a.send(chosen, target, from, s) })
	}
}

// eachChosen visits the expressions of which an expression gives one just as it is.
func eachChosen(e ast.Expr, visit func(chosen ast.Expr)) {
	switch e.Kind() {
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		if !t.Then().IsNil() {
			visit(t.Then())
		}
		visit(t.Else())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			visit(arm.Body())
		}
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](e); as.Op() == token.Equals {
			visit(as.Value())
		}
	}
}

func (a *Analyzer) sentItem(container, key types.Type) types.Type {
	if container.IsNil() || !a.allOf(container, a.iterable) {
		return types.Type{}
	}
	return a.expectedItem(container, key)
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

// holdsLambda tells whether an array literal holds a lambda that learns its parameters from
// what the array is expected to be. Without inference one that a condition chooses is none, as
// for PHPStan.
func (a *Analyzer) holdsLambda(e ast.Expr) bool {
	if a.infersUndeclared() {
		return e.Kind() == ast.KindArray && givesLambda(e)
	}
	return writesLambda(e)
}

func writesLambda(e ast.Expr) bool {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return false
	}
	for _, item := range array.Items().All() {
		if !item.IsNil() && !item.Unpack() && (closureLiteral(item.Value()) || writesLambda(item.Value())) {
			return true
		}
	}
	return false
}

// givesLambda tells whether an expression gives a lambda that is written out in it, or an array
// that holds one.
func givesLambda(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return true
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() && !item.Unpack() && givesLambda(item.Value()) {
				return true
			}
		}
		return false
	}
	gives := false
	eachChosen(e, func(chosen ast.Expr) { gives = gives || givesLambda(chosen) })
	return gives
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
	mark, strays, params, reserved := len(a.sends), len(a.strays), len(a.params), len(a.bindBuf)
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
	a.sends, a.strays = a.sends[:mark], a.strays[:strays]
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
	a.eachKeyed(ast.Narrow[ast.Array](literal), s, func(item ast.Expr, key types.Type) {
		if value := a.expectedItem(container, key); !value.IsNil() {
			a.expectItem(item, value, s)
		} else if closureLiteral(item) {
			a.strays = append(a.strays, item.ID())
		}
	})
}

func (a *Analyzer) expectItem(item ast.Expr, value types.Type, s *scope) {
	switch {
	case closureLiteral(item):
		if signature, ok := a.commonSignature(value); ok {
			a.sends = append(a.sends, lambdaSend{lambda: item.ID(), params: a.boundParams(signature, nil, callee{})})
		}
	case a.holdsLambda(item):
		a.expectItems(item, value, s)
	case a.infersUndeclared():
		eachChosen(item, func(chosen ast.Expr) { a.expectItem(chosen, value, s) })
	}
}

// eachKeyed visits what an array literal holds that is written out, with its keys.
func (a *Analyzer) eachKeyed(literal ast.Array, s *scope, visit func(item ast.Expr, key types.Type)) {
	keys, counted := autoKeys{resumes: a.cb.Version() >= token.PHP83}, true
	for _, item := range literal.Items().All() {
		switch {
		case item.IsNil():
		case item.Unpack():
			counted = false
		case !item.Key().IsNil():
			a.quiet++
			key := a.arena.CastKey(a.expr(item.Key(), s))
			a.quiet--
			if key.Kind() == types.KindIntLit {
				keys.taken(key.IntValue())
			} else if key.Kind() != types.KindStringLit {
				counted = false
			}
			visit(item.Value(), key)
		case counted:
			key := keys.most
			keys.taken(key)
			visit(item.Value(), a.arena.IntLit(key))
		default:
			visit(item.Value(), a.arena.Int())
		}
	}
}

// expectedItem gives what a container is declared to hold under a key, or nothing where it
// says nothing of that very key.
func (a *Analyzer) expectedItem(container, key types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range container.Atoms() {
		if !a.iterable(atom) || a.lacksLiteral(atom, key) {
			continue
		}
		if v := a.declaredItem(atom, key); !v.IsNil() {
			a.typeBuf = append(a.typeBuf, v)
		}
	}
	if len(a.typeBuf) == mark {
		return types.Type{}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

// declaredItem gives what an array holds under a key. A shape tells of the keys it names and,
// where it is unsealed, of the others together.
func (a *Analyzer) declaredItem(array, key types.Type) types.Type {
	if array.Kind() != types.KindShape {
		return a.iteratedValue(array)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range key.Atoms() {
		item, named := a.shapeItem(array, atom)
		switch {
		case named:
		case !array.Unsealed():
			return types.Type{}
		case literalKey(atom):
			item = a.orMixed(array.Value())
		default:
			item = a.iteratedValue(array)
		}
		a.typeBuf = append(a.typeBuf, item)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}
