package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eloquentHasFactory = `Illuminate\Database\Eloquent\Factories\HasFactory`
	eloquentUseFactory = `Illuminate\Database\Eloquent\Attributes\UseFactory`
	eloquentUseModel   = `Illuminate\Database\Eloquent\Factories\Attributes\UseModel`
	methodFactory      = "factory"
	methodNewFactory   = "newFactory"
	methodCreate       = "create"
	propertyFactory    = "factory"
	propertyModel      = "model"
	parameterFactory   = "factory"
	appNamespace       = `App\`
	modelsNamespace    = appNamespace + `Models\`
	factoryNamespace   = `Database\Factories\`
	factorySuffix      = "Factory"
)

var (
	factoryModels = queried{ancestor: classFactory, template: templateModel}
	makingModels  = []string{
		"raw", "make", "makeOne", "makeMany", methodCreate, "createOne", "createOneQuietly", "createMany", "createManyQuietly", "createQuietly", "lazy",
	}
	creatingModels         = []string{methodCreate, "createOne", "createMany", "lazy"}
	factoryRelationMethods = []string{"has", "for"}
	factoryHooks           = []struct {
		method string
		on     func(f *framework, factory string) []occasion
	}{
		{"definition", func(_ *framework, factory string) []occasion {
			return []occasion{call{side: instanceSide, class: factory, members: makingModels}}
		}},
		{"configure", func(f *framework, factory string) []occasion {
			occasions := []occasion{call{side: querySide, class: factory, members: []string{"new", "times"}}}
			for _, model := range f.h.Descendants(index.EloquentModel) {
				if made, ok := modelFactory(f.h, model); ok && f.h.Is(made, factory) {
					occasions = append(occasions, call{side: querySide, class: model, members: []string{methodFactory}})
				}
			}
			return occasions
		}},
	}
)

type factoryRelations struct{}

func (r factoryRelations) plugin() analyzer.Extensions {
	return analyzer.Extensions{Methods: []analyzer.MethodsExtension{r}}
}

func (factoryRelations) Method(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	if relation, ok := factoryRelation(x.Name); !ok || relation == "" || !x.Class.Extends(classFactory) || x.Receiver.IsNil() {
		return analyzer.ResolvedMethod{}, false
	}
	return analyzer.ResolvedMethod{Callable: extension.Variadic(dst, parameterFactory, x.Receiver)}, true
}

func factoryRelation(method string) (string, bool) {
	for _, prefix := range factoryRelationMethods {
		if len(method) >= len(prefix) && strings.EqualFold(method[:len(prefix)], prefix) {
			return method[len(prefix):], true
		}
	}
	return "", false
}

func isFactory(h *index.Hierarchy, class string) bool {
	return !strings.EqualFold(class, classFactory) && h.Exists(class) && h.Exists(classFactory) && h.Is(class, classFactory)
}

func literalClass(h *index.Hierarchy, t types.Type) (string, bool) {
	if texts := literalTexts(t); len(texts) == 1 && h.Exists(texts[0]) {
		return h.Canonical(texts[0]), true
	}
	return "", false
}

func declaredClass(h *index.Hierarchy, class, property, base string) (string, bool) {
	declared, ok := h.Lookup(target.Property, class, property)
	if !ok || strings.EqualFold(declared.Declaring().Name(), base) {
		return "", false
	}
	return literalClass(h, declared.Member().Value())
}

func attributedClass(h *index.Hierarchy, class, attribute string) (string, bool) {
	k, ok := h.Class(class)
	if !ok {
		return "", false
	}
	found, ok := firstAttribute(k.Decl(), attribute)
	if !ok {
		return "", false
	}
	argument, ok := firstArgument(found)
	if !ok {
		return "", false
	}
	return literalClass(h, argument)
}

func modelFactory(h *index.Hierarchy, model string) (string, bool) {
	if !h.Exists(eloquentHasFactory) || !h.UsesTrait(model, eloquentHasFactory) {
		return "", false
	}
	dst := types.NewArena()
	for _, method := range []string{methodFactory, methodNewFactory} {
		declared, ok := h.Lookup(target.Method, model, method)
		if !ok {
			continue
		}
		for atom := range declared.Type(dst).Atoms() {
			if atom.Kind() == types.KindNamed && isFactory(h, atom.Class()) {
				return h.Canonical(atom.Class()), true
			}
		}
	}
	if factory, ok := declaredClass(h, model, propertyFactory, eloquentHasFactory); ok {
		return factory, true
	}
	if factory, ok := attributedClass(h, model, eloquentUseFactory); ok {
		return factory, true
	}
	relative, ok := strings.CutPrefix(model, modelsNamespace)
	if !ok {
		relative = strings.TrimPrefix(model, appNamespace)
	}
	factory := factoryNamespace + relative + factorySuffix
	return h.Canonical(factory), isFactory(h, factory)
}

func factoryModel(h *index.Hierarchy, factory string) (string, bool) {
	if model, ok := attributedClass(h, factory, eloquentUseModel); ok {
		return model, true
	}
	return declaredClass(h, factory, propertyModel, classFactory)
}

func (f *framework) factoryTriggers(class, method string) []trigger {
	if !isFactory(f.h, class) {
		return nil
	}
	for _, hook := range factoryHooks {
		if strings.EqualFold(hook.method, method) {
			return []trigger{{occasions: hook.on(f, class), resolution: target.Typed}}
		}
	}
	return nil
}

func (f *framework) factoryMakes(owner string) []occasion {
	var factories []string
	for _, model := range f.h.Descendants(index.EloquentModel) {
		if !declares(f.h, model, owner, "") {
			continue
		}
		if factory, ok := modelFactory(f.h, model); ok {
			factories = append(factories, factory)
		}
	}
	return factoryCalls(sortedSet(factories), makingModels)
}

func (f *framework) factoryCreates(model string) []occasion {
	factory, ok := modelFactory(f.h, model)
	if !ok {
		return nil
	}
	return factoryCalls([]string{factory}, creatingModels)
}

func factoryCalls(factories, members []string) []occasion {
	occasions := make([]occasion, len(factories))
	for i, factory := range factories {
		occasions[i] = call{side: instanceSide, class: factory, members: members}
	}
	return occasions
}
