package laravel

import (
	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/types"
)

const macroClosureArg = 1

type macroThis struct{ r *resolver }

func (macroThis) Callees() []analyzer.Callee {
	return []analyzer.Callee{{Class: classMacroable, Name: macroMethod}, {Class: discovery.ClassFacade, Name: macroMethod}}
}

func (m macroThis) ClosureThis(c analyzer.Call, arg int) (types.Type, bool) {
	if arg != macroClosureArg {
		return types.Type{}, false
	}
	if facade, ok := m.r.cb.Class(c.Callee.Class); ok {
		if root, ok := m.r.app.FacadeRoot(facade); ok {
			if target, ok := m.r.cb.Class(root); ok {
				return c.Arena.Named(target.Name(), types.Exact), true
			}
		}
	}
	if c.Receiver.IsNil() {
		return c.Arena.Named(c.Callee.Class, types.Exact), true
	}
	return c.Receiver, true
}
