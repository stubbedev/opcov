package laravel

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	authFunction = "auth"
	userMethod   = "user"
	routeMethod  = "route"
	paramGuard   = "guard"
	paramName    = "name"
	paramParam   = "param"
	guardMethod  = guardKey
)

func (r *resolver) authReturns() []extension.Return {
	return []extension.Return{
		{On: []analyzer.Callee{{Name: authFunction}}, Of: r.authHelper},
		{On: []analyzer.Callee{{Class: classAuthFactory, Name: guardMethod}, {Class: classAuthFacade, Name: guardMethod}}, Of: r.guard},
		{On: []analyzer.Callee{{Class: classGuard, Name: userMethod}, {Class: classAuthFacade, Name: userMethod}}, Of: r.guardUser},
		{On: extension.Callees(classRequest, userMethod), Of: r.requestUser},
		{On: extension.Callees(classRequest, routeMethod), Of: r.route},
	}
}

func (r *resolver) authHelper(c analyzer.Call) (types.Type, bool) {
	name := extension.ArgNamed(c, 0, paramGuard)
	if name.IsNil() {
		return types.Type{}, false
	}
	return r.namedGuard(c.Arena, name)
}

func (r *resolver) guard(c analyzer.Call) (types.Type, bool) {
	name := extension.ArgNamed(c, 0, paramName)
	if name.IsNil() {
		g, ok := r.app.defaultGuardOf()
		return guardType(c.Arena, g), ok
	}
	return r.namedGuard(c.Arena, name)
}

func (r *resolver) namedGuard(dst *types.Arena, name types.Type) (types.Type, bool) {
	if name.Kind() != types.KindStringLit {
		return types.Type{}, false
	}
	g, ok := r.app.guardOf(name.Literal())
	return guardType(dst, g), ok
}

func guardType(dst *types.Arena, g guard) types.Type {
	class := classGuard
	if g.stateful {
		class = classStatefulGuard
	}
	if g.model == token.TextNone {
		return dst.Named(class, types.Exact)
	}
	return dst.Named(class, types.Exact, dst.Named(g.model, types.Exact))
}

func (r *resolver) guardUser(c analyzer.Call) (types.Type, bool) {
	if model, ok := extension.TypeArg(c.Receiver); ok && model.Kind() == types.KindNamed {
		return c.Arena.Union(c.Arena.Import(model), c.Arena.Null()), true
	}
	g, ok := r.app.defaultGuardOf()
	return user(c.Arena, g, ok)
}

func (r *resolver) requestUser(c analyzer.Call) (types.Type, bool) {
	g, ok := r.app.defaultGuardOf()
	if name := extension.ArgNamed(c, 0, paramGuard); name.Kind() == types.KindStringLit {
		g, ok = r.app.guardOf(name.Literal())
	}
	return user(c.Arena, g, ok)
}

func user(dst *types.Arena, g guard, ok bool) (types.Type, bool) {
	if !ok || g.model == token.TextNone {
		return types.Type{}, false
	}
	return dst.Union(dst.Named(g.model, types.Exact), dst.Null()), true
}

func (r *resolver) route(c analyzer.Call) (types.Type, bool) {
	if extension.ArgNamed(c, 0, paramParam).IsNil() {
		return types.Type{}, false
	}
	return c.Arena.Mixed(types.MixedAny), true
}
