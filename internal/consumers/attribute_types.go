package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	supportCollection         = `Illuminate\Support\Collection`
	eloquentHasTimestamps     = `Illuminate\Database\Eloquent\Concerns\HasTimestamps`
	eloquentWithoutTimestamps = `Illuminate\Database\Eloquent\Attributes\WithoutTimestamps`
	eloquentTable             = `Illuminate\Database\Eloquent\Attributes\Table`
	propertyTimestamps        = "timestamps"
	methodAsDate              = "asDate"
	methodAsDateTime          = "asDateTime"
	methodToImmutable         = "toImmutable"
	castEncrypted             = "encrypted"
)

var timestampColumns = [...]struct{ getter, constant string }{
	{getter: "getCreatedAtColumn", constant: "CREATED_AT"},
	{getter: "getUpdatedAtColumn", constant: "UPDATED_AT"},
}

type attributeTypes struct{ h *index.Hierarchy }

func (a attributeTypes) plugin() analyzer.Extensions {
	return analyzer.Extensions{Properties: []analyzer.PropertiesExtension{a}}
}

func (a attributeTypes) Property(dst *types.Arena, x analyzer.MemberAccess) (types.Type, bool) {
	if !x.Class.Extends(index.EloquentModel) {
		return types.Type{}, false
	}
	model := castModel{h: a.h, dst: dst, class: x.Class}
	if getter, isAccessor := model.accessor(x.Name); isAccessor {
		return getter, !getter.IsNil()
	}
	t := model.attribute(x.Name)
	if t.IsNil() {
		return types.Type{}, false
	}
	return dst.Union(t, dst.Null()), true
}

type castModel struct {
	h     *index.Hierarchy
	dst   *types.Arena
	class codex.Class
}

func (m castModel) accessor(name string) (types.Type, bool) {
	for look := range m.class.Members() {
		if look.Member().Kind() != symbols.Method || folded(look.Name()) != folded(name) || !returnsAttribute(look.Member().Native()) {
			continue
		}
		getter, ok := m.h.AttributeGetter(look.Declaring().Name(), look.Name())
		if !ok || !m.h.Exists(getter) {
			return types.Type{}, true
		}
		return m.dst.Class(getter), true
	}
	return types.Type{}, false
}

func (m castModel) attribute(name string) types.Type {
	table := castsOf(m.h, m.class.Name())
	if !table.complete {
		return types.Type{}
	}
	if at := slices.IndexFunc(table.casts, func(cast index.Cast) bool { return cast.Key == name }); at >= 0 {
		return m.cast(table.casts[at].Cast)
	}
	if m.timestamped(name) {
		return m.returned(m.class, methodAsDateTime)
	}
	return types.Type{}
}

func (m castModel) timestamped(name string) bool {
	property, ok := m.class.Property(propertyTimestamps)
	if !ok || property.Member().Value().Kind() != types.KindTrue {
		return false
	}
	for _, attribute := range []string{eloquentWithoutTimestamps, eloquentTable} {
		if _, ok := inheritedAttribute(m.h, m.class.Name(), attribute); ok {
			return false
		}
	}
	for _, column := range timestampColumns {
		declaring, ok := m.h.Declaring(target.Method, m.class.Name(), column.getter)
		if !ok || !listed([]string{index.EloquentModel, eloquentHasTimestamps}, declaring) {
			continue
		}
		constant, ok := m.class.Constant(column.constant)
		if !ok {
			continue
		}
		if text, ok := literalText(constant.Member().Value()); ok && text == name {
			return true
		}
	}
	return false
}

func (m castModel) returned(class codex.Class, method string) types.Type {
	look, ok := class.Method(method)
	if !ok {
		return types.Type{}
	}
	return look.Type(m.dst)
}

func (m castModel) immutable(mutable types.Type) types.Type {
	if mutable.IsNil() || mutable.Kind() != types.KindNamed {
		return types.Type{}
	}
	class, ok := m.h.Class(mutable.Class())
	if !ok {
		return types.Type{}
	}
	return m.returned(class, methodToImmutable)
}

func (m castModel) cast(cast string) types.Type {
	name, arguments, _ := strings.Cut(cast, index.CastArguments)
	if strings.EqualFold(name, castEncrypted) {
		name = arguments
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "date":
		return m.returned(m.class, methodAsDate)
	case "datetime", "custom_datetime":
		return m.returned(m.class, methodAsDateTime)
	case "immutable_date":
		return m.immutable(m.returned(m.class, methodAsDate))
	case "immutable_datetime", "immutable_custom_datetime":
		return m.immutable(m.returned(m.class, methodAsDateTime))
	case "collection":
		return m.dst.Class(supportCollection)
	case "int", "integer", "timestamp":
		return m.dst.Int()
	case "real", "float", "double":
		return m.dst.Float()
	case "decimal", "string", "hashed":
		return m.dst.String(0)
	case "bool", "boolean":
		return m.dst.Bool()
	}
	class, ok := m.h.Class(name)
	if !ok {
		return types.Type{}
	}
	if class.Decl().Kind() == symbols.Enum && !class.Extends(eloquentCastable) {
		return m.dst.Class(class.Name())
	}
	if !class.Extends(eloquentCastable) {
		return m.got(m.dst.Class(class.Name()))
	}
	using, ok := class.Method(methodCastUsing)
	if !ok {
		return types.Type{}
	}
	var got []types.Type
	for caster := range m.bound(using, strings.Split(arguments, index.CastArgumentSeparator)).Atoms() {
		t := m.got(casterObject(m.dst, caster))
		if t.IsNil() {
			return types.Type{}
		}
		got = append(got, t)
	}
	if len(got) == 0 {
		return types.Type{}
	}
	return m.dst.Union(got...)
}

func casterObject(dst *types.Arena, caster types.Type) types.Type {
	switch caster.Kind() {
	case types.KindNamed:
		return caster
	case types.KindClassStringLit:
		return dst.Class(caster.Class())
	case types.KindClassString:
		return caster.Of()
	}
	return types.Type{}
}

func (m castModel) bound(using codex.Lookup, arguments []string) types.Type {
	given := map[string]types.Type{}
	for param := range using.Params() {
		for atom := range param.Type().Atoms() {
			if atom.Kind() != types.KindShape {
				break
			}
			for key, value := range shapeItems(atom) {
				at := int(key.IntValue())
				if value.Kind() != types.KindClassString || value.Of().IsNil() || value.Of().Kind() != types.KindTemplate || at >= len(arguments) || !m.h.Exists(arguments[at]) {
					continue
				}
				given[value.Of().Name()] = m.dst.Class(m.h.Canonical(arguments[at]))
			}
		}
		break
	}
	return m.dst.Map(using.Type(m.dst), func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindTemplate {
			return types.Type{}, false
		}
		t, ok := given[atom.Name()]
		return t, ok
	})
}

func (m castModel) got(caster types.Type) types.Type {
	if caster.IsNil() || caster.Kind() != types.KindNamed {
		return types.Type{}
	}
	class, ok := m.h.Class(caster.Class())
	if !ok || !class.Extends(eloquentCastsAttribute) && !strings.EqualFold(class.Name(), eloquentCastsAttribute) {
		return types.Type{}
	}
	look, ok := class.Method(methodCasterGet)
	if !ok {
		return types.Type{}
	}
	got := m.dst.Map(look.Type(m.dst), class.Binding(m.dst, caster))
	if got.Kind() == types.KindMixed || types.HasTemplate(got) {
		return types.Type{}
	}
	return got
}
