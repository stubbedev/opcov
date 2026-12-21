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
	methodCastUsing        = "castUsing"
	methodCasterGet        = "get"
	methodCasterSerialize  = "serialize"
	eloquentHasAttributes  = `Illuminate\Database\Eloquent\Concerns\HasAttributes`
	eloquentCastsAttribute = `Illuminate\Contracts\Database\Eloquent\CastsAttributes`
	eloquentCastable       = `Illuminate\Contracts\Database\Eloquent\Castable`
	eloquentSerializesCast = `Illuminate\Contracts\Database\Eloquent\SerializesCastableAttributes`
)

type castTable struct {
	casts    []index.Cast
	complete bool
}

func (t *castTable) overlay(casts []index.Cast) {
	for _, cast := range casts {
		t.casts = append(slices.DeleteFunc(t.casts, func(known index.Cast) bool { return known.Key == cast.Key }), cast)
	}
}

func castsOf(h *index.Hierarchy, model string) castTable {
	table := castTable{complete: true}
	if property, ok := h.Lookup(target.Property, model, propertyCasts); ok {
		table.overlayType(property.Member().Value())
	}
	method, ok := h.Lookup(target.Method, model, index.CastsMethod)
	if !ok {
		return table
	}
	declaring := method.Declaring().Name()
	if strings.EqualFold(declaring, index.EloquentModel) || strings.EqualFold(declaring, eloquentHasAttributes) {
		return table
	}
	if body, read := h.MethodCasts(declaring); read && body.Complete {
		table.overlay(body.Casts)
		return table
	}
	if returned := method.Member().Type(); sealedShapes(returned) {
		table.overlayType(returned)
		return table
	}
	body, _ := h.MethodCasts(declaring)
	table.overlay(body.Casts)
	table.complete = false
	return table
}

func (t *castTable) overlayType(table types.Type) {
	if !sealedShapes(table) {
		t.complete = false
	}
	var casts []index.Cast
	for key, value := range shapeItems(table) {
		name, named := literalText(key)
		if !named {
			t.complete = false
			continue
		}
		casts = append(casts, index.Cast{Key: name, Cast: writtenCast(value)})
	}
	t.overlay(casts)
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

func writtenCast(t types.Type) string {
	if text, ok := literalText(t); ok {
		return text
	}
	if t.Kind() != types.KindShape || !t.IsList() {
		return ""
	}
	var parts []string
	for _, part := range shapeItems(t) {
		text, ok := literalText(part)
		if !ok {
			return ""
		}
		parts = append(parts, text)
	}
	return index.JoinCast(parts)
}

func casterClasses(h *index.Hierarchy, cast string) []string {
	class, _, _ := strings.Cut(cast, index.CastArguments)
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
