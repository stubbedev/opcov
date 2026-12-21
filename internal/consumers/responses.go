package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodToJSON       = "toJson"
	methodToArray      = "toArray"
	methodToPrettyJSON = "toPrettyJson"
	methodRender       = "render"
	laravelJsonable    = `Illuminate\Contracts\Support\Jsonable`
	laravelArrayable   = `Illuminate\Contracts\Support\Arrayable`
	laravelRenderable  = `Illuminate\Contracts\Support\Renderable`
	laravelResponsable = `Illuminate\Contracts\Support\Responsable`
	laravelEnumerable  = `Illuminate\Support\Enumerable`
	laravelEnumerates  = `Illuminate\Support\Traits\EnumeratesValues`
	jsonSerializable   = "JsonSerializable"
	arrayObject        = "ArrayObject"
	standardObject     = "stdClass"
	symfonyResponse    = `Symfony\Component\HttpFoundation\Response`
	psrResponse        = `Psr\Http\Message\ResponseInterface`
	templateValue      = "TValue"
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
	return c.serialised(t, e)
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
		if classes.Open {
			found = append(found, calls(possibleSerialisers[e], unknownClasses())...)
		}
	}
	return found
}

func (c *collector) items(atom types.Type, members []string) []Reference {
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
		for _, reference := range c.items(atom, []string{member}) {
			c.push(n, reference)
		}
	}
}

func (f *framework) serialisations(class, method string) []trigger {
	callers := serialisationCallers(f.h, class, method)
	if len(callers) == 0 {
		return nil
	}
	return []trigger{{occasions: []occasion{call{side: instanceSide, class: class, members: callers}}, resolution: target.Typed}}
}
