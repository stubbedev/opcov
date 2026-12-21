package consumers

import (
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

type keyedCast struct{ key, cast string }

func castsOf(h *index.Hierarchy, model string) []keyedCast {
	var casts []keyedCast
	for _, table := range castTables(h, model) {
		for key, value := range shapeItems(table) {
			name, named := literalText(key)
			if !named {
				continue
			}
			if cast, ok := writtenCast(value); ok {
				casts = append(casts, keyedCast{key: name, cast: cast})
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
