package syntax

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
)

const (
	functionInArray = "in_array"
	thisVariable    = variableSigil + token.TextThis
)

type callee uint8

const (
	resolvedAtRuntime callee = iota
	maybeResolvedWhenCompiled
)

type landing struct {
	span     ast.Span
	presence presence
}

func (c *collector) landed(e ast.Expr, evaluated []ast.Span) []landing {
	spans := c.landings(e, evaluated)
	slices.SortStableFunc(spans, func(a, b ast.Span) int { return cfg.CompareLines(c.index.line(a.Start), c.index.line(b.Start)) })
	spans = slices.CompactFunc(spans, func(a, b ast.Span) bool { return c.index.lineRange(a) == c.index.lineRange(b) })
	reached := emitted
	if len(spans) > 1 {
		reached = conditional
	}
	landed := make([]landing, len(spans))
	for index, span := range spans {
		landed[index] = landing{span: span, presence: reached}
	}
	return landed
}

func everywhere(spans ...ast.Span) []landing {
	landed := make([]landing, len(spans))
	for index, span := range spans {
		landed[index] = landing{span: span, presence: emitted}
	}
	return landed
}

func at(offset uint32) []ast.Span {
	return []ast.Span{{Start: offset, End: offset}}
}

func leading(e ast.Expr) uint32 {
	switch e.Kind() {
	case ast.KindArray:
		if items := ast.Narrow[ast.Array](e).Items(); items.Len() > 0 {
			return leading(items.At(0).Value())
		}
	case ast.KindInterpolatedString:
		if parts := ast.Narrow[ast.InterpolatedString](e).Parts(); parts.Len() > 0 {
			return parts.At(0).Span().Start
		}
	case ast.KindMatch:
		return leading(ast.Narrow[ast.Match](e).Subject())
	case ast.KindBinary:
		return leading(ast.Narrow[ast.Binary](e).Left())
	case ast.KindTernary:
		return leading(ast.Narrow[ast.Ternary](e).Cond())
	case ast.KindUnary:
		return leading(ast.Narrow[ast.Unary](e).Operand())
	case ast.KindCast:
		return leading(ast.Narrow[ast.Cast](e).Operand())
	}
	return e.Span().Start
}

func foldsOperands(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindArray, ast.KindArrayItem, ast.KindTernary, ast.KindArrayDimFetch, ast.KindPropertyFetch, ast.KindClassConstFetch, ast.KindCast, ast.KindNew, ast.KindArgList, ast.KindArg:
		return true
	case ast.KindBinary:
		return ast.Narrow[ast.Binary](n).Op() != token.Pipe
	case ast.KindUnary:
		op := ast.Narrow[ast.Unary](n).Op()
		return op == token.Bang || isArithmeticSign(op)
	}
	return false
}

func entering(n ast.Node, evaluated []ast.Span) []ast.Span {
	if !foldsOperands(n) {
		return nil
	}
	if array, isArray := ast.As[ast.Array](n); isArray && len(evaluated) == 0 {
		return at(leading(array.Expr()))
	}
	return evaluated
}

func (c *collector) landings(e ast.Expr, evaluated []ast.Span) []ast.Span {
	inner := entering(e.Node(), evaluated)
	if e.Kind() == ast.KindArray {
		evaluated = inner
	}
	unfolded := c.unfoldedLandings(e, inner)
	if e.Kind() != ast.KindLiteral && len(evaluated) > 0 && c.folds(e).possible() {
		return slices.Concat(evaluated, unfolded)
	}
	return unfolded
}

//nolint:gocyclo
func (c *collector) unfoldedLandings(e ast.Expr, evaluated []ast.Span) []ast.Span {
	next := func(operand ast.Expr) []ast.Span { return c.landings(operand, evaluated) }
	switch e.Kind() {
	case ast.KindLiteral, ast.KindConstFetch, ast.KindMagicConst, ast.KindVariable, ast.KindIdentifierExpr:
		return at(e.Span().Start)
	case ast.KindVariableVariable:
		return next(ast.Narrow[ast.VariableVariable](e).Name())
	case ast.KindInterpolatedString:
		if parts := ast.Narrow[ast.InterpolatedString](e).Parts(); parts.Len() > 0 {
			return next(parts.At(parts.Len() - 1))
		}
	case ast.KindBinary:
		return c.binaryLandings(ast.Narrow[ast.Binary](e), evaluated)
	case ast.KindUnary:
		return next(ast.Narrow[ast.Unary](e).Operand())
	case ast.KindPostfix:
		return next(ast.Narrow[ast.Postfix](e).Operand())
	case ast.KindCast:
		return next(ast.Narrow[ast.Cast](e).Operand())
	case ast.KindPrint:
		return next(ast.Narrow[ast.Print](e).Operand())
	case ast.KindInclude:
		return next(ast.Narrow[ast.Include](e).Operand())
	case ast.KindEmpty:
		return next(ast.Narrow[ast.Empty](e).Operand())
	case ast.KindIsset:
		if values := ast.Narrow[ast.Isset](e).Vars(); values.Len() > 0 {
			return next(values.At(values.Len() - 1))
		}
	case ast.KindInstanceOf:
		check := ast.Narrow[ast.InstanceOf](e)
		if check.Class().Kind() == ast.KindConstFetch {
			return next(check.Operand())
		}
		return next(check.Class())
	case ast.KindAssign:
		return c.assignmentLandings(ast.Narrow[ast.Assign](e), evaluated)
	case ast.KindTernary:
		return next(ast.Narrow[ast.Ternary](e).Else())
	case ast.KindPropertyFetch:
		return next(ast.Narrow[ast.PropertyFetch](e).Name())
	case ast.KindStaticPropertyFetch:
		return next(ast.Narrow[ast.StaticPropertyFetch](e).Name())
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		if fetch.Dim().IsNil() {
			return next(fetch.Array())
		}
		return next(fetch.Dim())
	case ast.KindClassConstFetch:
		fetch := ast.Narrow[ast.ClassConstFetch](e)
		return append(at(fetch.Span().Start), next(fetch.Name())...)
	case ast.KindArray:
		return c.arrayLandings(ast.Narrow[ast.Array](e), evaluated)
	case ast.KindMatch:
		if arms := ast.Narrow[ast.Match](e).Arms(); arms.Len() > 0 {
			return next(arms.At(arms.Len() - 1).Body())
		}
	case ast.KindClosure:
		return at(e.Span().End - 1)
	case ast.KindArrowFunction:
		return append(at(e.Span().End-1), at(nextToken(c.src, e.Span().End))...)
	case ast.KindCall:
		return c.callLandings(ast.Narrow[ast.Call](e), evaluated)
	case ast.KindMethodCall:
		return c.methodCallLandings(ast.Narrow[ast.MethodCall](e), evaluated)
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		return c.argumentLandings(call.Args(), next(call.Name()), maybeResolvedWhenCompiled)
	case ast.KindNew:
		instantiation := ast.Narrow[ast.New](e)
		if instantiation.Anonymous().IsNil() {
			return c.argumentLandings(instantiation.Args(), next(instantiation.Class()), resolvedAtRuntime)
		}
	}
	return []ast.Span{e.Span()}
}

func (c *collector) binaryLandings(binary ast.Binary, evaluated []ast.Span) []ast.Span {
	if binary.Op() == token.Pipe {
		return []ast.Span{binary.Span()}
	}
	right := c.landings(binary.Right(), evaluated)
	if _, class, short := shortCircuit(binary.Op()); short && class == shortCircuitSite && c.folds(binary.Left()).skips(binary.Op()) {
		return append(right, c.landings(binary.Left(), evaluated)...)
	}
	return right
}

func (c *collector) assignmentLandings(assignment ast.Assign, evaluated []ast.Span) []ast.Span {
	target := assignment.Target()
	switch {
	case isDestructuring(target):
		return []ast.Span{assignment.Span()}
	case assignment.Op() == token.Equals && !assignment.ByRef() && target.Kind() == ast.KindVariable:
		return at(target.Span().Start)
	}
	return c.landings(assignment.Value(), evaluated)
}

func (c *collector) arrayLandings(array ast.Array, evaluated []ast.Span) []ast.Span {
	items := array.Items()
	if items.Len() == 0 {
		return []ast.Span{array.Span()}
	}
	return c.landings(items.At(items.Len()-1).Value(), evaluated)
}

func (c *collector) callLandings(call ast.Call, evaluated []ast.Span) []ast.Span {
	name := c.landings(call.Callee(), evaluated)
	if call.Callee().Kind() != ast.KindConstFetch {
		return c.argumentLandings(call.Args(), name, resolvedAtRuntime)
	}
	landings := c.argumentLandings(call.Args(), name, maybeResolvedWhenCompiled)
	if c.searchesConstantArray(call) {
		return append(landings, c.landings(call.Args().Args().At(0).Value(), nil)...)
	}
	return landings
}

func (c *collector) searchesConstantArray(call ast.Call) bool {
	if !c.callsBuiltin(call, functionInArray) {
		return false
	}
	args := call.Args().Args()
	return args.Len() > 1 && args.At(1).Value().Kind() == ast.KindArray && c.folds(args.At(1).Value()).possible()
}

func (c *collector) methodCallLandings(call ast.MethodCall, evaluated []ast.Span) []ast.Span {
	resolved := resolvedAtRuntime
	if object, isVariable := ast.As[ast.Variable](call.Object()); isVariable && object.Span().Text(c.src) == thisVariable {
		resolved = maybeResolvedWhenCompiled
	}
	return c.argumentLandings(call.Args(), c.landings(call.Name(), evaluated), resolved)
}

func (c *collector) argumentLandings(args ast.ArgList, name []ast.Span, resolved callee) []ast.Span {
	if args.IsNil() || args.CreatesClosure() || args.Args().Len() == 0 {
		return name
	}
	list := args.Args()
	last := list.At(list.Len() - 1)
	if last.Unpack() || last.Value().Kind() != ast.KindVariable {
		return c.landings(last.Value(), nil)
	}
	first := list.At(0)
	opening := leading(first.Value())
	if named := first.Name(); !named.IsNil() {
		opening = named.Span().Start
	}
	if resolved == resolvedAtRuntime {
		return at(opening)
	}
	return append(at(opening), at(last.Value().Span().Start)...)
}
