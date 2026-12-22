package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	buildsQueries       = `Illuminate\Database\Concerns\BuildsQueries`
	supportCollection   = `Illuminate\Support\Collection`
	enumeratesValues    = `Illuminate\Support\Traits\EnumeratesValues`
	chunkCallback       = 1
	callbackName        = "callback"
	chunkRows           = "chunk rows"
	groupByParameters   = 2
	collectionTemplates = 2
	nestedKeyMarks      = ".*"
)

var chunkingMethods = map[string]bool{"chunk": true, "chunkbyid": true, "chunkbyiddesc": true, "orderedchunkbyid": true}

type retention uint8

const (
	readsRows retention = iota + 1
	keepsRows
	mapsRows
	groupsRows
)

var collectionMethods = map[string]retention{
	"isempty": readsRows, "isnotempty": readsRows, "count": readsRows, "first": readsRows, "last": readsRows,
	"all": keepsRows, "keys": keepsRows, "values": keepsRows, "keyby": keepsRows,
	"map": mapsRows, "groupby": groupsRows,
}

var collectionClasses = []string{supportCollection, index.EloquentCollection, enumeratesValues}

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

func (f *file) collectionCall(call ast.MethodCall) retention {
	if ast.ArgsOf(call.Node()).RestPlaceholder() {
		return 0
	}
	name := strings.ToLower(ast.MethodName(f.source.Src, call.Expr()))
	retained := collectionMethods[name]
	if retained == 0 || !f.collection(call.Object()) || !f.laravelDeclares(name) {
		return 0
	}
	return retained
}

func (f *file) collection(object ast.Expr) bool {
	classes, typed := f.objectClasses(object)
	return typed && !slices.ContainsFunc(classes, func(class string) bool { return !f.x.Hierarchy().Is(class, supportCollection) })
}

func (f *file) laravelDeclares(method string) bool {
	hierarchy := f.x.Hierarchy()
	return !slices.ContainsFunc(hierarchy.Runtimes(supportCollection), func(runtime string) bool {
		declaring, declared := hierarchy.Declaring(target.Method, runtime, method)
		return !declared || !slices.ContainsFunc(collectionClasses, func(class string) bool { return strings.EqualFold(class, declaring) })
	})
}

func (f *file) chunkOf(subject ast.Expr) bool {
	at := subject.Span().End
	grouped := false
	for subject.Kind() == ast.KindMethodCall {
		call := ast.Narrow[ast.MethodCall](subject)
		switch f.collectionCall(call) {
		case keepsRows:
		case mapsRows:
			if grouped {
				return false
			}
		case groupsRows:
			if grouped || !f.groupsEveryRow(call) {
				return false
			}
			grouped = true
		default:
			return false
		}
		subject = call.Object()
	}
	variable, isVariable := ast.As[ast.Variable](subject)
	if !isVariable {
		return false
	}
	s := f.scopes[variable.ID()]
	if s == nil {
		return false
	}
	found, isChunked := f.chunks[s.function]
	if !isChunked || found.closure.Params().Len() == 0 {
		return false
	}
	rows := found.closure.Params().At(0)
	name := f.name(variable)
	if rows.ByRef() || rows.Variadic() || f.name(rows.Var()) != name {
		return false
	}
	if s.poisoned || s.referenced[name] || len(s.defs[name]) > 0 || f.escapedBefore(s.touches[name], at) {
		return false
	}
	return f.buildsQueries(found.call)
}

func (f *file) groupsEveryRow(call ast.MethodCall) bool {
	args := call.Args().Args()
	if args.Len() == 0 || args.Len() > groupByParameters {
		return false
	}
	for _, arg := range args.All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			return false
		}
	}
	key := f.result.TypeOf(args.At(0).Value().ID())
	if key.IsNil() || key.Kind() != types.KindStringLit || key.Literal() == "" || strings.ContainsAny(key.Literal(), nestedKeyMarks) {
		return false
	}
	models, typed := f.items(call.Object())
	return typed && !slices.ContainsFunc(models, func(model string) bool {
		return !consumers.NeverReadsArray(f.x.Hierarchy(), model, key.Literal())
	})
}

func (f *file) items(collection ast.Expr) ([]string, bool) {
	var classes []string
	for _, atom := range atoms(f.result.TypeOf(collection.ID())) {
		if atom.Kind() != types.KindNamed || atom.Len() != collectionTemplates {
			return nil, false
		}
		item := atom.At(collectionTemplates - 1)
		if item.Kind() == types.KindTemplate {
			item = item.Bound()
		}
		for _, held := range atoms(item) {
			if held.Kind() != types.KindNamed {
				return nil, false
			}
			classes = append(classes, held.Class())
		}
	}
	return classes, len(classes) > 0
}

func (f *file) buildsQueries(call ast.MethodCall) bool {
	classes, typed := f.objectClasses(call.Object())
	if !typed {
		return false
	}
	name := ast.MethodName(f.source.Src, call.Expr())
	return !slices.ContainsFunc(classes, func(class string) bool {
		return !f.everyRuntimeDeclares(class, name, buildsQueries) && !f.forwardsToBuilder(class, name)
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
	redeclared := slices.ContainsFunc(hierarchy.Runtimes(class), func(runtime string) bool {
		_, declared := hierarchy.Declaring(target.Method, runtime, method)
		return declared
	})
	return !redeclared && f.everyRuntimeDeclares(class, token.TextCall, index.EloquentRelation) &&
		f.everyRuntimeDeclares(index.EloquentBuilder, method, buildsQueries)
}
