package extension

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/types"
)

type Return struct {
	On []analyzer.Callee
	Of func(c analyzer.Call) (types.Type, bool)
}

func (r Return) Callees() []analyzer.Callee { return r.On }

func (r Return) ReturnType(c analyzer.Call) (types.Type, bool) { return r.Of(c) }

func ReturnTypes(groups ...[]Return) []analyzer.ReturnTypeExtension {
	return flatten(groups, func(r Return) analyzer.ReturnTypeExtension { return r })
}

type ParameterType struct {
	On []analyzer.Callee
	Of func(c analyzer.Call, param int) (types.Type, bool)
}

func (p ParameterType) Callees() []analyzer.Callee { return p.On }

func (p ParameterType) ParameterType(c analyzer.Call, param int) (types.Type, bool) {
	return p.Of(c, param)
}

type ClosureParams struct {
	On []analyzer.Callee
	Of func(c analyzer.Call, arg int) ([]types.Type, bool)
}

func (p ClosureParams) Callees() []analyzer.Callee { return p.On }

func (p ClosureParams) ClosureParams(c analyzer.Call, arg int) ([]types.Type, bool) {
	return p.Of(c, arg)
}

func ClosureParamTypes(groups ...[]ClosureParams) []analyzer.ClosureParamsExtension {
	return flatten(groups, func(p ClosureParams) analyzer.ClosureParamsExtension { return p })
}

func ParameterTypes(groups ...[]ParameterType) []analyzer.ParameterTypeExtension {
	return flatten(groups, func(p ParameterType) analyzer.ParameterTypeExtension { return p })
}

type Check struct {
	On  []analyzer.Callee
	Run func(c analyzer.Call)
}

func (k Check) Callees() []analyzer.Callee { return k.On }

func (k Check) CheckCall(c analyzer.Call) { k.Run(c) }

func Checks(groups ...[]Check) []analyzer.CallCheckExtension {
	return flatten(groups, func(k Check) analyzer.CallCheckExtension { return k })
}

func flatten[T, E any](groups [][]T, as func(T) E) []E {
	n := 0
	for _, g := range groups {
		n += len(g)
	}
	out := make([]E, 0, n)
	for _, g := range groups {
		for _, x := range g {
			out = append(out, as(x))
		}
	}
	return out
}

type selfOut struct{ Return }

func (s selfOut) SelfOut(c analyzer.Call) (types.Type, bool) { return s.Of(c) }

func SelfOuts(rs []Return) []analyzer.SelfOutExtension {
	out := make([]analyzer.SelfOutExtension, len(rs))
	for i, r := range rs {
		out[i] = selfOut{r}
	}
	return out
}

func Callees(class string, names ...string) []analyzer.Callee {
	out := make([]analyzer.Callee, len(names))
	for i, name := range names {
		out[i] = analyzer.Callee{Class: class, Name: name}
	}
	return out
}
