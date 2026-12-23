package evaluate

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	methodWrap       = "wrap"
	methodFacadeRoot = "getfacaderoot"
	methodAppPath    = "path"
)

var containerGetters = map[string]bool{"make": true, "get": true}

func (a *activation) given(list ast.ArgList, s *state) (arguments, bool) {
	given, ok := arguments{}, true
	for _, arg := range list.Args().All() {
		if arg.Placeholder() {
			ok = false
			continue
		}
		value := a.eval(arg.Value(), s)
		switch {
		case arg.Unpack():
			ok = false
		case arg.Name().IsNil():
			given.positional = append(given.positional, value)
		default:
			if given.named == nil {
				given.named = map[string]Possible{}
			}
			given.named[a.view.text(arg.Name().Node())] = value
		}
	}
	return given, ok
}

func (g arguments) at(position int, name string) Possible {
	if value, ok := g.named[name]; ok {
		return value
	}
	if position < len(g.positional) {
		return g.positional[position]
	}
	return Possible{}
}

func (g arguments) first() Possible {
	if len(g.positional) == 0 {
		return unknown
	}
	return g.positional[0]
}

func (a *activation) register(name string, given arguments, whole bool, accepts func(registrar) bool) {
	r, ok := registrars[name]
	if !ok || !accepts(r) {
		return
	}
	found := Found{Registering: r.registering, Given: make([]Possible, len(r.parameters))}
	for position, parameter := range r.parameters {
		found.Given[position] = unknown
		if whole {
			found.Given[position] = given.at(position, parameter)
		}
	}
	a.e.found = append(a.e.found, found)
}

func (e *Evaluator) isAny(class string, ancestors []string) bool {
	for _, ancestor := range ancestors {
		if e.is(class, ancestor) {
			return true
		}
	}
	return false
}

func (a *activation) function(call ast.Call, s *state) Possible {
	local := strings.ToLower(ast.FunctionName(a.view.source.Src, call))
	if local == "" {
		a.eval(call.Callee(), s)
	}
	list := call.Args()
	if list.RestPlaceholder() {
		return a.functionValue(call, local)
	}
	if pushing[local] && list.Args().Len() > 0 {
		return a.push(call, s)
	}
	given, whole := a.given(list, s)
	if local == "" {
		for _, arg := range list.Args().All() {
			a.lent(arg.Value(), s)
		}
		return a.view.of(call.Expr())
	}
	if f, ok := a.declaredFunction(call); ok {
		a.lend(list, writersOf(f), s)
	}
	if resolved, ok := a.functionName(call); ok && names.SameName(names.Function, resolved.Name, functionQueueable) {
		return given.first()
	}
	if !whole {
		return a.view.of(call.Expr())
	}
	if array, ok := arrayFunctions[local]; ok && len(given.positional) >= array.least && len(given.positional) <= array.most {
		return array.call(given.positional)
	}
	switch local {
	case "app", "resolve":
		if len(given.positional) == 1 {
			return given.first().mapped(a.e.resolved)
		}
	case "app_path":
		return under(a.e.App, given)
	case "base_path":
		return under(a.e.Base, given)
	case "get_class":
		return a.classNames(given)
	case "get_called_class":
		if a.frame.late != "" {
			return TextOf(a.frame.late)
		}
	}
	return a.view.of(call.Expr())
}

var pushing = map[string]bool{"array_push": true, "array_unshift": true}

func (a *activation) push(call ast.Call, s *state) Possible {
	args := call.Args().Args()
	at, path, ok := a.place(args.At(0).Value(), s)
	for i := 1; i < args.Len(); i++ {
		value := a.eval(args.At(i).Value(), s)
		if args.At(i).Unpack() {
			value = unknown
		}
		if ok {
			a.write(at, append(slices.Clip(path), nil), value, s)
		}
	}
	return a.view.of(call.Expr())
}

func (a *activation) functionName(call ast.Call) (names.Resolved, bool) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return names.Resolved{}, false
	}
	return a.view.source.Names().Lookup(fetch.Name().ID())
}

func (a *activation) declaredFunction(call ast.Call) (codex.Member, bool) {
	resolved, ok := a.functionName(call)
	if !ok {
		return codex.Member{}, false
	}
	codebase := a.e.Hierarchy.Codebase()
	if f, ok := codebase.Function(resolved.Name); ok {
		return f, true
	}
	return codebase.Function(resolved.Global())
}

func (a *activation) functionValue(call ast.Call, local string) Possible {
	if local == "" {
		return unknown
	}
	name := local
	if f, ok := a.declaredFunction(call); ok {
		name = f.Name()
	}
	return Of(Value{Kind: Function, Method: name})
}

func (a *activation) classNames(given arguments) Possible {
	if len(given.positional) == 0 {
		if a.frame.own == "" {
			return unknown
		}
		return TextOf(a.frame.own)
	}
	return given.first().mapped(func(v Value) Possible {
		if v.Kind != Object {
			return unknown
		}
		return TextOf(v.Class)
	})
}

func under(base string, given arguments) Possible {
	if len(given.positional) == 0 {
		return TextOf(base)
	}
	return given.first().mapped(func(v Value) Possible {
		if v.Kind != Text {
			return unknown
		}
		return TextOf(path.Join(base, v.Text))
	})
}

func (e *Evaluator) resolved(v Value) Possible {
	abstract := strings.TrimPrefix(v.Text, token.TextNamespaceSeparator)
	switch {
	case v.Kind != Text:
	case abstract == bindingEvents || e.is(abstract, ClassDispatcher):
		return dispatcher
	case e.Hierarchy.Exists(abstract):
		return ObjectOf(abstract)
	}
	return unknown
}

func (a *activation) methodCall(call ast.MethodCall, s *state) Possible {
	receivers := a.eval(call.Object(), s)
	name, named := codex.MemberName(call.Name(), a.view.source.Src)
	if !named {
		a.eval(call.Name(), s)
	}
	if named && call.Args().RestPlaceholder() {
		return receivers.mapped(func(v Value) Possible {
			if v.Kind != Object {
				return unknown
			}
			return Of(Value{Kind: Method, Class: v.Class, Method: name})
		})
	}
	given, whole := a.given(call.Args(), s)
	if !named {
		a.lendAll(call.Args(), s)
		return a.view.of(call.Expr())
	}
	a.lend(call.Args(), a.e.methodWriters(name), s)
	lower := strings.ToLower(name)
	a.register(lower, given, whole, func(r registrar) bool {
		for _, v := range receivers.values {
			if v.Kind == Dispatcher && a.e.isAny(ClassDispatcher, r.objects) || v.Kind == Object && a.e.isAny(v.Class, r.objects) {
				return true
			}
		}
		return false
	})
	own := codex.IsThis(call.Object(), a.view.source.Src)
	return receivers.mapped(func(v Value) Possible {
		switch v.Kind {
		case Dispatcher:
			return null
		case Object:
			return a.onObject(v.Class, name, given, whole, own, call.Expr(), s)
		}
		return a.view.of(call.Expr())
	})
}

func (a *activation) lendAll(list ast.ArgList, s *state) {
	for _, arg := range list.Args().All() {
		a.lent(arg.Value(), s)
	}
}

func (a *activation) onObject(class, name string, given arguments, whole, own bool, call ast.Expr, s *state) Possible {
	lower := strings.ToLower(name)
	switch {
	case containerGetters[lower] && a.e.is(class, ClassContainer):
		return given.first().mapped(a.e.resolved)
	case lower == methodAppPath && a.e.is(class, scripts.ApplicationClass):
		return under(a.e.App, given)
	}
	f := frame{late: class, this: class}
	if own {
		f.late = a.frame.late
	}
	return a.inlined(f.late, name, f, given, whole, own, call, s)
}

func (a *activation) inlined(class, name string, f frame, given arguments, whole, own bool, call ast.Expr, s *state) Possible {
	if !whole {
		return a.view.of(call)
	}
	f.arguments = &given
	if own {
		f.properties = s.properties()
	}
	r, ok := a.e.invoke(class, name, f)
	if !ok {
		return a.view.of(call)
	}
	if own {
		for property, value := range r.properties {
			s.values[variable{name: property, property: true}] = value
		}
	}
	return r.returned
}

func (a *activation) staticCall(call ast.StaticCall, s *state) Possible {
	class, known := a.class(call.Class(), s)
	name, named := codex.MemberName(call.Name(), a.view.source.Src)
	if named && call.Args().RestPlaceholder() {
		if !known {
			return unknown
		}
		return Of(Value{Kind: Method, Class: class, Method: name})
	}
	given, whole := a.given(call.Args(), s)
	if !named {
		a.lendAll(call.Args(), s)
		return a.view.of(call.Expr())
	}
	a.lend(call.Args(), a.e.methodWriters(name), s)
	if !known {
		return a.view.of(call.Expr())
	}
	lower := strings.ToLower(name)
	a.register(lower, given, whole, func(r registrar) bool { return a.e.isAny(class, r.classes) })
	switch {
	case lower == methodWrap && a.e.is(class, classArr):
		return given.first().mapped(wrapped)
	case lower == methodFacadeRoot && a.e.is(class, ClassEventFacade):
		return dispatcher
	}
	own := codex.ClassKeyword(call.Class(), a.view.source.Src)
	f := frame{late: class}
	if own {
		f.late, f.this = a.frame.late, a.frame.this
	}
	return a.inlined(class, name, f, given, whole, own, call.Expr(), s)
}

func wrapped(v Value) Possible {
	switch v.Kind {
	case Array:
		return Of(v)
	case Null:
		return arrayOf(nil)
	}
	return arrayOf(pushed(nil, Of(v)))
}
