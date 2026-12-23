package extension

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func Arg(c analyzer.Call, i int) types.Type {
	if i < 0 || i >= len(c.Args) {
		return types.Type{}
	}
	return c.Args[i]
}

func Argument(c analyzer.Call, position int, name string) (int, bool) {
	for i, n := range c.Names {
		if n == name || n == token.TextNone && i == position {
			return i, true
		}
	}
	return 0, false
}

func ArgNamed(c analyzer.Call, position int, name string) types.Type {
	i, ok := Argument(c, position, name)
	if !ok {
		return types.Type{}
	}
	return c.Args[i]
}

func Text(t types.Type) (string, bool) {
	switch t.Kind() {
	case types.KindStringLit:
		return t.Literal(), true
	case types.KindClassStringLit:
		return t.Class(), true
	}
	return token.TextNone, false
}

func Instance(cb *codex.Codebase, dst *types.Arena, t types.Type) (types.Type, bool) {
	switch t.Kind() {
	case types.KindClassStringLit:
		return dst.Named(t.Class(), types.Exact), true
	case types.KindClassString:
		if of := t.Of(); !of.IsNil() {
			return of, true
		}
	case types.KindStringLit:
		if k, ok := cb.Class(t.Literal()); ok {
			return dst.Named(k.Name(), types.Exact), true
		}
	}
	return types.Type{}, false
}

func Imported(dst *types.Arena, t types.Type) (types.Type, bool) {
	if t.IsNil() {
		return types.Type{}, false
	}
	return dst.Import(t), true
}

func Canonical(cb *codex.Codebase, class string) (string, bool) {
	k, ok := cb.Class(class)
	if !ok {
		return token.TextNone, false
	}
	return k.Name(), true
}

func Named(cb *codex.Codebase, dst *types.Arena, class string) types.Type {
	k, ok := cb.Class(class)
	if !ok {
		return types.Type{}
	}
	return dst.Named(k.Name(), types.Exact)
}

func IsClass(t types.Type, class string) bool {
	return t.Kind() == types.KindNamed && strings.EqualFold(t.Class(), class)
}

func TypeArg(t types.Type) (types.Type, bool) {
	if t.Kind() != types.KindNamed || t.Len() == 0 {
		return types.Type{}, false
	}
	return t.At(0), true
}
