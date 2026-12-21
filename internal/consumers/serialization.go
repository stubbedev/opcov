package consumers

import (
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eloquentCollection       = `Illuminate\Database\Eloquent\Collection`
	eloquentAttribute        = `Illuminate\Database\Eloquent\Casts\Attribute`
	eloquentAppendsAttribute = `Illuminate\Database\Eloquent\Attributes\Appends`
	propertyAppends          = "appends"
	prefixGet                = "get"
	suffixAttribute          = "Attribute"
	serializedWord           = "\x00serialized"
	functionJSONEncode       = "json_encode"
	attributeSeparators      = "-_"
)

var (
	serializingMethods = []string{methodToArray, methodToJSON, methodJSONSerialize}
	serializedNeedles  = append([]string{functionJSONEncode, serializedWord}, serializingMethods...)
	serializedCalls    = []struct {
		method string
		sure   target.Resolution
	}{
		{methodToArray, target.Typed},
		{methodJSONSerialize, target.Typed},
		{"attributesToArray", target.Typed},
		{"relationsToArray", target.Typed},
		{"serializeDate", target.ByName},
	}
)

type SerializedUse struct{ Models Classes }

func (SerializedUse) word() string { return serializedWord }

func (r SerializedUse) forCopy(user, parent string) Reference {
	r.Models = r.Models.forCopy(user, parent)
	return r
}

type serialized struct{ models Classes }

func (serialized) occurs() {}

type modelSerialized struct {
	owner  string
	method string
	sure   target.Resolution
}

func (m modelSerialized) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(serialized)
	if !ok {
		return 0, false
	}
	r, ok := at.models.matching(func(candidate string) bool { return declares(f.h, candidate, m.owner, m.method) })
	return r.Max(m.sure), ok
}

func (modelSerialized) needles(*framework) []string { return serializedNeedles }

func serializedModels(h *index.Hierarchy, dst *types.Arena, t types.Type, this string) (Classes, bool) {
	receivers := classesOf(t, this, readObjects)
	open, eloquent := receivers.Open, false
	var models []string
	for _, class := range receivers.Known {
		if class == usingClass || class == usingParent || h.Exists(class) && h.Is(class, index.EloquentModel) {
			models = append(models, class)
			eloquent = true
		}
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed || !h.Exists(atom.Class()) || !h.Is(atom.Class(), eloquentCollection) {
			continue
		}
		eloquent = true
		k, _ := h.Class(atom.Class())
		found, ok := templatedModels(h, dst, k, atom, queried{ancestor: eloquentCollection, template: templateModel}, this)
		open = open || !ok || found.Open
		models = append(models, found.Known...)
	}
	if !eloquent && !open {
		return Classes{}, false
	}
	return Classes{Known: sortedSet(models), Open: open}, true
}

func (c *collector) serializedValue(t types.Type) []Reference {
	atoms := flattenedAtoms(t)
	if t.IsNil() || len(atoms) == 0 {
		return nil
	}
	if models, ok := serializedModels(c.h, c.dst, c.dst.Union(atoms...), c.this()); ok {
		return []Reference{SerializedUse{Models: models}}
	}
	return nil
}

func (c *collector) serializedCall(t types.Type, member string) []Reference {
	if !listed(serializingMethods, member) {
		return nil
	}
	if t.IsNil() {
		return []Reference{SerializedUse{Models: unknownClasses()}}
	}
	if models, ok := serializedModels(c.h, c.dst, t, c.this()); ok {
		return []Reference{SerializedUse{Models: models}}
	}
	return nil
}

func (f *framework) serializedHooks(class, method string) []trigger {
	var occasions []occasion
	if f.basedOn(class, index.EloquentModel) {
		for _, call := range serializedCalls {
			if strings.EqualFold(call.method, method) {
				occasions = append(occasions, modelSerialized{owner: class, method: call.method, sure: call.sure})
			}
		}
	}
	if accessor, ok := f.accessor(class, method); ok {
		occasions = append(occasions, accessor)
	}
	occasions = append(occasions, f.castSerialized(class, method)...)
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func (f *framework) accessor(class, method string) (modelSerialized, bool) {
	if !f.basedOn(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return modelSerialized{}, false
	}
	lookup, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return modelSerialized{}, false
	}
	name := lookup.Name()
	attribute, getter := studlyBetween(name, prefixGet)
	if !getter {
		if !returnsAttribute(lookup.Member().Native()) {
			return modelSerialized{}, false
		}
		attribute = name
	}
	sure := target.ByName
	for _, appended := range f.appends(class) {
		if folded(appended) == folded(attribute) {
			sure = target.Typed
		}
	}
	return modelSerialized{owner: class, method: name, sure: sure}, true
}

func (f *framework) appends(class string) []string {
	var appends []string
	if property, ok := f.h.Lookup(target.Property, class, propertyAppends); ok {
		appends = listedStrings(property.Member().Value())
	}
	attribute, ok := inheritedAttribute(f.h, class, eloquentAppendsAttribute)
	if !ok {
		return appends
	}
	for _, argument := range shapeItems(attribute.Args()) {
		appends = append(appends, listedStrings(argument)...)
	}
	return appends
}

func studlyBetween(name, prefix string) (string, bool) {
	if len(name) < len(prefix)+len(suffixAttribute) || !strings.EqualFold(name[:len(prefix)], prefix) {
		return "", false
	}
	rest := name[len(prefix):]
	studly := rest[:len(rest)-len(suffixAttribute)]
	return studly, studly != "" && strings.EqualFold(rest[len(studly):], suffixAttribute)
}

func returnsAttribute(native types.Type) bool {
	return anyAtom(native, func(atom types.Type) bool {
		return atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), eloquentAttribute)
	})
}

func folded(text string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune(attributeSeparators, r) || unicode.IsSpace(r)
	}), ""))
}

func listedStrings(t types.Type) []string {
	if t.IsNil() {
		return nil
	}
	var found []string
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			found = append(found, text)
			continue
		}
		switch atom.Kind() {
		case types.KindShape, types.KindList, types.KindArray:
			for _, value := range arrayValues(atom) {
				found = append(found, listedStrings(value)...)
			}
		}
	}
	return found
}
