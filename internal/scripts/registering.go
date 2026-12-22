package scripts

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	registerMethod     = "register"
	bootMethod         = "boot"
	baseProviders      = "registerbaseserviceproviders"
	ApplicationBuilder = `Illuminate\Foundation\Configuration\ApplicationBuilder`
	appProperty        = "app"
	appFunction        = "app"
	providerArgument   = "provider"
	callbackArgument   = "callback"
)

var bootingMethods = map[string]bool{"booting": true, "booted": true}

type Registered uint8

const (
	Always Registered = iota
	Conditionally
)

var registeredNames = [...]string{Always: "always", Conditionally: "conditionally"}

func (r Registered) MarshalText() ([]byte, error) { return []byte(registeredNames[r]), nil }

type Provider struct {
	Class      string
	Registered Registered
}

type timing uint8

const (
	immediate timing = iota
	whileBooting
)

type registersProvider struct{ given Location }

type callsMethod struct {
	class     Owner
	method    string
	arguments []callArgument
}

type providerAct interface{ isProviderAct() }

func (registersProvider) isProviderAct() {}
func (callsMethod) isProviderAct()       {}

type providerStep struct {
	line       int
	registered Registered
	timing     timing
	act        providerAct
}

type stepCollector struct {
	reader
	class     string
	lines     ast.Lines
	branching int
	timing    timing
	exited    []bool
	booting   map[uint32]bool
	found     []providerStep
}

func (c *parsedClass) steps(method ast.Method) []providerStep {
	if method.Body().IsNil() {
		return nil
	}
	s := &stepCollector{reader: c.reader(), class: c.name(), lines: ast.NewLines(c.src), exited: []bool{false}, booting: map[uint32]bool{}}
	s.bindParameters(method.Params())
	s.node(method.Body().Node())
	return s.found
}

func (s *stepCollector) node(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindFunctionDecl:
		return
	case ast.KindIf, ast.KindSwitch, ast.KindFor, ast.KindWhile, ast.KindDoWhile, ast.KindTry, ast.KindTernary, ast.KindMatch:
		s.branch(n)
		return
	case ast.KindBinary:
		if shortCircuits(ast.Narrow[ast.Binary](n).Op()) {
			s.branch(n)
			return
		}
	case ast.KindForeach:
		s.foreach(ast.Narrow[ast.Foreach](n))
		return
	case ast.KindClosure, ast.KindArrowFunction:
		s.closure(n)
		return
	case ast.KindAssign:
		s.bindAssigned(ast.Narrow[ast.Assign](n))
	case ast.KindReturn, ast.KindThrow:
		if s.branching > 0 {
			s.exited[len(s.exited)-1] = true
		}
	case ast.KindMethodCall:
		s.methodCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindStaticCall:
		s.staticCall(ast.Narrow[ast.StaticCall](n))
	}
	ast.Children(n, s.node)
}

func shortCircuits(op token.Kind) bool {
	switch op {
	case token.BooleanAnd, token.BooleanOr, token.And, token.Or, token.Coalesce:
		return true
	}
	return false
}

func (s *stepCollector) branch(n ast.Node) {
	s.branching++
	ast.Children(n, s.node)
	s.branching--
}

func (s *stepCollector) foreach(loop ast.Foreach) {
	mark := len(s.bound)
	subject := s.providers(loop.Subject())
	if name, ok := s.variableName(loop.Value()); ok {
		s.bound = append(s.bound, binding{variable: name, location: subject})
	}
	if iterates(subject) {
		ast.Children(loop.Node(), s.node)
	} else {
		s.branch(loop.Node())
	}
	s.bound = s.bound[:mark]
}

func iterates(subject Location) bool {
	switch subject := subject.(type) {
	case property:
		return true
	case each:
		return len(subject) > 0
	}
	return false
}

func (s *stepCollector) closure(n ast.Node) {
	enclosing, branching := s.timing, s.branching
	if s.booting[n.Span().Start] {
		s.timing = whileBooting
	} else {
		s.branching++
	}
	s.exited = append(s.exited, false)
	ast.Children(n, s.node)
	s.exited = s.exited[:len(s.exited)-1]
	s.timing, s.branching = enclosing, branching
}

func (s *stepCollector) push(offset uint32, act providerAct) {
	step := providerStep{timing: s.timing, act: act}
	at, _ := s.lines.Position(offset)
	step.line = at + 1
	if s.branching > 0 || slices.Contains(s.exited, true) {
		step.registered = Conditionally
	}
	s.found = append(s.found, step)
}

func (s *stepCollector) register(list ast.ArgList, offset uint32) {
	var given Location = unknown{}
	if provider, ok := s.argument(list, 0, providerArgument); ok {
		given = s.providers(provider)
	}
	s.push(offset, registersProvider{given: given})
}

func (s *stepCollector) call(class Owner, method string, list ast.ArgList, offset uint32) {
	s.push(offset, callsMethod{class: class, method: lower(method), arguments: s.callArguments(list)})
}

func (s *stepCollector) isThis(e ast.Expr) bool {
	name, ok := s.variableName(e)
	return ok && name == token.TextThis
}

func (s *stepCollector) isApplication(object ast.Expr) bool {
	if fetch, ok := ast.As[ast.PropertyFetch](object); ok {
		name, named := s.identifier(fetch.Name())
		return named && name == appProperty && s.isThis(fetch.Object())
	}
	call, ok := ast.As[ast.Call](object)
	if !ok || call.Args().Args().Len() > 0 {
		return false
	}
	name, ok := s.functionName(call.Callee())
	return ok && name == appFunction
}

func (s *stepCollector) methodCall(call ast.MethodCall) {
	method, ok := s.identifier(call.Name())
	if !ok {
		return
	}
	this := s.isThis(call.Object())
	application := s.isApplication(call.Object()) || this && sameClass(s.class, ApplicationClass)
	name := lower(method)
	if bootingMethods[name] && (application || this) {
		if callback, ok := s.argument(call.Args(), 0, callbackArgument); ok {
			s.booting[callback.Span().Start] = true
		}
	}
	switch {
	case application && name == registerMethod:
		s.register(call.Args(), call.Span().Start)
	case this:
		s.call(Owner{relation: late}, name, call.Args(), call.Span().Start)
	}
}

func (s *stepCollector) staticCall(call ast.StaticCall) {
	method, ok := s.identifier(call.Name())
	if !ok {
		return
	}
	class, ok := s.owner(call.Class())
	switch {
	case !ok:
	case class.relation != named:
		s.call(class, method, call.Args(), call.Span().Start)
	case lower(method) == registerMethod && sameClass(class.class, appFacade):
		s.register(call.Args(), call.Span().Start)
	}
}

func (r reader) providers(e ast.Expr) Location {
	switch e.Kind() {
	case ast.KindNew:
		if class, ok := r.owner(ast.Narrow[ast.New](e).Class()); ok {
			return classOf{class}
		}
	case ast.KindClassConstFetch:
		fetch := ast.Narrow[ast.ClassConstFetch](e)
		if name, ok := r.identifier(fetch.Name()); ok && lower(name) == token.TextClass {
			if class, ok := r.owner(fetch.Class()); ok {
				return classOf{class}
			}
		}
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		if object, ok := r.variableName(fetch.Object()); ok && object == token.TextThis {
			if name, ok := r.identifier(fetch.Name()); ok {
				return property(name)
			}
		}
	}
	return r.location(e)
}

type classMethod struct{ class, method string }

type branches uint8

const (
	respected branches = iota
	idempotent
)

type running struct {
	frame      frame
	registered Registered
	timing     timing
	branches   branches
	visiting   map[classMethod]bool
}

type registering struct {
	resolver    *resolver
	found       []Provider
	positions   map[string]int
	deferred    []Provider
	steps       map[classMethod][]providerStep
	files       map[string]bool
	unevaluated map[Unfollowed]bool
}

func newRegistering(r *resolver) *registering {
	return &registering{resolver: r, positions: map[string]int{}, steps: map[classMethod][]providerStep{}, files: map[string]bool{}, unevaluated: map[Unfollowed]bool{}}
}

func (g *registering) report(path string, line int, cause Cause) {
	g.unevaluated[Unfollowed{Path: path, Line: line, Cause: cause}] = true
}

func (g *registering) register(p Provider) {
	key := classKey(p.Class)
	at, seen := g.positions[key]
	switch {
	case !seen:
		p.Class = strings.TrimPrefix(p.Class, token.TextNamespaceSeparator)
		g.positions[key] = len(g.found)
		g.found = append(g.found, p)
	case g.found[at].Registered <= p.Registered:
		return
	default:
		g.found[at].Registered = p.Registered
	}
	g.enter(p, registerMethod, respected)
}

func (g *registering) enter(p Provider, method string, b branches) {
	g.run(p.Class, method, running{frame: frame{late: p.Class}, registered: p.Registered, branches: b, visiting: map[classMethod]bool{}})
}

func (g *registering) build(methods []string) {
	for _, method := range methods {
		g.enter(Provider{Class: ApplicationBuilder}, method, idempotent)
	}
}

func (g *registering) boot() {
	for booted := 0; booted < len(g.found) || len(g.deferred) > 0; {
		if len(g.deferred) > 0 {
			next := g.deferred[0]
			g.deferred = g.deferred[1:]
			g.register(next)
			continue
		}
		g.enter(g.found[booted], bootMethod, respected)
		booted++
	}
}

func (g *registering) run(class, method string, in running) {
	owner, declared, ok := g.resolver.methodOf(class, method)
	if !ok {
		return
	}
	at := classMethod{classKey(owner.name()), method}
	if in.visiting[at] {
		return
	}
	in.visiting[at] = true
	defer delete(in.visiting, at)
	steps, ok := g.steps[at]
	if !ok {
		steps = declared.in.steps(declared.method)
		g.steps[at] = steps
		g.files[declared.in.path] = true
	}
	in.frame.own = &enclosing{name: owner.name(), parent: owner.parent()}
	in.frame.directory = path.Dir(declared.in.path)
	for _, step := range steps {
		next := in
		if in.branches == respected {
			next.registered = max(in.registered, step.registered)
		}
		next.timing = max(in.timing, step.timing)
		switch act := step.act.(type) {
		case registersProvider:
			classes, ok := g.resolver.values(act.given, next.frame)
			if !ok {
				g.report(declared.in.path, step.line, UnevaluatedProvider)
			}
			for _, class := range classes {
				g.add(Provider{Class: class, Registered: next.registered}, next.timing)
			}
		case callsMethod:
			start, ok := next.frame.start(act.class)
			if !ok {
				continue
			}
			next.frame.arguments = g.resolver.argumentValues(act.arguments, in.frame)
			g.run(start, act.method, next)
		}
	}
}

func (g *registering) add(p Provider, t timing) {
	if t == whileBooting {
		g.deferred = append(g.deferred, p)
		return
	}
	g.register(p)
}
