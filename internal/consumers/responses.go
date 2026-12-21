package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodToJSON              = "toJson"
	methodToArray             = "toArray"
	methodToPrettyJSON        = "toPrettyJson"
	methodRender              = "render"
	laravelJsonable           = `Illuminate\Contracts\Support\Jsonable`
	laravelArrayable          = `Illuminate\Contracts\Support\Arrayable`
	laravelRenderable         = `Illuminate\Contracts\Support\Renderable`
	laravelResponsable        = `Illuminate\Contracts\Support\Responsable`
	laravelEnumerable         = `Illuminate\Support\Enumerable`
	laravelEnumerates         = `Illuminate\Support\Traits\EnumeratesValues`
	jsonSerializable          = "JsonSerializable"
	arrayObject               = "ArrayObject"
	standardObject            = "stdClass"
	symfonyResponse           = `Symfony\Component\HttpFoundation\Response`
	psrResponse               = `Psr\Http\Message\ResponseInterface`
	templateValue             = "TValue"
	laravelJSONResource       = `Illuminate\Http\Resources\Json\JsonResource`
	laravelResourceCollection = `Illuminate\Http\Resources\Json\ResourceCollection`
	laravelCollectsAttribute  = `Illuminate\Http\Resources\Attributes\Collects`
	propertyCollects          = "collects"
	suffixCollection          = "Collection"
	suffixResource            = "Resource"
	methodCollection          = "collection"
)

var (
	resourceItemCalls   = []string{"resolve", "resolveResourceData", "toAttributes", methodToArray}
	resourceSerialisers = []string{methodToArray, methodToJSON, methodToPrettyJSON, methodJSONSerialize, methodToResponse, "resolve", "response"}
)

type encoding uint8

const (
	encodingData encoding = iota
	encodingContent
	encodingRoute
	encodingItems
	encodingArrayed
	encodingEncoded
	encodingCount
)

var possibleSerialisers = [encodingCount][]string{
	encodingData:    {methodToJSON, methodJSONSerialize, methodToArray},
	encodingContent: {methodToJSON, methodJSONSerialize, methodToArray, methodRender, token.TextToString},
	encodingRoute:   {methodToJSON, methodJSONSerialize, methodToArray, methodRender, token.TextToString},
	encodingItems:   {methodToJSON, methodJSONSerialize, methodToArray},
	encodingArrayed: {methodToArray},
	encodingEncoded: {methodJSONSerialize},
}

type serialisationChain struct {
	declaring string
	caller    string
	callees   []string
}

var serialisationChains = []serialisationChain{
	{index.EloquentModel, methodToPrettyJSON, []string{methodToJSON}},
	{index.EloquentModel, token.TextToString, []string{methodToJSON}},
	{index.EloquentModel, methodToJSON, []string{methodJSONSerialize}},
	{index.EloquentModel, methodJSONSerialize, []string{methodToArray}},
	{index.EloquentModel, methodToArray, []string{"attributesToArray", "relationsToArray"}},
	{laravelEnumerates, methodToPrettyJSON, []string{methodToJSON}},
	{laravelEnumerates, token.TextToString, []string{methodToJSON}},
	{laravelEnumerates, methodToJSON, []string{methodJSONSerialize}},
}

var serialisers = func() []string {
	var all []string
	for _, possible := range possibleSerialisers {
		all = append(all, possible...)
	}
	for _, chain := range serialisationChains {
		all = append(all, chain.callees...)
	}
	return sortedSet(all)
}()

func (e encoding) reached() []string { return serialisers }

func (e encoding) handled(c *collector, _ conventionCall, value ast.Expr) []Reference {
	return c.encoded(value, e)
}

func declaredBy(h *index.Hierarchy, class, member, declaring string) bool {
	found, ok := h.Declaring(target.Method, class, member)
	return ok && strings.EqualFold(found, declaring)
}

func chained(h *index.Hierarchy, class string, members []string) []string {
	reached := slices.Clone(members)
	for i := 0; i < len(reached); i++ {
		for _, chain := range serialisationChains {
			if !strings.EqualFold(chain.caller, reached[i]) || !declaredBy(h, class, chain.caller, chain.declaring) {
				continue
			}
			for _, callee := range chain.callees {
				if !listed(reached, callee) {
					reached = append(reached, callee)
				}
			}
		}
	}
	return reached
}

func serialisationCallers(h *index.Hierarchy, class, member string) []string {
	var callers []string
	for _, chain := range serialisationChains {
		if !strings.EqualFold(chain.caller, member) && listed(chained(h, class, []string{chain.caller}), member) {
			callers = append(callers, chain.caller)
		}
	}
	return sortedSet(callers)
}

func entries(h *index.Hierarchy, class string, e encoding) []string {
	is := func(family string) bool { return h.Is(class, family) }
	stringable := func() bool {
		_, ok := h.Lookup(target.Method, class, token.TextToString)
		return ok
	}
	data := func() []string {
		switch {
		case is(laravelJsonable):
			return []string{methodToJSON}
		case is(jsonSerializable):
			return []string{methodJSONSerialize}
		case is(laravelArrayable):
			return []string{methodToArray}
		}
		return nil
	}
	content := func() []string {
		switch {
		case is(laravelJsonable):
			return []string{methodToJSON}
		case is(laravelArrayable):
			return []string{methodToArray}
		case is(jsonSerializable):
			return []string{methodJSONSerialize}
		case is(arrayObject):
			return nil
		case is(laravelRenderable):
			return []string{methodRender}
		case stringable():
			return []string{token.TextToString}
		}
		return nil
	}
	switch e {
	case encodingData:
		return data()
	case encodingContent:
		return content()
	case encodingRoute:
		switch {
		case is(laravelResponsable) || is(psrResponse):
			return nil
		case is(index.EloquentModel):
			return []string{methodToJSON, token.TextToString}
		case stringable():
			return []string{token.TextToString}
		case is(symfonyResponse):
			return nil
		case is(laravelArrayable) || is(laravelJsonable) || is(arrayObject) || is(jsonSerializable) || is(standardObject):
			return data()
		}
		return content()
	case encodingItems:
		switch {
		case is(jsonSerializable):
			return []string{methodJSONSerialize}
		case is(laravelJsonable):
			return []string{methodToJSON}
		case is(laravelArrayable):
			return []string{methodToArray}
		}
	case encodingArrayed:
		if is(laravelArrayable) {
			return []string{methodToArray}
		}
	case encodingEncoded:
		if is(jsonSerializable) {
			return []string{methodJSONSerialize}
		}
	}
	return nil
}

func itemEncoding(reached []string) (encoding, bool) {
	switch {
	case listed(reached, methodJSONSerialize):
		return encodingItems, true
	case listed(reached, methodToArray):
		return encodingArrayed, true
	}
	return 0, false
}

func (c *collector) encoded(value ast.Expr, e encoding) []Reference {
	t := c.typeOf(value.ID())
	if t.IsNil() {
		return calls(possibleSerialisers[e], unknownClasses())
	}
	return append(c.serialised(t, e), c.serializedValue(t)...)
}

func calls(members []string, receivers Classes) []Reference {
	if len(receivers.Known) == 0 && !receivers.Open {
		return nil
	}
	found := make([]Reference, 0, len(members))
	for _, member := range members {
		found = append(found, MethodUse{Member: member, Receivers: receivers, Dispatch: Late})
	}
	return found
}

func (c *collector) serialised(t types.Type, e encoding) []Reference {
	var found []Reference
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape, types.KindList, types.KindArray:
			for _, item := range arrayValues(atom) {
				found = append(found, c.serialised(item, encodingEncoded)...)
			}
			continue
		}
		classes := classesOf(atom, c.this(), readObjects)
		for _, class := range classes.Known {
			members := entries(c.h, class, e)
			found = append(found, calls(members, knownClasses(class))...)
			found = append(found, c.items(atom, members)...)
		}
		found = append(found, c.resourceItems(atom)...)
		if classes.Open {
			found = append(found, calls(possibleSerialisers[e], unknownClasses())...)
		}
	}
	return found
}

func (c *collector) items(atom types.Type, members []string) []Reference {
	if slices.ContainsFunc(members, func(member string) bool { return listed(resourceSerialisers, member) }) {
		if resources := c.resourceItems(atom); len(resources) > 0 {
			return resources
		}
	}
	if atom.Kind() != types.KindNamed || !c.h.Exists(laravelEnumerable) || !c.h.Is(atom.Class(), laravelEnumerable) {
		return nil
	}
	e, ok := itemEncoding(chained(c.h, atom.Class(), members))
	if !ok {
		return nil
	}
	k, ok := c.h.Class(atom.Class())
	if !ok {
		return nil
	}
	values, ok := templateArgument(c.h, c.dst, k, atom, queried{ancestor: laravelEnumerable, template: templateValue})
	if !ok {
		return nil
	}
	return c.serialised(values, e)
}

func (c *collector) collected(n ast.Node, t types.Type, member string) {
	for atom := range t.Atoms() {
		c.pushAll(n, c.items(atom, []string{member}))
	}
}

func (f *framework) serialisations(class, method string) []trigger {
	callers := serialisationCallers(f.h, class, method)
	if len(callers) == 0 {
		return nil
	}
	return []trigger{{occasions: []occasion{call{side: instanceSide, class: class, members: callers}}, resolution: target.Typed}}
}

func (c *collector) resourceItems(atom types.Type) []Reference {
	if atom.Kind() != types.KindNamed || !c.h.Exists(laravelResourceCollection) || !c.h.Is(atom.Class(), laravelResourceCollection) {
		return nil
	}
	if atom.Len() > 0 {
		return calls(resourceItemCalls, classesOf(atom.At(atom.Len()-1), c.this(), readObjects))
	}
	if collected := collects(c.h, atom.Class()); len(collected) > 0 {
		return calls(resourceItemCalls, knownClasses(collected...))
	}
	return calls(resourceItemCalls, unknownClasses())
}

func collects(h *index.Hierarchy, collection string) []string {
	k, ok := h.Class(collection)
	if !ok {
		return nil
	}
	if attribute, ok := firstAttribute(k.Decl(), laravelCollectsAttribute); ok {
		argument, ok := firstArgument(attribute)
		if !ok {
			return nil
		}
		return classesOf(argument, k.Name(), readClassNames).Known
	}
	if property, ok := h.Lookup(target.Property, collection, propertyCollects); ok {
		if declared := classesOf(property.Member().Value(), k.Name(), readClassNames).Known; len(declared) > 0 {
			return declared
		}
	}
	head, ok := strings.CutSuffix(k.Name(), suffixCollection)
	if !ok {
		return nil
	}
	for _, candidate := range []string{head, head + suffixResource} {
		if found, ok := h.Class(candidate); ok {
			return []string{found.Name()}
		}
	}
	return nil
}

func mappedItems(collected []string) []Reference {
	if len(collected) == 0 {
		return nil
	}
	classes := knownClasses(collected...)
	return append(calls(resourceItemCalls, classes), StaticUse{Member: token.TextConstructor, Receivers: classes, Dispatch: Exact})
}

func (c *collector) collectionFactory(classes Classes, member string) []Reference {
	if !strings.EqualFold(member, methodCollection) {
		return nil
	}
	return mappedItems(slices.DeleteFunc(slices.Clone(classes.Known), func(class string) bool {
		return !c.h.Exists(class) || !c.h.Is(class, laravelJSONResource)
	}))
}

func (c *collector) collectedResources(classes Classes) []Reference {
	var collected []string
	for _, class := range classes.Known {
		if c.h.Exists(class) && c.h.Is(class, laravelResourceCollection) {
			collected = append(collected, collects(c.h, class)...)
		}
	}
	return mappedItems(collected)
}

func firstAttribute(decl codex.ClassLike, name string) (codex.Attribute, bool) {
	for attribute := range decl.Attributes() {
		if strings.EqualFold(attribute.Name(), name) {
			return attribute, true
		}
	}
	return codex.Attribute{}, false
}

func inheritedAttribute(h *index.Hierarchy, class, name string) (codex.Attribute, bool) {
	for k, ok := h.Class(class); ok; k, ok = h.Class(k.Decl().Parent()) {
		if attribute, found := firstAttribute(k.Decl(), name); found {
			return attribute, true
		}
	}
	return codex.Attribute{}, false
}

func firstArgument(attribute codex.Attribute) (types.Type, bool) {
	for _, value := range shapeItems(attribute.Args()) {
		return value, true
	}
	return types.Type{}, false
}
