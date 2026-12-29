package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodFromCallable = "fromCallable"
)

type closureReturning struct{}

func (closureReturning) Callees() []Callee {
	return []Callee{
		{Class: token.TextClosure, Name: token.TextBind},
		{Class: token.TextClosure, Name: token.TextBindTo},
		{Class: token.TextClosure, Name: token.TextCallClosure},
	}
}

func (closureReturning) ReturnType(c Call) (types.Type, bool) {
	switch c.Callee.Name {
	case token.TextCallClosure:
		return c.Receiver.Return(), c.Receiver.Kind() == types.KindCallable && c.Receiver.HasSignature()
	case token.TextBindTo:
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
			if c.bindsScope(thisArg + 1) {
				return closure, true
			}
		case !isUnknown(c.Args[thisArg]) && !c.from.anyOf(c.Args[thisArg], isNull):
			return null, true
		}
	}
	return c.from.withFailure(c.Callee.Name, c.Arena.Benevolent(closure, null)), true
}

// bindsScope tells whether PHP surely takes the scope that a closure is bound to: it warns and
// gives null for one of its own classes, and for one that does not exist.
func (c Call) bindsScope(at int) bool {
	scope, known := c.arg(at)
	return at >= len(c.Args) || known && c.from.allOf(scope, func(atom types.Type) bool { return isNull(atom) || c.from.bindableScope(atom) })
}

type closureScopeChecking struct{}

func (closureScopeChecking) Callees() []Callee { return closureReturning{}.Callees() }

// CheckCall reports the scopes PHP refuses to bind a closure to: those of its
// own classes.
func (closureScopeChecking) CheckCall(c Call) {
	at := bindScopeArg
	switch c.Callee.Name {
	case token.TextCallClosure:
		at = 0
	case token.TextBindTo:
		at = bindScopeArg - 1
	}
	if scope, ok := c.arg(at); ok && !c.from.allOf(scope, c.from.bindableScope) {
		c.from.unprovenCall(subject{class: c.Callee.Class, name: c.Callee.Name}, c.at)
	}
}

func (a *Analyzer) bindableScope(atom types.Type) bool {
	if atom.Kind() == types.KindStringLit && strings.EqualFold(atom.Literal(), token.TextStatic) {
		return true
	}
	k, ok := a.scopeClass(atom)
	return ok && !a.cb.Builtin(k.Decl().File())
}
