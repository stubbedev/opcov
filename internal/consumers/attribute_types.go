package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/laravel"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eloquentHasTimestamps     = `Illuminate\Database\Eloquent\Concerns\HasTimestamps`
	eloquentWithoutTimestamps = `Illuminate\Database\Eloquent\Attributes\WithoutTimestamps`
	eloquentTable             = `Illuminate\Database\Eloquent\Attributes\Table`
	propertyTimestamps        = "timestamps"
	methodAsDateTime          = "asDateTime"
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
	if related := model.related(x.Name); !related.IsNil() {
		return related, true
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
	attribute := folded(name)
	for look := range m.class.Members() {
		if look.Member().Kind() != symbols.Method || !returnsAttribute(look.Member().Native()) || folded(look.Name()) != attribute {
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

func (m castModel) related(name string) types.Type {
	look, ok := m.class.Method(name)
	if !ok {
		return types.Type{}
	}
	relation, ok := m.h.Related(look.Declaring().Name(), look.Name())
	if !ok || !m.h.Exists(relation.Model) || relationshipOf(m.h, look).kind != typedRelation {
		return types.Type{}
	}
	model := m.dst.Class(m.h.Canonical(relation.Model))
	if relation.Many {
		return m.dst.Named(index.EloquentCollection, types.Exact, m.dst.Int(), model)
	}
	return m.dst.Union(model, m.dst.Null())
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
		return m.returned(methodAsDateTime)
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

func (m castModel) returned(method string) types.Type {
	look, ok := m.class.Method(method)
	if !ok {
		return types.Type{}
	}
	return look.Type(m.dst)
}

func (m castModel) cast(cast string) types.Type {
	name, _, _ := strings.Cut(cast, index.CastArguments)
	if class, ok := m.h.Class(name); ok && class.Extends(eloquentCastable) {
		return m.castBy(cast)
	}
	t := laravel.CastType(m.dst, m.h.Codebase(), cast, discovery.Column{})
	if t.IsNil() || t.Kind() == types.KindMixed {
		return types.Type{}
	}
	return t
}

func (m castModel) castBy(cast string) types.Type {
	casters, ok := laravel.Caster(m.dst, m.h.Codebase(), cast)
	if !ok {
		return types.Type{}
	}
	var got []types.Type
	for caster := range casters.Atoms() {
		t := m.got(caster)
		if t.IsNil() {
			return types.Type{}
		}
		got = append(got, t)
	}
	return m.dst.Union(got...)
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
