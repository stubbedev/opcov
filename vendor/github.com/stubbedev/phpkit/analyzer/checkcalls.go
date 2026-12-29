package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionArrayMultisort  = "array_multisort"
	functionHighlightString = "highlight_string"
	functionPrintR          = "print_r"
	functionVarExport       = "var_export"

	msgFilterEmpty       = "array_filter() has no effect on the empty array %s"
	msgFilterSame        = "array_filter() keeps every value of %s, which holds no falsy values"
	msgFilterAlwaysEmpty = "array_filter() removes every value of %s, which holds falsy values only"
	msgLowerSame         = "strtolower() keeps %s as it is, which holds no uppercase letters"
	msgPrinted           = "%s() prints its result, so its return value says nothing; pass true as the second argument to return it"
	msgNeedsVariable     = "%s is passed by reference to $%s, which only takes a variable"
	msgReadonlyReference = "readonly property %s::$%s is passed by reference to $%s"
)

func (a *Analyzer) builtinCall(e ast.Expr, name string, params []parameter, args []argument) {
	name = strings.ToLower(name)
	if values, ok := formattedFrom[name]; ok {
		a.placeholderValues(name, values, args, e.Span())
	}
	a.provenResultInteger(name, args, e.Span())
	a.provenKeysOf(name, args)
	a.convertedNumbers(name, params, args)
	a.callsWithRest(name, args, e.Span())
	switch name {
	case token.TextSprintf, functionPrintf, functionVsprintf, functionVprintf, functionSscanf, functionFscanf:
		a.formatArguments(name, args, e.Span())
	case functionArrayFilter:
		a.filtersNothing(args, e.Span())
	case functionPrintR, functionVarExport, functionHighlightString:
		a.printedResult(e, name, params, args)
	case functionStrToLower:
		a.lowersNothing(args, e.Span())
	}
}

func (a *Analyzer) lowersNothing(args []argument, at ast.Span) {
	if !a.infersAsPsalm() || len(args) != 1 || args[0].unpack || !a.enabled.has(RedundantFunctionCall) {
		return
	}
	text := a.expand(args[0].typ)
	if lowercaseString(text) {
		a.breach(RedundantFunctionCall, at, msgLowerSame, text)
	}
}

func (a *Analyzer) filtersNothing(args []argument, at ast.Span) {
	if len(args) != 1 || args[0].unpack || !a.enabled.has(RedundantFunctionCall) {
		return
	}
	array := a.expand(args[0].typ)
	if isUnknown(array) {
		return
	}
	if a.allOf(array, types.IsEmptyShape) {
		a.breach(RedundantFunctionCall, at, msgFilterEmpty, array.Describe())
		return
	}
	_, value := a.keyValue(array)
	switch a.truthOf(a.expand(value)) {
	case types.AlwaysTruthy:
		a.breach(RedundantFunctionCall, at, msgFilterSame, array.Describe())
	case types.AlwaysFalsy:
		a.breach(RedundantFunctionCall, at, msgFilterAlwaysEmpty, array.Describe())
	}
}

func (a *Analyzer) printedResult(e ast.Expr, name string, params []parameter, args []argument) {
	if len(args) == 0 || e.ID() == a.flow.statement || !a.enabled.has(UselessReturnValue) || spreads(args) {
		return
	}
	if returned, ok := argumentAt(params, args, 1); ok && returned.typ.Kind() != types.KindFalse {
		return
	}
	a.breach(UselessReturnValue, e.Span(), msgPrinted, name)
}

func (a *Analyzer) passedByReference(d declared, i int, arg ast.Arg, s *scope) {
	if !a.enabled.has(InvalidPassByReference) || !d.ok || arg.Unpack() || d.prefersReference() {
		return
	}
	param, ok := memberParam(d.member, i, a.argumentName(arg))
	if !ok {
		return
	}
	value := arg.Value()
	if usesNullsafe(value) || !a.referable(value, s) {
		a.breach(InvalidPassByReference, arg.Span(), msgNeedsVariable, value.Span().Text(a.src.Text), param.Name())
		return
	}
	p, ok := a.fetchedInstanceProperty(value, s)
	switch {
	case !ok && onlyReads[string(a.hooks.lowered(d.name))]:
	case !ok:
		a.propertyModified(value, s)
	case readonlyMember(p.look):
		a.breach(InvalidPassByReference, arg.Span(), msgReadonlyReference, p.look.Declaring().Name(), p.look.Name(), param.Name())
	default:
		a.referenceModifies(p, value.Span())
	}
}

func (a *Analyzer) argumentName(arg ast.Arg) string {
	if arg.Name().IsNil() {
		return token.TextNone
	}
	return arg.Name().Span().Text(a.src.Text)
}

func (d declared) prefersReference() bool {
	if d.kind != FunctionCall {
		return false
	}
	switch strings.ToLower(d.name) {
	case functionArrayMultisort, token.TextExtract, functionCurrent, functionKey:
		return true
	}
	return false
}

func (a *Analyzer) referable(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindArrayDimFetch, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	}
	m, ok := a.calledMember(e, s)
	return ok && m.Flags()&symbols.ByRef != 0
}

// calledMember gives the function or method a call names.
func (a *Analyzer) calledMember(e ast.Expr, s *scope) (codex.Member, bool) {
	switch e.Kind() {
	case ast.KindCall:
		if name, ok := ast.As[ast.ConstFetch](ast.Narrow[ast.Call](e).Callee()); ok {
			fn, _, found := a.function(name.Name())
			return fn, found
		}
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		if name, named := codex.MemberName(m.Name(), a.src.Text); named {
			d := a.methodDeclared(MethodCall, a.peek(m.Object(), s), name, e.Span())
			return d.member, d.ok
		}
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](e)
		name, named := codex.MemberName(c.Name(), a.src.Text)
		a.quiet++
		target, ok := a.class(c.Class(), s)
		a.quiet--
		if named && ok {
			return methodOf(target.class, name)
		}
	}
	return codex.Member{}, false
}

func methodOf(k codex.Class, name string) (codex.Member, bool) {
	look, ok := k.Method(name)
	if !ok {
		return codex.Member{}, false
	}
	return look.Member(), true
}

func (a *Analyzer) refersToResult(as ast.Assign, s *scope) {
	if !as.ByRef() || !a.enabled.has(NonVariableReferenceAssignment) {
		return
	}
	if m, ok := a.calledMember(as.Value(), s); ok && m.Flags()&symbols.ByRef == 0 {
		a.reportFormatted(NonVariableReferenceAssignment, as.Value().Span(), []any{as.Value().Span().Text(a.src.Text)})
	}
}

func (a *Analyzer) peek(e ast.Expr, s *scope) types.Type {
	a.quiet++
	defer func() { a.quiet-- }()
	return a.expr(e, s)
}

func readonlyMember(look codex.Lookup) bool {
	return look.Member().Flags()&symbols.Readonly != 0 || documentedReadonly(look)
}

func (a *Analyzer) fetchedInstanceProperty(e ast.Expr, s *scope) (fetchedProperty, bool) {
	if e.Kind() != ast.KindPropertyFetch {
		return fetchedProperty{}, false
	}
	a.quiet++
	p, ok := a.fetchedProperty(e, s)
	a.quiet--
	return p, ok && p.look.Member().Origin() == codex.Declared
}
