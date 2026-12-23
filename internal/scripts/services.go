package scripts

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

type ViewService uint8

const (
	ViewFactory ViewService = iota
	ViewFinder
	BladeCompiler
	LivewireManager
)

const (
	applicationVariable = "app"
	makeMethod          = "make"
	getFinderMethod     = "getfinder"
)

var (
	viewServices = map[string]ViewService{
		"view":                                    ViewFactory,
		`illuminate\support\facades\view`:         ViewFactory,
		`illuminate\contracts\view\factory`:       ViewFactory,
		`illuminate\view\factory`:                 ViewFactory,
		"view.finder":                             ViewFinder,
		`illuminate\view\viewfinderinterface`:     ViewFinder,
		`illuminate\view\fileviewfinder`:          ViewFinder,
		"blade.compiler":                          BladeCompiler,
		`illuminate\support\facades\blade`:        BladeCompiler,
		`illuminate\view\compilers\bladecompiler`: BladeCompiler,
		"livewire":                                LivewireManager,
		"livewire.finder":                         LivewireManager,
		`livewire\livewire`:                       LivewireManager,
		`livewire\livewiremanager`:                LivewireManager,
	}
	afterResolving = map[string]bool{"callafterresolving": true, "afterresolving": true, "resolving": true}
)

func namedService(name string) (ViewService, bool) {
	service, ok := fold.Lookup(viewServices, strings.TrimPrefix(name, token.TextNamespaceSeparator))
	return service, ok
}

type Reader struct{ reader }

func NewReader(src string, resolved *names.Table) Reader {
	return Reader{reader{src: src, names: resolved}}
}

func (r Reader) Argument(list ast.ArgList, position int, name string) (ast.Expr, bool) {
	return r.argument(list, position, name)
}

func (r Reader) StringLiteral(e ast.Expr) (string, bool) { return r.stringLiteral(e) }

func (r Reader) Identifier(e ast.Expr) (string, bool) { return r.identifier(e) }

func (r Reader) NamedClass(e ast.Expr) (string, bool) { return r.namedClass(e) }

func (r Reader) FunctionName(e ast.Expr) (string, bool) { return r.functionName(e) }

func (r Reader) VariableName(e ast.Expr) (string, bool) { return r.variableName(e) }

func (r Reader) IsThis(e ast.Expr) bool {
	name, ok := r.variableName(e)
	return ok && name == token.TextThis
}

func (r reader) ClassOrString(e ast.Expr) (string, bool) {
	if literal, ok := r.stringLiteral(e); ok {
		return literal, true
	}
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return token.TextNone, false
	}
	constant, ok := r.identifier(fetch.Name())
	if !ok || !strings.EqualFold(constant, token.TextClass) {
		return token.TextNone, false
	}
	return r.namedClass(fetch.Class())
}

func (r reader) isApplication(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable:
		name, _ := r.variableName(e)
		return name == applicationVariable
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		name, ok := r.identifier(fetch.Name())
		this, _ := r.variableName(fetch.Object())
		return ok && name == applicationVariable && this == token.TextThis
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		function, ok := r.functionName(call.Callee())
		return ok && resolvers[function] && call.Args().Args().Len() == 0
	}
	return false
}

func (r reader) resolvedService(list ast.ArgList) (ViewService, bool) {
	args := list.Args()
	if args.Len() == 0 {
		return 0, false
	}
	name, ok := r.ClassOrString(args.At(0).Value())
	if !ok {
		return 0, false
	}
	return namedService(name)
}

func (r reader) ViewService(e ast.Expr) (ViewService, bool) {
	if class, ok := r.namedClass(e); ok {
		return namedService(class)
	}
	switch e.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		function, ok := r.functionName(call.Callee())
		if !ok || !resolvers[function] {
			return 0, false
		}
		return r.resolvedService(call.Args())
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		name, ok := r.stringLiteral(fetch.Dim())
		if !ok || !r.isApplication(fetch.Array()) {
			return 0, false
		}
		return namedService(name)
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		method, ok := r.identifier(call.Name())
		if !ok {
			return 0, false
		}
		if token.EqualFoldASCII(method, makeMethod) && r.isApplication(call.Object()) {
			return r.resolvedService(call.Args())
		}
		service, ok := r.ViewService(call.Object())
		return ViewFinder, token.EqualFoldASCII(method, getFinderMethod) && ok && service == ViewFactory
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		method, ok := r.identifier(call.Name())
		class, named := r.namedClass(call.Class())
		if !ok || !named {
			return 0, false
		}
		if token.EqualFoldASCII(method, makeMethod) && strings.EqualFold(class, appFacade) {
			return r.resolvedService(call.Args())
		}
		service, ok := namedService(class)
		return ViewFinder, token.EqualFoldASCII(method, getFinderMethod) && ok && service == ViewFactory
	}
	return 0, false
}

type boundService struct {
	variable string
	service  ViewService
}

type resolvedCallback struct {
	offset  uint32
	service ViewService
}

type Services struct {
	bound     []boundService
	marks     []int
	callbacks []resolvedCallback
}

func (s *Services) Resolving(r Reader, method string, list ast.ArgList) {
	if !fold.Get(afterResolving, method) {
		return
	}
	abstract, ok := r.argument(list, 0, "abstract")
	if !ok {
		return
	}
	callback, ok := r.argument(list, 1, "callback")
	if !ok {
		return
	}
	name, ok := r.ClassOrString(abstract)
	if !ok {
		return
	}
	if service, ok := namedService(name); ok {
		s.callbacks = append(s.callbacks, resolvedCallback{offset: callback.Span().Start, service: service})
	}
}

func (s *Services) Enter(r Reader, start uint32, params ast.Nodes[ast.Param]) {
	s.marks = append(s.marks, len(s.bound))
	at := slices.IndexFunc(s.callbacks, func(c resolvedCallback) bool { return c.offset == start })
	for position, param := range params.All() {
		service, ok := r.hinted(param)
		if !ok && position == 0 && at >= 0 {
			service, ok = s.callbacks[at].service, true
		}
		if ok {
			s.bound = append(s.bound, boundService{variable: ast.VariableName(r.src, param.Var()), service: service})
		}
	}
}

func (r reader) hinted(param ast.Param) (ViewService, bool) {
	hint, ok := ast.As[ast.NamedType](param.Type())
	if !ok {
		return 0, false
	}
	return namedService(r.resolved(hint.Name()))
}

func (s *Services) Leave() {
	mark := s.marks[len(s.marks)-1]
	s.marks = s.marks[:len(s.marks)-1]
	s.bound = s.bound[:mark]
}

func (s *Services) Service(r Reader, e ast.Expr) (ViewService, bool) {
	if name, ok := r.variableName(e); ok {
		for _, b := range slices.Backward(s.bound) {
			if b.variable == name {
				return b.service, true
			}
		}
	}
	return r.ViewService(e)
}

func (r Reader) Names() *names.Table { return r.names }
