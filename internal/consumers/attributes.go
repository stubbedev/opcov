package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	unknownAttribute     = "\x00eloquent"
	eloquentCastsInbound = `Illuminate\Contracts\Database\Eloquent\CastsInboundAttributes`
	methodCasterSet      = "set"
)

var (
	attributeValueParameters = []string{"attributes", "values"}
	attributeKeyParameters   = []string{"key", "column"}
	attributeWriters         = map[string]side{
		"fill": instanceSide, "forcefill": instanceSide, "update": instanceSide, "updatequietly": instanceSide, "updateorfail": instanceSide,
		"create": querySide, "forcecreate": querySide, "createquietly": querySide, "forcecreatequietly": querySide, "make": querySide,
		"firstorcreate": querySide, "firstornew": querySide, "updateorcreate": querySide, "createorfirst": querySide,
		"newmodelinstance": querySide, "createone": querySide, "makeone": querySide, "createonequietly": querySide,
	}
	attributeKeyed = map[string]attributeAccess{
		"setattribute": attributeSet, "getattribute": attributeGet, "getattributevalue": attributeGet,
		"increment": attributeGetSet, "decrement": attributeGetSet, "incrementquietly": attributeGetSet, "decrementquietly": attributeGetSet,
	}
	writerModels = [...]modelKinds{instanceSide: modelInstances, querySide: modelInstances | modelQueries | modelFactories}
)

type attributeAccess uint8

const (
	attributeGet attributeAccess = 1 << iota
	attributeSet
	attributeGetSet = attributeGet | attributeSet
)

func (a attributeAccess) meets(other attributeAccess) bool { return a&other != 0 }

func (a attributeAccess) magics() []magic {
	var magics []magic
	if a&attributeGet != 0 {
		magics = append(magics, magicGet)
	}
	if a&attributeSet != 0 {
		magics = append(magics, magicSet)
	}
	return magics
}

var usageAccess = [usageCount]attributeAccess{
	usageRead:   attributeGet,
	usageCheck:  attributeGet,
	usageProbe:  attributeGet,
	usageWrite:  attributeSet,
	usageUpdate: attributeGetSet,
	usageFill:   attributeGetSet,
}

type attributeKey struct {
	name  string
	named bool
}

func namedAttribute(name string) attributeKey { return attributeKey{name: name, named: true} }

func (k attributeKey) appendWords(words []string) []string {
	if !k.named {
		return append(words, unknownAttribute)
	}
	return append(words, strings.ToLower(k.name), folded(k.name))
}

type AttributeUse struct {
	Models Classes
	Key    attributeKey
	Access attributeAccess
}

func (r AttributeUse) appendWords(words []string) []string { return r.Key.appendWords(words) }

func (r AttributeUse) forCopy(user, parent string) Reference {
	r.Models = r.Models.forCopy(user, parent)
	return r
}

type accessedAttribute struct {
	models Classes
	key    attributeKey
	access attributeAccess
}

func (accessedAttribute) occurs() {}

type attributeName struct {
	text  string
	exact bool
}

func (n attributeName) names(key attributeKey) (target.Resolution, bool) {
	if !key.named {
		return target.Unresolved(target.UnknownName), true
	}
	if n.exact {
		return target.Typed, key.name == n.text
	}
	return target.Typed, folded(key.name) == folded(n.text)
}

func (n attributeName) needles() []string {
	if n.exact {
		return []string{strings.ToLower(n.text), folded(n.text)}
	}
	return []string{folded(n.text), snake(n.text)}
}

type serializedAs struct {
	sure       target.Resolution
	serialized bool
}

type modelAttribute struct {
	owner      string
	method     string
	name       attributeName
	access     attributeAccess
	serialized serializedAs
}

func (m modelAttribute) reached(f *framework, o occurrence) (target.Resolution, bool) {
	owned := func(models Classes) (target.Resolution, bool) {
		return models.matching(func(candidate string) bool { return declares(f.h, candidate, m.owner, m.method) })
	}
	switch at := o.(type) {
	case accessedAttribute:
		if !m.access.meets(at.access) {
			return 0, false
		}
		named, ok := m.name.names(at.key)
		if !ok {
			return 0, false
		}
		r, ok := owned(at.models)
		return r.Max(named), ok
	case serialized:
		if !m.serialized.serialized {
			return 0, false
		}
		r, ok := owned(at.models)
		return r.Max(m.serialized.sure), ok
	}
	return 0, false
}

func (m modelAttribute) needles(*framework) []string {
	needles := append(m.name.needles(), unknownAttribute)
	if m.serialized.serialized {
		needles = append(needles, serializedNeedles...)
	}
	return needles
}

func (f *framework) attributeHooks(class, method string) []trigger {
	occasions := slices.Concat(f.accessors(class, method), f.casters(class, method))
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func accessorNamed(look codex.Lookup) bool {
	_, gets := studlyBetween(look.Name(), index.PrefixGet)
	_, sets := studlyBetween(look.Name(), index.PrefixSet)
	return gets || sets || returnsAttribute(look.Member().Native())
}

func (f *framework) accessors(class, method string) []occasion {
	if !f.basedOn(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return nil
	}
	lookup, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return nil
	}
	name := lookup.Name()
	attribute := func(studly string, access attributeAccess, serializes bool) occasion {
		hook := modelAttribute{owner: class, method: name, name: attributeName{text: studly}, access: access}
		if serializes {
			hook.serialized = serializedAs{sure: f.appendedAs(class, studly), serialized: true}
		}
		return hook
	}
	var occasions []occasion
	if studly, ok := studlyBetween(name, index.PrefixGet); ok {
		occasions = append(occasions, attribute(studly, attributeGet, true))
	}
	if studly, ok := studlyBetween(name, index.PrefixSet); ok {
		occasions = append(occasions, attribute(studly, attributeSet, false))
	}
	if returnsAttribute(lookup.Member().Native()) {
		occasions = append(occasions, attribute(name, attributeGetSet, true))
	}
	return occasions
}

func (f *framework) appendedAs(class, studly string) target.Resolution {
	if slices.ContainsFunc(f.appends(class), func(appended string) bool { return folded(appended) == folded(studly) }) {
		return target.Typed
	}
	return target.ByName
}

type casterHook struct {
	method     string
	contracts  []string
	access     attributeAccess
	serialized bool
}

var casterHooks = []casterHook{
	{method: methodCasterGet, contracts: []string{eloquentCastsAttribute}, access: attributeGet, serialized: true},
	{method: methodCasterSet, contracts: []string{eloquentCastsAttribute, eloquentCastsInbound}, access: attributeSet},
	{method: methodCastUsing, contracts: []string{eloquentCastable}, access: attributeGetSet, serialized: true},
}

func (f *framework) casters(class, method string) []occasion {
	implements := func(contract string) bool { return f.basedOn(class, contract) }
	hooks := slices.DeleteFunc(slices.Clone(casterHooks), func(hook casterHook) bool {
		return !strings.EqualFold(hook.method, method) || !slices.ContainsFunc(hook.contracts, implements)
	})
	serializing := strings.EqualFold(method, methodCasterSerialize) && implements(eloquentSerializesCast)
	if len(hooks) == 0 && !serializing {
		return nil
	}
	var occasions []occasion
	for _, model := range f.h.Descendants(index.EloquentModel) {
		for _, cast := range castsOf(f.h, model).casts {
			if !slices.ContainsFunc(casterClasses(f.h, cast.Cast), func(caster string) bool { return f.h.Is(caster, class) }) {
				continue
			}
			for _, hook := range hooks {
				occasions = append(occasions, modelAttribute{
					owner: model, name: attributeName{text: cast.Key, exact: true}, access: hook.access,
					serialized: serializedAs{sure: target.ByName, serialized: hook.serialized},
				})
			}
			if serializing {
				occasions = append(occasions, modelSerialized{owner: model, sure: target.ByName})
			}
		}
	}
	return occasions
}

func (c *collector) propertyAttributes(fetch ast.PropertyFetch, member string, named bool) []Reference {
	access := usageAccess[c.usages[fetch.ID()]]
	if access == 0 {
		return nil
	}
	models, ok := c.eloquentModels(c.typeOf(fetch.Object().ID()), modelInstances)
	if !ok {
		return nil
	}
	keys := []attributeKey{namedAttribute(member)}
	if !named {
		keys = c.literalKeys(fetch.Name())
	}
	var found []Reference
	for _, key := range keys {
		served := models
		if key.named {
			served = c.unserved(models, key.name, access)
		}
		if len(served.Known) > 0 || served.Open {
			found = append(found, AttributeUse{Models: served, Key: key, Access: access})
		}
	}
	return found
}

func (c *collector) unserved(models Classes, key string, access attributeAccess) Classes {
	scope := c.frame().scope
	return models.with(slices.DeleteFunc(slices.Clone(models.Known), func(model string) bool {
		return !slices.ContainsFunc(access.magics(), func(m magic) bool {
			return !c.h.Serves(m.kind(), model, key, m.access(), scope)
		})
	}))
}

func (c *collector) literalKeys(e ast.Expr) []attributeKey {
	texts := literalTexts(c.typeOf(e.ID()))
	if len(texts) == 0 {
		return []attributeKey{{}}
	}
	keys := make([]attributeKey, len(texts))
	for i, text := range texts {
		keys[i] = namedAttribute(text)
	}
	return keys
}

func (c *collector) methodAttributes(object ast.Expr, member string, args ast.ArgList) []Reference {
	lowered := strings.ToLower(member)
	if s, ok := attributeWriters[lowered]; ok {
		return c.written(c.typeOf(object.ID()), writerModels[s], c.writtenKeys(args, everyPosition), attributeSet)
	}
	access, ok := attributeKeyed[lowered]
	if !ok {
		return nil
	}
	return c.written(c.typeOf(object.ID()), modelInstances, c.namedKeys(args, 0, attributeKeyParameters), access)
}

func (c *collector) staticAttributes(classes Classes, member string, args ast.ArgList) []Reference {
	if s, ok := fold.Lookup(attributeWriters, member); !ok || s != querySide {
		return nil
	}
	return c.writtenTo(c.modelClasses(classes), c.writtenKeys(args, everyPosition), attributeSet)
}

func (c *collector) createdAttributes(classes Classes, args ast.ArgList) []Reference {
	models := c.modelClasses(classes)
	if len(models.Known) == 0 {
		return nil
	}
	return c.writtenTo(models, c.writtenKeys(args, firstPosition), attributeSet)
}

func (c *collector) modelClasses(classes Classes) Classes {
	return classes.with(slices.DeleteFunc(slices.Clone(classes.Known), func(class string) bool {
		return !c.h.Exists(class) || !c.h.Is(class, index.EloquentModel)
	}))
}

func (c *collector) written(t types.Type, kinds modelKinds, keys []attributeKey, access attributeAccess) []Reference {
	models, ok := c.eloquentModels(t, kinds)
	if !ok {
		return nil
	}
	return c.writtenTo(models, keys, access)
}

func (c *collector) writtenTo(models Classes, keys []attributeKey, access attributeAccess) []Reference {
	if len(models.Known) == 0 && !models.Open {
		return nil
	}
	found := make([]Reference, len(keys))
	for i, key := range keys {
		found[i] = AttributeUse{Models: models, Key: key, Access: access}
	}
	return found
}

type positions uint8

const (
	everyPosition positions = iota
	firstPosition
)

func (c *collector) writtenKeys(args ast.ArgList, wanted positions) []attributeKey {
	var keys []attributeKey
	for _, t := range c.argumentTypes(args, attributeValueParameters, wanted) {
		keys = append(keys, attributeKeys(t)...)
	}
	return sortedKeys(keys)
}

func (c *collector) argumentTypes(args ast.ArgList, named []string, wanted positions) []types.Type {
	var found []types.Type
	for at, arg := range args.Args().All() {
		switch {
		case !arg.Name().IsNil():
			if !listed(named, arg.Name().Span().Text(c.source.Src)) {
				continue
			}
		case arg.Unpack():
			found = append(found, types.Type{})
			continue
		case wanted == firstPosition && at > 0:
			continue
		}
		found = append(found, c.typeOf(arg.Value().ID()))
	}
	return found
}

func attributeKeys(t types.Type) []attributeKey {
	if t.IsNil() {
		return []attributeKey{{}}
	}
	var keys []attributeKey
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape:
			if atom.Unsealed() {
				keys = append(keys, attributeKey{})
			}
			for key := range shapeItems(atom) {
				switch {
				case key.Kind() == types.KindIntLit:
				case key.Kind() == types.KindStringLit:
					keys = append(keys, namedAttribute(key.Literal()))
				default:
					keys = append(keys, attributeKey{})
				}
			}
		case types.KindList, types.KindNull:
		default:
			keys = append(keys, attributeKey{})
		}
	}
	return keys
}

func (c *collector) namedKeys(args ast.ArgList, position int, parameters []string) []attributeKey {
	for _, parameter := range parameters {
		if value, given := scripts.Argument(args, c.source.Src, position, parameter); given {
			return c.literalKeys(value)
		}
	}
	return nil
}

func sortedKeys(keys []attributeKey) []attributeKey {
	slices.SortFunc(keys, func(a, b attributeKey) int {
		if a.named != b.named {
			if a.named {
				return 1
			}
			return -1
		}
		return strings.Compare(a.name, b.name)
	})
	return slices.Compact(keys)
}
