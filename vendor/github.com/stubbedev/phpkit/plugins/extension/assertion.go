package extension

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

type Narrow func(a *types.Arena, args []types.Type) (types.Type, bool)

type Assertion struct {
	On      []analyzer.Callee
	Arg     int
	Need    int
	Negated bool
	Narrow  Narrow
	out     [1]analyzer.Narrowing
}

func (r *Assertion) Callees() []analyzer.Callee { return r.On }

func (r *Assertion) Specify(c analyzer.Call, when codex.AssertKind) []analyzer.Narrowing {
	if when != codex.Asserts || len(c.Args) <= r.Need {
		return nil
	}
	t, ok := r.Narrow(c.Arena, c.Args)
	if !ok {
		return nil
	}
	r.out[0] = analyzer.Narrowing{Arg: r.Arg, Type: t, Negated: r.Negated}
	return r.out[:]
}

func Specifiers(rules []*Assertion) []analyzer.TypeSpecifyingExtension {
	out := make([]analyzer.TypeSpecifyingExtension, len(rules))
	for i, r := range rules {
		out[i] = r
	}
	return out
}

func Keyword(word string) Narrow {
	return func(a *types.Arena, _ []types.Type) (types.Type, bool) { return a.Keyword(word) }
}

func Singleton(t types.Type) (types.Type, bool) {
	switch t.Kind() {
	case types.KindNull, types.KindTrue, types.KindFalse, types.KindIntLit, types.KindStringLit, types.KindClassStringLit, types.KindEnumCase:
		return t, true
	}
	return types.Type{}, false
}
