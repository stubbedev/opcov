package laravel

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"
)

const (
	envFunction     = "env"
	dataGetFunction = "data_get"
	defaultParam    = "default"
	envDefaultArg   = 1
	itemKeyArg      = 1
	itemDefaultArg  = 2
)

func (r *resolver) supportReturns() []extension.Return {
	return []extension.Return{
		{On: append(extension.Callees(classEnv, getMethod), analyzer.Callee{Name: envFunction}), Of: r.untyped(environment)},
		{On: append(extension.Callees(classArr, getMethod), analyzer.Callee{Name: dataGetFunction}), Of: r.untyped(itemAt)},
	}
}

// environment is what env() makes of a variable: text, or the value that true,
// false, empty and null stand for.
func environment(c analyzer.Call) (types.Type, bool) {
	read := []types.Type{c.Arena.String(0), c.Arena.Bool(), c.Arena.Null()}
	if fallback := defaultValue(c, envDefaultArg); fallback.Kind() != types.KindNull {
		if fallback.Kind() == types.KindMixed {
			return types.Type{}, false
		}
		read = append(read, fallback)
	}
	return c.Arena.Benevolent(read...), true
}

func itemAt(c analyzer.Call) (types.Type, bool) {
	key := extension.Arg(c, itemKeyArg)
	if key.IsNil() {
		return types.Type{}, false
	}
	path, ok := extension.Text(key)
	if !ok {
		return types.Type{}, false
	}
	return dug(c, c.Args[0], path, defaultValue(c, itemDefaultArg))
}

// defaultValue is what value() makes of a default: what a closure returns, and
// anything else as it is.
func defaultValue(c analyzer.Call, position int) types.Type {
	given := extension.ArgNamed(c, position, defaultParam)
	if given.IsNil() {
		return c.Arena.Null()
	}
	return c.Arena.Map(given, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindCallable || atom.Form() != types.Closure {
			return types.Type{}, false
		}
		if ret := atom.Return(); !ret.IsNil() {
			return ret, true
		}
		return c.Arena.Mixed(types.MixedAny), true
	})
}
