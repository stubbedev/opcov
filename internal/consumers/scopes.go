package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"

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
