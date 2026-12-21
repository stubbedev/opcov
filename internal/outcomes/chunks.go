package outcomes

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
)

const (
	buildsQueries = `Illuminate\Database\Concerns\BuildsQueries`
	chunkCallback = 1
	chunkRows     = "chunk rows"
)

var chunkingMethods = map[string]bool{"chunk": true, "chunkbyid": true, "chunkbyiddesc": true, "orderedchunkbyid": true}

type chunked struct {
	call    ast.MethodCall
	closure ast.Closure
}

func (f *file) chunking(n ast.Node, position int, arg ast.Arg, value ast.Expr) {
	if n.Kind() != ast.KindMethodCall || position != chunkCallback || !arg.Name().IsNil() || arg.Unpack() || value.Kind() != ast.KindClosure {
		return
	}
	call := ast.Narrow[ast.MethodCall](n)
	if !chunkingMethods[strings.ToLower(ast.MethodName(f.source.Src, call.Expr()))] {
		return
	}
	f.chunks[value.ID()] = chunked{call: call, closure: ast.Narrow[ast.Closure](value)}
}

func (f *file) chunkOf(subject ast.Expr, at uint32) bool {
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
	if s.poisoned || s.referenced[name] || len(s.defs[name]) > 0 || len(s.writes[name]) > 0 || f.escapedBefore(s.escapes[name], at) {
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
