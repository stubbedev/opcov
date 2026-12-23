package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

type located struct {
	offset    uint32
	scope     index.Scope
	inTrait   bool
	reference Reference
	floor     target.Resolution
	routed    *routes.Action
}

type frame struct {
	class   string
	self    string
	parent  string
	scope   index.Scope
	inTrait bool
}

func declaredFrame(declared codex.ClassLike) frame {
	class := declared.Name()
	return frame{class: class, self: class, parent: declared.Parent(), scope: index.ScopeOf(class), inTrait: declared.Kind() == symbols.Trait}
}

type sites struct {
	found      []located
	registered registered
	wired      wired
}

type collector struct {
	source  *index.Source
	h       *index.Hierarchy
	dst     *types.Arena
	typeOf  func(ast.NodeID) types.Type
	native  func(ast.NodeID) types.Type
	alone   func(ast.NodeID) types.Type
	macros  passedTypes
	takers  *nameTakers
	wrote   func(ast.Expr)
	paths   func(ast.NodeID) []analyzer.Variable
	scanned map[uint32]codex.ClassLike
	frames  []frame
	bodies  []body
	within  []*enclosing
	keys    map[ast.NodeID]EntryKey
	usages  map[ast.NodeID]usage
	vias    map[ast.Span]pipeVia
	found   []located
	runs    runner

	registered registered
	wired      wired
	accesses   map[ast.NodeID]accessedBy
	rebound    rebindings
	derived    map[ast.NodeID]types.Type
	narrowed   map[ast.NodeID]Classes

	recipients map[uint32]recipient
	contained  map[uint32]bool

	declaredFunctions map[uint32]codex.Member
}

func collectSites(h *index.Hierarchy, dst *types.Arena, source *index.Source, result *analyzer.Result, around surroundings) sites {
	c := &collector{
		source: source, h: h, dst: dst, scanned: map[uint32]codex.ClassLike{}, keys: map[ast.NodeID]EntryKey{},
		usages:            map[ast.NodeID]usage{},
		vias:              map[ast.Span]pipeVia{},
		recipients:        map[uint32]recipient{},
		declaredFunctions: map[uint32]codex.Member{},
		derived:           map[ast.NodeID]types.Type{},
		narrowed:          map[ast.NodeID]Classes{},
		accesses:          map[ast.NodeID]accessedBy{},
		macros:            around.macros,
		takers:            around.takers,
		wired:             wired{delegates: map[string]bool{}},
	}
	for class := range source.Scan.Classes() {
		c.scanned[class.Span().Start] = class
	}
	for function := range source.Scan.Functions() {
		c.declaredFunctions[function.Span().Start] = function
	}
	c.typeOf = func(id ast.NodeID) types.Type {
		if derived, ok := c.derived[id]; ok {
			return derived
		}
		if result == nil {
			return types.Type{}
		}
		return result.TypeOf(id)
	}
	c.native = func(id ast.NodeID) types.Type {
		if result == nil {
			return types.Type{}
		}
		return result.NativeTypeOf(id)
	}
	c.alone = func(id ast.NodeID) types.Type {
		if around.alone == nil {
			return types.Type{}
		}
		return dst.Import(around.alone.TypeOf(id))
	}
	c.paths = func(id ast.NodeID) []analyzer.Variable {
		if result == nil {
			return nil
		}
		paths, _ := result.Paths(id)
		return paths
	}
	c.wrote = c.writtenThrough
	c.frames = []frame{around.lexical}
	c.rebound = c.rebindings(around)
	c.contained = containedClosures(source.Tree.Program().Node(), source.Src)
	c.walk(source.Tree.Program().Node())
	return sites{found: append(c.found, c.probes()...), registered: c.registered, wired: c.wired}
}

func (c *collector) types(id ast.NodeID) Classes {
	if narrowed, ok := c.narrowed[id]; ok {
		return narrowed
	}
	return classesOf(c.typeOf(id), c.this(), readObjects)
}

func (c *collector) classes(id ast.NodeID) Classes {
	return classesOf(c.typeOf(id), c.this(), readClassNames)
}

func (c *collector) frame() frame { return c.frames[len(c.frames)-1] }

func (c *collector) this() string {
	if f := c.frame(); f.inTrait {
		return usingClass
	}
	return c.frame().class
}

func (c *collector) push(n ast.Node, reference Reference) { c.pushFloored(n, reference, target.Typed) }

func (c *collector) pushAll(n ast.Node, references []Reference) {
	for _, reference := range references {
		c.push(n, reference)
	}
}

func (c *collector) pushFloored(n ast.Node, reference Reference, floor target.Resolution) {
	c.found = append(c.found, c.locate(n, reference, floor, nil))
}

func (c *collector) locate(n ast.Node, reference Reference, floor target.Resolution, routed *routes.Action) located {
	f := c.frame()
	return located{offset: n.Span().Start, scope: f.scope, inTrait: f.inTrait, reference: reference, floor: floor, routed: routed}
}

func (c *collector) text(n ast.Node) string { return n.Span().Text(c.source.Src) }

func (c *collector) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		c.accessed(n)
		c.converts(n)
		c.implicitCalls(n)
		c.disturbing(n)
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			c.classLike(n)
			return false
		case ast.KindMethodCall:
			c.methodCall(ast.Narrow[ast.MethodCall](n))
		case ast.KindStaticCall:
			c.staticCall(ast.Narrow[ast.StaticCall](n))
		case ast.KindNew:
			c.created(ast.Narrow[ast.New](n))
		case ast.KindCall:
			c.functionCall(ast.Narrow[ast.Call](n))
		case ast.KindConstFetch:
			c.constant(ast.Narrow[ast.ConstFetch](n))
		case ast.KindClassConstFetch:
			c.classConstant(ast.Narrow[ast.ClassConstFetch](n))
		case ast.KindArrayDimFetch:
			fetch := ast.Narrow[ast.ArrayDimFetch](n)
			c.keyed(fetch)
			c.offsets(fetch.Array(), c.usages[fetch.ID()])
		case ast.KindPropertyFetch:
			c.property(ast.Narrow[ast.PropertyFetch](n))
		case ast.KindStaticPropertyFetch:
			c.staticProperty(ast.Narrow[ast.StaticPropertyFetch](n))
		case ast.KindMethod:
			method := ast.Narrow[ast.Method](n)
			name := c.text(method.Name().Node())
			invoked := methodInvocation(c.h, c.frame().class, name)
			c.resolvedParameters(method.Params(), invoked.resolved)
			c.running(runner{class: c.frame().class, member: name}, func() {
				c.enter(n, c.methodBody(method), enclosing{method: name, static: staticMethod(method), response: invoked.responded, body: n})
			})
			return false
		case ast.KindFunctionDecl:
			function := ast.Narrow[ast.FunctionDecl](n)
			c.resolvedParameters(function.Params(), functionInvocation.resolved)
			c.running(c.functionRunner(n), func() { c.enter(n, c.functionBody(function), enclosing{body: n}) })
			return false
		case ast.KindClosure:
			c.inClosure(n, func() { c.closure(ast.Narrow[ast.Closure](n)) })
			return false
		case ast.KindArrowFunction:
			c.inClosure(n, func() { c.arrowFunction(ast.Narrow[ast.ArrowFunction](n)) })
			return false
		case ast.KindThrow:
			c.hand(momentThrown, ast.Narrow[ast.Throw](n).Operand())
		case ast.KindReturn:
			value := ast.Narrow[ast.Return](n).Value()
			c.returned(value)
			c.returnedRules(value)
			if e := c.enclosing(); !value.IsNil() {
				e.answering = append(e.answering, value.Span())
				c.respond(value, e.response)
			}
		case ast.KindParam:
			c.defaulted(ast.Narrow[ast.Param](n))
		case ast.KindPropertyItem:
			item := ast.Narrow[ast.PropertyItem](n)
			if initial := item.Default(); !initial.IsNil() {
				c.place(initial, c.declared(c.own(c.frame()), ast.VariableName(c.source.Src, item.Var())))
			}
		case ast.KindAssign:
			c.assigned(ast.Narrow[ast.Assign](n))
		}
		return true
	})
}

func (c *collector) closure(closure ast.Closure) {
	n := closure.Node()
	c.hinted(closure.Params(), closure.Body().Node())
	invoked := c.closureInvocation(n)
	c.resolvedParameters(closure.Params(), invoked.resolved)
	c.enter(n, c.closureBody(n, closure.Params(), closure.ReturnType()), enclosing{response: invoked.responded, contained: c.contained[n.Span().Start]})
}

func (c *collector) arrowFunction(arrow ast.ArrowFunction) {
	n := arrow.Node()
	c.hinted(arrow.Params(), arrow.Body().Node())
	b := c.closureBody(n, arrow.Params(), arrow.ReturnType())
	invoked := c.closureInvocation(n)
	c.resolvedParameters(arrow.Params(), invoked.resolved)
	e := enclosing{response: invoked.responded, arrowBody: arrow.Body().Span(), contained: c.contained[n.Span().Start]}
	c.coerce(arrow.Body(), returnPosition{b})
	if !e.contained {
		c.place(arrow.Body(), returnPosition{b})
	}
	c.respond(arrow.Body(), e.response)
	c.enter(n, b, e)
}

func (c *collector) hinted(params ast.Nodes[ast.Param], body ast.Node) {
	var alternatives []string
	for _, param := range params.All() {
		if param.Type().Kind() == ast.KindUnionType {
			alternatives = append(alternatives, ast.VariableName(c.source.Src, param.Var()))
		}
	}
	if len(alternatives) == 0 {
		return
	}
	ast.Walk(body, func(n ast.Node) bool {
		variable, ok := ast.As[ast.Variable](n)
		if !ok || !slices.Contains(alternatives, ast.VariableName(c.source.Src, variable)) {
			return true
		}
		if hint := c.withTraversable(c.native(n.ID())); c.drops(c.types(n.ID()), classesOf(hint, c.this(), readObjects)) {
			c.derived[n.ID()] = hint
		}
		return true
	})
}

func (c *collector) drops(inferred, hinted Classes) bool {
	return !inferred.Open && slices.ContainsFunc(hinted.Known, func(hint string) bool {
		return !slices.ContainsFunc(inferred.Known, func(class string) bool { return c.h.Is(class, hint) })
	})
}

func (c *collector) withTraversable(t types.Type) types.Type {
	return c.dst.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindIterable {
			return types.Type{}, false
		}
		return c.dst.Union(c.dst.Array(atom.Key(), atom.Value(), types.MaybeEmpty), c.dst.Named(interfaceTraversable, types.Exact, atom.Key(), atom.Value())), true
	})
}

func (c *collector) running(r runner, walk func()) {
	within := c.runs
	c.runs = r
	walk()
	c.runs = within
}

func (c *collector) functionRunner(n ast.Node) runner {
	if function, ok := c.declaredFunctions[n.Span().Start]; ok {
		return runner{member: function.Name()}
	}
	return c.runs
}

func (c *collector) classLike(n ast.Node) {
	c.inClassLike(n, func() { ast.Children(n, c.walk) })
}

func (c *collector) inClassLike(n ast.Node, walk func()) {
	declared, ok := c.scanned[n.Span().Start]
	if !ok {
		walk()
		return
	}
	c.inFrame(declaredFrame(declared), walk)
}

func (c *collector) inFrame(f frame, walk func()) {
	c.frames = append(c.frames, f)
	walk()
	c.frames = c.frames[:len(c.frames)-1]
}

type classReference struct {
	classes  Classes
	dispatch Dispatch
}

func (c *collector) classReference(e ast.Expr) classReference {
	fetch, ok := ast.As[ast.ConstFetch](e)
	if !ok {
		if name, isName := ast.As[ast.Name](e); isName {
			return c.named(name)
		}
		return classReference{classes: c.classes(e.ID()), dispatch: Late}
	}
	return c.named(fetch.Name())
}

func (c *collector) named(name ast.Name) classReference {
	if resolved, ok := c.source.Names.Lookup(name.ID()); ok {
		return classReference{classes: knownClasses(resolved.Name), dispatch: Exact}
	}
	return c.textClass(c.text(name.Node()))
}

func (c *collector) textClass(text string) classReference {
	f := c.frame()
	switch strings.ToLower(text) {
	case token.TextSelf:
		return classReference{classes: c.scopeClass(f), dispatch: Exact}
	case token.TextStatic:
		return classReference{classes: c.own(f), dispatch: Late}
	case token.TextParent:
		if f.inTrait {
			return classReference{classes: knownClasses(usingParent), dispatch: Exact}
		}
		if f.parent == "" {
			return classReference{classes: unknownClasses(), dispatch: Exact}
		}
		return classReference{classes: knownClasses(f.parent), dispatch: Exact}
	}
	return classReference{classes: knownClasses(lexer.TrimLeadingSeparator(text)), dispatch: Exact}
}

func (c *collector) runsAs(class ast.Expr, named Classes) Classes {
	if c.relative(class) {
		return c.own(c.frame())
	}
	return named
}

func (c *collector) own(f frame) Classes { return frameClass(f, f.class) }

func (c *collector) scopeClass(f frame) Classes { return frameClass(f, f.self) }

func frameClass(f frame, class string) Classes {
	switch {
	case f.inTrait:
		return knownClasses(usingClass)
	case class == "":
		return unknownClasses()
	}
	return knownClasses(class)
}

func (c *collector) receiver(e ast.Expr) (Classes, bool) {
	if codex.IsThis(e, c.source.Src) {
		return c.own(c.frame()), true
	}
	return c.types(e.ID()), false
}

func (c *collector) memberName(name ast.Expr) (string, bool) { return memberName(name, c.source.Src) }

func memberName(name ast.Expr, src string) (string, bool) {
	switch name.Kind() {
	case ast.KindIdentifierExpr:
		return name.Span().Text(src), true
	case ast.KindVariable:
		return "", false
	}
	return ast.StringValue(name, src)
}

func (c *collector) calledMember(name ast.Expr) (string, bool) {
	members, named := c.members(name)
	if !named || len(members) != 1 {
		return "", false
	}
	return members[0], true
}

func (c *collector) methodCall(call ast.MethodCall) {
	receivers, throughThis := c.receiver(call.Object())
	member, ok := c.calledMember(call.Name())
	callees := c.methods(receivers, member, ok)
	c.handTo(call.Args(), callRecipient{classes: receivers.withFacadeRoots(c.h), member: member, named: ok})
	c.markVia(call)
	c.conventional(call.Node(), conventionCall{receivers: receivers.withFacadeRoots(c.h), member: member, args: call.Args(), callees: callees, via: c.pipedVia(call, member)})
	c.arguments(call.Args(), callees)
	c.validatedByMethod(member, receivers.withFacadeRoots(c.h), call.Args())
	if !ok {
		c.pushAll(call.Node(), c.computed(call.Name(), computedMember{kind: target.Method, receivers: receivers, dispatch: Late, magics: []magic{magicCall}}, func(member string) Reference {
			return MethodUse{Member: member, Receivers: receivers, Query: c.query(call.Object()), Dispatch: Late, ThroughThis: throughThis, Argument: c.argument(call.Args())}
		}))
		return
	}
	c.magic(call.Node(), magicCall, member, ok, receivers, Late)
	c.push(call.Node(), MethodUse{
		Member: member, Receivers: receivers, Query: c.query(call.Object()), Dispatch: Late, ThroughThis: throughThis,
		Argument: c.argument(call.Args()), Held: c.heldRead(call, receivers), State: c.receiverState(call, receivers), Got: c.gotten(call),
	})
	c.accesses[call.Object().ID()] = accessedBy{method: member, configuring: c.configures(call, member)}
	if strings.EqualFold(member, methodView) {
		c.pushAll(call.Node(), c.renderedByArguments(receivers, call.Args(), routeSlots))
	}
	c.makesThrough(member, receivers, call.Args())
	c.rebindsThrough(member, receivers, call.Args())
	c.givesThrough(call, member, receivers)
	c.registers(member, registeringCall{object: call.Object(), receivers: receivers, args: call.Args()})
	c.collected(call.Node(), c.typeOf(call.Object().ID()), member)
	c.pushAll(call.Node(), c.serializedCall(c.typeOf(call.Object().ID()), member))
	c.pushAll(call.Node(), c.methodAttributes(call.Object(), member, call.Args()))
	c.pushAll(call.Node(), c.methodRelations(call.Object(), member, call.Args()))
	if c.answering(call.Node()) {
		c.pushAll(call.Node(), c.resourceTransforms(call.Object(), member, call.Args()))
	}
	c.passing(call.Node(), member, receiving{classes: receivers, calling: onObject, origin: c.origin(call.Object())}, call.Args())
	c.forwards(call.Node(), member, onObject, receivers)
}

func (c *collector) staticCall(call ast.StaticCall) {
	class := c.classReference(call.Class())
	member, ok := c.calledMember(call.Name())
	callees := c.methods(class.classes, member, ok)
	c.handTo(call.Args(), callRecipient{classes: class.classes.withFacadeRoots(c.h), member: member, named: ok})
	c.conventional(call.Node(), conventionCall{receivers: class.classes.withFacadeRoots(c.h), member: member, args: call.Args(), callees: callees})
	c.arguments(call.Args(), callees)
	c.validatedByMethod(member, class.classes.withFacadeRoots(c.h), call.Args())
	serving := c.staticMagic(call.Class(), class.classes)
	if !ok {
		c.pushAll(call.Node(), c.computed(call.Name(), computedMember{kind: target.Method, receivers: class.classes, dispatch: class.dispatch, magics: []magic{serving}}, func(member string) Reference {
			return StaticUse{Member: member, Receivers: class.classes, Dispatch: class.dispatch, Argument: c.argument(call.Args())}
		}))
		return
	}
	c.magic(call.Node(), serving, member, ok, class.classes, class.dispatch)
	c.push(call.Node(), StaticUse{Member: member, Receivers: class.classes, Dispatch: class.dispatch, Argument: c.argument(call.Args())})
	if strings.EqualFold(member, methodView) {
		c.pushAll(call.Node(), c.renderedByArguments(class.classes, call.Args(), routeSlots))
	}
	c.delegatesConstruction(call, member)
	c.makesThrough(member, class.classes, call.Args())
	c.rebindsThrough(member, class.classes, call.Args())
	c.registers(member, registeringCall{receivers: class.classes, args: call.Args()})
	c.pushAll(call.Node(), c.staticAttributes(class.classes, member, call.Args()))
	c.pushAll(call.Node(), c.staticRelations(class.classes, member, call.Args()))
	if c.answering(call.Node()) {
		runsAs := c.runsAs(call.Class(), class.classes)
		c.pushAll(call.Node(), c.collectionFactory(runsAs, member))
		c.pushAll(call.Node(), c.resourceFactory(runsAs, member))
	}
	c.passing(call.Node(), member, receiving{classes: class.classes, calling: onClass, origin: unknownClasses()}, call.Args())
	c.forwards(call.Node(), member, onClass, class.classes)
}

func (c *collector) created(created ast.New) {
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		declared, ok := c.scanned[anonymous.Span().Start]
		if ok {
			c.arguments(created.Args(), c.constructors(knownClasses(declared.Name())))
			c.push(created.Node(), NewUse{Classes: knownClasses(declared.Name()), Dispatch: Exact, Supplied: c.supplied(created.Args())})
			c.passing(created.Node(), token.TextConstructor, receiving{classes: knownClasses(declared.Name()), calling: onClass, origin: unknownClasses()}, created.Args())
		}
		return
	}
	class := c.classReference(created.Class())
	given := c.supplied(created.Args())
	c.createsDynamic(created, class.classes, given)
	constructors := c.constructors(class.classes)
	c.handTo(created.Args(), callRecipient{classes: class.classes, member: token.TextConstructor, named: true})
	c.conventional(created.Node(), conventionCall{receivers: class.classes, member: token.TextConstructor, args: created.Args(), callees: constructors})
	c.arguments(created.Args(), constructors)
	if c.answering(created.Node()) {
		c.pushAll(created.Node(), c.collectedResources(class.classes))
	}
	c.push(created.Node(), NewUse{Classes: class.classes, Dispatch: class.dispatch, Supplied: given, Prefix: c.classPrefix(created.Class())})
	c.pushAll(created.Node(), c.createdAttributes(class.classes, created.Args()))
	c.pushAll(created.Node(), c.renderedByArguments(class.classes, created.Args(), contentSlots))
	c.passing(created.Node(), token.TextConstructor, receiving{classes: class.classes, calling: onClass, origin: unknownClasses()}, created.Args())
}

func (c *collector) classPrefix(class ast.Expr) string {
	if namesClass(class) {
		return ""
	}
	prefix, _ := c.typeOf(class.ID()).Prefix()
	return lexer.TrimLeadingSeparator(prefix)
}

func (c *collector) functionCall(call ast.Call) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		c.invoked(call)
		return
	}
	if candidates, ok := c.source.Candidates(fetch.Name(), names.Function); ok {
		functions := c.functions(candidates)
		if slices.ContainsFunc(makingFunctions, func(function string) bool { return listed(candidates, function) }) {
			c.makesWith(call.Args())
		}
		function, _, declared := c.declaredFunction(candidates)
		c.handTo(call.Args(), functionRecipient{declared: declared})
		c.conventional(call.Node(), conventionCall{function: candidates, args: call.Args(), callees: functions})
		c.arguments(call.Args(), functions)
		c.validatedByFunction(candidates, call.Args())
		if declared {
			c.implicitFunction(call.Node(), function, call.Args())
			c.handedArguments(function, call.Args())
		}
		c.push(call.Node(), FunctionUse{Candidates: candidates, Argument: c.argument(call.Args())})
	}
}

func (c *collector) invoked(call ast.Call) {
	c.place(call.Callee(), invokedPosition{})
	if partiallyApplied(call.Expr()) {
		return
	}
	receivers, _ := c.receiver(call.Callee())
	c.arguments(call.Args(), c.methods(receivers, token.TextInvoke, true))
}

func (c *collector) constant(fetch ast.ConstFetch) {
	if candidates, ok := c.source.Candidates(fetch.Name(), names.Constant); ok {
		c.push(fetch.Node(), ConstantUse{Candidates: candidates})
	}
}

func (c *collector) classConstant(fetch ast.ClassConstFetch) {
	class := c.classReference(fetch.Class())
	member, ok := c.memberName(fetch.Name())
	if !ok {
		c.pushAll(fetch.Node(), c.computed(fetch.Name(), computedMember{kind: target.Constant, receivers: class.classes, dispatch: class.dispatch}, func(member string) Reference {
			return ClassConstantUse{Member: member, Classes: class.classes, Dispatch: class.dispatch}
		}))
		return
	}
	if strings.EqualFold(member, token.TextClass) {
		return
	}
	c.push(fetch.Node(), ClassConstantUse{Member: member, Classes: class.classes, Dispatch: class.dispatch})
}

func (c *collector) keyed(fetch ast.ArrayDimFetch) {
	if fetch.Dim().IsNil() {
		return
	}
	if key, ok := index.LiteralKey(fetch.Dim(), c.source.Src); ok {
		c.keys[fetch.Array().ID()] = EntryKey{Name: key, Literal: true}
	}
}

func (c *collector) property(fetch ast.PropertyFetch) {
	receivers, _ := c.receiver(fetch.Object())
	member, ok := c.memberName(fetch.Name())
	magics := usageMagics[c.usages[fetch.ID()]]
	c.pushAll(fetch.Node(), c.propertyAttributes(fetch, member, ok))
	if !ok {
		c.pushAll(fetch.Node(), c.computed(fetch.Name(), computedMember{kind: target.Property, receivers: receivers, dispatch: Late, magics: magics}, func(member string) Reference {
			return PropertyUse{Member: member, Receivers: receivers, Dispatch: Late, Key: c.keys[fetch.ID()], Called: c.accesses[fetch.ID()]}
		}))
		return
	}
	for _, m := range magics {
		c.magic(fetch.Node(), m, member, ok, receivers, Late)
	}
	c.push(fetch.Node(), PropertyUse{Member: member, Receivers: receivers, Dispatch: Late, Key: c.keys[fetch.ID()], Called: c.accesses[fetch.ID()]})
}

func (c *collector) query(object ast.Expr) Classes {
	return queriedModels(c.h, c.dst, c.typeOf(object.ID()), c.this())
}

func (c *collector) argument(args ast.ArgList) argument {
	var found argument
	if args.Args().Len() == 0 {
		return found
	}
	for atom := range c.typeOf(args.Args().At(0).Value().ID()).Atoms() {
		switch atom.Kind() {
		case types.KindStringLit:
			found.names = append(found.names, atom.Literal())
		case types.KindClassStringLit:
			found.names = append(found.names, atom.Class())
		case types.KindClassString:
			if of := atom.Of(); !of.IsNil() && of.Kind() == types.KindNamed {
				found.names = append(found.names, of.Class())
			}
		case types.KindNamed:
			found.objects = append(found.objects, atom.Class())
		}
	}
	return found
}

func (c *collector) staticProperty(fetch ast.StaticPropertyFetch) {
	class := c.classReference(fetch.Class())
	variable, ok := ast.As[ast.Variable](fetch.Name())
	if !ok {
		c.push(fetch.Node(), AnyUse{Kind: target.Property, Receivers: class.classes, Dispatch: class.dispatch})
		return
	}
	c.push(fetch.Node(), PropertyUse{Member: ast.VariableName(c.source.Src, variable), Receivers: class.classes, Dispatch: class.dispatch})
}

func namesDynamically(source *index.Source) bool {
	dynamic := false
	ast.Walk(source.Tree.Program().Node(), func(n ast.Node) bool {
		if dynamic {
			return false
		}
		switch n.Kind() {
		case ast.KindMethodCall, ast.KindPropertyFetch, ast.KindStaticCall, ast.KindClassConstFetch:
			_, name, _ := ast.MemberAccess(n)
			_, literal := memberName(name, source.Src)
			dynamic = !literal
		case ast.KindStaticPropertyFetch:
			_, literal := ast.As[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](n).Name())
			dynamic = !literal
		}
		return true
	})
	return dynamic
}

type enclosing struct {
	method    string
	static    bool
	response  *response
	answering []ast.Span
	arrowBody ast.Span
	contained bool
	body      ast.Node
	flow      *bodyFlow
}

func staticMethod(method ast.Method) bool {
	for _, m := range method.Modifiers().All() {
		if m.Token() == token.Static {
			return true
		}
	}
	return false
}

func (c *collector) enclosing() *enclosing {
	if len(c.within) == 0 {
		return &enclosing{}
	}
	return c.within[len(c.within)-1]
}

func (c *collector) answering(n ast.Node) bool {
	at, e := n.Span(), c.enclosing()
	return at == e.arrowBody || slices.ContainsFunc(e.answering, func(answer ast.Span) bool {
		return answer.Start <= at.Start && at.End <= answer.End
	})
}

type receiving struct {
	classes Classes
	calling calling
	origin  Classes
}

func (c *collector) origin(object ast.Expr) Classes {
	if call, ok := ast.As[ast.StaticCall](object); ok {
		return c.classReference(call.Class()).classes
	}
	call, ok := ast.As[ast.Call](object)
	if !ok || call.Args().Args().Len() == 0 {
		return unknownClasses()
	}
	first := call.Args().Args().At(0)
	if first.Unpack() || !first.Name().IsNil() {
		return unknownClasses()
	}
	return c.passed(first.Value()).classes
}

func (c *collector) passing(n ast.Node, member string, on receiving, args ast.ArgList) {
	if !passedTo(member) {
		return
	}
	var arguments []passed
	open := false
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			open = true
			break
		}
		argument := c.passed(arg.Value())
		if on.calling == onClass && listed(dataCreates, member) {
			argument.payload = c.payload(arg.Value())
		}
		arguments = append(arguments, argument)
	}
	c.push(n, PassedUse{Member: member, Receivers: on.classes, Calling: on.calling, Origin: on.origin, Arguments: arguments, Open: open, Within: c.enclosing().method})
}

func (c *collector) returnedPassing(value ast.Expr) {
	e := c.enclosing()
	if !e.static || !returnsPassed(e.method) {
		return
	}
	c.push(value.Node(), PassedUse{Member: e.method, Receivers: c.own(c.frame()), Calling: onClass, Origin: unknownClasses(), Arguments: []passed{c.passed(value)}, Within: e.method})
}

func (c *collector) passed(e ast.Expr) passed {
	t := c.typeOf(e.ID())
	if t.IsNil() {
		return passed{classes: unknownClasses(), first: unknownClasses(), each: unknownClasses()}
	}
	var found passed
	var first, each []types.Type
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			found.strings = append(found.strings, text)
		}
		switch atom.Kind() {
		case types.KindShape:
			for item := range atom.Elems() {
				if key := item.Key(); !key.IsNil() && key.Kind() == types.KindIntLit && key.IntValue() == 0 {
					first = append(first, item.Value())
				}
				each = append(each, item.Value())
				c.literalStrings(&found, item.Value())
			}
		case types.KindList, types.KindArray:
			first = append(first, atom.Value())
			each = append(each, atom.Value())
			c.literalStrings(&found, atom.Value())
		case types.KindEnumCase:
			if value, ok := caseValue(c.h, atom.Class(), atom.Name()); ok {
				found.strings = append(found.strings, value)
			}
			each = append(each, atom)
		case types.KindNamed:
			if !c.h.Exists(atom.Class()) || !c.h.Is(atom.Class(), interfaceTraversable) {
				each = append(each, atom)
				continue
			}
			if atom.Len() == 0 {
				found.each = unknownClasses()
				continue
			}
			each = append(each, atom.At(atom.Len()-1))
		default:
			each = append(each, atom)
		}
	}
	found.strings = sortedSet(found.strings)
	found.classes = classesOf(t, c.this(), readClassNames)
	for _, item := range first {
		found.first = union(found.first, classesOf(item, c.this(), readClassNames))
	}
	for _, item := range each {
		found.each = union(found.each, classesOf(item, c.this(), readClassNames))
	}
	return found
}

func (c *collector) literalStrings(found *passed, t types.Type) {
	if t.IsNil() {
		return
	}
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			found.strings = append(found.strings, text)
		}
	}
}
