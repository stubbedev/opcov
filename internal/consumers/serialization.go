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
	eloquentAppendsAttribute = `Illuminate\Database\Eloquent\Attributes\Appends`
	propertyAppends          = "appends"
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

func (SerializedUse) words() []string { return []string{serializedWord} }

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

type modelKinds uint8

const (
	modelInstances modelKinds = 1 << iota
	modelQueries
	modelCollections
	modelFactories
)

type templatedKind struct {
	kind    modelKinds
	queried queried
}

var templatedKinds = []templatedKind{
	{modelQueries, builderModels},
	{modelQueries, relationModels},
	{modelCollections, queried{ancestor: eloquentCollection, template: templateModel}},
	{modelFactories, factoryModels},
}

func (c *collector) eloquentModels(t types.Type, kinds modelKinds) (Classes, bool) {
	if t.IsNil() {
		return unknownClasses(), true
	}
	receivers := classesOf(t, c.this(), readObjects)
	open, eloquent := receivers.Open, false
	var models []string
	for _, class := range receivers.Known {
		if kinds&modelInstances != 0 && (class == usingClass || class == usingParent || c.h.Exists(class) && c.h.Is(class, index.EloquentModel)) {
			models = append(models, class)
			eloquent = true
		}
	}
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNamed || !c.h.Exists(atom.Class()) {
			continue
		}
		k, _ := c.h.Class(atom.Class())
		for _, templated := range templatedKinds {
			if kinds&templated.kind == 0 || !c.h.Exists(templated.queried.ancestor) || !c.h.Is(atom.Class(), templated.queried.ancestor) {
				continue
			}
			eloquent = true
			if templated.kind == modelFactories {
				if model, ok := factoryModel(c.h, k.Name()); ok {
					models = append(models, model)
					continue
				}
			}
			found, ok := templatedModels(c.h, c.dst, k, atom, templated.queried, c.this())
			open = open || !ok || found.Open
			models = append(models, found.Known...)
		}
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
	if models, ok := c.eloquentModels(c.dst.Union(atoms...), modelInstances|modelCollections); ok {
		return []Reference{SerializedUse{Models: models}}
	}
	return nil
}

func (c *collector) serializedCall(t types.Type, member string) []Reference {
	if !listed(serializingMethods, member) {
		return nil
	}
	if models, ok := c.eloquentModels(t, modelInstances|modelCollections); ok {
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
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func (f *framework) appends(class string) []string {
	return f.listedOn(class, propertyAppends, eloquentAppendsAttribute)
}

func (f *framework) listedOn(class, property, attribute string) []string {
	var found []string
	if declared, ok := f.h.Lookup(target.Property, class, property); ok {
		found = listedStrings(declared.Member().Value())
	}
	inherited, ok := inheritedAttribute(f.h, class, attribute)
	if !ok {
		return found
	}
	for _, argument := range shapeItems(inherited.Args()) {
		found = append(found, listedStrings(argument)...)
	}
	return found
}

func studlyBetween(name, prefix string) (string, bool) {
	if len(name) < len(prefix)+len(index.SuffixAttribute) || !strings.EqualFold(name[:len(prefix)], prefix) {
		return "", false
	}
	rest := name[len(prefix):]
	studly := rest[:len(rest)-len(index.SuffixAttribute)]
	return studly, studly != "" && strings.EqualFold(rest[len(studly):], index.SuffixAttribute)
}

func returnsAttribute(native types.Type) bool {
	return anyAtom(native, func(atom types.Type) bool {
		return atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), index.EloquentAttribute)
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
