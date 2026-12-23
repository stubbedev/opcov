package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) argumentsWritten(d declared, args []argument, s *scope) {
	a.argumentsTyped(d, args, s)
	a.callbacksCalled(d, args, s)
	a.codeRan(d, args, s)
	a.resourcesUsed(d, args, s)
	if !d.ok || keepsFluentArguments(d) {
		return
	}
	writes := a.writesArguments(d)
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && p.Flags()&symbols.ByRef != 0 || a.allOf(arg.typ, cannotHoldObject) {
			continue
		}
		if !writes && (!ok || !passedWritten(p)) {
			continue
		}
		if key, ok := a.stateKey(arg.value); ok {
			a.stateWritten(key, s)
		}
	}
}

func (a *Analyzer) callbacksCalled(d declared, args []argument, s *scope) {
	if !d.ok {
		return
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && a.callsAtOnce(d, p) && a.anyOf(arg.typ, isCallable) {
			a.outsideCalled(arg.typ, s)
		}
	}
}

func (a *Analyzer) callsAtOnce(d declared, p codex.Param) bool {
	if p.Doc()&codex.LaterInvoked != 0 {
		return false
	}
	return p.Doc()&codex.ImmediatelyInvoked != 0 || d.kind == FunctionCall && a.anyOf(a.arena.Import(p.Type()), isCallable)
}

func (a *Analyzer) writesArguments(d declared) bool {
	m := d.member
	isConstructor := d.kind != FunctionCall && constructor(m)
	returnsVoid := m.Type().Kind() == types.KindVoid
	if !isConstructor && returnsVoid && !anyParam(m, callablePure) {
		return !a.cb.Builtin(m.File()) || !listsWrites(m)
	}
	if pure, known := declaredPurity(d.member.Doc(), d.owner(), isConstructor || !returnsVoid); known {
		return !pure
	}
	return d.kind != FunctionCall && isThisType(m.Type())
}

func listsWrites(m codex.Member) bool {
	return m.Doc()&codex.MutationFree != 0 || anyParam(m, passedWritten)
}

func anyParam(m codex.Member, is func(codex.Param) bool) bool {
	for p := range m.Params() {
		if is(p) {
			return true
		}
	}
	return false
}

func passedWritten(p codex.Param) bool { return p.Doc()&codex.PureUnlessParameterPassed != 0 }

func keepsFluentArguments(d declared) bool {
	if d.kind != MethodCall || !isThisType(d.member.Type()) {
		return false
	}
	pure, known := declaredPurity(d.member.Doc(), d.owner(), true)
	return pure || !known
}

func (d declared) owner() codex.DocFlags {
	if d.kind == FunctionCall {
		return 0
	}
	return d.look.Declaring().Doc()
}

func declaredPurity(doc, owner codex.DocFlags, classPure bool) (pure, known bool) {
	switch {
	case doc&codex.Pure != 0:
		return true, true
	case doc&codex.Impure != 0:
		return false, true
	case owner&codex.AllMethodsPure != 0:
		return classPure, classPure
	case owner&codex.AllMethodsImpure != 0:
		return false, true
	}
	return false, false
}
