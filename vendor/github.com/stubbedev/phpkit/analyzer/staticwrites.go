package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// staticWrite is a static property that code writes, of the class that declares it.
type staticWrite struct {
	declaring codex.Class
	property  string
}

// spread is a part of a list that many share.
type spread struct{ from, to int32 }

func (r spread) empty() bool { return r.from == r.to }

// staticReach is what code is found to do to static properties, and to those of objects. One that
// is unknown calls a value that may stand for any code. An unnamed one calls a method of an object
// that it is given and of which nothing tells the class.
type staticReach struct {
	writes  spread
	touches spread
	unknown bool
	unnamed bool
}

func (r staticReach) none() bool { return r.writes.empty() && !r.unknown }

// staticKey names a body: that of a function or a method, or that of a lambda of the file.
type staticKey struct {
	calleeKey
	lambda ast.NodeID
}

// staticBody is what a body does to static properties, itself and by what it calls. It is read
// once it is asked for.
type staticBody struct {
	lambda        ast.Expr
	class         codex.Class
	member        codex.Member
	look          codex.Lookup
	kind          CallKind
	writes, calls spread
	touches       spread
	reached       staticReach
	seen          int32
	unknown       bool
	unnamed       bool
	// yields tells that the code is that of a generator, which runs once that is iterated.
	yields         bool
	read, followed bool
}

// staticUses are the bodies that have been asked for the static properties they write, with
// what they write and call in lists that all of them share.
type staticUses struct {
	places  map[staticKey]int32
	bodies  []staticBody
	writes  []staticWrite
	touched []touchedProperty
	touches []int32
	calls   []int32
	pending []int32
	targets []declared
	round   int32
}

func (u *staticUses) reset() {
	clear(u.places)
	clear(u.bodies)
	clear(u.writes)
	clear(u.touched)
	u.bodies, u.writes, u.touched, u.touches, u.calls, u.round = u.bodies[:0], u.writes[:0], u.touched[:0], u.touches[:0], u.calls[:0], 0
}

// staticPlace gives the place of a body, and none for one that is known to write nothing.
func (a *Analyzer) staticPlace(d declared) (int32, bool) {
	if a.cb.Builtin(d.member.File()) || d.member.Body(a).OnlyReadsAlone() {
		return 0, false
	}
	a.readsTwin(d.member.File())
	u := &a.staticUses
	at, _ := u.place(staticKey{class: className(d.class), member: d.member}, staticBody{class: d.class, member: d.member, look: d.look, kind: d.kind})
	return at, true
}

func (u *staticUses) place(key staticKey, body staticBody) (at int32, known bool) {
	if at, known = u.places[key]; !known {
		at = int32(len(u.bodies))
		u.places[key] = at
		u.bodies = append(u.bodies, body)
	}
	return at, known
}

// staticBodyRead reads what a body writes and calls.
func (a *Analyzer) staticBodyRead(at int32) {
	u := &a.staticUses
	if u.bodies[at].read {
		return
	}
	b := u.bodies[at]
	site, ok := a.siteOf(b.declared())
	if !ok {
		u.bodies[at].read = true
		return
	}
	a.staticSiteRead(at, site, a.siteTargets)
}

func (b *staticBody) declared() declared {
	return declared{class: b.class, member: b.member, look: b.look, kind: b.kind}
}

// staticSiteRead reads what the code at a site writes and calls.
func (a *Analyzer) staticSiteRead(at int32, site bodySite, targetsOf func(bodySite, ast.Node, []declared) ([]declared, bool)) {
	u := &a.staticUses
	writes, touches, calls := int32(len(u.writes)), int32(len(u.touched)), int32(len(u.calls))
	unknown, unnamed, yields := false, false, false
	write := func(target ast.Expr) {
		a.staticTarget(site, target)
		u.noteTouched(site, target)
	}
	buffer := u.targets[:0]
	u.targets = nil
	ast.WalkOwnCode(site.body, func(n ast.Node) bool {
		codex.WriteTargets(n, write)
		yields = yields || n.Kind() == ast.KindYield || n.Kind() == ast.KindYieldFrom
		if targets, resolved := targetsOf(site, n, buffer[:0]); resolved {
			if len(targets) > 0 {
				buffer = targets
			}
			for _, target := range targets {
				a.staticCallee(target)
			}
		} else if call, ok := ast.As[ast.Call](n); ok {
			unknown = unknown || a.callsUnknown(site, call)
		} else if call, ok := ast.As[ast.MethodCall](n); ok {
			unnamed = unnamed || a.callsUnnamed(site, call)
		}
		if made, ok := ast.As[ast.New](n); ok {
			if k, known := a.siteCreated(site, made); known {
				if look, ok := k.Method(token.TextDestructor); ok {
					a.staticCallee(declaredOf(k, look))
				}
			}
		}
		return true
	})
	clear(buffer[:cap(buffer)])
	u.targets = buffer
	u.touchedOnce(touches, site.src.Text)
	b := &u.bodies[at]
	b.read, b.unknown, b.writes, b.calls = true, unknown, spread{writes, int32(len(u.writes))}, spread{calls, int32(len(u.calls))}
	b.unnamed, b.yields, b.touches = unnamed, yields, spread{touches, int32(len(u.touched))}
}

// callsUnknown tells whether a call at a site is that of a value which may stand for any code. A
// lambda of the body is read together with it, and what a parameter stands for is followed where
// it is given.
func (a *Analyzer) callsUnknown(site bodySite, call ast.Call) bool {
	callee := call.Callee()
	if v, ok := ast.As[ast.Variable](callee); ok {
		name := ast.VariableName(site.src.Text, v)
		if site.member != (codex.Member{}) {
			if _, given := parameterNamed(site.member, name); given {
				return false
			}
		}
		use, _ := a.usesIn(site, namesOfAll, name)
		return !use.givenLambda || use.givenOther
	}
	return callee.Kind() != ast.KindConstFetch && !isLambda(callee)
}

// callsUnnamed tells whether a call of a method that is not known is one of what the code was given.
func (a *Analyzer) callsUnnamed(site bodySite, call ast.MethodCall) bool {
	object, ok := root(call.Object())
	if !ok {
		return false
	}
	name := ast.VariableName(site.src.Text, object)
	if name == token.TextThis {
		return false
	}
	if site.member == (codex.Member{}) {
		return true
	}
	if _, given := parameterNamed(site.member, name); given {
		return true
	}
	use, _ := a.usesIn(site, namesOfAll, name)
	return use.iterated
}

// lambdaStatics gives what a lambda of the file does to static properties when it is called.
func (a *Analyzer) lambdaStatics(lambda ast.Expr) staticReach {
	body, params, _ := lambdaParts(lambda)
	site := a.lambdaSite(body)
	at, known := a.staticUses.place(staticKey{class: className(site.ownedBy.class), lambda: lambda.ID()}, staticBody{lambda: lambda})
	if !known {
		a.staticSiteRead(at, site, func(site bodySite, n ast.Node, targets []declared) ([]declared, bool) {
			if call, ok := ast.As[ast.MethodCall](n); ok {
				if classes, resolved := a.lambdaReceivers(site, params, call.Object()); resolved {
					return methodsNamed(classes, call.Name(), site.src.Text, targets)
				}
			}
			return a.siteTargets(site, n, targets)
		})
	}
	return a.staticsReached(at)
}

// lambdaReceivers gives the classes of what a variable of a lambda holds that it declares or
// assigns itself.
func (a *Analyzer) lambdaReceivers(site bodySite, params ast.Nodes[ast.Param], object ast.Expr) ([]codex.Class, bool) {
	v, ok := ast.As[ast.Variable](object)
	if !ok {
		return nil, false
	}
	name := ast.VariableName(site.src.Text, v)
	for _, p := range params.All() {
		if ast.VariableName(site.src.Text, p.Var()) == name {
			return a.classesOf(a.native(p.Type()))
		}
	}
	uses, kept := a.receiverUses(site, name)
	if !kept || uses.assignments != 1 {
		return nil, false
	}
	return a.siteReceivers(site, uses.value)
}

func (a *Analyzer) staticCallee(d declared) {
	if at, writes := a.staticPlace(d); writes {
		a.staticUses.calls = append(a.staticUses.calls, at)
	}
}

func (a *Analyzer) staticTarget(site bodySite, target ast.Expr) {
	p, ok := ast.As[ast.StaticPropertyFetch](offsetBase(target))
	if !ok {
		return
	}
	name, named := ast.As[ast.Variable](p.Name())
	k, known := a.siteClass(site, p.Class())
	if !named || !known {
		return
	}
	property := ast.VariableName(site.src.Text, name)
	if declaring, ok := a.staticDeclaring(k, property); ok {
		a.staticUses.writes = append(a.staticUses.writes, staticWrite{declaring: declaring, property: property})
	}
}

// staticDeclaring gives the class that has the static property which a class names.
func (a *Analyzer) staticDeclaring(k codex.Class, property string) (codex.Class, bool) {
	look, ok := k.Property(property)
	if !ok || look.Member().Flags()&symbols.Static == 0 {
		return codex.Class{}, false
	}
	if declaring, ok := a.cb.Class(look.Declaring().Name()); ok {
		return declaring, true
	}
	return k, true
}

// staticsWritten gives the static properties that a method or a function is found to write,
// itself or by what it calls.
func (a *Analyzer) staticsWritten(d declared) staticReach {
	root, writes := a.staticPlace(d)
	if !writes {
		return staticReach{}
	}
	return a.staticsReached(root)
}

func (a *Analyzer) staticsReached(root int32) staticReach {
	u := &a.staticUses
	if u.bodies[root].followed && !a.twin.analysed() {
		return u.bodies[root].reached
	}
	u.round++
	u.bodies[root].seen = u.round
	u.pending = append(u.pending[:0], root)
	for at := 0; at < len(u.pending); at++ {
		a.staticBodyRead(u.pending[at])
		calls := u.bodies[u.pending[at]].calls
		for _, called := range u.calls[calls.from:calls.to] {
			a.readsTwin(u.bodies[called].member.File())
			if u.bodies[called].seen != u.round {
				u.bodies[called].seen = u.round
				u.pending = append(u.pending, called)
			}
		}
	}
	from, unknown, unnamed := int32(len(u.writes)), false, false
	for _, at := range u.pending {
		unknown, unnamed = unknown || u.bodies[at].unknown, unnamed || u.bodies[at].unnamed
		own := u.bodies[at].writes
		for i := own.from; i < own.to; i++ {
			if w := u.writes[i]; !slices.Contains(u.writes[from:], w) {
				u.writes = append(u.writes, w)
			}
		}
	}
	b := &u.bodies[root]
	b.followed, b.reached = true, staticReach{writes: spread{from, int32(len(u.writes))}, touches: u.touching(), unknown: unknown, unnamed: unnamed}
	return b.reached
}

// holdsStatics tells whether anything is known of a static property, or follows from what
// else is known.
func (s *scope) holdsStatics() bool {
	if slices.ContainsFunc(s.facts, func(f fact) bool { return f.path && readsStatic(f.variable) }) {
		return true
	}
	if s.references.toStatics() {
		return true
	}
	if s.vars.count(pathVariable) == 0 {
		return false
	}
	holds := false
	s.vars.ofClasses(func(_ int, v *variable) { holds = holds || !v.doubted && readsStatic(v.name) })
	return holds
}

// staticsForgotten forgets what is known of the static properties that other code wrote. What a
// method gave that is named like one is only doubted: most that write what they give fill it in
// once.
func (a *Analyzer) staticsForgotten(reach staticReach, s *scope) {
	if reach.unknown {
		a.staticsDoubted(s, func(string, string) bool { return true })
		s.forgetRelated(readsStatic)
	}
	writes := reach.writes
	if writes.empty() {
		return
	}
	written := func(owner, member string) bool {
		for _, w := range a.staticUses.writes[writes.from:writes.to] {
			if memberName(member) == w.property && a.mayNameStatic(owner, w) {
				return true
			}
		}
		return false
	}
	a.objectsKept(writes, s)
	a.staticsDoubted(s, func(owner, member string) bool { return !namesProperty(member) && written(owner, member) })
	s.forgetStaticPaths(func(owner, member string) bool { return namesProperty(member) && written(owner, member) })
}

// staticObject is what a static property held before other code wrote to it. Whether that code did
// so is not certain, and where it did not the next write lets go of the object.
type staticObject struct {
	of   staticWrite
	held types.Type
}

// objectsKept notes the objects that static properties hold which are about to be forgotten.
func (a *Analyzer) objectsKept(writes spread, s *scope) {
	s.vars.ofClasses(func(_ int, v *variable) {
		owner, member, ok := strings.Cut(v.name, token.TextDoubleColon)
		if !ok || !namesProperty(member) {
			return
		}
		for _, w := range a.staticUses.writes[writes.from:writes.to] {
			if memberName(member) == w.property && a.mayNameStatic(owner, w) {
				a.objectKept(w, v.typ)
			}
		}
	})
}

func (a *Analyzer) objectKept(of staticWrite, held types.Type) {
	kept := staticObject{of: of, held: held}
	if a.carriesObject(held, 0) && !slices.Contains(a.fn.staticObjects, kept) {
		a.fn.staticObjects = append(a.fn.staticObjects, kept)
	}
}

// objectsForgotten gives the objects that a static property may still hold of which nothing is
// known.
func (a *Analyzer) objectsForgotten(of staticWrite) types.Type {
	var held types.Type
	for _, kept := range a.fn.staticObjects {
		switch {
		case kept.of != of:
		case held.IsNil():
			held = kept.held
		default:
			held = a.unionOf(held, kept.held)
		}
	}
	return held
}

func (a *Analyzer) staticsDoubted(s *scope, doubted func(owner, member string) bool) {
	s.vars.ofClasses(func(at int, v *variable) {
		if !v.doubted && readsStaticWhere(v.name, doubted) {
			s.vars.doubt(at)
			a.flow.doubts = true
		}
	})
}

// valueCalled lets what a callable does change what it can reach.
func (a *Analyzer) valueCalled(from ast.Expr, callable types.Type, s *scope) {
	a.staticsCalled(from, callable, s)
	a.methodsCalled(from, callable, s)
	a.outsideCalled(callable, s)
}

// staticsCalled forgets the static properties that a callable writes once it is called, and doubts
// those of objects.
func (a *Analyzer) staticsCalled(from ast.Expr, callable types.Type, s *scope) {
	if a.forgetsAliases() || !s.holdsStatics() && !s.vars.undoubtedReader(token.TextNone) {
		return
	}
	if lambda := a.lambdaCalled(from, s); lambda.Kind() == ast.KindClosure || lambda.Kind() == ast.KindArrowFunction {
		a.codeReached(a.lambdaStatics(lambda), s)
		return
	}
	if callable.IsNil() {
		a.anyCodeReached(s)
		return
	}
	for atom := range callable.Atoms() {
		d, named := a.calleeNamed(atom)
		switch {
		case pureCallable(atom), isNull(atom):
		case named:
			a.codeReached(a.staticsWritten(d), s)
		default:
			a.anyCodeReached(s)
		}
	}
}

// calleeNamed gives the function or method that a callable names, and none for a closure of which
// nothing tells where it was made.
func (a *Analyzer) calleeNamed(callable types.Type) (declared, bool) {
	if _, named := callable.Origin(); !named && (isCallable(callable) || plainClosure(callable)) {
		return declared{}, false
	}
	return a.calleeOf(callable)
}

// methodsCalled forgets what the methods that a callable names write on the objects they may run
// on. The object is known where the callable is written out, which callableWritten follows.
func (a *Analyzer) methodsCalled(from ast.Expr, callable types.Type, s *scope) {
	if callable.IsNil() || namesMethod(from) {
		return
	}
	for atom := range callable.Atoms() {
		if d, named := a.calleeNamed(atom); named {
			a.ranOnAny(d, s)
		}
	}
}

// ranOnAny forgets what a method writes on every object that it may have run on.
func (a *Analyzer) ranOnAny(d declared, s *scope) {
	if a.forgetsAliases() || d.kind != MethodCall || d.member.Flags()&symbols.Static != 0 || s.vars.count(pathVariable) == 0 {
		return
	}
	on := a.arena.Class(d.class.Name())
	var objects []string
	for _, v := range s.vars.of(pathVariable) {
		for at := 0; ; {
			next := strings.Index(v.name[at:], pathSeparator)
			if next < 0 {
				break
			}
			if object := v.name[:at+next]; !slices.Contains(objects, object) {
				objects = append(objects, object)
			}
			at += next + len(pathSeparator)
		}
	}
	for _, object := range objects {
		if held, known := s.get(object); !known || held.typ.IsNil() || !a.check.Disjoint(held.typ, on) {
			a.fluentWritten(object, d, s)
		}
	}
}

// anyStaticWritten doubts what is known of static properties where code ran that is not known.
func (a *Analyzer) anyStaticWritten(s *scope) {
	if !a.forgetsAliases() && s.holdsStatics() {
		a.staticsForgotten(staticReach{unknown: true}, s)
	}
}

// generatorRan forgets what the generators write which an expression gives: their code runs where
// they are iterated.
func (a *Analyzer) generatorRan(e ast.Expr, t types.Type, s *scope) {
	untold := t.IsNil() || isUnknown(t)
	if a.forgetsAliases() || !untold && !a.anyOf(t, a.mayGenerate) {
		return
	}
	made := a.held(e, s)
	if untold && !isCall(made) || !s.holdsStatics() && !s.vars.any(anyVariable, showsProperties) {
		return
	}
	var few [fewTargets]declared
	targets, resolved := a.madeByCall(made, s, few[:0])
	if untold {
		if !resolved {
			return
		}
		targets = slices.DeleteFunc(targets, func(d declared) bool { return !a.yieldsItems(d) })
		if len(targets) == 0 {
			return
		}
	}
	if !resolved || slices.ContainsFunc(targets, a.givenCallable) {
		a.anyCodeReached(s)
		a.capturedWritten(s)
		return
	}
	for _, target := range targets {
		a.codeReached(a.staticsWritten(target), s)
		a.ranOnAny(target, s)
	}
}

func (a *Analyzer) yieldsItems(d declared) bool {
	at, writes := a.staticPlace(d)
	if !writes {
		return false
	}
	a.staticBodyRead(at)
	return a.staticUses.bodies[at].yields
}

// madeByCall gives what a call runs that was made here. A method runs on what its variable holds now.
func (a *Analyzer) madeByCall(made ast.Expr, s *scope, targets []declared) ([]declared, bool) {
	site := a.lambdaSite(a.functionRoot())
	call, ok := ast.As[ast.MethodCall](made)
	if !ok {
		return a.siteTargets(site, made.Node(), targets)
	}
	object, ok := ast.As[ast.Variable](call.Object())
	if !ok {
		return a.siteTargets(site, made.Node(), targets)
	}
	held, _ := s.get(ast.VariableName(a.src.Text, object))
	name, named := codex.MemberName(call.Name(), a.src.Text)
	if held.typ.IsNil() || !named {
		return nil, false
	}
	for atom := range held.typ.Atoms() {
		d := a.methodDeclared(MethodCall, atom, name, ast.Span{})
		if !d.ok {
			return nil, false
		}
		targets = append(targets, d)
	}
	return targets, true
}

// iterationRan lets the code change what it can reach that gives a loop its next item.
func (a *Analyzer) iterationRan(f ast.Foreach, iterated types.Type, s *scope) {
	a.anythingRan(s)
	if isUnknown(iterated) || a.anyOf(iterated, isTraversable) {
		a.anyStaticWritten(s)
	}
	a.generatorRan(f.Subject(), iterated, s)
}

// generatorsGiven forgets what the generators write that a call is given and may iterate.
func (a *Analyzer) generatorsGiven(args []argument, s *scope) {
	for _, arg := range args {
		a.generatorRan(arg.value, arg.typ, s)
	}
}

func (a *Analyzer) givenCallable(d declared) bool {
	for p := range d.member.Params() {
		if a.takesCallable(p) {
			return true
		}
	}
	return false
}

// namesProperty tells whether what follows the class in a static access is a property.
func namesProperty(member string) bool { return strings.HasPrefix(member, token.TextVariablePrefix) }

func memberName(member string) string {
	return strings.TrimPrefix(propertyLabel(member), token.TextVariablePrefix)
}

// mayNameStatic tells whether a class, as it is written here, has the property that is written.
func (a *Analyzer) mayNameStatic(owner string, w staticWrite) bool {
	k, known := a.classNamedHere(owner)
	if !known {
		return true
	}
	declaring, ok := a.staticDeclaring(k, w.property)
	return ok && strings.EqualFold(declaring.Name(), w.declaring.Name())
}

// sameStatic tells whether a member that is read from one class, as it is written here, is a
// static property that another class has too.
func (a *Analyzer) sameStatic(owner, member string, k codex.Class) bool {
	property := memberName(member)
	declaring, ok := a.staticDeclaring(k, property)
	return ok && a.mayNameStatic(owner, staticWrite{declaring: declaring, property: property})
}

// classNamedHere gives the class that a name stands for where the file writes it, unless it stands
// for more than one.
func (a *Analyzer) classNamedHere(name string) (codex.Class, bool) {
	switch {
	case strings.EqualFold(name, token.TextSelf), strings.EqualFold(name, token.TextStatic):
		return a.classNamed(a.src.In.Self)
	case strings.EqualFold(name, token.TextParent):
		return a.classNamed(a.src.In.Parent)
	}
	stands, known := a.classesWritten[name]
	if !known {
		for id, resolved := range a.src.Names.All() {
			if resolved.Symbol != names.Class || strings.EqualFold(resolved.Name, stands) || a.tree.Node(id).Span().Text(a.src.Text) != name {
				continue
			}
			if stands != token.TextNone {
				stands = token.TextNone
				break
			}
			stands = resolved.Name
		}
		a.classesWritten[name] = stands
	}
	if stands == token.TextNone {
		return codex.Class{}, false
	}
	return a.classNamed(stands)
}
