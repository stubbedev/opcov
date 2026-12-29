package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionHeaderRegisterCallback = "header_register_callback"
	functionSetErrorHandler        = "set_error_handler"

	wherePrinting    = "prints"
	whereSignalled   = "is interrupted by a signal"
	whereTicking     = "ends a statement"
	whereWarning     = "raises a warning"
	whereNamingClass = "names a class"

	msgRunsUnasked = "PHP may run what %s registers wherever code %s, and what that writes is not taken into account there"
)

// handlerRegistration tells which argument is run, and where that may be. One that loads
// registers code of its own when it is given none, which includes files.
type handlerRegistration struct {
	handler int
	where   string
	loads   bool
}

// handlerRegistrations are the functions that give PHP code to run nearly anywhere.
var handlerRegistrations = map[string]handlerRegistration{
	functionHeaderRegisterCallback: {firstArg, wherePrinting, false},
	functionObStart:                {firstArg, wherePrinting, false},
	functionPcntlSignal:            {secondArg, whereSignalled, false},
	functionRegisterTickFunction:   {firstArg, whereTicking, false},
	functionSetErrorHandler:        {firstArg, whereWarning, false},
	functionSplAutoloadRegister:    {firstArg, whereNamingClass, true},
}

// handlerRegistered reports code that PHP may run nearly anywhere, unless it is known to
// write nothing. Forgetting everything at each such place would leave nothing known.
func (a *Analyzer) handlerRegistered(fn codex.Member, args []argument, at ast.Span) {
	registration, registers := handlerRegistrations[fn.Name()]
	if !registers || a.strict&StrictAliases == 0 {
		return
	}
	switch {
	case len(args) > registration.handler:
		handler := args[registration.handler]
		if a.lambdaWritesNothing(handler.value) || a.allOf(handler.typ, a.writesNothing) {
			return
		}
		at = handler.span
	case !registration.loads:
		return
	}
	a.breach(UnprovenCall, at, msgRunsUnasked, fn.Name(), registration.where)
}

// writesNothing tells whether a handler is one of PHP's own, which pcntl_signal() takes as
// a number, or code that changes nothing.
func (a *Analyzer) writesNothing(handler types.Type) bool {
	if isInt(handler) || isNull(handler) || pureCallable(handler) {
		return true
	}
	callee, known := a.knownCallee(handler)
	return known && a.keepsState(callee.declared(), nil)
}

func (a *Analyzer) lambdaWritesNothing(handler ast.Expr) bool {
	if handler.IsNil() || !isWrittenLambda(handler) || !codex.OnlyReadsBeside(handler.Node(), a.src.Text, a.leavesState) {
		return false
	}
	if closure, ok := ast.As[ast.Closure](handler); ok {
		for _, use := range closure.Uses().All() {
			if use.ByRef() {
				return false
			}
		}
	}
	return true
}

// leavesState tells whether a call of a builtin function, or making one of PHP's own
// exceptions, writes to no variable or property.
func (a *Analyzer) leavesState(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindNew:
		made, named := codex.ClassOf(ast.Narrow[ast.New](n).Class(), a.src)
		if !named {
			return false
		}
		k, known := a.classNamed(made.Name)
		return known && a.cb.Builtin(k.Decl().File()) && k.Extends(token.TextThrowable)
	case ast.KindCall:
		return a.leavesGivenItems(ast.Narrow[ast.Call](n))
	}
	return false
}
