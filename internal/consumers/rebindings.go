package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classClosureCommand    = `Illuminate\Foundation\Console\ClosureCommand`
	classBladeCompiler     = `Illuminate\View\Compilers\BladeCompiler`
	classFilesystemAdapter = `Illuminate\Filesystem\FilesystemAdapter`
	classFactory           = `Illuminate\Database\Eloquent\Factories\Factory`
	traitRebindsCallbacks  = `Illuminate\Support\RebindsCallbacksToSelf`
	methodBind             = index.MethodBind
	methodBindTo           = "bindTo"
	methodFromCallable     = "fromCallable"
)

type rebindingKind uint8

const (
	bindsUnknown rebindingKind = iota
	bindsThisOnly
	bindsClassScope
	bindsDerivedScope
)

type rebinding struct {
	kind  rebindingKind
	this  string
	scope string
}

func rebindsTo(class string) rebinding {
	return rebinding{kind: bindsClassScope, this: class, scope: class}
}

func (r rebinding) merged(other rebinding) rebinding {
	if r != other {
		return rebinding{}
	}
	return r
}

type rebindings map[ast.NodeID]rebinding

func (r rebindings) add(closure ast.NodeID, by rebinding) {
	if seen, ok := r[closure]; ok {
		by = seen.merged(by)
	}
	r[closure] = by
}

type mixedMethods map[memberRef]rebinding

func (m mixedMethods) add(method memberRef, by rebinding) {
	if seen, ok := m[method]; ok {
		by = seen.merged(by)
	}
	m[method] = by
}

type frameworkRebinder struct {
	base      string
	closureAt int
	flagAt    int
	binds     func(receiver string) rebinding
}

var frameworkRebinders = map[string]frameworkRebinder{
	"command": {base: classConsoleKernel, closureAt: 1, binds: func(string) rebinding { return rebindsTo(classClosureCommand) }},
	"directive": {base: classBladeCompiler, closureAt: 1, flagAt: 2, binds: func(receiver string) rebinding {
		return rebinding{kind: bindsClassScope, this: receiver, scope: classBladeCompiler}
	}},
	"buildtemporaryurlsusing":       {base: classFilesystemAdapter, binds: rebindsTo},
	"buildtemporaryuploadurlsusing": {base: classFilesystemAdapter, binds: rebindsTo},
	"state":                         {base: classFactory, binds: func(receiver string) rebinding { return rebinding{kind: bindsThisOnly, this: receiver} }},
}

type pestRebinder struct {
	closureAt int
	static    bool
}

var pestRebinders = map[string]pestRebinder{
	pestTest:       {closureAt: 1},
	pestIt:         {closureAt: 1},
	pestBeforeEach: {},
	pestAfterEach:  {},
	"beforeall":    {static: true},
	"afterall":     {static: true},
}

type surroundings struct {
	pest    *pestCases
	takers  *nameTakers
	mixed   mixedMethods
	macros  passedTypes
	alone   *analyzer.Result
	lexical frame
}

func (r rebinding) frame(h *index.Hierarchy, lexical frame) frame {
	bound := frame{class: r.this}
	switch r.kind {
	case bindsUnknown:
		return frame{scope: index.Scope{Kind: index.Unbound}}
	case bindsThisOnly:
		bound.self, bound.parent, bound.scope = lexical.self, lexical.parent, lexical.scope
	case bindsClassScope:
		bound.self, bound.scope = r.scope, index.ScopeOf(r.scope)
		if class, ok := h.Class(r.scope); ok {
			bound.parent = class.Decl().Parent()
		}
	case bindsDerivedScope:
		bound.self, bound.parent, bound.scope = r.scope, r.scope, index.Scope{Kind: index.Derived, Class: r.scope}
	}
	if bound.class == "" {
		bound.class = bound.self
	}
	return bound
}

type heldClosure struct {
	closure  ast.NodeID
	variable variableOf
	by       rebinding
}

type variableOf struct {
	body ast.NodeID
	name string
}

type rebindingScan struct {
	c        *collector
	around   surroundings
	body     ast.NodeID
	method   string
	found    []heldClosure
	assigned map[variableOf]ast.NodeID
	varied   map[variableOf]bool
}

func (c *collector) rebindings(around surroundings) rebindings {
	s := &rebindingScan{c: c, around: around, assigned: map[variableOf]ast.NodeID{}, varied: map[variableOf]bool{}}
	s.walk(c.source.Tree().Program().Node())
	found := rebindings{}
	for _, held := range s.found {
		if held.variable == (variableOf{}) {
			found.add(held.closure, held.by)
			continue
		}
		if closure, ok := s.assigned[held.variable]; ok && !s.varied[held.variable] {
			found.add(closure, held.by)
		}
	}
	return found
}

func (s *rebindingScan) within(n ast.Node, body ast.NodeID, method string) {
	outerBody, outerMethod := s.body, s.method
	s.body, s.method = body, method
	ast.Children(n, s.walk)
	s.body, s.method = outerBody, outerMethod
}

func (s *rebindingScan) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			s.c.inClassLike(n, func() { ast.Children(n, s.walk) })
			return false
		case ast.KindMethod:
			s.within(n, n.ID(), s.c.text(ast.Narrow[ast.Method](n).Name().Node()))
			return false
		case ast.KindFunctionDecl, ast.KindClosure:
			s.within(n, n.ID(), "")
			return false
		case ast.KindArrowFunction:
			s.within(n, s.body, "")
			return false
		case ast.KindAssign:
			s.assign(ast.Narrow[ast.Assign](n))
		case ast.KindReturn:
			s.returned(ast.Narrow[ast.Return](n).Value())
		case ast.KindCall:
			s.pestHook(ast.Narrow[ast.Call](n))
		case ast.KindMethodCall:
			s.methodCall(ast.Narrow[ast.MethodCall](n))
		case ast.KindStaticCall:
			s.staticCall(ast.Narrow[ast.StaticCall](n))
		}
		return true
	})
}

func (s *rebindingScan) literal(e ast.Expr) (ast.NodeID, bool) {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return e.ID(), true
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		if callable, ok := argumentAt(call.Args(), 0); ok && s.closureCall(call, methodFromCallable) {
			return s.literal(callable)
		}
	}
	return 0, false
}

func (s *rebindingScan) closureCall(call ast.StaticCall, method string) bool {
	name, ok := s.c.memberName(call.Name())
	return ok && strings.EqualFold(name, method) && listed(s.c.classReference(call.Class()).classes.Known, closureClass)
}

func (s *rebindingScan) hold(e ast.Expr, by rebinding) {
	if closure, ok := s.literal(e); ok {
		s.found = append(s.found, heldClosure{closure: closure, by: by})
		return
	}
	if name, ok := s.c.variable(e); ok {
		s.found = append(s.found, heldClosure{variable: variableOf{body: s.body, name: name}, by: by})
		return
	}
	if call, ok := ast.As[ast.StaticCall](e); ok && s.closureCall(call, methodFromCallable) {
		if callable, ok := argumentAt(call.Args(), 0); ok {
			s.hold(callable, by)
		}
	}
}

func (s *rebindingScan) assign(assign ast.Assign) {
	name, ok := s.c.variable(assign.Target())
	if !ok || assign.Op() != token.Equals {
		return
	}
	variable := variableOf{body: s.body, name: name}
	closure, isClosure := s.literal(assign.Value())
	if _, again := s.assigned[variable]; again || !isClosure {
		s.varied[variable] = true
		return
	}
	s.assigned[variable] = closure
}

func (s *rebindingScan) returned(value ast.Expr) {
	if value.IsNil() || s.method == "" {
		return
	}
	if by, ok := s.around.mixed[refOf(s.c.frame().class, s.method)]; ok {
		s.hold(value, by)
	}
}

func (s *rebindingScan) pestHook(call ast.Call) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return
	}
	written, _ := pestFunction(s.c.source.Names(), fetch, s.c.src())
	name := index.ShortName(written)
	hook, ok := fold.Lookup(pestRebinders, name)
	if !ok || !s.around.pest.declares(name) {
		return
	}
	closure, ok := argumentAt(call.Args(), hook.closureAt)
	if !ok {
		return
	}
	testCase := s.around.pest.testCase(s.c.source.Path)
	by := rebinding{kind: bindsDerivedScope, scope: testCase}
	if !hook.static {
		by.this = testCase
	}
	s.hold(closure, by)
}

func (s *rebindingScan) methodCall(call ast.MethodCall) {
	member, ok := s.c.memberName(call.Name())
	if !ok {
		return
	}
	switch {
	case strings.EqualFold(member, methodBindTo):
		if by, ok := s.bound(call.Args(), 0); ok {
			s.hold(call.Object(), by)
		}
	case strings.EqualFold(member, methodCall):
		s.called(call)
	}
	receivers, _ := s.c.receiver(call.Object())
	s.registered(member, registeringCall{object: call.Object(), receivers: receivers, args: call.Args()})
}

func (s *rebindingScan) staticCall(call ast.StaticCall) {
	member, ok := s.c.memberName(call.Name())
	if !ok {
		return
	}
	if s.closureCall(call, methodBind) {
		closure, given := argumentAt(call.Args(), 0)
		if by, ok := s.bound(call.Args(), 1); ok && given {
			s.hold(closure, by)
		}
		return
	}
	s.registered(member, registeringCall{receivers: s.c.classReference(call.Class()).classes, args: call.Args()})
}

func (s *rebindingScan) called(call ast.MethodCall) {
	this, ok := argumentAt(call.Args(), 0)
	if !ok {
		return
	}
	objects, _ := s.c.receiver(this)
	class, ok := objects.one()
	switch {
	case !ok:
		s.hold(call.Object(), rebinding{})
	case class != usingClass:
		s.hold(call.Object(), rebindsTo(class))
	}
}

func (s *rebindingScan) bound(args ast.ArgList, thisAt int) (rebinding, bool) {
	this, ok := argumentAt(args, thisAt)
	if !ok {
		return rebinding{}, true
	}
	object, objectKnown := "", s.null(this)
	if !objectKnown {
		objects, _ := s.c.receiver(this)
		object, objectKnown = objects.one()
	}
	scope, kept, scopeKnown := s.scope(args, thisAt+1)
	switch {
	case !objectKnown || !scopeKnown:
		return rebinding{}, true
	case object == usingClass:
		return rebinding{}, !kept && scope != usingClass
	case kept:
		return rebinding{kind: bindsThisOnly, this: object}, true
	case scope == usingClass:
		return rebinding{}, true
	}
	return rebinding{kind: bindsClassScope, this: object, scope: scope}, true
}

func (s *rebindingScan) null(e ast.Expr) bool {
	t := s.c.typeOf(e.ID())
	return !t.IsNil() && t.Kind() == types.KindNull
}

func (s *rebindingScan) scope(args ast.ArgList, at int) (class string, kept, known bool) {
	e, ok := argumentAt(args, at)
	if !ok {
		return "", true, true
	}
	if literal, ok := ast.StringValue(e, s.c.src()); ok {
		return literal, strings.EqualFold(literal, token.TextStatic), true
	}
	if codex.IsThis(e, s.c.src()) {
		class, known = s.c.own(s.c.frame()).one()
		return class, false, known
	}
	class, known = s.c.classes(e.ID()).one()
	return class, false, known
}

func (s *rebindingScan) registered(member string, call registeringCall) {
	if strings.EqualFold(member, methodMacro) {
		s.rebinds(call, 1, func(class string) (rebinding, bool) {
			_, declared := s.c.h.Declaring(target.Method, class, methodMacro)
			return rebindsTo(class), call.static() || declared
		})
		return
	}
	if strings.EqualFold(member, methodExtend) {
		s.rebinds(call, 1, func(class string) (rebinding, bool) {
			declaring, ok := s.c.h.Declaring(target.Method, class, methodExtend)
			return rebindsTo(class), ok && s.c.h.UsesTrait(declaring, traitRebindsCallbacks)
		})
		return
	}
	rebinder, ok := fold.Lookup(frameworkRebinders, member)
	if !ok {
		return
	}
	binds, decided := s.flagged(call, rebinder.flagAt)
	if decided && !binds {
		return
	}
	s.rebinds(call, rebinder.closureAt, func(class string) (rebinding, bool) {
		if s.c.isA(class, rebinder.base) {
			if !decided {
				return rebinding{}, true
			}
			return rebinder.binds(class), true
		}
		_, declared := s.c.h.Declaring(target.Method, class, member)
		return rebinding{}, !declared
	})
}

func (s *rebindingScan) flagged(call registeringCall, at int) (set, decided bool) {
	if at == 0 {
		return true, true
	}
	flag, ok := call.argument(at)
	if !ok {
		return false, true
	}
	switch s.c.typeOf(flag.ID()).Kind() {
	case types.KindTrue:
		return true, true
	case types.KindFalse:
		return false, true
	}
	return false, false
}

func (s *rebindingScan) rebinds(call registeringCall, closureAt int, by func(class string) (rebinding, bool)) {
	closure, ok := call.argument(closureAt)
	if !ok {
		return
	}
	registrars := s.c.registrarsOf(call)
	var bound []rebinding
	for _, class := range registrars.Known {
		if r, ok := by(class); ok {
			bound = append(bound, r)
		}
	}
	switch {
	case registrars.Open || len(registrars.Known) == 0 || 0 < len(bound) && len(bound) < len(registrars.Known):
		s.hold(closure, rebinding{})
	case len(bound) > 0:
		merged := bound[0]
		for _, other := range bound[1:] {
			merged = merged.merged(other)
		}
		s.hold(closure, merged)
	}
}

func (c *collector) inClosure(n ast.Node, walk func()) {
	by, ok := c.rebound[n.ID()]
	if !ok {
		walk()
		return
	}
	f := by.frame(c.h, c.frame())
	c.derive(n, f)
	c.inFrame(f, walk)
}

func (c *collector) derive(closure ast.Node, f frame) {
	ast.Children(closure, func(child ast.Node) {
		ast.Walk(child, func(n ast.Node) bool {
			switch n.Kind() {
			case ast.KindClassDecl:
				return false
			case ast.KindClosure, ast.KindArrowFunction:
				_, rebound := c.rebound[n.ID()]
				return !rebound
			}
			if e, ok := ast.As[ast.Expr](n); ok {
				c.rootedAtThis(e, f)
			}
			return true
		})
	})
}

func (c *collector) rootedAtThis(e ast.Expr, f frame) (types.Type, bool) {
	if derived, ok := c.derived[e.ID()]; ok {
		return derived, true
	}
	var derived types.Type
	switch e.Kind() {
	case ast.KindVariable:
		if !codex.IsThis(e, c.source.Src) {
			return types.Type{}, false
		}
		if class, ok := classesOf(c.typeOf(e.ID()), "", readObjects).one(); ok && strings.EqualFold(class, f.class) {
			return types.Type{}, false
		}
		if f.class != "" {
			derived = c.dst.Named(f.class, types.Exact)
		}
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		object, ok := c.rootedAtThis(fetch.Object(), f)
		if !ok {
			return types.Type{}, false
		}
		derived = c.memberType(target.Property, object, fetch.Name(), f)
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		object, ok := c.rootedAtThis(call.Object(), f)
		if !ok {
			return types.Type{}, false
		}
		derived = c.memberType(target.Method, object, call.Name(), f)
	default:
		return types.Type{}, false
	}
	c.derived[e.ID()] = derived
	return derived, true
}

func (c *collector) memberType(kind target.Kind, object types.Type, name ast.Expr, f frame) types.Type {
	member, named := c.memberName(name)
	owners := classesOf(object, f.class, readObjects)
	if !named || owners.Open || len(owners.Known) == 0 {
		return types.Type{}
	}
	found := make([]types.Type, len(owners.Known))
	for i, class := range owners.Known {
		lookup, ok := c.h.Lookup(kind, class, member)
		if !ok {
			return types.Type{}
		}
		declared := lookup.Type(c.dst)
		if declared.IsNil() {
			return types.Type{}
		}
		found[i] = c.dst.Map(declared, func(atom types.Type) (types.Type, bool) {
			if atom.Kind() != types.KindNamed || atom.Late() == types.Exact {
				return types.Type{}, false
			}
			return c.dst.Named(class, types.Exact, slices.Collect(atom.Elems())...), true
		})
	}
	return c.dst.Union(found...)
}
