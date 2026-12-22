package outcomes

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
	buildsQueries = `Illuminate\Database\Concerns\BuildsQueries`
	chunkCallback = 1
	callbackName  = "callback"
)

var forwarders = []string{index.EloquentBuilder, index.EloquentRelation, queryBuilder}

var chunkingMethods = map[string]bool{chunkMethod: true, "chunkbyid": true, "chunkbyiddesc": true, "orderedchunkbyid": true}

type chunked struct {
	call    ast.MethodCall
	closure ast.Closure
}

func (f *file) chunking(n ast.Node, position int, arg ast.Arg, value ast.Expr) {
	if n.Kind() != ast.KindMethodCall || !f.chunkArgument(position, arg) || value.Kind() != ast.KindClosure {
		return
	}
	call := ast.Narrow[ast.MethodCall](n)
	if !chunkingMethods[strings.ToLower(ast.MethodName(f.source.Src, call.Expr()))] {
		return
	}
	f.chunks[value.ID()] = chunked{call: call, closure: ast.Narrow[ast.Closure](value)}
}

func (f *file) chunkArgument(position int, arg ast.Arg) bool {
	if name := arg.Name(); !name.IsNil() {
		return name.Span().Text(f.source.Src) == callbackName
	}
	return position == chunkCallback && !arg.Unpack()
}

func (f *file) chunkRows(s *scope) (string, promise) {
	found, isChunked := f.chunks[s.function]
	if !isChunked || found.closure.Params().Len() == 0 || !f.buildsQueries(found.call) {
		return "", promise{}
	}
	rows := found.closure.Params().At(0)
	if rows.ByRef() || rows.Variadic() {
		return "", promise{}
	}
	return f.name(rows.Var()), promise{rows: true, typed: true, fresh: true}
}

func (f *file) buildsQueries(call ast.MethodCall) bool {
	name := ast.MethodName(f.source.Src, call.Expr())
	return f.everyBuilder(call.Object(), func(class string) bool {
		return f.everyRuntimeDeclares(class, name, buildsQueries) || f.forwardsToBuilder(class, name)
	})
}

func (f *file) everyBuilder(object ast.Expr, holds func(class string) bool) bool {
	builders := atoms(f.builder(object))
	return len(builders) > 0 && !slices.ContainsFunc(builders, func(atom types.Type) bool {
		return atom.Kind() != types.KindNamed || !holds(atom.Class())
	})
}

func (f *file) builder(object ast.Expr) types.Type {
	receiver, method, static := ast.MemberAccess(object.Node())
	if receiver.IsNil() || f.callees(object.Node()).resolved {
		if !f.trusted(object, missedLookup) && !f.assignedBuilder(object) {
			return types.Type{}
		}
		return f.result.TypeOf(object.ID())
	}
	if method.Kind() != ast.KindIdentifierExpr {
		return types.Type{}
	}
	name := method.Span().Text(f.source.Src)
	if static {
		model, named := f.className(receiver)
		if !named || f.holdsMacro(name) || !f.x.Hierarchy().Is(model, index.EloquentModel) || !f.scopesBuild(model, name) {
			return types.Type{}
		}
		return f.result.TypeOf(object.ID())
	}
	built := f.builder(receiver)
	if !f.forwardsToQuery(built, name) {
		return types.Type{}
	}
	return built
}

func (f *file) assignedBuilder(object ast.Expr) bool {
	variable, isVariable := ast.As[ast.Variable](object)
	if !isVariable {
		return false
	}
	s, name := f.scopes[variable.ID()], f.name(variable)
	key := varKey{scope: s, name: name}
	if s == nil || s.poisoned || s.referenced[name] || s.captured[name] || f.following[key] {
		return false
	}
	if _, isParam := s.params[name]; isParam || s.arrow || len(s.defs[name]) == 0 {
		return false
	}
	f.following[key] = true
	defer delete(f.following, key)
	return !slices.ContainsFunc(s.defs[name], func(def definition) bool {
		return def.kind != assigned || f.builder(def.expr).IsNil()
	})
}

func (f *file) holdsMacro(name string) bool {
	return slices.ContainsFunc(forwarders, func(class string) bool { return f.x.Hierarchy().MayHoldMacro(class, name) })
}

func (f *file) scopesBuild(model, name string) bool {
	hierarchy := f.x.Hierarchy()
	return !slices.ContainsFunc(hierarchy.Runtimes(model), func(runtime string) bool {
		return slices.ContainsFunc([]string{name, index.PrefixScope + name}, func(method string) bool {
			scope, declared := hierarchy.Lookup(target.Method, runtime, method)
			return declared && !f.returnsBuilder(scope.Member().Native())
		})
	})
}

func (f *file) returnsBuilder(returned types.Type) bool {
	builders := atoms(returned)
	return len(builders) > 0 && !slices.ContainsFunc(builders, func(atom types.Type) bool {
		return atom.Kind() != types.KindVoid && (atom.Kind() != types.KindNamed || !f.x.Hierarchy().Is(atom.Class(), index.EloquentBuilder))
	})
}

func (f *file) forwardsToQuery(builder types.Type, name string) bool {
	builders := atoms(builder)
	return len(builders) > 0 && !f.holdsMacro(name) && !slices.ContainsFunc(builders, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed || !f.everyRuntimeForwards(atom.Class()) || f.declaredBelow(atom.Class(), name) {
			return true
		}
		models := []string{index.EloquentModel}
		if atom.Len() > 0 {
			if queried, typed := f.classesIn(atom.At(0)); typed {
				models = queried
			}
		}
		return slices.ContainsFunc(models, func(model string) bool { return !f.scopesBuild(model, name) })
	})
}

func (f *file) everyRuntimeForwards(class string) bool {
	return f.everyRuntimeDeclares(class, token.TextCall, index.EloquentBuilder) || f.everyRuntimeDeclares(class, token.TextCall, index.EloquentRelation)
}

func (f *file) declaredBelow(class, method string) bool {
	hierarchy := f.x.Hierarchy()
	return slices.ContainsFunc(hierarchy.Runtimes(class), func(runtime string) bool {
		found, listed := hierarchy.Lookup(target.Method, runtime, method)
		return listed && found.Member().Origin() == codex.Declared
	})
}

func (f *file) everyRuntimeDeclares(class, method, declarer string) bool {
	hierarchy := f.x.Hierarchy()
	return !slices.ContainsFunc(hierarchy.Runtimes(class), func(runtime string) bool {
		declaring, declared := hierarchy.Declaring(target.Method, runtime, method)
		return !declared || !strings.EqualFold(declaring, declarer)
	})
}

func (f *file) forwardsToBuilder(class, method string) bool {
	hierarchy := f.x.Hierarchy()
	if !hierarchy.Is(class, index.EloquentRelation) || hierarchy.MayHoldMacro(index.EloquentRelation, method) {
		return false
	}
	return !f.declaredBelow(class, method) && f.everyRuntimeDeclares(class, token.TextCall, index.EloquentRelation) &&
		f.everyRuntimeDeclares(index.EloquentBuilder, method, buildsQueries)
}
