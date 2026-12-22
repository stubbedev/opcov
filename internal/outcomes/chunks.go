package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	buildsQueries      = `Illuminate\Database\Concerns\BuildsQueries`
	supportCollection  = `Illuminate\Support\Collection`
	eloquentCollection = `Illuminate\Database\Eloquent\Collection`
	enumeratesValues   = `Illuminate\Support\Traits\EnumeratesValues`
	chunkCallback      = 1
	callbackName       = "callback"
	chunkRows          = "chunk rows"
)

var chunkingMethods = map[string]bool{"chunk": true, "chunkbyid": true, "chunkbyiddesc": true, "orderedchunkbyid": true}

type retention uint8

const (
	readsRows retention = iota + 1
	keepsRows
)

var collectionMethods = map[string]retention{
	"isempty": readsRows, "isnotempty": readsRows, "count": readsRows, "first": readsRows, "last": readsRows,
	"all": keepsRows, "keys": keepsRows, "values": keepsRows, "map": keepsRows, "keyby": keepsRows,
}

var collectionClasses = []string{supportCollection, eloquentCollection, enumeratesValues}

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
	for subject.Kind() == ast.KindMethodCall {
		call := ast.Narrow[ast.MethodCall](subject)
		if f.collectionCall(call) != keepsRows {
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

func (f *file) buildsQueries(call ast.MethodCall) bool {
	classes, typed := f.objectClasses(call.Object())
	if !typed {
		return false
	}
	name := ast.MethodName(f.source.Src, call.Expr())
	for _, class := range classes {
		declared, exists := f.x.Codebase().Class(class)
		if !exists {
			return false
		}
		method, has := declared.Method(name)
		if !has || !strings.EqualFold(method.Declaring().Name(), buildsQueries) {
			return false
		}
	}
	return true
}
