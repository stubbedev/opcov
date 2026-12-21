package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	propertyCasts          = "casts"
	methodCasts            = "casts"
	methodCastUsing        = "castUsing"
	methodCasterGet        = "get"
	methodCasterSerialize  = "serialize"
	castArguments          = ":"
	castArgumentSeparator  = ","
	eloquentHasAttributes  = `Illuminate\Database\Eloquent\Concerns\HasAttributes`
	eloquentCastsAttribute = `Illuminate\Contracts\Database\Eloquent\CastsAttributes`
	eloquentCastable       = `Illuminate\Contracts\Database\Eloquent\Castable`
	eloquentSerializesCast = `Illuminate\Contracts\Database\Eloquent\SerializesCastableAttributes`
)

type castHook struct{ method, contract string }

var castSerializers = []castHook{
	{methodCasterGet, eloquentCastsAttribute},
	{methodCastUsing, eloquentCastable},
	{methodCasterSerialize, eloquentSerializesCast},
}

func (f *framework) castSerialized(class, method string) []occasion {
	if !slices.ContainsFunc(castSerializers, func(hook castHook) bool {
		return strings.EqualFold(hook.method, method) && f.basedOn(class, hook.contract)
	}) {
		return nil
	}
	var occasions []occasion
	for _, model := range f.h.Descendants(index.EloquentModel) {
		if slices.ContainsFunc(castsOf(f.h, model), func(cast string) bool {
			return slices.ContainsFunc(casterClasses(f.h, cast), func(caster string) bool { return f.h.Is(caster, class) })
		}) {
			occasions = append(occasions, modelSerialized{owner: model, sure: target.ByName})
		}
	}
	return occasions
}

func castsOf(h *index.Hierarchy, model string) []string {
	var casts []string
	for _, table := range castTables(h, model) {
		for key, value := range shapeItems(table) {
			if _, named := literalText(key); !named {
				continue
			}
			if cast, ok := writtenCast(value); ok {
				casts = append(casts, cast)
			}
		}
	}
	return casts
}

func castTables(h *index.Hierarchy, model string) []types.Type {
	var tables []types.Type
	if property, ok := h.Lookup(target.Property, model, propertyCasts); ok {
		tables = append(tables, property.Member().Value())
	}
	method, ok := h.Lookup(target.Method, model, methodCasts)
	if !ok {
		return tables
	}
	declaring := method.Declaring().Name()
	if strings.EqualFold(declaring, index.EloquentModel) || strings.EqualFold(declaring, eloquentHasAttributes) {
		return tables
	}
	if returned := method.Member().Type(); sealedShapes(returned) {
		tables = append(tables, returned)
	}
	return tables
}

func sealedShapes(t types.Type) bool {
	if t.IsNil() {
		return false
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindShape || atom.Unsealed() {
			return false
		}
	}
	return true
}

func writtenCast(t types.Type) (string, bool) {
	if text, ok := literalText(t); ok {
		return text, true
	}
	if t.Kind() != types.KindShape || !t.IsList() {
		return "", false
	}
	var parts []string
	for _, part := range shapeItems(t) {
		text, ok := literalText(part)
		if !ok {
			return "", false
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "", false
	}
	if len(parts) == 1 {
		return parts[0], true
	}
	return parts[0] + castArguments + strings.Join(parts[1:], castArgumentSeparator), true
}

func casterClasses(h *index.Hierarchy, cast string) []string {
	class, _, _ := strings.Cut(cast, castArguments)
	k, ok := h.Class(class)
	if !ok {
		return nil
	}
	casters := []string{k.Name()}
	if !h.Is(k.Name(), eloquentCastable) {
		return casters
	}
	using, ok := h.Lookup(target.Method, k.Name(), methodCastUsing)
	if !ok {
		return casters
	}
	return append(casters, classesOf(using.Member().Type(), k.Name(), readClassNames).Known...)
}
