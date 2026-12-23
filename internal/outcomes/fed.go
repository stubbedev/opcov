package outcomes

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
)

const arrayKeysFunction = "array_keys"

type comparison uint8

const (
	byValue comparison = iota + 1
	byKey
)

var comparers = map[string]comparison{
	"array_diff": byValue, "array_diff_assoc": byValue, "array_diff_key": byKey,
	"array_intersect": byValue, "array_intersect_assoc": byValue, "array_intersect_key": byKey,
	"array_filter": byValue,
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

func (f *file) assignedReturn(e ast.Expr) (string, bool) {
	variable, isVariable := ast.As[ast.Variable](e)
	if !isVariable {
		return "", false
	}
	key := varKey{scope: f.scopes[variable.ID()], name: f.name(variable)}
	result, retyped := f.assigned[key]
	if !retyped {
		result = f.assigning(key)
		f.assigned[key] = result
	}
	typed := result.TypeOf(e.ID())
	return display(typed), nonEmpty(typed)
}

func (f *file) assigning(key varKey) analyzer.Result {
	inferred := inferredReturns{}
	for _, def := range key.scope.defs[key.name] {
		if def.kind != assigned {
			continue
		}
		if returned, resolved := f.returnTypes(def.expr); resolved && returned.nonEmpty {
			inferred[def.expr.Span()] = inferredReturn{callees: f.result.Callees(def.expr.ID()), returned: returned.types}
		}
	}
	if len(inferred) == 0 {
		return f.result
	}
	return f.retyped(inferred.plugin)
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

func (f *file) keysKnown(e ast.Expr) bool {
	array, isArray := ast.As[ast.Array](e)
	if !isArray {
		return false
	}
	for _, item := range array.Items().All() {
		if item.Unpack() || !item.Key().IsNil() && !f.known(item.Key()) {
			return false
		}
	}
	return true
}

func (f *file) comparesUnknown(call ast.Call) bool {
	name, named := f.functionName(call)
	if !named {
		return false
	}
	compared := fold.Get(comparers, name)
	if compared == 0 {
		return false
	}
	for _, arg := range call.Args().Args().All() {
		value := arg.Value()
		if !f.known(value) && (compared != byKey || !f.keysKnown(value)) {
			return true
		}
	}
	return false
}
