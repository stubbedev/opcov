package laravel

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	hasNamedScope       = "hasNamedScope"
	callNamedScope      = "callNamedScope"
	newBaseQueryBuilder = "newBaseQueryBuilder"
)

var scopeResolution = [...]string{hasNamedScope, callNamedScope, newBaseQueryBuilder}

// Refuses tells that the __call of an Eloquent builder throws
// BadMethodCallException: the name is no macro, no scope of the model, no
// dynamic where and no method of the query builder.
func (r *resolver) Refuses(dst *types.Arena, x analyzer.MemberAccess) bool {
	if r.app.ownQuery || extension.HasPrefixFold(x.Name, wherePrefix) || !r.forwardsAsShipped(x.Class, classEloquentBuilder) {
		return false
	}
	query, ok := r.cb.Class(classQueryBuilder)
	if !ok || !r.forwardsAsShipped(query, classQueryBuilder) || declaresPublic(query, x.Name) || r.maybeAdded(x.Name) {
		return false
	}
	model := queriedModel(dst, x)
	if model.IsNil() {
		return false
	}
	for atom := range model.Atoms() {
		if !r.lacksScope(x.Class, atom, x.Name) {
			return false
		}
	}
	return true
}

// forwardsAsShipped tells that k answers unknown methods and keeps macros as
// the class of the framework does.
func (r *resolver) forwardsAsShipped(k codex.Class, shipped string) bool {
	call, ok := k.Method(token.TextCall)
	if !ok || !strings.EqualFold(call.Declaring().Name(), shipped) || !r.wholeAncestry(k) {
		return false
	}
	for decl := range extension.Declarations(k) {
		if strings.EqualFold(decl.Name(), shipped) {
			return true
		}
		if declaresMacros(decl) {
			return false
		}
	}
	return false
}

func declaresMacros(decl codex.ClassLike) bool {
	for m := range decl.Members() {
		if m.Kind() == symbols.Property && (m.Name() == macrosProperty || m.Name() == localMacrosProperty) {
			return true
		}
	}
	return false
}

func (r *resolver) lacksScope(builder codex.Class, model types.Type, name string) bool {
	if model.Kind() == types.KindTemplate {
		model = model.Bound()
	}
	if model.IsNil() || model.Kind() != types.KindNamed {
		return false
	}
	k, ok := r.cb.Class(model.Class())
	if !ok || !k.Extends(classModel) || !instantiable(k) || !r.wholeAncestry(k) {
		return false
	}
	replaced := func(method string) bool { return overridden(k, method) }
	if slices.ContainsFunc(scopeResolution[:], replaced) || slices.ContainsFunc(modelQueries[:], replaced) {
		return false
	}
	if _, ok := r.scope(k, name); ok {
		return false
	}
	own, ok := r.cb.Class(r.builder(k).Class())
	switch {
	case !ok || strings.EqualFold(own.Name(), classEloquentBuilder) && overridden(k, newEloquentBuilder):
		return false
	case builder.Extends(own.Name()):
		return true
	}
	return !declaresPublic(own, name) && r.forwardsAsShipped(own, classEloquentBuilder)
}

func overridden(model codex.Class, method string) bool {
	look, ok := model.Method(method)
	return ok && !strings.EqualFold(look.Declaring().Name(), classModel) && !strings.EqualFold(look.Declaring().Name(), classHasBuilder)
}

// wholeAncestry tells that every class and trait k is made of is declared.
func (r *resolver) wholeAncestry(k codex.Class) bool {
	declared := func(name string) bool {
		_, ok := r.cb.Class(name)
		return ok
	}
	for decl := range extension.Declarations(k) {
		if parent := decl.Parent(); parent != token.TextNone && !declared(parent) {
			return false
		}
		for used := range decl.Traits() {
			if !declared(used) {
				return false
			}
		}
	}
	return true
}

func (r *resolver) maybeAdded(name string) bool {
	return slices.ContainsFunc(r.app.macros, func(m macro) bool {
		return strings.EqualFold(m.name, name) && r.addsToBuilders(m.class)
	}) || slices.ContainsFunc(r.app.additions, func(a addition) bool {
		if a.name != token.TextNone && !strings.EqualFold(a.name, name) {
			return false
		}
		if a.maker != token.TextNone {
			return r.makesBuilder(a.class, a.maker)
		}
		return r.addsToBuilders(a.class)
	})
}

// addsToBuilders tells whether a macro of the class may reach a builder. All
// Eloquent builders share the macros of the one they extend.
func (r *resolver) addsToBuilders(class string) bool {
	k, ok := r.cb.Class(class)
	if !ok {
		return true
	}
	if k.Decl().Kind() == symbols.Trait {
		return slices.ContainsFunc(r.cb.TraitUsers(k.Name()), func(user codex.TraitUser) bool { return r.builds(r.cb.Declared(user.Class)) })
	}
	return r.builds(k)
}

func (r *resolver) makesBuilder(class, maker string) bool {
	k, ok := r.cb.Class(class)
	if !ok {
		return true
	}
	look, ok := k.Method(maker)
	if !ok {
		return true
	}
	made := look.Type(r.arena)
	if made.IsNil() {
		return true
	}
	for atom := range made.Atoms() {
		if atom.Kind() != types.KindNamed || r.addsToBuilders(atom.Class()) {
			return true
		}
	}
	return false
}

func (r *resolver) builds(k codex.Class) bool {
	return slices.ContainsFunc([]string{classEloquentBuilder, classQueryBuilder}, func(builder string) bool {
		return k.Extends(builder) || r.cb.Extends(builder, k.Name())
	})
}
