package consteval

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const (
	trueText         = "1"
	decimal          = 10
	anyBase          = 0
	minDirnameLevels = 1
	argStackSize     = 8
	doubleQuote      = string(rune(token.CharDoubleQuote))
)

var scopeWriters = map[string]bool{token.TextExtract: true, token.TextParseStr: true}

type Options struct {
	File      Value
	Self      string
	Functions Functions
	Constant  func(name names.Resolved) (Value, bool)
	IndexRule IndexRule
}

var symbolicFunctions = Functions{token.TextDirname: dirnameBuiltin}

func Symbolic(rule IndexRule) Options {
	return Options{File: Value{kind: ThisFile}, Functions: symbolicFunctions, Constant: symbolicConstant, IndexRule: rule}
}

func symbolicConstant(r names.Resolved) (Value, bool) {
	if r.Effective() == token.TextDirectorySeparator {
		return StringValue(platformTexts[Unix].directorySeparator), true
	}
	return constantReference(r), true
}

func constantReference(r names.Resolved) Value {
	kind := PartConstant
	if r.Fallback {
		kind = PartConstantOrGlobal
	}
	return Value{kind: Composite, parts: &[]Part{{kind, r.Name}}}
}

type Evaluator struct {
	src   string
	names *names.Table
	machine
}

func New(src string, table *names.Table, opts Options) Evaluator {
	return Evaluator{src: src, names: table, opts: opts, opaque: true}
}

func Returned(tree *ast.File, src string, table *names.Table) (Value, bool) {
	e := New(src, table, Symbolic(IndexRuleUnknown))
	for s := range tree.Program().TopLevel() {
		if ret, ok := ast.As[ast.Return](s); ok {
			v := e.Eval(ret.Value())
			return v, v.Known()
		}
		e.Exec(s)
	}
	return Value{}, false
}

func (e *Evaluator) Exec(s ast.Stmt) {
	name, value, ok := e.assignment(s)
	if !ok {
		e.forgetWrites(s.Node())
		return
	}
	if v := e.Eval(value); v.Known() {
		e.set(name, v)
		return
	}
	e.forget(value.Node())
	e.drop(name)
}

func (e *Evaluator) assignment(s ast.Stmt) (string, ast.Expr, bool) {
	stmt, ok := ast.As[ast.ExprStmt](s)
	if !ok {
		return token.TextNone, ast.Expr{}, false
	}
	assign, ok := ast.As[ast.Assign](stmt.Expr())
	if !ok || assign.Op() != token.Equals || assign.ByRef() {
		return token.TextNone, ast.Expr{}, false
	}
	v, ok := ast.As[ast.Variable](assign.Target())
	if !ok {
		return token.TextNone, ast.Expr{}, false
	}
	return ast.VariableName(e.src, v), assign.Value(), true
}

func (e *Evaluator) Eval(x ast.Expr) Value {
	c := scratchCode.Get().(*code)
	v := e.eval(c, compiler{e.src, e.names, e.opts.Self, c}.compile(x))
	c.reset()
	scratchCode.Put(c)
	return v
}

func (e *Evaluator) drop(name string) {
	if e.opaque {
		delete(e.vars, name)
		return
	}
	e.set(name, UnknownValue())
}

func (e *Evaluator) tracksNothing() bool { return e.opaque && len(e.vars) == 0 }

func (e *Evaluator) forget(n ast.Node) {
	if e.tracksNothing() {
		return
	}
	ast.Walk(n, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariable:
			e.drop(ast.VariableName(e.src, ast.Narrow[ast.Variable](n)))
		case ast.KindInclude, ast.KindEval, ast.KindVariableVariable:
			e.taint()
		case ast.KindCall:
			if e.writesScope(ast.Narrow[ast.Call](n)) {
				e.taint()
			}
		}
		return true
	})
}

func resolvedName(table *names.Table, src string, n ast.Name) names.Resolved {
	if r, ok := table.Lookup(n.ID()); ok {
		return r
	}
	return names.Resolved{Name: lexer.TrimLeadingSeparator(n.Span().Text(src))}
}

func knownConstant(name string) (Value, bool) {
	switch {
	case strings.EqualFold(name, token.TextTrue):
		return BoolValue(true), true
	case strings.EqualFold(name, token.TextFalse):
		return BoolValue(false), true
	case strings.EqualFold(name, token.TextNull):
		return Value{}, true
	}
	return Value{}, false
}

func (c compiler) classConstant(fetch ast.ClassConstFetch) Value {
	id, ok := ast.As[ast.IdentifierExpr](fetch.Name())
	if !ok || !strings.EqualFold(id.Span().Text(c.src), token.TextClass) {
		return UnknownValue()
	}
	if class, ok := ast.As[ast.ConstFetch](fetch.Class()); ok && c.self != token.TextNone && strings.EqualFold(class.Span().Text(c.src), token.TextSelf) {
		return StringValue(c.self)
	}
	if class, ok := className(c.names, fetch.Class()); ok {
		return StringValue(class)
	}
	return UnknownValue()
}

func className(table *names.Table, x ast.Expr) (string, bool) {
	class, ok := ast.As[ast.ConstFetch](x)
	if !ok {
		return token.TextNone, false
	}
	r, ok := table.Lookup(class.Name().ID())
	if !ok || token.IsClassFetchWord(r.Name) {
		return token.TextNone, false
	}
	return r.Name, true
}

func concat(left, right Value) Value {
	r, rightText := right.StringCast()
	if l, ok := left.StringCast(); ok && rightText {
		return StringValue(l + r)
	}
	if left.kind == Path && rightText {
		if v, ok := appendToPath(left.text, r); ok {
			return v
		}
	}
	if v, ok := composite(left, right); ok {
		return v
	}
	return UnknownValue()
}

func calleeName(table *names.Table, src string, c ast.Call) (string, bool) {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return token.TextNone, false
	}
	return resolvedName(table, src, fetch.Name()).Effective(), true
}

func callee(table *names.Table, src string, c ast.Call) (string, bool) {
	name, ok := calleeName(table, src, c)
	return FunctionKey(name), ok
}

func (e *Evaluator) writesScope(c ast.Call) bool {
	key, ok := callee(e.names, e.src, c)
	return ok && scopeWriters[key]
}
