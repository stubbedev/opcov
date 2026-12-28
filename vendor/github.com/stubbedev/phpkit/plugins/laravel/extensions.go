package laravel

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	discovery "github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type typing struct {
	cb    *codex.Codebase
	arena *types.Arena
}

type resolver struct {
	typing
	app       *App
	eloquent  eloquentModels
	schema    discovery.Schema
	options   Option
	concrete  map[string]string
	returns   []extension.Return
	retyped   []extension.ParameterType
	methods   extension.Members[analyzer.ResolvedMethod]
	props     extension.Members[types.Type]
	models    extension.Memo[types.Type]
	builders  extension.Memo[types.Type]
	factories extension.Memo[string]
	scopes    extension.Memo[modelScopes]
}

const extraArguments = "arguments"

type Option uint8

const (
	ParseModelCastsMethod Option = 1 << iota
	// ReportUnknownBuilderMethods reports a method that an Eloquent builder does
	// not know. Laravel lets any code add one, so this holds only when every file
	// that does is among the sources of the project and no method name that adds
	// one comes from another file or from outside the code.
	ReportUnknownBuilderMethods
)

func (app *App) Extend(cb *codex.Codebase) analyzer.Extender {
	concrete := concretes(cb, app)
	models := eloquentModels{cb: cb, app: app}
	schema := app.migrations.Schema(models.keys)
	return func() analyzer.Extensions {
		r := &resolver{
			cb: cb, arena: types.NewArena(), app: app, eloquent: models, schema: schema, options: app.options, concrete: concrete,
			methods: extension.Members[analyzer.ResolvedMethod]{}, props: extension.Members[types.Type]{}, models: extension.Memo[types.Type]{},
			builders: extension.Memo[types.Type]{}, factories: extension.Memo[string]{}, scopes: extension.Memo[modelScopes]{},
		}
		r.returns = slices.Concat(r.containerReturns(), r.authReturns(), r.eloquentReturns(), r.columnReturns(), r.collectionReturns(), r.supportReturns(), r.factoryReturns())
		r.retyped = r.eloquentParameterTypes()
		var refusals []analyzer.RefusingExtension
		if r.options&ReportUnknownBuilderMethods != 0 {
			refusals = append(refusals, r)
		}
		return analyzer.Extensions{
			ReturnTypes:    extension.ReturnTypes(r.returns),
			ParameterTypes: extension.ParameterTypes(r.retyped),
			Methods:        []analyzer.MethodsExtension{r}, Refusals: refusals, Properties: []analyzer.PropertiesExtension{r},
			ClosureThis:   []analyzer.ClosureThisExtension{macroThis{r}},
			ClosureParams: extension.ClosureParamTypes(modelEventClosures()),
			ArrayAccesses: []analyzer.ArrayAccessExtension{r}, Generics: []analyzer.GenericsExtension{r},
		}
	}
}

func concretes(cb *codex.Codebase, app *App) map[string]string {
	out := map[string]string{classFilesystem: classFilesystemAdapt, classCloud: classFilesystemAdapt}
	for _, group := range app.bindings {
		concrete := token.TextNone
		for _, name := range group {
			if k, ok := cb.Class(name); ok && instantiable(k) {
				concrete = k.Name()
				break
			}
		}
		if concrete == token.TextNone {
			continue
		}
		for _, name := range group {
			if k, ok := cb.Class(name); ok && !instantiable(k) {
				out[k.Name()] = concrete
			}
		}
	}
	return out
}

func instantiable(k codex.Class) bool {
	return k.Decl().Kind() == symbols.Class && k.Decl().Flags()&symbols.Abstract == 0
}

func (r *resolver) Method(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	k, name := x.Class, x.Name
	if _, macro := r.macro(k, name); !macro {
		switch {
		case k.Extends(classRelation):
			if m, ok := r.relationMethod(dst, x); ok {
				return m, true
			}
		case k.Extends(classModel):
			if look, ok := k.Method(name); ok && strings.EqualFold(look.Declaring().Name(), classModel) {
				return analyzer.ResolvedMethod{}, false
			}
		case k.Extends(classEloquentBuilder):
			if m, ok := r.builderScope(dst, x); ok {
				return m, true
			}
		case k.Extends(classFactory):
			if m, ok := r.factoryStateMethod(dst, x); ok {
				return m, true
			}
		}
	}
	m := r.methods.Get(k.Name(), name, func() analyzer.ResolvedMethod { return r.method(k, name) })
	if m.Callable.IsNil() || !extension.Generic(k) || x.Receiver.Kind() != types.KindNamed {
		return extension.ImportedMethod(dst, m)
	}
	bind := k.Binding(dst, x.Receiver)
	m.Callable = dst.Map(m.Callable, func(atom types.Type) (types.Type, bool) {
		if extension.LateBound(atom) && strings.EqualFold(atom.Class(), k.Name()) {
			return x.Receiver, true
		}
		return bind(atom)
	})
	return m, true
}

func (r *resolver) Property(dst *types.Arena, x analyzer.MemberAccess) (types.Type, bool) {
	if strings.EqualFold(x.Class.Name(), classHigherOrder) {
		return r.proxied(dst, x)
	}
	return extension.Imported(dst, r.props.Get(x.Class.Name(), x.Name, func() types.Type { return r.property(x.Class, x.Name) }))
}

func (r *resolver) facadeMethod(root, name string) analyzer.ResolvedMethod {
	target, ok := r.cb.Class(root)
	if !ok {
		return analyzer.ResolvedMethod{}
	}
	if look, ok := target.Method(name); ok && look.Member().Origin() == codex.PseudoMethod {
		return analyzer.ResolvedMethod{}
	}
	m, _ := r.forward(target, name, r.plain(target))
	return m
}

func (r *resolver) macro(k codex.Class, name string) (macro, bool) {
	contract := k.Decl().Kind() == symbols.Interface
	for _, m := range r.app.macros {
		if strings.EqualFold(m.name, name) && (k.Extends(m.class) || contract && r.cb.Extends(m.class, k.Name())) {
			return m, true
		}
	}
	return macro{}, false
}

func (r *resolver) method(k codex.Class, name string) analyzer.ResolvedMethod {
	if m, ok := r.macro(k, name); ok {
		return analyzer.ResolvedMethod{Callable: r.arena.Import(m.signature)}
	}
	if k.Extends(classModel) {
		return r.modelMethod(k, name)
	}
	if root, ok := r.app.FacadeRoot(k); ok && k.Extends(discovery.ClassFacade) {
		return r.facadeMethod(root, name)
	}
	if concrete, ok := r.concrete[k.Name()]; ok {
		if target, ok := r.cb.Class(concrete); ok {
			if t, ok := r.forward(target, name, r.plain(target)); ok {
				return t
			}
			return r.method(target, name)
		}
	}
	self := r.self(k)
	if self.IsNil() {
		self = r.arena.Named(k.Name(), types.Static)
	}
	m, _ := r.mixin(k, name, self)
	return m
}

type forwarding struct {
	bind   types.Mapping
	self   types.Type
	hooked types.Type
	sig    signature
}

func (f forwarding) receiver() types.Type {
	if f.hooked.IsNil() {
		return f.self
	}
	return f.hooked
}

type signature interface {
	returns(dst *types.Arena, look codex.Lookup) types.Type
	param(dst *types.Arena, look codex.Lookup, i int) types.Type
}

type inherited struct{}

func (inherited) returns(dst *types.Arena, look codex.Lookup) types.Type { return look.Type(dst) }

func (inherited) param(dst *types.Arena, look codex.Lookup, i int) types.Type {
	return look.ParamType(dst, i)
}

type through struct{ class codex.Class }

func (t through) returns(dst *types.Arena, look codex.Lookup) types.Type {
	if in, ok := t.inherited(look); ok {
		return in.Type(dst)
	}
	return look.Member().Type()
}

func (t through) param(dst *types.Arena, look codex.Lookup, i int) types.Type {
	if in, ok := t.inherited(look); ok {
		return in.ParamType(dst, i)
	}
	return look.Member().Param(i).Type()
}

func (t through) inherited(look codex.Lookup) (codex.Lookup, bool) {
	in, ok := t.class.Method(look.Name())
	return in, ok && strings.EqualFold(in.Declaring().Name(), look.Declaring().Name())
}

func (r *resolver) plain(k codex.Class) forwarding {
	return forwarding{bind: k.Binding(r.arena, r.arena.Named(k.Name(), types.Exact)), self: r.self(k), sig: inherited{}}
}

func (r *resolver) self(k codex.Class) types.Type {
	if extension.Generic(k) {
		return types.Type{}
	}
	return r.arena.Named(k.Name(), types.Exact)
}

func (r *resolver) mixin(k codex.Class, name string, self types.Type) (analyzer.ResolvedMethod, bool) {
	for decl := range extension.Declarations(k) {
		for m := range decl.Mixins() {
			if m.Kind() != types.KindNamed {
				continue
			}
			target, ok := r.cb.Class(m.Class())
			if !ok || extension.Generic(target) && m.Len() == 0 {
				continue
			}
			look, ok := target.Method(name)
			if !ok {
				continue
			}
			m, ok = r.inTermsOf(k, decl, m)
			if !ok {
				continue
			}
			return extension.Forwarded(target, look, r.callable(target, look, forwarding{bind: target.Binding(r.arena, m), self: self, sig: inherited{}})), true
		}
	}
	return analyzer.ResolvedMethod{}, false
}

func (r *resolver) inTermsOf(k codex.Class, decl codex.ClassLike, t types.Type) (types.Type, bool) {
	if !types.HasTemplate(t) || strings.EqualFold(decl.Name(), k.Name()) {
		return r.arena.Import(t), true
	}
	args, ok := k.ArgsOf(decl.Name())
	owner, found := r.cb.Class(decl.Name())
	if !ok || !found {
		return types.Type{}, false
	}
	return r.arena.Map(t, owner.Binding(r.arena, r.arena.Named(decl.Name(), types.Exact, args...))), true
}

func (r *resolver) forward(target codex.Class, name string, via forwarding) (analyzer.ResolvedMethod, bool) {
	look, ok := target.Method(name)
	if !ok {
		return r.mixin(target, name, via.self)
	}
	return extension.Forwarded(target, look, r.callable(target, look, via)), true
}

func (r *resolver) callable(target codex.Class, look codex.Lookup, via forwarding) types.Type {
	ret, ok := r.bound(via.sig.returns(r.arena, look), via)
	if !ok {
		ret = types.Type{}
	}
	if hooked, ok := r.hookedReturn(target, look, via.self, ret); ok {
		ret = hooked
	}
	params := r.params(look, via, 0)
	for i := range min(len(params), look.Member().NumParams()) {
		if t, ok := r.hookedParam(target, look, via.receiver(), i); ok {
			params[i] = extension.Param(r.arena, look.Member().Param(i), t)
		}
	}
	return extension.Closure(r.arena, params, ret)
}

func (r *resolver) params(look codex.Lookup, via forwarding, skip int) []types.Type {
	m := look.Member()
	params := make([]types.Type, 0, max(m.NumParams()-skip, 0)+1)
	for i := skip; i < m.NumParams(); i++ {
		typ, _ := r.bound(via.sig.param(r.arena, look, i), via)
		params = append(params, extension.Param(r.arena, m.Param(i), typ))
	}
	if m.Body()&codex.ReadsArguments != 0 {
		params = append(params, extension.Rest(r.arena, extraArguments))
	}
	return params
}

func (t typing) bound(typ types.Type, via forwarding) (types.Type, bool) {
	if typ.IsNil() {
		return typ, true
	}
	lost := false
	out := t.arena.Map(typ, func(atom types.Type) (types.Type, bool) {
		if extension.LateBound(atom) {
			if via.self.IsNil() {
				lost = true
				return atom, true
			}
			return via.self, true
		}
		return via.bind(atom)
	})
	return out, !lost
}

func (r *resolver) hookedReturn(target codex.Class, look codex.Lookup, self, ret types.Type) (types.Type, bool) {
	for _, e := range r.returns {
		if forwardedTo(e.On, target, look) {
			return e.Of(forwardedCall(target, look, self, ret, r.arena))
		}
	}
	return types.Type{}, false
}

func (r *resolver) hookedParam(target codex.Class, look codex.Lookup, self types.Type, param int) (types.Type, bool) {
	for _, e := range r.retyped {
		if forwardedTo(e.On, target, look) {
			return e.Of(forwardedCall(target, look, self, types.Type{}, r.arena), param)
		}
	}
	return types.Type{}, false
}

func forwardedTo(on []analyzer.Callee, target codex.Class, look codex.Lookup) bool {
	return slices.ContainsFunc(on, func(callee analyzer.Callee) bool {
		return callee.Class != token.TextNone && strings.EqualFold(callee.Name, look.Name()) && target.Extends(callee.Class)
	})
}

func forwardedCall(target codex.Class, look codex.Lookup, self, ret types.Type, dst *types.Arena) analyzer.Call {
	return analyzer.Call{Kind: analyzer.MethodCall, Callee: analyzer.Callee{Class: target.Name(), Name: look.Name()}, Receiver: self, Returns: ret, Arena: dst}
}
