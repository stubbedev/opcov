package evaluate

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	ClassDispatcher     = `Illuminate\Contracts\Events\Dispatcher`
	ClassEventFacade    = `Illuminate\Support\Facades\Event`
	ClassEventProvider  = `Illuminate\Foundation\Support\Providers\EventServiceProvider`
	classDiscoverEvents = `Illuminate\Foundation\Events\DiscoverEvents`
	ClassContainer      = `Illuminate\Contracts\Container\Container`
	classArr            = `Illuminate\Support\Arr`
	functionQueueable   = `illuminate\events\queueable`
	bindingEvents       = "events"
	MethodSubscribe     = "subscribe"

	deepestCall = 8
	mostRounds  = 16
	nestedShift = 2
)

type Registering uint8

const (
	Listens Registering = iota
	Subscribes
	DisablesDiscovery
	SetsDiscoveryPaths
	AddsDiscoveryPaths
	Configures
	WithEvents
	GuessesClassNames
)

type registrar struct {
	registering Registering
	objects     []string
	classes     []string
	parameters  []string
}

var registrars = map[string]registrar{
	"listen":                 {Listens, []string{ClassDispatcher}, []string{ClassEventFacade}, []string{"events", "listener"}},
	MethodSubscribe:          {Subscribes, []string{ClassDispatcher}, []string{ClassEventFacade}, []string{"subscriber"}},
	"disableeventdiscovery":  {DisablesDiscovery, nil, []string{ClassEventProvider}, nil},
	"seteventdiscoverypaths": {SetsDiscoveryPaths, nil, []string{ClassEventProvider}, []string{"paths"}},
	"addeventdiscoverypaths": {AddsDiscoveryPaths, nil, []string{ClassEventProvider}, []string{"paths"}},
	"configure":              {Configures, nil, []string{scripts.ApplicationClass}, nil},
	"withevents":             {WithEvents, []string{scripts.ApplicationBuilder}, nil, []string{"discover"}},
	"guessclassnamesusing":   {GuessesClassNames, nil, []string{classDiscoverEvents}, nil},
}

func Registers(method string) bool {
	_, ok := fold.Lookup(registrars, method)
	return ok
}

type Found struct {
	Registering Registering
	Given       []Possible
}

type TypeOf func(ast.Expr) types.Type

type unit struct {
	owner     string
	method    string
	within    string
	params    ast.Nodes[ast.Param]
	stmts     ast.Nodes[ast.Stmt]
	returned  ast.Expr
	registers bool
}

type view struct {
	source  *index.Source
	units   []*unit
	initial map[initializer]*unit
	inspect func(*index.Source) TypeOf
	typeOf  TypeOf
}

func (v *view) of(e ast.Expr) Possible {
	if v.typeOf == nil {
		v.typeOf = v.inspect(v.source)
	}
	return OfType(v.typeOf(e))
}

func (v *view) text(n ast.Node) string { return n.Span().Text(v.source.Src) }

func (v *view) method(class, name string) (*unit, bool) {
	for _, u := range v.units {
		if u.method != "" && strings.EqualFold(u.owner, class) && strings.EqualFold(u.method, name) {
			return u, true
		}
	}
	return nil, false
}

type member struct{ class, name string }

type initializer struct {
	kind target.Kind
	member
}

func memberOf(class, name string) member {
	return member{strings.ToLower(class), strings.ToLower(name)}
}

type arguments struct {
	positional []Possible
	named      map[string]Possible
}

type frame struct {
	own        string
	late       string
	this       string
	arguments  *arguments
	properties map[string]Possible
}

type invocation struct {
	at    member
	frame string
}

type ran struct {
	returned   Possible
	properties map[string]Possible
	found      []Found
}

type Context struct {
	Hierarchy *index.Hierarchy
	App, Base string
	Parsed    func(class string) (*index.Source, bool)
	Inspect   func(*index.Source) TypeOf
}

type Evaluator struct {
	Context
	views        map[string]*view
	found        []Found
	stack        []member
	calls        map[invocation]ran
	assumed      map[member]Possible
	writers      map[string][]writer
	initializing map[initializer]bool
	dst          *types.Arena
}

func New(c Context) *Evaluator {
	return &Evaluator{Context: c, views: map[string]*view{}, calls: map[invocation]ran{}, assumed: map[member]Possible{}, initializing: map[initializer]bool{}, dst: types.NewArena()}
}

func (e *Evaluator) Take() []Found {
	found := e.found
	e.found = nil
	return found
}

func (e *Evaluator) Assume(class, property string, value Possible) {
	at := member{strings.ToLower(class), property}
	e.assumed[at] = e.assumed[at].Or(value)
	clear(e.calls)
}

func (e *Evaluator) Property(class, name string) (Possible, bool) {
	if assumed, ok := e.assumed[member{strings.ToLower(class), name}]; ok {
		return assumed, true
	}
	return e.initial(target.Property, class, name)
}

func (e *Evaluator) constant(class, name string) (Possible, bool) {
	return e.initial(target.Constant, class, name)
}

func (e *Evaluator) initial(kind target.Kind, class, name string) (Possible, bool) {
	declared, ok := e.Hierarchy.Lookup(kind, class, name)
	if !ok || declared.Member().Value().IsNil() {
		return Possible{}, false
	}
	declaring := declared.Declaring().Name()
	if v, ok := e.declaringView(declaring); ok {
		at := initializer{kind, member{declaring, name}}
		if u, ok := v.initial[at]; ok && !e.initializing[at] {
			e.initializing[at] = true
			defer delete(e.initializing, at)
			return e.run(v, u, frame{own: declaring, late: class}).returned, true
		}
	}
	return OfType(declared.ValueType(e.dst)), true
}

func (e *Evaluator) is(class, ancestor string) bool {
	return e.Hierarchy.Is(strings.TrimPrefix(class, token.TextNamespaceSeparator), ancestor)
}

func (e *Evaluator) viewOf(source *index.Source) *view {
	if v, ok := e.views[source.Abs]; ok {
		return v
	}
	scan := unitsOf(source)
	v := &view{source: source, units: scan.units, initial: scan.initial, inspect: e.Inspect}
	e.views[source.Abs] = v
	return v
}

func (e *Evaluator) declaringView(class string) (*view, bool) {
	source, ok := e.Parsed(class)
	if !ok {
		return nil, false
	}
	return e.viewOf(source), true
}

func (e *Evaluator) Registrations(source *index.Source) {
	v := e.viewOf(source)
	for _, u := range v.units {
		if u.registers && !strings.EqualFold(u.method, MethodSubscribe) {
			e.run(v, u, frame{own: u.owner, late: u.owner, this: u.owner})
		}
	}
}

func (e *Evaluator) Returned(source *index.Source) Possible {
	v := e.viewOf(source)
	return e.run(v, v.units[0], frame{}).returned
}

func (e *Evaluator) Call(class, method string, given ...Possible) (Possible, bool) {
	r, ok := e.invoke(class, method, frame{late: class, this: class, arguments: &arguments{positional: given}})
	return r.returned, ok
}

func (e *Evaluator) Properties(class string, methods ...string) map[string]Possible {
	var held map[string]Possible
	for _, method := range methods {
		if r, ok := e.invoke(class, method, frame{late: class, this: class, arguments: &arguments{}, properties: held}); ok {
			held = r.properties
		}
	}
	return held
}

func (f frame) id() string {
	parts := []string{f.late, f.this}
	if f.arguments != nil {
		for _, value := range f.arguments.positional {
			parts = append(parts, value.id())
		}
		parts = append(parts, idsOf(f.arguments.named)...)
	}
	return strings.Join(append(parts, idsOf(f.properties)...), token.TextNewline)
}

func idsOf(values map[string]Possible) []string {
	ids := make([]string, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		ids = append(ids, token.TextObjectOperator+name+values[name].id())
	}
	return ids
}

func (e *Evaluator) invoke(class, method string, f frame) (ran, bool) {
	look, ok := e.Hierarchy.Lookup(target.Method, class, method)
	if !ok {
		return ran{}, false
	}
	declaring := look.Declaring().Name()
	v, ok := e.declaringView(declaring)
	if !ok {
		return ran{}, false
	}
	u, ok := v.method(declaring, look.Member().Name())
	if !ok {
		return ran{}, false
	}
	at := memberOf(declaring, look.Member().Name())
	key := invocation{at, f.id()}
	if known, ok := e.calls[key]; ok {
		e.found = append(e.found, known.found...)
		return known, true
	}
	if len(e.stack) >= deepestCall || slices.Contains(e.stack, at) {
		return ran{}, false
	}
	e.stack = append(e.stack, at)
	f.own = declaring
	r := e.run(v, u, f)
	e.stack = e.stack[:len(e.stack)-1]
	e.calls[key] = r
	return r, true
}

func (e *Evaluator) run(v *view, u *unit, f frame) ran {
	before := len(e.found)
	a := &activation{e: e, view: v, unit: u, frame: f}
	s := a.entry()
	var p paths
	if u.returned.IsNil() {
		p = a.all(u.stmts, s)
	} else {
		p.returned = a.eval(u.returned, s)
		p.returns = s
	}
	if p.fall != nil {
		p.returned = p.returned.Or(null)
	}
	exit := a.join(p.fall, p.returns)
	r := ran{returned: p.returned, found: slices.Clone(e.found[before:])}
	if exit != nil {
		r.properties = exit.properties()
	}
	return r
}

func (v *view) directory() string { return filepath.ToSlash(filepath.Dir(v.source.Abs)) }

type unitScan struct {
	source  *index.Source
	classes map[uint32]string
	units   []*unit
	initial map[initializer]*unit
	owner   string
	current *unit
}

func unitsOf(source *index.Source) *unitScan {
	s := &unitScan{source: source, classes: map[uint32]string{}, initial: map[initializer]*unit{}}
	for class := range source.Scan.Classes() {
		s.classes[class.Span().Start] = class.Name()
	}
	s.open(&unit{stmts: source.Tree().Program().Stmts()}, func() { ast.Children(source.Tree().Program().Node(), s.node) })
	return s
}

func (s *unitScan) open(u *unit, visit func()) {
	enclosing := s.current
	s.current = u
	s.units = append(s.units, u)
	visit()
	s.current = enclosing
}

func (s *unitScan) body(u *unit, body ast.Block) {
	u.stmts = body.Stmts()
	s.open(u, func() { ast.Children(body.Node(), s.node) })
}

func (s *unitScan) node(n ast.Node) {
	if _, ok := symbols.ClassDeclOf(n); ok {
		s.class(n)
		return
	}
	switch n.Kind() {
	case ast.KindMethod:
		m := ast.Narrow[ast.Method](n)
		if !m.Body().IsNil() {
			name := m.Name().Span().Text(s.source.Src)
			s.body(&unit{owner: s.owner, method: name, within: name, params: m.Params()}, m.Body())
		}
		return
	case ast.KindProperty:
		for _, item := range ast.Narrow[ast.Property](n).Items().All() {
			s.initializer(target.Property, ast.VariableName(s.source.Src, item.Var()), item.Default())
		}
	case ast.KindClassConst:
		for _, item := range ast.Narrow[ast.ClassConst](n).Items().All() {
			s.initializer(target.Constant, item.Name().Span().Text(s.source.Src), item.Value())
		}
	case ast.KindFunctionDecl:
		f := ast.Narrow[ast.FunctionDecl](n)
		s.body(&unit{within: s.function(f), params: f.Params()}, f.Body())
		return
	case ast.KindClosure:
		c := ast.Narrow[ast.Closure](n)
		s.body(&unit{owner: s.current.owner, within: s.current.within, params: c.Params()}, c.Body())
		return
	case ast.KindArrowFunction:
		f := ast.Narrow[ast.ArrowFunction](n)
		s.open(&unit{owner: s.current.owner, within: s.current.within, params: f.Params(), returned: f.Body()}, func() { s.node(f.Body().Node()) })
		return
	case ast.KindMethodCall, ast.KindStaticCall:
		if _, name, _ := ast.MemberAccess(n); !name.IsNil() {
			if member, ok := codex.MemberName(name, s.source.Src); ok && Registers(member) {
				s.current.registers = true
			}
		}
	}
	ast.Children(n, s.node)
}

func (s *unitScan) initializer(kind target.Kind, name string, value ast.Expr) {
	if !value.IsNil() {
		s.initial[initializer{kind, member{s.owner, name}}] = &unit{owner: s.owner, returned: value}
	}
}

func (s *unitScan) class(n ast.Node) {
	enclosing := s.owner
	s.owner = s.classes[n.Span().Start]
	ast.Children(n, s.node)
	s.owner = enclosing
}

func (s *unitScan) function(f ast.FunctionDecl) string {
	name := f.Name().Span().Text(s.source.Src)
	if namespace := s.source.Names().Namespace(f.Span().Start); namespace != "" {
		return namespace + token.TextNamespaceSeparator + name
	}
	return name
}
