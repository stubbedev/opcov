package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodBind         = "bind"
	methodBindTo       = "bindTo"
	methodClosureCall  = "call"
	methodFromCallable = "fromCallable"
)

type closureReturning struct{}

func (closureReturning) Callees() []Callee {
	return []Callee{
		{Class: token.TextClosure, Name: methodBind},
		{Class: token.TextClosure, Name: methodBindTo},
		{Class: token.TextClosure, Name: methodClosureCall},
	}
}

func (closureReturning) ReturnType(c Call) (types.Type, bool) {
	switch c.Callee.Name {
	case methodClosureCall:
		return c.Receiver.Return(), c.Receiver.Kind() == types.KindCallable && c.Receiver.HasSignature()
	case methodBindTo:
		return c.rebound(c.Receiver, 0)
	}
	if len(c.Args) == 0 {
		return types.Type{}, false
	}
	return c.rebound(c.Args[0], 1)
}

func (c Call) rebound(closure types.Type, thisArg int) (types.Type, bool) {
	if !plainClosure(closure) && (closure.Kind() != types.KindCallable || closure.Form() != types.Closure) {
		return types.Type{}, false
	}
	null := c.Arena.Null()
	if closure.Kind() == types.KindCallable && closure.Static() {
		switch {
		case thisArg >= len(c.Args) || c.from.allOf(c.Args[thisArg], isNull):
			return closure, true
		case !isUnknown(c.Args[thisArg]) && !c.from.anyOf(c.Args[thisArg], isNull):
			return null, true
		}
	}
	return c.from.withFailure(c.Callee.Name, c.Arena.Benevolent(closure, null)), true
}

type closureScopeChecking struct{}

func (closureScopeChecking) Callees() []Callee { return closureReturning{}.Callees() }

// CheckCall reports the scopes PHP refuses to bind a closure to: those of its
// own classes.
func (closureScopeChecking) CheckCall(c Call) {
	at := bindScopeArg
	switch c.Callee.Name {
	case methodClosureCall:
		at = 0
	case methodBindTo:
		at = bindScopeArg - 1
	}
	if scope, ok := c.arg(at); ok && !c.from.allOf(scope, c.from.bindableScope) {
		c.from.unprovenCall(subject{class: c.Callee.Class, name: c.Callee.Name}.String(), c.at)
	}
}

func (a *Analyzer) bindableScope(atom types.Type) bool {
	if atom.Kind() == types.KindStringLit && strings.EqualFold(atom.Literal(), token.TextStatic) {
		return true
	}
	k, ok := a.scopeClass(atom)
	return ok && !a.cb.Builtin(k.Decl().File())
}
