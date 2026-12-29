package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) invokedCallee(callable types.Type) (namedCallee, bool) {
	c, ok := a.knownCallee(callable)
	if !ok && callable.Kind() == types.KindNamed {
		return a.namedMethod(callable.Class(), token.TextInvoke)
	}
	return c, ok
}

func (a *Analyzer) calleeOf(callable types.Type) (declared, bool) {
	c, ok := a.invokedCallee(callable)
	if !ok {
		return declared{}, false
	}
	kind := FunctionCall
	if c.class != (codex.Class{}) {
		kind = MethodCall
	}
	return declared{member: c.member, look: c.look, class: c.class, name: c.member.Name(), kind: kind, ok: true}, true
}

func (a *Analyzer) throwsOf(d declared) codex.Code {
	if d.kind == FunctionCall {
		return d.member.Code()
	}
	return a.inheritedThrows(d.look)
}

func (a *Analyzer) valueThrows(callable types.Type, from ast.Expr, args []argument, at ast.Span) {
	a.noteValueCalled(UseCall, callable, from)
	for atom := range callable.Atoms() {
		switch d, ok := a.calleeOf(atom); {
		case !ok:
		case a.cb.Builtin(d.member.File()):
			a.raisedByCalled(d, args, at)
		default:
			a.declaredThrows(a.throwsOf(d), d.callee(), at)
		}
	}
}

func (a *Analyzer) handsCallback(m codex.Member, i int, arg argument) bool {
	p, ok := memberParam(m, i, arg.name)
	return ok && !arg.unpack && !arg.typ.IsNil() && a.takesCallable(p)
}

func (a *Analyzer) takesCallable(p codex.Param) bool {
	return a.anyOf(p.Type(), func(t types.Type) bool { return isCallable(t) || plainClosure(t) })
}

func (a *Analyzer) handedThrows(d declared, args []argument, at ast.Span) {
	a.notesAsked(d, args)
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || !a.handsCallback(d.member, i, arg) {
			continue
		}
		a.noteValueCalled(UseCallable, arg.typ, arg.value)
		atOnce := a.callsAtOnce(d, p)
		if atOnce && a.cb.Builtin(d.member.File()) {
			a.noteValueCalled(UseImplicitCall, arg.typ, arg.value)
		}
		for atom := range arg.typ.Atoms() {
			switch callback, ok := a.calleeOf(atom); {
			case !ok || a.cb.Builtin(callback.member.File()):
			case atOnce:
				a.declaredThrows(a.throwsOf(callback), callback.callee(), at)
			default:
				a.leaks(a.throwsOf(callback), at)
			}
		}
	}
}
