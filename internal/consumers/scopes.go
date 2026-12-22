package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eloquentScope       = `Illuminate\Database\Eloquent\Scope`
	eloquentScopedBy    = `Illuminate\Database\Eloquent\Attributes\ScopedBy`
	methodAddScope      = "addGlobalScope"
	methodAddScopes     = "addGlobalScopes"
	scopeImplementation = 1
)

var (
	scopeMethods = []string{"apply", "extend"}
	executing    = []string{
		"pluck", "value", "soleValue", "valueOrFail", "aggregate", "average", "avg", "count", "dd", "ddRawSql", "doesntExist", "doesntExistOr",
		"dump", "dumpRawSql", "exists", "existsOr", "explain", "implode", "max", "min", "numericAggregate", "rawValue", "sum", "toSql", "toRawSql",
		"update", "delete", "forceDelete", "increment", "decrement", "incrementEach", "decrementEach", "toBase",
	}
	queryRunners = slices.Concat(retrieving, executing)
)

type globalScope struct{ holder, class string }

func (s *hookScan) globalScopes(holder, method string, args ast.ArgList) {
	values := args.Args()
	if values.Len() == 0 {
		return
	}
	given := values.At(0).Value()
	if strings.EqualFold(method, methodAddScopes) {
		list, ok := ast.As[ast.Array](given)
		if !ok {
			s.scoped(holder, "")
			return
		}
		for _, item := range list.Items().All() {
			if item.IsNil() || item.Unpack() {
				s.scoped(holder, "")
				continue
			}
			s.globalScope(holder, item.Value())
		}
		return
	}
	if _, named := ast.StringValue(given, s.source.Src); named && values.Len() > scopeImplementation {
		given = values.At(scopeImplementation).Value()
	}
	s.globalScope(holder, given)
}

func (s *hookScan) globalScope(holder string, scope ast.Expr) {
	switch scope.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return
	case ast.KindNew:
		created := ast.Narrow[ast.New](scope)
		if ref, ok := codex.ClassOf(created.Class(), s.src()); ok && created.Anonymous().IsNil() {
			s.scoped(holder, ref.Name)
			return
		}
	case ast.KindClassConstFetch:
		for _, class := range s.classes(scope) {
			s.scoped(holder, class)
		}
		return
	}
	s.scoped(holder, "")
}

func (s *hookScan) scoped(holder, class string) {
	s.found.scopes = append(s.found.scopes, globalScope{holder: holder, class: class})
}

func (f *framework) scopedBy(model string) []string {
	var scopes []string
	for k, ok := f.h.Class(model); ok && !strings.EqualFold(k.Name(), index.EloquentModel); k, ok = f.h.Class(k.Decl().Parent()) {
		declarations := []codex.ClassLike{k.Decl()}
		for used := range k.Decl().Traits() {
			if trait, ok := f.h.Class(used); ok {
				declarations = append(declarations, trait.Decl())
			}
		}
		for _, declared := range declarations {
			for attribute := range declared.Attributes() {
				if !strings.EqualFold(attribute.Name(), eloquentScopedBy) {
					continue
				}
				for _, argument := range shapeItems(attribute.Args()) {
					scopes = append(scopes, listedStrings(argument)...)
				}
			}
		}
	}
	return scopes
}

type modelQueried struct {
	model     string
	relations []string
}

func (q modelQueried) reached(f *framework, o occurrence) (target.Resolution, bool) {
	return fetchedModels(f, o, queryRunners, func(classes Classes) (target.Resolution, bool) { return anyIs(f.h, classes, q.model) })
}

func (q modelQueried) needles(*framework) []string { return slices.Concat(queryRunners, q.relations) }

func (f *framework) scopeTriggers(class, method string) []trigger {
	if !listed(scopeMethods, method) || !f.basedOn(class, eloquentScope) {
		return nil
	}
	is := func(scope string) bool { return f.h.Exists(scope) && f.h.Is(scope, class) }
	var typed, byName []string
	for _, model := range f.h.Descendants(index.EloquentModel) {
		if slices.ContainsFunc(f.scopedBy(model), is) {
			typed = append(typed, model)
		}
	}
	for _, scope := range f.scopes {
		switch {
		case scope.class == "":
			byName = append(byName, scope.holder)
		case is(scope.class):
			typed = append(typed, scope.holder)
		}
	}
	var triggers []trigger
	for _, scoped := range []struct {
		models     []string
		resolution target.Resolution
	}{{sortedSet(typed), target.Typed}, {sortedSet(byName), target.ByName}} {
		if len(scoped.models) == 0 {
			continue
		}
		occasions := make([]occasion, len(scoped.models))
		for i, model := range scoped.models {
			fetches := func(related string) bool { return f.h.Exists(related) && f.h.Is(related, model) }
			occasions[i] = modelQueried{model: model, relations: f.fetchingRelations(fetches)}
		}
		triggers = append(triggers, trigger{occasions: occasions, resolution: scoped.resolution})
	}
	return triggers
}

const (
	eloquentScopeAttribute = `Illuminate\Database\Eloquent\Attributes\Scope`
	methodResolveRelation  = "resolveRelationUsing"
	prefixThrough          = "through"
)

var countingCalls = []string{
	"increment", "decrement", "incrementQuietly", "decrementQuietly", "incrementEach", "decrementEach", "incrementEachQuietly", "decrementEachQuietly",
}

type naming interface {
	names(h *index.Hierarchy, name string) (target.Resolution, bool)
}

type literalName string

type mixinName string

type unreadName struct{}

func (l literalName) names(_ *index.Hierarchy, name string) (target.Resolution, bool) {
	return target.Typed, string(l) == name
}

func (m mixinName) names(h *index.Hierarchy, name string) (target.Resolution, bool) {
	found, ok := realMethod(h, string(m), name)
	return target.Typed, ok && found.Visibility() != symbols.Private
}

func (unreadName) names(*index.Hierarchy, string) (target.Resolution, bool) {
	return target.ByName, true
}

type registeredName struct {
	holders []string
	naming  naming
}

func (s *hookScan) calledClass(class ast.Expr) []string {
	ref, ok := codex.ClassOf(class, s.src())
	if !ok || ref.Name == "" {
		return nil
	}
	return []string{ref.Name}
}

func (s *hookScan) relationResolver(name ast.Expr, holders []string, args ast.ArgList) {
	member, ok := memberName(name, s.source.Src)
	if !ok || !strings.EqualFold(member, methodResolveRelation) {
		return
	}
	var named naming = unreadName{}
	if values := args.Args(); values.Len() > 0 {
		if text, ok := ast.StringValue(values.At(0).Value(), s.source.Src); ok {
			named = literalName(text)
		}
	}
	s.found.resolvers = append(s.found.resolvers, registeredName{holders: holders, naming: named})
}

type shadow uint8

const (
	unshadowed shadow = iota
	possiblyShadowed
	certainlyShadowed
)

func (s shadow) past() (target.Resolution, bool) {
	switch s {
	case unshadowed:
		return target.Typed, true
	case possiblyShadowed:
		return target.ByName, true
	}
	return 0, false
}

type heldShadow struct {
	holders []string
	shadow  shadow
}

func shadowsNaming(h *index.Hierarchy, names []registeredName, name string) []heldShadow {
	var found []heldShadow
	for _, n := range names {
		sure, ok := n.naming.names(h, name)
		if !ok {
			continue
		}
		s := possiblyShadowed
		if len(n.holders) > 0 && sure == target.Typed {
			s = certainlyShadowed
		}
		found = append(found, heldShadow{holders: n.holders, shadow: s})
	}
	return found
}

func strongest(shadows []heldShadow, applies func(holder string) bool) shadow {
	found := unshadowed
	for _, s := range shadows {
		if len(s.holders) == 0 || slices.ContainsFunc(s.holders, applies) {
			found = max(found, s.shadow)
		}
	}
	return found
}

type scopeDeclared uint8

const (
	prefixedScope scopeDeclared = iota
	attributedScope
)

type scopeCall struct {
	owner, name string
	declared    scopeDeclared
	builder     shadow
	relation    shadow
	resolvers   []heldShadow
}

func (s scopeCall) needles(*framework) []string { return []string{s.name} }

func (s scopeCall) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(called)
	if !ok || !strings.EqualFold(at.member, s.name) {
		return 0, false
	}
	return at.receivers.resolving(func(receiver string) (target.Resolution, bool) { return s.through(f.h, receiver, at) })
}

func (s scopeCall) handled(h *index.Hierarchy, class string, scope index.Scope) bool {
	return h.Serves(target.Method, class, s.name, index.Reading, scope)
}

func (s scopeCall) builderCall(h *index.Hierarchy, builder string, scope index.Scope) (target.Resolution, bool) {
	if s.handled(h, builder, scope) {
		return 0, false
	}
	return s.builder.past()
}

func (s scopeCall) modelQuery(h *index.Hierarchy, model, caller string) (target.Resolution, bool) {
	builder, ok := h.Builder(model)
	if !ok {
		return 0, false
	}
	return s.builderCall(h, builder, index.ScopeOf(caller))
}

func (s scopeCall) modelCall(h *index.Hierarchy, model string) (target.Resolution, bool) {
	if listed(countingCalls, s.name) {
		return 0, false
	}
	resolved, ok := strongest(s.resolvers, func(holder string) bool { return h.Exists(holder) && h.Is(model, holder) }).past()
	if !ok {
		return 0, false
	}
	if relation, through := strings.CutPrefix(s.name, prefixThrough); through && relation != "" {
		if _, ok := realMethod(h, model, lowerFirst(relation)); ok {
			return 0, false
		}
	}
	queried, ok := s.modelQuery(h, model, index.EloquentModel)
	return queried.Max(resolved), ok
}

func (s scopeCall) modelReceives(h *index.Hierarchy, model string, at called) (target.Resolution, bool) {
	if !declares(h, model, s.owner, "") || s.handled(h, model, at.scope) {
		return 0, false
	}
	if at.calling == onClass {
		if s.declared == attributedScope {
			return s.modelQuery(h, model, index.EloquentModel)
		}
		if s.handled(h, model, index.ScopeOf(index.EloquentModel)) {
			return 0, false
		}
	}
	return s.modelCall(h, model)
}

func (s scopeCall) through(h *index.Hierarchy, receiver string, at called) (target.Resolution, bool) {
	switch {
	case !h.Exists(receiver):
		return 0, false
	case h.Is(receiver, index.EloquentModel):
		return s.modelReceives(h, receiver, at)
	case at.calling == onClass:
		return 0, false
	case h.Is(receiver, index.EloquentBuilder):
		called, ok := s.builderCall(h, receiver, at.scope)
		if !ok {
			return 0, false
		}
		return at.query.resolving(func(model string) (target.Resolution, bool) { return called, declares(h, model, s.owner, "") })
	case h.Is(receiver, index.EloquentRelation):
		if s.handled(h, receiver, at.scope) {
			return 0, false
		}
		related, ok := s.relation.past()
		if !ok {
			return 0, false
		}
		return at.query.resolving(func(model string) (target.Resolution, bool) {
			if !declares(h, model, s.owner, "") {
				return 0, false
			}
			queried, ok := s.modelQuery(h, model, index.EloquentRelation)
			return queried.Max(related), ok
		})
	}
	return 0, false
}

func localScope(look codex.Lookup) (string, scopeDeclared, bool) {
	for attribute := range look.Member().Attributes() {
		if strings.EqualFold(attribute.Name(), eloquentScopeAttribute) {
			return look.Name(), attributedScope, true
		}
	}
	name, ok := strings.CutPrefix(look.Name(), index.PrefixScope)
	return lowerFirst(name), prefixedScope, ok && name != ""
}

func (f *framework) localScopeTriggers(class, method string) []trigger {
	if !f.h.Is(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return nil
	}
	look, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return nil
	}
	name, declared, ok := localScope(look)
	if !ok {
		return nil
	}
	macros := shadowsNaming(f.h, f.registry.names, name)
	on := func(family string) shadow {
		return strongest(macros, func(holder string) bool { return f.h.Exists(holder) && f.h.Is(holder, family) })
	}
	return []trigger{{occasions: []occasion{scopeCall{
		owner: class, name: name, declared: declared,
		builder: on(index.EloquentBuilder), relation: on(index.EloquentRelation), resolvers: shadowsNaming(f.h, f.resolvers, name),
	}}, resolution: target.Typed}}
}
