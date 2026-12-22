package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	dataCast                   = `Spatie\LaravelData\Casts\Cast`
	dataCastable               = `Spatie\LaravelData\Casts\Castable`
	dataTransformer            = `Spatie\LaravelData\Transformers\Transformer`
	dataWithCast               = `Spatie\LaravelData\Attributes\WithCast`
	dataWithCastable           = `Spatie\LaravelData\Attributes\WithCastable`
	dataWithTransformer        = `Spatie\LaravelData\Attributes\WithTransformer`
	dataWithCastAndTransformer = `Spatie\LaravelData\Attributes\WithCastAndTransformer`
	dataCollectionOf           = `Spatie\LaravelData\Attributes\DataCollectionOf`
)

type dataCaster struct {
	contract   string
	methods    []string
	attributes []string
	configured string
	stage      dataStage
}

var dataCasters = []dataCaster{
	{
		contract: dataCast, methods: []string{"cast", token.TextConstructor},
		attributes: []string{dataWithCast, dataWithCastAndTransformer}, configured: scripts.DataCasts, stage: dataPiped,
	},
	{
		contract: dataCastable, methods: []string{"dataCastUsing"},
		attributes: []string{dataWithCastable}, stage: dataPiped,
	},
	{
		contract: dataTransformer, methods: []string{"transform", token.TextConstructor},
		attributes: []string{dataWithTransformer, dataWithCastAndTransformer}, configured: scripts.DataTransformers, stage: dataTransformed,
	},
}

type namingAttribute struct{ attribute, class string }

type dataClass struct {
	name       string
	nested     []string
	natives    []string
	attributed []namingAttribute
}

func namedClasses(t types.Type) []string {
	if t.IsNil() {
		return nil
	}
	var found []string
	for _, atom := range flattenedAtoms(t) {
		if atom.Kind() != types.KindNamed {
			continue
		}
		found = append(found, atom.Class())
		for argument := range atom.Elems() {
			found = append(found, namedClasses(argument)...)
		}
	}
	return found
}

func namingAttributes(m codex.Member) []namingAttribute {
	var found []namingAttribute
	for attribute := range m.Attributes() {
		named, ok := firstArgument(attribute)
		if !ok {
			continue
		}
		for _, class := range literalTexts(named) {
			found = append(found, namingAttribute{attribute: attribute.Name(), class: class})
		}
	}
	return found
}

func (f *framework) dataClasses() []dataClass {
	if !f.h.Exists(dataContract) {
		return nil
	}
	dst := types.NewArena()
	names := f.h.Descendants(dataContract)
	found := make([]dataClass, len(names))
	for i, name := range names {
		data := dataClass{name: name}
		for _, look := range publicPropertyLookups(f.h, name) {
			attributed := namingAttributes(look.Member())
			data.attributed = append(data.attributed, attributed...)
			data.natives = append(data.natives, namedClasses(look.Member().Native())...)
			data.nested = append(data.nested, namedClasses(look.Type(dst))...)
			for _, a := range attributed {
				if strings.EqualFold(a.attribute, dataCollectionOf) {
					data.nested = append(data.nested, a.class)
				}
			}
		}
		data.nested = slices.DeleteFunc(sortedSet(data.nested), func(class string) bool { return !f.basedOn(class, dataContract) })
		found[i] = data
	}
	return found
}

func (f *framework) dataOwners(owns func(dataClass) bool) []string {
	var found []string
	for _, data := range f.data() {
		if owns(data) {
			found = append(found, data.name)
		}
	}
	return found
}

func (f *framework) dataOuters(class, method string) []string {
	outers := f.dataHolding(class, method)
	for i := 0; i < len(outers); i++ {
		for _, outer := range f.dataHolding(outers[i], "") {
			if !slices.Contains(outers, outer) {
				outers = append(outers, outer)
			}
		}
	}
	return outers
}

func (f *framework) dataHolding(class, method string) []string {
	return f.dataOwners(func(data dataClass) bool {
		return slices.ContainsFunc(data.nested, func(nested string) bool { return declares(f.h, nested, class, method) })
	})
}

func (f *framework) dataCasts(class, method string) []occasion {
	var occasions []occasion
	for _, c := range dataCasters {
		if !listed(c.methods, method) || !f.basedOn(class, c.contract) {
			continue
		}
		owners := f.dataOwners(func(data dataClass) bool {
			return slices.ContainsFunc(data.attributed, func(a namingAttribute) bool {
				return listed(c.attributes, a.attribute) && declares(f.h, a.class, class, method)
			})
		})
		if c.configured != "" {
			for _, item := range f.configuration.Get(c.configured).Items().All() {
				to, ok := item.Value.Text()
				if !ok || !declares(f.h, to, class, method) {
					continue
				}
				from, ok := item.Key.Text()
				if !ok {
					occasions = append(occasions, dataUse{data: dataContract, stage: c.stage, depth: dataNested})
					continue
				}
				owners = append(owners, f.dataTyped(from)...)
			}
		}
		for _, owner := range sortedSet(owners) {
			occasions = append(occasions, f.dataUses(owner, "", c.stage)...)
		}
	}
	return occasions
}

func (f *framework) dataTyped(from string) []string {
	if !f.h.Exists(from) {
		return nil
	}
	return f.dataOwners(func(data dataClass) bool {
		return slices.ContainsFunc(data.natives, func(native string) bool { return f.h.Exists(native) && f.h.Is(native, from) })
	})
}
