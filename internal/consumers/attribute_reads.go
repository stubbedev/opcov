package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

var attributeReaders = []string{
	"__get", "getAttribute", "getAttributeValue", "transformModelValue", "hasCast", "getCasts", "castAttribute",
	"getCastType", "isEnumCastable", "getEnumCastableAttributeValue", "getEnumCaseFromValue",
}

func EnumCast(h *index.Hierarchy, class, attribute string) (string, bool) {
	var enum string
	ok := everyModelReads(h, class, attribute, func(model codex.Class, cast string) bool {
		declared, exists := h.Class(cast)
		if !exists || declared.Decl().Kind() != symbols.Enum || declared.Extends(eloquentCastable) || enum != "" && enum != declared.Name() {
			return false
		}
		_, accessed := castModel{h: h, dst: types.NewArena(), class: model}.accessor(attribute)
		enum = declared.Name()
		return !accessed
	})
	return enum, ok
}

func ReadsRaw(h *index.Hierarchy, class, attribute string) bool {
	return everyModelReads(h, class, attribute, func(class codex.Class, cast string) bool {
		model := castModel{h: h, dst: types.NewArena(), class: class}
		_, accessed := model.accessor(attribute)
		return !accessed && cast == "" && model.datesNeither(attribute)
	})
}

func (m castModel) datesNeither(attribute string) bool {
	for _, column := range timestampColumns {
		declaring, ok := m.h.Declaring(target.Method, m.class.Name(), column.getter)
		if !ok {
			continue
		}
		constant, declared := m.class.Constant(column.constant)
		if !declared || !listed([]string{index.EloquentModel, eloquentHasTimestamps}, declaring) {
			return false
		}
		text, literal := literalText(constant.Member().Value())
		if text == attribute || !literal && constant.Member().Value().Kind() != types.KindNull {
			return false
		}
	}
	return true
}

func NeverReadsArray(h *index.Hierarchy, class, attribute string) bool {
	return everyModelReads(h, class, attribute, func(class codex.Class, cast string) bool {
		model := castModel{h: h, dst: types.NewArena(), class: class}
		if getter, accessed := model.accessor(attribute); accessed {
			return !getter.IsNil()
		}
		return cast == "" || notArray(model.cast(cast))
	})
}

func notArray(t types.Type) bool {
	return !t.IsNil() && !anyAtom(t, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindNull, types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit,
			types.KindFloat, types.KindFloatLit, types.KindString, types.KindStringLit, types.KindNamed, types.KindEnumCase:
			return false
		}
		return true
	})
}

func everyModelReads(h *index.Hierarchy, class, attribute string, holds func(model codex.Class, cast string) bool) bool {
	if h.RecastsAtRuntime() || !h.Is(class, index.EloquentModel) {
		return false
	}
	return !slices.ContainsFunc(h.Runtimes(class), func(runtime string) bool {
		model, exists := h.Class(runtime)
		if !exists || !readsAsFramework(h, model, attribute) {
			return true
		}
		cast, known := castOf(h, runtime, attribute)
		return !known || !holds(model, cast)
	})
}

func castOf(h *index.Hierarchy, model, attribute string) (string, bool) {
	table := castsOf(h, model)
	at := slices.IndexFunc(table.casts, func(cast index.Cast) bool { return cast.Key == attribute })
	if at < 0 {
		return "", table.complete
	}
	cast := table.casts[at].Cast
	return cast, table.complete && cast != ""
}

func readsAsFramework(h *index.Hierarchy, model codex.Class, attribute string) bool {
	if property, ok := model.Property(attribute); ok && property.Member().Origin() == codex.Declared {
		return false
	}
	for look := range model.Members() {
		studly, legacy := studlyBetween(look.Name(), index.PrefixGet)
		if look.Member().Kind() == symbols.Method && legacy && folded(studly) == folded(attribute) {
			return false
		}
	}
	return !slices.ContainsFunc(attributeReaders, func(method string) bool {
		declaring, ok := h.Declaring(target.Method, model.Name(), method)
		return ok && !listed([]string{index.EloquentModel, eloquentHasAttributes}, declaring)
	})
}
