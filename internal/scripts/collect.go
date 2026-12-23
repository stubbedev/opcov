package scripts

import (
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

const (
	RouteFacade    = `Illuminate\Support\Facades\Route`
	RouterVariable = "router"
	WithRouting    = "withrouting"
	LoadRoutesFrom = "loadroutesfrom"
	WebRoutes      = "web"
	APIRoutes      = "api"
	collectHelper  = "collect"
)

type loading uint8

const (
	certain loading = iota
	possible
)

type Registration uint8

const (
	ViewsRegistration Registration = iota
	NamespaceRegistration
	LocationRegistration
	AnonymousComponentsRegistration
	LivewireRegistration
)

type viewLoad struct {
	registration Registration
	namespace    Location
}

type inclusion struct {
	line      int
	loading   loading
	enclosing *enclosing
	method    string
	within    string
	location  Location
	view      *viewLoad
}

func (i inclusion) enclosingClass() string {
	if i.enclosing == nil {
		return token.TextNone
	}
	return i.enclosing.name
}

type receiverKind uint8

const (
	classReceiver receiverKind = iota
	unknownReceiver
)

type callArgument struct {
	name     string
	location Location
}

type callSite struct {
	line      int
	caller    *enclosing
	receiver  receiverKind
	owner     Owner
	method    string
	arguments []callArgument
}

type Loads struct {
	inclusions Inclusions
	calls      []callSite
}

type scope struct {
	method string
	mark   int
}

type callback struct {
	offset   uint32
	iterated Location
}

type collector struct {
	reader
	lines     ast.Lines
	methods   map[string]bool
	classes   []*enclosing
	scopes    []scope
	callbacks []callback
	services  Services
	found     Loads
}

// Syntax is the tree of a script and the names it resolves to.
type Syntax struct {
	Tree  *ast.File
	Names *names.Table
}

type Inclusions []inclusion

type Parsed struct {
	Abs string
	Src string

	syntax     func() Syntax
	lowered    func() string
	inclusions func() Inclusions
}

func NewParsed(abs, src string, syntax func() Syntax) Parsed {
	p := Parsed{Abs: abs, Src: src, syntax: syntax, lowered: sync.OnceValue(func() string { return lower(src) })}
	unlinked := p
	p.inclusions = sync.OnceValue(func() Inclusions { return collect(unlinked, nil).inclusions })
	return p
}

func (p Parsed) Including(known Inclusions) Parsed {
	p.inclusions = func() Inclusions { return known }
	return p
}

func (p Parsed) Tree() *ast.File { return p.syntax().Tree }

func (p Parsed) Names() *names.Table { return p.syntax().Names }

func (p Parsed) Lowered() string { return p.lowered() }

func (p Parsed) Inclusions() Inclusions { return p.inclusions() }

func (p Parsed) names(methods map[string]bool) bool {
	for method := range methods {
		if strings.Contains(p.lowered(), method) {
			return true
		}
	}
	return false
}

func collect(p Parsed, methods map[string]bool) Loads {
	c := &collector{src: p.Src, names: p.Names(), lines: ast.NewLines(p.Src), methods: methods}
	c.node(p.Tree().Program().Node())
	return c.found
}

func (c *collector) line(offset uint32) int {
	line, _ := c.lines.Position(offset)
	return line + 1
}

func (c *collector) enclosing() *enclosing {
	if len(c.classes) == 0 {
		return nil
	}
	return c.classes[len(c.classes)-1]
}

func (c *collector) within() string {
	for _, s := range slices.Backward(c.scopes) {
		if s.method != token.TextNone {
			return s.method
		}
	}
	return token.TextNone
}

func (c *collector) node(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl:
		decl := ast.Narrow[ast.ClassDecl](n)
		if decl.Name().IsNil() {
			c.nested(n, nil)
			return
		}
		declared := &enclosing{name: names.NameOf(c.names, decl.Name(), c.src)}
		if extends := decl.Extends(); !extends.IsNil() {
			declared.parent = c.resolved(extends)
		}
		for _, modifier := range decl.Modifiers().All() {
			declared.abstract = declared.abstract || modifier.Token() == token.Abstract
		}
		c.nested(n, declared)
		return
	case ast.KindEnumDecl:
		c.nested(n, &enclosing{name: names.NameOf(c.names, ast.Narrow[ast.EnumDecl](n).Name(), c.src)})
		return
	case ast.KindInterfaceDecl:
		c.nested(n, &enclosing{name: names.NameOf(c.names, ast.Narrow[ast.InterfaceDecl](n).Name(), c.src)})
		return
	case ast.KindTraitDecl:
		c.nested(n, nil)
		return
	case ast.KindMethod:
		m := ast.Narrow[ast.Method](n)
		c.function(n, c.text(m.Name().Node()), m.Params())
		return
	case ast.KindFunctionDecl:
		c.function(n, token.TextNone, ast.Narrow[ast.FunctionDecl](n).Params())
		return
	case ast.KindClosure:
		c.function(n, token.TextNone, ast.Narrow[ast.Closure](n).Params())
		return
	case ast.KindArrowFunction:
		c.function(n, token.TextNone, ast.Narrow[ast.ArrowFunction](n).Params())
		return
	case ast.KindForeach:
		c.foreach(ast.Narrow[ast.Foreach](n))
		return
	case ast.KindAssign:
		c.bindAssigned(ast.Narrow[ast.Assign](n))
	case ast.KindInclude:
		c.script(certain, ast.Narrow[ast.Include](n).Operand(), n.Span().Start)
	case ast.KindCall:
		c.functionCall(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall:
		c.methodCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindStaticCall:
		c.staticCall(ast.Narrow[ast.StaticCall](n))
	}
	ast.Children(n, c.node)
}

func (c *collector) nested(n ast.Node, declared *enclosing) {
	c.classes = append(c.classes, declared)
	ast.Children(n, c.node)
	c.classes = c.classes[:len(c.classes)-1]
}

func (c *collector) function(n ast.Node, method string, params ast.Nodes[ast.Param]) {
	mark := len(c.bound)
	var iterated Location
	for _, cb := range slices.Backward(c.callbacks) {
		if cb.offset == n.Span().Start {
			iterated = cb.iterated
			break
		}
	}
	if method != token.TextNone {
		c.bindParameters(params)
	} else {
		c.bindIterated(params, iterated)
	}
	c.services.Enter(Reader{c.reader}, n.Span().Start, params)
	c.scopes = append(c.scopes, scope{method: method, mark: mark})
	ast.Children(n, c.node)
	c.scopes = c.scopes[:len(c.scopes)-1]
	c.services.Leave()
	c.bound = c.bound[:mark]
}

func (c *collector) bindIterated(params ast.Nodes[ast.Param], iterated Location) {
	for position, param := range params.All() {
		var bound Location = unknown{}
		if position == 0 && iterated != nil && !param.Variadic() {
			bound = iterated
		}
		c.bound = append(c.bound, binding{variable: ast.VariableName(c.src, param.Var()), location: bound})
	}
}

func (c *collector) foreach(loop ast.Foreach) {
	mark := len(c.bound)
	if name, ok := c.variableName(loop.Value()); ok {
		c.bound = append(c.bound, binding{variable: name, location: c.location(loop.Subject())})
	}
	ast.Children(loop.Node(), c.node)
	c.bound = c.bound[:mark]
}

func (c *collector) record(l loading, location Location, offset uint32) {
	c.found.inclusions = append(c.found.inclusions, c.inclusion(l, location, offset))
}

func (c *collector) inclusion(l loading, location Location, offset uint32) inclusion {
	within := c.within()
	method := token.TextNone
	if takesArguments(location) {
		method = within
	}
	return inclusion{line: c.line(offset), loading: l, enclosing: c.enclosing(), method: method, within: lower(within), location: location}
}

func (c *collector) recordView(location Location, registration Registration, namespace Location, offset uint32) {
	i := c.inclusion(certain, location, offset)
	i.view = &viewLoad{registration: registration, namespace: namespace}
	c.found.inclusions = append(c.found.inclusions, i)
}

func (c *collector) located(list ast.ArgList, position int, name string) Location {
	if value, ok := c.argument(list, position, name); ok {
		return c.location(value)
	}
	return unknown{}
}

func (c *collector) viewRegistration(service ViewService, method string, list ast.ArgList, offset uint32) {
	registered := func(position int, name string, registration Registration, namespace Location) {
		if value, ok := c.argument(list, position, name); ok {
			c.recordView(c.location(value), registration, namespace, offset)
		}
	}
	switch {
	case service == ViewFactory || service == ViewFinder:
		switch method {
		case "addnamespace", "prependnamespace", "replacenamespace":
			registered(1, "hints", NamespaceRegistration, c.located(list, 0, "namespace"))
		case "addlocation", "prependlocation":
			registered(0, "location", LocationRegistration, unknown{})
		case "setpaths":
			if service == ViewFinder {
				registered(0, "paths", LocationRegistration, unknown{})
			}
		}
	case service == BladeCompiler && method == "anonymouscomponentpath":
		registered(0, "path", AnonymousComponentsRegistration, c.located(list, 1, "prefix"))
	case service == LivewireManager && method == "addlocation":
		registered(0, "viewPath", LivewireRegistration, unknown{})
	case service == LivewireManager && method == "addnamespace":
		registered(1, "viewPath", LivewireRegistration, c.located(list, 0, "namespace"))
	}
}

func (c *collector) script(l loading, e ast.Expr, offset uint32) {
	if isCallable(e) {
		return
	}
	c.record(l, c.location(e), offset)
}

func (c *collector) routed(object ast.Expr) bool {
	switch object.Kind() {
	case ast.KindMethodCall:
		return c.routed(ast.Narrow[ast.MethodCall](object).Object())
	case ast.KindStaticCall:
		return c.isClass(ast.Narrow[ast.StaticCall](object).Class(), RouteFacade)
	case ast.KindVariable:
		name, _ := c.variableName(object)
		return name == RouterVariable
	}
	return false
}

func (c *collector) group(list ast.ArgList, routed bool, offset uint32) {
	args := list.Args()
	if args.Len() == 0 {
		return
	}
	l := possible
	if routed {
		l = certain
	}
	c.script(l, args.At(args.Len()-1).Value(), offset)
}

func (c *collector) required(list ast.ArgList, offset uint32) {
	if path, ok := c.argument(list, 0, "path"); ok {
		c.script(certain, path, offset)
	}
}

func (c *collector) callSite(receiver receiverKind, owner Owner, method string, list ast.ArgList, offset uint32) {
	if !fold.Get(c.methods, method) {
		return
	}
	c.found.calls = append(c.found.calls, callSite{
		line: c.line(offset), caller: c.enclosing(), receiver: receiver, owner: owner, method: lower(method), arguments: c.callArguments(list),
	})
}

func (c *collector) iteratedBy(callbackExpr, iterated ast.Expr) {
	if !isCallable(callbackExpr) {
		return
	}
	c.callbacks = append(c.callbacks, callback{offset: callbackExpr.Span().Start, iterated: c.location(iterated)})
}

func (c *collector) functionCall(call ast.Call) {
	name, ok := c.functionName(call.Callee())
	if !ok {
		return
	}
	list := call.Args()
	var callbackExpr, iterated ast.Expr
	var found, listed bool
	switch name {
	case "array_map":
		callbackExpr, found = c.argument(list, 0, "callback")
		iterated, listed = c.argument(list, 1, "array")
	case "array_walk":
		callbackExpr, found = c.argument(list, 1, "callback")
		iterated, listed = c.argument(list, 0, "array")
	}
	if found && listed {
		c.iteratedBy(callbackExpr, iterated)
	}
}

func (c *collector) methodCall(call ast.MethodCall) {
	method, ok := c.identifier(call.Name())
	if !ok {
		return
	}
	offset := call.Span().Start
	object := call.Object()
	receiver := unknownReceiver
	var owner Owner
	if name, isVariable := c.variableName(object); isVariable && name == token.TextThis {
		receiver, owner = classReceiver, Owner{relation: late}
	}
	c.callSite(receiver, owner, method, call.Args(), offset)
	list := call.Args()
	name := lower(method)
	r := Reader{c.reader}
	if service, ok := c.services.Service(r, object); ok {
		c.viewRegistration(service, name, list, offset)
	}
	c.services.Resolving(r, method, list)
	if name == "each" || name == "map" {
		c.collected(object, list)
	}
	switch {
	case name == "group":
		c.group(list, c.routed(object), offset)
	case name == "requireonce" || name == "getrequire" || name == "require" && c.isFilesystem(object):
		c.required(list, offset)
	case name == "path" && c.isMigrator(object):
		if p, ok := c.argument(list, 0, "path"); ok {
			c.record(certain, migrations{c.location(p)}, offset)
		}
	case name == "loadmigrationsfrom":
		if p, ok := c.argument(list, 0, "paths"); ok {
			c.record(certain, migrations{c.location(p)}, offset)
		}
	case name == "loadviewsfrom":
		if p, ok := c.argument(list, 0, "path"); ok {
			c.recordView(c.location(p), ViewsRegistration, c.located(list, 1, "namespace"), offset)
		}
	default:
		for _, wanted := range scriptArguments[name] {
			if value, ok := c.argument(list, wanted.Position, wanted.Name); ok {
				c.script(certain, value, offset)
			}
		}
	}
}

func (c *collector) collected(object ast.Expr, list ast.ArgList) {
	call, ok := ast.As[ast.Call](object)
	if !ok {
		return
	}
	if name, ok := c.functionName(call.Callee()); !ok || name != collectHelper {
		return
	}
	iterated, listed := c.argument(call.Args(), 0, "value")
	callbackExpr, found := c.argument(list, 0, "callback")
	if listed && found {
		c.iteratedBy(callbackExpr, iterated)
	}
}

type NamedArgument struct {
	Position int
	Name     string
}

var RoutingFiles = []NamedArgument{{1, WebRoutes}, {2, APIRoutes}, {3, "commands"}, {4, "channels"}}

var scriptArguments = map[string][]NamedArgument{
	LoadRoutesFrom:         {{0, "path"}},
	"withbroadcasting":     {{0, "channels"}},
	"withcommands":         {{0, "commands"}},
	"addcommandroutepaths": {{0, "paths"}},
	WithRouting:            RoutingFiles,
}

func (c *collector) staticCall(call ast.StaticCall) {
	method, ok := c.identifier(call.Name())
	if !ok {
		return
	}
	offset := call.Span().Start
	list := call.Args()
	if owner, ok := c.owner(call.Class()); ok {
		c.callSite(classReceiver, owner, method, list, offset)
	}
	name := lower(method)
	if name == "group" {
		c.group(list, c.isClass(call.Class(), RouteFacade), offset)
	}
	if c.isClass(call.Class(), fileFacade) && (name == "requireonce" || name == "getrequire" || name == "require") {
		c.required(list, offset)
	}
	if service, ok := (Reader{c.reader}).ViewService(call.Class()); ok {
		c.viewRegistration(service, name, list, offset)
	}
}

func SameLoads(a, b Parsed) bool {
	return reflect.DeepEqual(a.inclusions(), b.inclusions())
}
