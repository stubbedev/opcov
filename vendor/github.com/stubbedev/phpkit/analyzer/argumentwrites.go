package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) argumentsWritten(d declared, args []argument, s *scope) {
	a.argumentsTyped(d, args, s)
	a.nullsRefused(d, args, s)
	a.callbacksCalled(d, args, s)
	a.codeRan(d, args, s)
	a.resourcesUsed(d, args, s)
	a.generatorsPassed(d, args, s)
	a.referencesLent(d, args, s)
	a.referencesKept(d, args, s)
	if !d.ok || keepsFluentArguments(d) {
		return
	}
	writes := a.writesArguments(d)
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && p.Flags()&symbols.ByRef != 0 || a.allOf(arg.typ, cannotHoldObject) {
			continue
		}
		mayWrite := writes || ok && passedWritten(p)
		if !mayWrite && (!ok || !a.trustsDeclaredWrites()) {
			continue
		}
		if key, held := a.stateKey(arg.value); held {
			a.objectPassed(key, passedObject{to: d, param: p}, mayWrite, s)
		}
	}
}

func (a *Analyzer) nullsRefused(d declared, args []argument, s *scope) {
	if !d.ok || !a.infersFromValidParts() || a.cb.Builtin(d.member.File()) || !runsDeclared(d) {
		return
	}
	for i, arg := range args {
		if !arg.typ.IsUnion() || !a.anyOf(arg.typ, isNull) {
			continue
		}
		p, held := a.variablePassed(d, i, arg, s)
		if held < 0 || s.vars[held].typ != arg.typ || p.Flags()&symbols.ByRef != 0 || a.anyOf(a.arena.Import(p.Native()), isNull) {
			continue
		}
		a.refine(arg.value, s, refinement{removed: a.arena.Null()})
	}
}

func runsDeclared(d declared) bool {
	named := d.kind == StaticCall || constructor(d.member)
	return d.kind == FunctionCall || named && d.receiver.Late() == types.Exact || runsExactly(d)
}

func (a *Analyzer) variablePassed(d declared, i int, arg argument, s *scope) (p codex.Param, held int) {
	v, isVariable := ast.As[ast.Variable](arg.value)
	p, ok := memberParam(d.member, i, arg.name)
	if !isVariable || !ok || arg.unpack || isUnknown(p.Native()) {
		return p, -1
	}
	return p, s.find(ast.VariableName(a.src.Text, v))
}

func (a *Analyzer) objectPassed(key string, passed passedObject, mayWrite bool, s *scope) {
	own := paramWritten{unknown: true}
	if passed.param != (codex.Param{}) && a.trustsDeclaredWrites() {
		own = a.passedWrites(passed)
	}
	if own.unknown {
		if mayWrite {
			a.stateWritten(key, s)
		}
		return
	}
	own.writtenTo(key, len(own.properties)+len(own.computed) > 0, s)
	if len(own.computed) > 0 {
		s.writeObject(key, own.computes, certain(a.arena.Mixed(types.MixedNonNull)))
	}
	if mayWrite && key == token.TextThis && a.fn.inClass {
		a.forgetStaticState(a.fn.class, s)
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
