package laravel

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	scopePrefix        = "scope"
	scopeFromAttribute = "isScopeMethodWithAttribute"
	scopeQueryParams   = 1
)

type scope struct {
	called   string
	method   string
	resolved analyzer.ResolvedMethod
}

type modelScopes []scope

func ScopeOf(cb *codex.Codebase, model, name string) (string, bool) {
	k, ok := cb.Class(model)
	if !ok || !k.Extends(classModel) {
		return token.TextNone, false
	}
	s, ok := scopesOf(k).named(name)
	if !ok {
		return token.TextNone, false
	}
	return s.method, true
}

func scopesOf(k codex.Class) modelScopes {
	var scopes modelScopes
	_, attributed := k.Method(scopeFromAttribute)
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Method {
			continue
		}
		name := look.Name()
		if extension.HasPrefixFold(name, scopePrefix) {
			scopes = append(scopes, scope{called: name[len(scopePrefix):], method: name})
		}
		if !attributed {
			continue
		}
		if _, ok := attributeNamed(m.Attributes(), classScope); ok {
			scopes = slices.Insert(scopes, 0, scope{called: name, method: name})
		}
	}
	return scopes
}

func (s modelScopes) named(name string) (*scope, bool) {
	i := slices.IndexFunc(s, func(s scope) bool { return strings.EqualFold(s.called, name) })
	if i < 0 {
		return nil, false
	}
	return &s[i], true
}

func (r *resolver) scope(k codex.Class, name string) (analyzer.ResolvedMethod, bool) {
	s, ok := r.scopes.Get(k.Name(), func() modelScopes { return scopesOf(k) }).named(name)
	if !ok {
		return analyzer.ResolvedMethod{}, false
	}
	if s.resolved.Callable.IsNil() {
		look, _ := k.Method(s.method)
		params := r.params(look, r.plain(k), scopeQueryParams)
		s.resolved = extension.Forwarded(k, look, r.arena.Callable(types.CallableSpec{
			Form: types.Closure, Signature: true, Templates: templatesIn(params), Params: params,
		}))
	}
	return s.resolved, true
}

func templatesIn(params []types.Type) []types.Type {
	var templates []types.Type
	for _, param := range params {
		if !types.HasTemplate(param) {
			continue
		}
		param.Walk(func(t types.Type) bool {
			if t.Kind() == types.KindTemplate && !slices.Contains(templates, t) {
				templates = append(templates, t)
			}
			return true
		})
	}
	return templates
}

func (r *resolver) builderScope(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	model := queriedModel(dst, x)
	if model.IsNil() {
		return analyzer.ResolvedMethod{}, false
	}
	m, ok := r.scopeOn(model, x.Name)
	if !ok {
		return analyzer.ResolvedMethod{}, false
	}
	return returning(dst, m, x.Receiver), true
}

func queriedModel(dst *types.Arena, x analyzer.MemberAccess) types.Type {
	if x.Receiver.Kind() != types.KindNamed {
		return types.Type{}
	}
	if strings.EqualFold(x.Class.Name(), classEloquentBuilder) {
		model, _ := extension.TypeArg(x.Receiver)
		return model
	}
	args, ok := x.Class.ArgsOf(classEloquentBuilder)
	if !ok || len(args) == 0 {
		return types.Type{}
	}
	if !types.HasTemplate(args[0]) {
		return args[0]
	}
	return dst.Map(args[0], x.Class.Binding(dst, x.Receiver))
}

func (r *resolver) scopeOn(model types.Type, name string) (analyzer.ResolvedMethod, bool) {
	switch model.Kind() {
	case types.KindNamed:
		if k, ok := r.cb.Class(model.Class()); ok && k.Extends(classModel) {
			return r.scope(k, name)
		}
	case types.KindTemplate:
		if bound := model.Bound(); !bound.IsNil() {
			return r.scopeOn(bound, name)
		}
	case types.KindUnion, types.KindIntersection:
		for part := range model.Elems() {
			if m, ok := r.scopeOn(part, name); ok {
				return m, true
			}
		}
	}
	return analyzer.ResolvedMethod{}, false
}

func returning(dst *types.Arena, m analyzer.ResolvedMethod, t types.Type) analyzer.ResolvedMethod {
	m.Callable = dst.MapSignature(m.Callable, dst.Import, func(types.Type) types.Type { return t })
	return m
}
