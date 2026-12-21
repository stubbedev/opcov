package consumers

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
)

type returnedClasses struct{ x *index.Index }

func (r returnedClasses) plugin() analyzer.Extensions {
	untyped := r.x.UntypedMethods()
	if len(untyped) == 0 {
		return analyzer.Extensions{}
	}
	callees := make([]analyzer.Callee, len(untyped))
	for i, m := range untyped {
		callees[i] = analyzer.Callee{Class: m.Class, Name: m.Name}
	}
	return analyzer.Extensions{ReturnTypes: extension.ReturnTypes([]extension.Return{{On: callees, Of: r.returned}})}
}

func (r returnedClasses) returned(call analyzer.Call) (types.Type, bool) {
	classes, ok := r.x.ReturnedClasses(call.Callee.Class, call.Callee.Name)
	if !ok {
		return types.Type{}, false
	}
	literals := make([]types.Type, len(classes))
	for i, class := range classes {
		literals[i] = call.Arena.ClassStringLit(class)
	}
	return call.Arena.Union(literals...), true
}
