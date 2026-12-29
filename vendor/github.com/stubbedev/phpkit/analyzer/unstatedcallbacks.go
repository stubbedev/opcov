package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionRegisterShutdownFunction = "register_shutdown_function"
	functionRegisterTickFunction     = "register_tick_function"
	functionUnregisterTickFunction   = "unregister_tick_function"
	functionOpcacheJITBlacklist      = "opcache_jit_blacklist"
	functionSplAutoloadUnregister    = "spl_autoload_unregister"
)

var callsRest = map[string]bool{functionRegisterShutdownFunction: true, functionRegisterTickFunction: true, functionForwardStaticCall: true}

var callsNothing = map[builtinMethod]bool{
	{name: functionUnregisterTickFunction}:   true,
	{name: functionSplAutoloadUnregister}:    true,
	{name: functionCallUserFunc}:             true,
	{name: functionCallUserFuncArray}:        true,
	{name: functionRegisterShutdownFunction}: true,
	{name: functionRegisterTickFunction}:     true,
	{name: functionForwardStaticCall}:        true,
	{name: functionForwardStaticCallArray}:   true,
	{name: functionIteratorApply}:            true,

	{name: functionOpcacheJITBlacklist}:               true,
	{token.TextClosure, token.TextBind}:               true,
	{token.TextClosure, methodFromCallable}:           true,
	{token.TextReflectionFunc, token.TextConstructor}: true,
}

func (a *Analyzer) callsUnstated(c callee, param string) bool {
	called := builtinMethod{c.subject.class, c.subject.name}
	if c.member == (codex.Member{}) || !a.cb.Builtin(c.member.File()) || callsNothing[called] {
		return false
	}
	return statedType(called, param).IsNil()
}

func statedType(called builtinMethod, param string) types.Type {
	accepting, limited := codex.Accepting(called.class, called.name)
	if !limited {
		return types.Type{}
	}
	p, ok := parameterNamed(accepting, param)
	if !ok {
		return types.Type{}
	}
	return p.DocType()
}

func (a *Analyzer) statedCallback(c callee, param string, declared, given types.Type) types.Type {
	if !a.builtin(c) || !a.leavesUnstated(declared, given) {
		return declared
	}
	stated := statedType(builtinMethod{c.subject.class, c.subject.name}, param)
	if stated.IsNil() || a.leavesUnstated(stated, given) {
		return declared
	}
	return a.arena.Import(stated)
}

func (a *Analyzer) statedOpaquely(c callee, param string, declared types.Type) types.Type {
	if !a.builtin(c) || !a.anyOf(declared, a.opaqueThroughout) {
		return types.Type{}
	}
	stated := statedType(builtinMethod{c.subject.class, c.subject.name}, param)
	if stated.IsNil() {
		return stated
	}
	return a.arena.Import(stated)
}

func (a *Analyzer) opaqueThroughout(atom types.Type) bool {
	if !isArray(atom) {
		return opaqueCallable(atom)
	}
	_, item := a.keyValue(atom)
	return a.anyOf(item, a.opaqueThroughout)
}

func (a *Analyzer) shortCallbacks(passed Issue) {
	sent, given := passed.types[0], passed.types[1]
	if !a.allOf(sent, isArray) || !a.allOf(given, isArray) {
		if !a.refusingCallback(sent, given, passed) {
			a.shortCallback(sent, given, passed)
		}
		return
	}
	_, item := a.keyValue(sent)
	_, callbacks := a.keyValue(given)
	for callback := range callbacks.Atoms() {
		if a.refusingCallback(item, callback, passed) || a.shortCallback(item, callback, passed) {
			return
		}
	}
}

// refusingCallback reports a callback with a parameter that takes no value it is called with.
// PHP calls a callback weakly typed, so a scalar may become another.
func (a *Analyzer) refusingCallback(sent, given types.Type, passed Issue) (reported bool) {
	if sent.Kind() != types.KindCallable {
		return false
	}
	signed, known := a.knownSignature(given)
	if !known {
		return false
	}
	for i := range min(sentTo(sent), signed.Len()) {
		value, taken := sent.At(i).ParamType(), signed.At(i).ParamType()
		if a.check.Disjoint(value, taken) && (!a.anyOf(value, a.becomesScalar) || !a.anyOf(taken, isScalar)) {
			passed.Code = InvalidArgument
			a.report(passed)
			return true
		}
	}
	return false
}

func (a *Analyzer) becomesScalar(atom types.Type) bool {
	return isScalar(atom) || atom.Kind() == types.KindNamed && a.convertible(atom)
}

func (a *Analyzer) shortCallback(sent, given types.Type, passed Issue) (reported bool) {
	if sent.Kind() != types.KindCallable || given.Kind() != types.KindCallable || !given.HasSignature() || given.Len() >= sentTo(sent) {
		return false
	}
	params := make([]types.Type, sent.Len())
	for i := range params {
		if params[i] = sent.At(i); i < given.Len() {
			params[i] = a.arena.Param(types.ParamSpec{Type: given.At(i).ParamType()})
		}
	}
	called := a.arena.Callable(types.CallableSpec{Signature: true, Params: params, Return: sent.Return()})
	code, rejected := a.argumentCode(called, given)
	if !rejected {
		return false
	}
	if passed.types[0] == sent {
		passed.types[0] = called
	}
	passed.Code = code
	a.report(passed)
	return true
}

func (a *Analyzer) leavesUnstated(declared, given types.Type) bool {
	if a.allOf(declared, isArray) && a.allOf(given, isArray) {
		_, item := a.keyValue(declared)
		_, passed := a.keyValue(given)
		return a.leavesUnstated(item, passed)
	}
	return a.unsigned(given) && a.anyOf(declared, opaqueCallable)
}

func (a *Analyzer) callsWithRest(name string, args []argument, at ast.Span) {
	applies := name == functionIteratorApply
	if !applies && !callsRest[name] || len(args) == 0 || spreads(args) || !a.reports(codes(UnprovenCall)) {
		return
	}
	if !applies {
		a.callPassed(args[firstArg].typ, args[secondArg:], at)
		return
	}
	if len(args) < thirdArg {
		return
	}
	mark := len(a.argBuf)
	defer func() { a.argBuf = a.argBuf[:mark] }()
	var passed []argument
	if len(args) > thirdArg && !a.allOf(args[thirdArg].typ, isNull) {
		listed, ok := a.listedItems(args[thirdArg])
		if !ok {
			a.unprovenCall(subject{name: name}, at)
			return
		}
		passed = listed
	}
	a.callPassed(args[secondArg].typ, passed, at)
}
