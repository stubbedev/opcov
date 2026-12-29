package analyzer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionShellExec = "shell_exec"
	functionVarDump   = "var_dump"

	accessedVariable = "a variable"
	accessedProperty = "a property"
	accessedMethod   = "a method"

	constructEmpty        = "empty()"
	constructBacktick     = "the backtick operator"
	constructShortTernary = "the short ternary operator"

	msgLooseComparison    = "loose comparison with %s"
	msgNonBoolean         = "%s expects a boolean, %s given"
	msgInvalidDynamicName = "%s names %s but is %s"
	msgDynamicName        = "%s is accessed by a dynamic name"
	msgDisallowed         = "%s is not allowed"
	msgUselessCast        = "%s converts a value that is already %s"
	msgNonNumeric         = "%s expects a number, %s given"
	msgDynamicStaticCall  = "static method %s::%s is called on an object"
	msgConstructorCall    = "__construct is called outside of a child class constructor"
	msgMissingParentCall  = "%s::__construct does not call the constructor of %s"
	msgLooseArgument      = "%s compares loosely unless its argument %d is true"
	msgLooseFilter        = "array_filter compares loosely without a callback"
	msgImplicitArray      = "array $%s is created implicitly"
	msgSwitchTypeMismatch = "a case of type %s never matches a subject of type %s"
	msgSwitchConverted    = "a case of type %s and a subject of type %s match only when PHP converts one of them"
)

var strictArguments = map[string]int{
	functionInArray:      2,
	functionArraySearch:  2,
	functionBase64Decode: 1,
	functionArrayKeys:    2,
}

func (a *Analyzer) booleanOperand(t types.Type, context string, at ast.Span) {
	if t.IsNil() || t.Kind() == types.KindNever || !a.reports(codes(NonBooleanCondition)) {
		return
	}
	if isUnknown(t) {
		if a.uncheckedMixed(t) && !t.Explicit() || t.Unresolved() {
			return
		}
	} else if !a.misfits(a.checkedPart(t, isBoolean), isBoolean) {
		return
	}
	a.breach(NonBooleanCondition, at, msgNonBoolean, context, t.Describe())
}

func (a *Analyzer) checkedPart(t types.Type, fits func(types.Type) bool) types.Type {
	if a.strict&StrictNulls == 0 && t.IsUnion() {
		t = a.without(t, types.KindNull)
	}
	return a.toCheck(t, fits)
}

func (a *Analyzer) dynamicNames(e ast.Expr) {
	if !a.enabled.has(DynamicNameAccess) {
		return
	}
	var name ast.Expr
	accessed := accessedMethod
	switch e.Kind() {
	case ast.KindVariableVariable:
		a.breach(DynamicNameAccess, e.Span(), msgDynamicName, accessedVariable)
		return
	case ast.KindMethodCall:
		name = ast.Narrow[ast.MethodCall](e).Name()
	case ast.KindStaticCall:
		name = ast.Narrow[ast.StaticCall](e).Name()
	case ast.KindStaticPropertyFetch:
		accessed = accessedProperty
		if name = ast.Narrow[ast.StaticPropertyFetch](e).Name(); name.Kind() == ast.KindVariable {
			return
		}
	default:
		return
	}
	if name.Kind() != ast.KindIdentifierExpr {
		a.breach(DynamicNameAccess, e.Span(), msgDynamicName, accessed)
	}
}

func (a *Analyzer) dynamicPropertyNamed(p ast.PropertyFetch, object, name types.Type) {
	if !a.enabled.has(DynamicNameAccess) || a.allOf(name, isLiteralText) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	if !slices.ContainsFunc(a.typeBuf[mark:], a.namesPropertiesFreely) {
		a.breach(DynamicNameAccess, p.Span(), msgDynamicName, accessedProperty)
	}
}

func isLiteralText(t types.Type) bool {
	return isTextLiteral(t) || t.Kind() == types.KindClassStringLit || t.Kind() == types.KindString && t.StringFlags()&types.Literal != 0
}

func (a *Analyzer) namesPropertiesFreely(object types.Type) bool {
	if isIntersection(object) {
		return anyPart(object, a.namesPropertiesFreely)
	}
	class, ok := calledClass(object)
	if !ok {
		return false
	}
	k, ok := a.classNamed(class)
	return ok && (k.Extends(token.TextStdClass) || k.Extends(token.TextSimpleXMLElement))
}

func (a *Analyzer) dynamicMethod(name ast.Expr, args ast.ArgList, s *scope) types.Type {
	t := a.expr(name, s)
	if !args.RestPlaceholder() {
		a.checkDynamicName(name, t, accessedMethod, stringLike)
	}
	return t
}

func (a *Analyzer) dynamicName(name ast.Expr, accessed string, s *scope) types.Type {
	t := a.expr(name, s)
	a.checkDynamicName(name, t, accessed, a.stringable)
	return t
}

func (a *Analyzer) checkDynamicName(name ast.Expr, t types.Type, accessed string, fits func(types.Type) bool) {
	if !a.reports(codes(InvalidDynamicName)) || a.uncheckedMixed(t) {
		return
	}
	if held := a.checkedPart(a.expand(t), fits); isUnknown(held) || a.misfits(held, fits) {
		a.breach(InvalidDynamicName, name.Span(), msgInvalidDynamicName, name.Span().Text(a.src.Text), accessed, held.Describe())
	}
}

// mayBeIntKey tells whether an expression is the key of an array that a foreach or a function
// reads, where PHP gives an int for a string such as "5".
func (a *Analyzer) mayBeIntKey(e ast.Expr, held types.Type, s *scope) bool {
	if !a.anyOf(held, mayBecomeInteger) {
		return false
	}
	if name, args, called := a.calledFunction(e); called {
		return keyReaders[name] && args.Args().Len() > iteratedArg && a.readsIntKeys(args.Args().At(iteratedArg).Value(), s)
	}
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return false
	}
	name := ast.VariableName(a.src.Text, v)
	names := func(target ast.Expr) bool {
		v, ok := ast.As[ast.Variable](target)
		return ok && ast.VariableName(a.src.Text, v) == name
	}
	return s.holdsBinding(name, boundByForeach) && slices.ContainsFunc(a.exits[a.fn.exits:], func(e exit) bool {
		f, loops := ast.As[ast.Foreach](e.stmt)
		if !loops {
			return false
		}
		if names(f.Key()) {
			return a.readsIntKeys(f.Subject(), s)
		}
		called, args, ok := a.calledFunction(f.Subject())
		return ok && called == functionArrayKeys && args.Args().Len() > iteratedArg && names(f.Value()) && a.readsIntKeys(args.Args().At(iteratedArg).Value(), s)
	})
}

// keyReaders are the functions that give a key of the array they are given first.
var keyReaders = map[string]bool{functionArrayKeyFirst: true, functionArrayKeyLast: true, functionKey: true}

func (a *Analyzer) readsIntKeys(array ast.Expr, s *scope) bool {
	return a.hidesIntKeys(a.expand(a.quietly(array, s).typ))
}

// hidesIntKeys tells whether the keys of an iterable are declared as strings only. Where
// ints are declared too, a string is one that a test left over.
func (a *Analyzer) hidesIntKeys(t types.Type) bool {
	key, _ := a.keyValue(t)
	return a.allOf(key, isString) && a.anyOf(t, func(atom types.Type) bool { return isArray(atom) || takesIterable(atom) })
}

func (a *Analyzer) uselessCast(c ast.Cast, operand types.Type, s *scope) {
	if isUnknown(operand) || operand.Kind() == types.KindNever || !a.reports(codes(UselessCast)) {
		return
	}
	var held func(types.Type) bool
	switch c.Token() {
	case token.StringCast:
		held = stringLike
	case token.IntCast:
		held = isInt
	case token.FloatCast:
		held = isFloat
	case token.BoolCast:
		held = isBoolean
	case token.ArrayCast:
		held = isArray
	case token.ObjectCast:
		held = isObject
	default:
		return
	}
	if a.allOf(operand, held) && !a.mayBeIntKey(c.Operand(), operand, s) {
		a.breach(UselessCast, c.Span(), msgUselessCast, c.Token().Text(), operand.Describe())
	}
}

func (a *Analyzer) numericOperands(op token.Kind, l, r types.Type, at ast.Span) {
	numeric := arithmeticOperators[op] || bitwiseOperators[op] && a.infersAsPsalm()
	if !a.enabled.has(NonNumericOperand) || !numeric || op == token.Plus && a.anyOf(l, isArray) && a.anyOf(r, isArray) {
		return
	}
	a.numericOperand(op, l, at)
	if a.infersAsPsalm() && a.allOf(l, holdsNothing) {
		return
	}
	a.numericOperand(op, r, at)
}

func holdsNothing(t types.Type) bool { return isNull(t) || isFalseAtom(t) }

var arithmeticOperators = map[token.Kind]bool{token.Plus: true, token.Minus: true, token.Asterisk: true, token.Slash: true, token.Percent: true, token.Pow: true}

func (a *Analyzer) numericOperand(op token.Kind, t types.Type, at ast.Span) {
	if t.IsNil() || !a.reports(codes(NonNumericOperand)) || isUnknown(t) || t.Kind() == types.KindNever || a.anyOf(t, notConvertible) {
		return
	}
	if a.misfits(a.checkedPart(t, numericOperandAtom), numericOperandAtom) {
		a.reportWith(described(NonNumericOperand, at, t), []any{fmt.Sprintf(msgNonNumeric, op.Text(), t.Describe())})
	}
}

func numericOperandAtom(t types.Type) bool { return isNumber(t) || numericString(t) }

func notConvertible(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindBool, types.KindTrue, types.KindFalse:
		return false
	case types.KindTemplate:
		return t.Bound().IsNil() || notConvertible(t.Bound())
	}
	return !numericOperandAtom(t)
}

func (a *Analyzer) steppedOperand(op token.Kind, t types.Type, at ast.Span) {
	if op == token.Increment && a.allOf(t, stringLike) {
		return
	}
	a.numericOperand(op, t, at)
}

func (a *Analyzer) staticCalledOn(m ast.MethodCall, d declared) {
	name, _ := codex.MemberName(m.Name(), a.src.Text)
	if strings.EqualFold(name, token.TextConstructor) {
		a.breach(ExplicitConstructorCall, m.Span(), msgConstructorCall)
	}
	if look, ok := a.reachedMethod(d); ok && look.Member().Flags()&symbols.Static != 0 {
		a.breach(DynamicStaticMethodCall, m.Span(), msgDynamicStaticCall, look.Declaring().Name(), d.name)
	}
}

func (a *Analyzer) reachedMethod(d declared) (codex.Lookup, bool) {
	if d.ok || d.class == (codex.Class{}) || !a.enabled.has(DynamicStaticMethodCall) {
		return d.look, d.ok
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.mixins(d.class, d.receiver, a.typeBuf)
	for _, mixin := range a.typeBuf[mark:] {
		if class, ok := calledClass(mixin); ok {
			if k, ok := a.classNamed(class); ok {
				if look, ok := k.Method(d.name); ok {
					return look, true
				}
			}
		}
	}
	return codex.Lookup{}, false
}

func (a *Analyzer) constructorCalledStatically(c ast.StaticCall, name string, target classTarget) {
	if !strings.EqualFold(name, token.TextConstructor) || !a.enabled.has(ExplicitConstructorCall) || a.inConstructor() && a.namesParent(target) {
		return
	}
	a.breach(ExplicitConstructorCall, c.Span(), msgConstructorCall)
}

func (a *Analyzer) inConstructor() bool {
	if !a.fn.inClass {
		return false
	}
	if strings.EqualFold(a.fn.subject.name, token.TextConstructor) {
		return true
	}
	return a.traitScope()
}

func (a *Analyzer) namesParent(target classTarget) bool {
	if target.dynamic || target.class == (codex.Class{}) {
		return false
	}
	return !strings.EqualFold(target.class.Name(), a.fn.class.Name()) && a.fn.class.Extends(target.class.Name())
}

func (a *Analyzer) parentConstructed(k codex.Class, method ast.Method) {
	if !a.enabled.has(MissingParentConstructorCall) || k.Decl().Kind() == symbols.Interface || method.Body().IsNil() || a.inTrait() {
		return
	}
	parent, ok := a.parentConstructor(k)
	if ok && !a.callsParentConstructor(method.Body().Stmts()) {
		a.breach(MissingParentConstructorCall, method.Span(), msgMissingParentCall, k.Name(), parent)
	}
}

func (a *Analyzer) parentConstructor(k codex.Class) (string, bool) {
	for anc := range k.Ancestors() {
		if anc.Kind() != symbols.Class {
			continue
		}
		p, ok := a.classNamed(anc.Name())
		if !ok {
			continue
		}
		look, ok := p.Method(token.TextConstructor)
		if ok && strings.EqualFold(look.Declaring().Name(), p.Name()) && look.Member().Flags()&symbols.Abstract == 0 && look.Visibility() != symbols.Private && look.Member().Doc()&codex.Deprecated == 0 {
			return p.Name(), true
		}
	}
	return token.TextNone, false
}

func (a *Analyzer) callsParentConstructor(stmts ast.Nodes[ast.Stmt]) bool {
	for _, st := range stmts.All() {
		if a.constructsParent(st) {
			return true
		}
	}
	return false
}

func (a *Analyzer) constructsParent(st ast.Stmt) bool {
	switch st.Kind() {
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](st).Expr()
		if u, ok := ast.As[ast.Unary](e); ok && u.Op() == token.At {
			e = u.Operand()
		}
		c, ok := ast.As[ast.StaticCall](e)
		if !ok {
			return false
		}
		name, _ := codex.MemberName(c.Name(), a.src.Text)
		return name == token.TextConstructor && c.Class().Span().Text(a.src.Text) == token.TextParent
	case ast.KindBlock:
		return a.callsParentConstructor(ast.Narrow[ast.Block](st).Stmts())
	case ast.KindIf:
		return a.constructsParent(ast.Narrow[ast.If](st).Then())
	case ast.KindWhile:
		return a.constructsParent(ast.Narrow[ast.While](st).Body())
	case ast.KindDoWhile:
		return a.constructsParent(ast.Narrow[ast.DoWhile](st).Body())
	case ast.KindFor:
		return a.constructsParent(ast.Narrow[ast.For](st).Body())
	case ast.KindForeach:
		return a.constructsParent(ast.Narrow[ast.Foreach](st).Body())
	case ast.KindTry:
		return a.callsParentConstructor(ast.Narrow[ast.Try](st).Body().Stmts())
	}
	return false
}

func (a *Analyzer) looseCall(fn codex.Member, params []parameter, args []argument, at ast.Span) {
	if !a.enabled.has(LooseFunctionCall) {
		return
	}
	name := strings.ToLower(fn.Name())
	if name == functionArrayFilter {
		a.looseFilter(params, args, at)
		return
	}
	position, strict := strictArguments[name]
	if !strict || name == functionArrayKeys && len(args) < 2 {
		return
	}
	given, ok := argumentAt(params, args, position)
	if !ok || given.typ.Kind() != types.KindTrue {
		a.breach(LooseFunctionCall, at, msgLooseArgument, name, position+1)
	}
}

func argumentAt(params []parameter, args []argument, i int) (argument, bool) {
	for j, arg := range args {
		if arg.name == token.TextNone && j == i || arg.name != token.TextNone && i < len(params) && arg.name == params[i].name {
			return arg, true
		}
	}
	return argument{}, false
}

func (a *Analyzer) looseFilter(params []parameter, args []argument, at ast.Span) {
	if len(args) == 0 {
		return
	}
	if callback, ok := argumentAt(params, args, 1); ok {
		if a.allOf(callback.typ, isNull) || a.strict&StrictNulls != 0 && a.anyOf(callback.typ, isNull) {
			a.breach(LooseFunctionCall, at, msgLooseFilter)
		}
		return
	}
	if _, item := a.keyValue(args[0].typ); !a.filterable(item) {
		a.breach(LooseFunctionCall, at, msgLooseFilter)
	}
}

func (a *Analyzer) filterable(item types.Type) bool {
	if !item.IsUnion() {
		return !item.IsNil() && (isBoolean(item) || isArray(item))
	}
	truthy, falsy := false, false
	for atom := range item.Atoms() {
		switch types.Truthiness(atom) {
		case types.AlwaysTruthy:
			truthy = true
		case types.AlwaysFalsy:
			falsy = true
		default:
			return false
		}
	}
	return truthy && falsy
}

func (a *Analyzer) implicitArray(as ast.Assign, s *scope) {
	if as.Target().Kind() != ast.KindArrayDimFetch || !a.enabled.has(ImplicitArrayCreation) || s.extracted() {
		return
	}
	v, ok := dimRoot(as.Target())
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	if held, known := s.get(name); (!known || held.maybe) && !superglobals[name] && name != token.TextThis {
		a.breach(ImplicitArrayCreation, as.Span(), msgImplicitArray, name)
	}
}

func (a *Analyzer) caseMatches(subject, value types.Type, at ast.Span) {
	a.comparedRuns(subject, value, at)
	a.provenComparison(token.IsEqual, subject, value, at)
	if subject.IsNil() || value.IsNil() || !a.enabled.has(SwitchTypeMismatch) {
		return
	}
	if !a.unrelated(subject, value) {
		return
	}
	format := msgSwitchTypeMismatch
	if a.looseRelation(subject, value) != types.AlwaysFalsy {
		format = msgSwitchConverted
	}
	a.breach(SwitchTypeMismatch, at, format, value.Describe(), subject.Describe())
}

type forbiddenChecking struct{}

func (forbiddenChecking) Callees() []Callee {
	return []Callee{{Name: functionShellExec}, {Name: functionVarDump}}
}

func (forbiddenChecking) CheckCall(c Call) { c.Report(ForbiddenFunction, WholeCall, c.Callee.Name) }
