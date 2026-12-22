package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eventTrashed      = "trashed"
	methodSoftDeleted = "softDeleted"
	paramCallback     = "callback"
)

var eventRegistrars = func() []string {
	names := make([]string, len(modelEvents))
	for i, e := range modelEvents {
		names[i] = e.name
		if e.name == eventTrashed {
			names[i] = methodSoftDeleted
		}
	}
	return names
}()

type modelClosures struct{ h *index.Hierarchy }

func (m modelClosures) plugin() analyzer.Extensions {
	return analyzer.Extensions{ClosureParams: []analyzer.ClosureParamsExtension{m}, Methods: []analyzer.MethodsExtension{m}}
}

func (m modelClosures) Callees() []analyzer.Callee {
	var on []analyzer.Callee
	for _, class := range []string{index.EloquentModel, classHasEvents, classSoftDeletes} {
		for _, name := range eventRegistrars {
			on = append(on, analyzer.Callee{Class: class, Name: name})
		}
	}
	return on
}

func (m modelClosures) ClosureParams(c analyzer.Call, _ int) ([]types.Type, bool) {
	if c.Receiver.IsNil() || c.Receiver.Kind() != types.KindNamed || !m.registers(c.Receiver.Class(), c.Callee.Name) {
		return nil, false
	}
	return []types.Type{c.Receiver}, true
}

func (m modelClosures) Method(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	if x.Class.Decl().Kind() != symbols.Trait || !listed(eventRegistrars, x.Name) {
		return analyzer.ResolvedMethod{}, false
	}
	users := m.h.TraitUsers(x.Class.Name())
	if len(users) == 0 || slices.ContainsFunc(users, func(user string) bool { return !m.registers(user, x.Name) }) {
		return analyzer.ResolvedMethod{}, false
	}
	model := dst.Param(types.ParamSpec{Type: x.Receiver})
	listener := dst.Callable(types.CallableSpec{Form: types.Closure, Signature: true, Params: []types.Type{model}, Return: dst.Mixed(types.MixedAny)})
	return analyzer.ResolvedMethod{Callable: dst.Callable(types.CallableSpec{
		Form: types.Closure, Signature: true, Params: []types.Type{dst.Param(types.ParamSpec{Type: listener, Name: paramCallback})}, Return: dst.Void(),
	})}, true
}

func (m modelClosures) registers(class, method string) bool {
	if !m.h.Is(class, index.EloquentModel) {
		return false
	}
	declaring, ok := m.h.Declaring(target.Method, class, method)
	return ok && listed([]string{classHasEvents, classSoftDeletes}, declaring)
}
