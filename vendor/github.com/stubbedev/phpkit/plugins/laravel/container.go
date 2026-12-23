package laravel

import (
	"slices"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	resolveFunction = "resolve"
	makeWithMethod  = "makeWith"
	resolveMethod   = resolveFunction
	offsetGetMethod = "offsetGet"
)

func (r *resolver) containerReturns() []extension.Return {
	return []extension.Return{{On: slices.Concat(
		[]analyzer.Callee{{Name: appFunction}, {Name: resolveFunction}},
		extension.Callees(classContainerContr, makeMethod, makeWithMethod, resolveMethod),
		extension.Callees(classContainer, offsetGetMethod),
		extension.Callees(classAppFacade, makeMethod, makeWithMethod),
	), Of: r.made}}
}

// ArrayAccess gives the container behind the contracts, which do not extend
// ArrayAccess themselves.
func (r *resolver) ArrayAccess(k codex.Class) (codex.Class, bool) {
	if !k.Extends(classContainerContr) {
		return codex.Class{}, false
	}
	container, ok := r.cb.Class(classContainer)
	return container, ok && container.Extends(token.TextArrayAccess)
}

func (r *resolver) made(c analyzer.Call) (types.Type, bool) {
	abstract := extension.Arg(c, 0)
	if abstract.IsNil() {
		return types.Type{}, false
	}
	var made types.Type
	for atom := range abstract.Atoms() {
		name, ok := extension.Text(atom)
		if !ok {
			return types.Type{}, false
		}
		concrete, settled, ok := r.app.resolve(name)
		if !ok || !settled {
			return types.Type{}, false
		}
		k, ok := r.cb.Class(concrete)
		if !ok || !instantiable(k) {
			return types.Type{}, false
		}
		class := c.Arena.Named(k.Name(), types.Exact)
		if made.IsNil() {
			made = class
			continue
		}
		made = c.Arena.Union(made, class)
	}
	return made, true
}
