package project

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	bindScopeArg   = 2
	bindToScopeArg = 1
	callScopeArg   = 0
	paramNewScope  = "newScope"
	paramNewThis   = "newThis"
	textThis       = token.TextVariablePrefix + token.TextThis
)

// bindings looks for the classes that code binds closures into the scope of.
type bindings struct {
	src      string
	resolved *names.Table
	table    *symbols.Table
	closures []string
	bound    []string
}

// boundScopes gives the classes that a file binds closures into the scope of, but for the
// class that does so or one that extends it. A scope that is not named is given as it is written.
func boundScopes(tree *ast.File, src string, resolved *names.Table, table *symbols.Table) []string {
	b := bindings{src: src, resolved: resolved, table: table}
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		if n.Kind() == ast.KindAssign {
			b.assigned(ast.Narrow[ast.Assign](n))
		}
		return true
	})
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		if scope, ok := b.scopeOf(n); ok {
			b.binds(scope)
		}
		return true
	})
	return b.bound
}

func (b *bindings) assigned(as ast.Assign) {
	if v, ok := ast.As[ast.Variable](as.Target()); ok && isClosure(as.Value()) {
		b.closures = append(b.closures, ast.VariableName(b.src, v))
	}
}

func isClosure(e ast.Expr) bool {
	return e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction
}

func (b *bindings) scopeOf(n ast.Node) (ast.Expr, bool) {
	switch n.Kind() {
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		if b.named(call.Name(), token.TextBind) && names.SameName(names.Class, b.class(call.Class()), token.TextClosure) {
			return call.Args().Find(bindScopeArg, paramNewScope, b.src)
		}
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		if b.named(call.Name(), token.TextBindTo) {
			return call.Args().Find(bindToScopeArg, paramNewScope, b.src)
		}
		if b.named(call.Name(), token.TextCallClosure) && b.holdsClosure(call.Object()) {
			return call.Args().Find(callScopeArg, paramNewThis, b.src)
		}
	}
	return ast.Expr{}, false
}

func (b *bindings) named(name ast.Expr, method string) bool {
	return strings.EqualFold(name.Span().Text(b.src), method)
}

func (b *bindings) holdsClosure(e ast.Expr) bool {
	v, ok := ast.As[ast.Variable](e)
	return isClosure(e) || ok && slices.Contains(b.closures, ast.VariableName(b.src, v))
}

func (b *bindings) binds(scope ast.Expr) {
	own, enclosed := b.enclosing(scope.Span().Start)
	class := b.scopeClass(scope)
	if class == token.TextStatic || enclosed && names.SameName(names.Class, class, own.Name()) {
		return
	}
	if !slices.Contains(b.bound, class) {
		b.bound = append(b.bound, class)
	}
}

// scopeClass gives the class that a scope names, static for the scope the closure has
// already, or the scope as it is written.
func (b *bindings) scopeClass(scope ast.Expr) string {
	if text, ok := ast.StringValue(scope, b.src); ok {
		return lexer.TrimLeadingSeparator(text)
	}
	if fetch, ok := ast.As[ast.ClassConstFetch](scope); ok && b.named(fetch.Name(), token.TextClass) {
		return b.class(fetch.Class())
	}
	text := scope.Span().Text(b.src)
	if own, enclosed := b.enclosing(scope.Span().Start); enclosed && (strings.EqualFold(text, token.TextClassConst) || text == textThis) {
		return own.Name()
	}
	return text
}

func (b *bindings) class(e ast.Expr) string {
	text, at := e.Span().Text(b.src), e.Span().Start
	own, enclosed := b.enclosing(at)
	switch {
	case enclosed && (strings.EqualFold(text, token.TextSelf) || strings.EqualFold(text, token.TextStatic)):
		return own.Name()
	case enclosed && strings.EqualFold(text, token.TextParent) && own.NumExtends() > 0:
		return own.ExtendsAt(0)
	}
	return b.resolved.Class(text, at)
}

func (b *bindings) enclosing(at uint32) (symbols.ClassSymbol, bool) {
	for i := range b.table.NumClasses() {
		if c := b.table.ClassAt(i); c.Span().Start <= at && at < c.Span().End {
			return c, true
		}
	}
	return symbols.ClassSymbol{}, false
}
