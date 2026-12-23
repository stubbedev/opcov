package extension

import (
	"slices"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const inlineParams = 8

func Param(dst *types.Arena, p codex.Param, typ types.Type) types.Type {
	flags := p.Flags()
	return dst.Param(types.ParamSpec{
		Type: typ, Default: dst.Import(p.Default()), Name: p.Name(), ByRef: flags&symbols.ByRef != 0, Variadic: flags&symbols.Variadic != 0, Optional: flags&symbols.Optional != 0,
	})
}

func Callable(dst *types.Arena, look codex.Lookup, ret types.Type) types.Type {
	return callable(dst, look, func(i int) types.Type { return look.ParamType(dst, i) }, ret)
}

func BoundCallable(dst *types.Arena, look codex.Lookup, bind types.Mapping) types.Type {
	return callable(dst, look, func(i int) types.Type { return dst.Map(look.ParamType(dst, i), bind) }, dst.Map(look.Type(dst), bind))
}

func callable(dst *types.Arena, look codex.Lookup, param func(i int) types.Type, ret types.Type) types.Type {
	m := look.Member()
	var buf [inlineParams]types.Type
	params := buf[:0]
	for i := range m.NumParams() {
		params = append(params, Param(dst, m.Param(i), param(i)))
	}
	return Closure(dst, params, ret)
}

// Closure is a method as a callable. The templates its parameters still hold
// are its own, for its calls to infer.
func Closure(dst *types.Arena, params []types.Type, ret types.Type) types.Type {
	return dst.Callable(types.CallableSpec{Form: types.Closure, Signature: true, Templates: templatesIn(params), Params: params, Return: ret})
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

func Rest(dst *types.Arena, name string) types.Type {
	return dst.Param(types.ParamSpec{Type: dst.Mixed(types.MixedAny), Name: name, Variadic: true, Optional: true})
}

func Variadic(dst *types.Arena, name string, ret types.Type) types.Type {
	params := [...]types.Type{Rest(dst, name)}
	return dst.Callable(types.CallableSpec{Form: types.Closure, Signature: true, Params: params[:], Return: ret})
}

func LateBound(atom types.Type) bool {
	return atom.Kind() == types.KindNamed && atom.Late() != types.Exact
}

func Late(self types.Type) types.Mapping { return Bound(self, unbound) }

func Bound(self types.Type, bind types.Mapping) types.Mapping {
	return func(atom types.Type) (types.Type, bool) {
		if LateBound(atom) {
			return self, true
		}
		return bind(atom)
	}
}

func unbound(atom types.Type) (types.Type, bool) { return atom, false }

func Forwarded(k codex.Class, look codex.Lookup, callable types.Type) analyzer.ResolvedMethod {
	return analyzer.ResolvedMethod{Callable: callable, Callee: analyzer.Callee{Class: k.Name(), Name: look.Name()}}
}

func ImportedMethod(dst *types.Arena, m analyzer.ResolvedMethod) (analyzer.ResolvedMethod, bool) {
	t, ok := Imported(dst, m.Callable)
	return analyzer.ResolvedMethod{Callable: t, Callee: m.Callee}, ok
}
