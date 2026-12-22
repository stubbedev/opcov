package outcomes

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"
)

const arrayKeysFunction = "array_keys"

var valueComparers = map[string]bool{
	"array_diff": true, "array_diff_assoc": true, "array_intersect": true, "array_intersect_assoc": true, "array_filter": true,
}

type inferredReturn struct {
	callees  []analyzer.Callee
	returned []types.Type
}

type inferredReturns map[ast.Span]inferredReturn

func (r inferredReturns) plugin() analyzer.Extensions {
	var on []analyzer.Callee
	for _, inferred := range r {
		on = append(on, inferred.callees...)
	}
	return analyzer.Extensions{ReturnTypes: extension.ReturnTypes([]extension.Return{{On: on, Of: r.of}})}
}

func (r inferredReturns) of(call analyzer.Call) (types.Type, bool) {
	inferred, ok := r[call.Span()]
	if !ok {
		return types.Type{}, false
	}
	returned := make([]types.Type, len(inferred.returned))
	for i, t := range inferred.returned {
		returned[i] = call.Arena.Import(t)
	}
	return call.Arena.Union(returned...), true
}

func (f *file) fed(e ast.Expr) types.Type {
	call, isCall := ast.As[ast.Call](e)
	if !isCall || !f.callees(call.Node()).builtin(f) {
		return types.Type{}
	}
	inferred := inferredReturns{}
	for _, arg := range call.Args().Args().All() {
		value := arg.Value()
		if returned, resolved := f.returnTypes(value); resolved && returned.known {
			inferred[value.Span()] = inferredReturn{callees: f.result.Callees(value.ID()), returned: returned.types}
			continue
		}
		if !f.known(value) {
			return types.Type{}
		}
	}
	if len(inferred) == 0 {
		return types.Type{}
	}
	return f.retyped(inferred.plugin).TypeOf(e.ID())
}

func (f *file) known(e ast.Expr) bool {
	if call, isCall := ast.As[ast.Call](e); isCall {
		args := call.Args().Args()
		if name, named := f.functionName(call); named && strings.EqualFold(name, arrayKeysFunction) && args.Len() == 1 && !args.At(0).Unpack() {
			return f.taint(args.At(0).Value()).self == 0
		}
	}
	return f.taint(e).whole() == 0
}

func (f *file) comparesUnknown(call ast.Call) bool {
	name, named := f.functionName(call)
	if !named || !valueComparers[strings.ToLower(name)] {
		return false
	}
	for _, arg := range call.Args().Args().All() {
		if !f.known(arg.Value()) {
			return true
		}
	}
	return false
}
