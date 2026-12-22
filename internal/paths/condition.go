package paths

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

const (
	subjectFormat  = "%s#%d"
	questionFormat = "%s %s"
	orderingFormat = "%s %s %s"
	leftOperand    = "left"
	rightOperand   = "right"
	intText        = "int:"
	stringText     = "string:"
	emptyArray     = "array:"
	zeroString     = "0"
	numericStart   = " \t\n\r\v\f0123456789+-."
	decimalBase    = 10
)

var typeChecks = map[string]class{
	"is_null":     classNull,
	"is_bool":     anyBool,
	"is_int":      anyInt,
	"is_integer":  anyInt,
	"is_long":     anyInt,
	"is_float":    anyFloat,
	"is_double":   anyFloat,
	"is_string":   anyString,
	"is_array":    anyArray,
	"is_object":   classObject,
	"is_scalar":   anyBool | anyInt | anyFloat | anyString,
	"is_resource": classResource,
}

var namedClasses = map[string]class{
	token.TextNull:     classNull,
	token.TextFalse:    classFalse,
	token.TextTrue:     classTrue,
	token.TextBool:     anyBool,
	token.TextInt:      anyInt,
	token.TextFloat:    anyFloat,
	token.TextString:   anyString,
	token.TextArray:    anyArray,
	token.TextObject:   classObject,
	token.TextIterable: anyArray | classObject,
	token.TextCallable: anyArray | anyString | classObject,
	token.TextMixed:    anyClass,
}

var booleanOperators = map[token.Kind]bool{
	token.BooleanAnd: true, token.And: true, token.BooleanOr: true, token.Or: true, token.Xor: true,
	token.IsIdentical: true, token.IsNotIdentical: true, token.IsEqual: true, token.IsNotEqual: true,
	token.LessThan: true, token.IsSmallerOrEqual: true, token.GreaterThan: true, token.IsGreaterOrEqual: true,
}

var castClasses = map[token.Kind]class{
	token.IntCast: anyInt, token.FloatCast: anyFloat, token.StringCast: anyString, token.ArrayCast: anyArray, token.ObjectCast: classObject,
}

var truthTest = classTest{yes: truthy, no: falsy}

type conditions struct {
	scope    *scope
	subjects map[string]int
	initial  subjects
	known    map[ast.NodeID]*condition
	next     int
}

func newConditions(s *scope) *conditions {
	return &conditions{scope: s, subjects: map[string]int{}, known: map[ast.NodeID]*condition{}}
}

func (c *conditions) node(op operator, left, right *condition) *condition {
	c.next++
	return &condition{id: c.next, op: op, left: left, right: right}
}

func (c *conditions) check(subject int, asked test) *condition {
	made := c.node(tested, nil, nil)
	made.subject, made.test = subject, asked
	return made
}

func (c *conditions) declared(t ast.Type) class {
	switch t.Kind() {
	case ast.KindNamedType:
		name := strings.ToLower(ast.Narrow[ast.NamedType](t).Name().Span().Text(c.scope.file.src))
		if known, builtin := namedClasses[name]; builtin {
			return known
		}
		return classObject
	case ast.KindNullableType:
		return classNull | c.declared(ast.Narrow[ast.NullableType](t).Inner())
	case ast.KindUnionType:
		var union class
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			union |= c.declared(member)
		}
		return union
	case ast.KindIntersectionType:
		return classObject
	}
	return anyClass
}

func (c *conditions) start(name string, segment int) value {
	if given, settled := c.scope.given(name, segment); settled {
		return c.result(given)
	}
	if segment > 0 {
		return value{classes: anyClass}
	}
	return value{classes: c.accepted(name)}
}

func (c *conditions) accepted(name string) class {
	param, isParam := c.scope.params[name]
	if !isParam || param.Variadic() || param.Type().IsNil() {
		return anyClass
	}
	classes := c.declared(param.Type())
	if byDefault := param.Default(); !byDefault.IsNil() {
		if found, isLiteral := c.literal(byDefault); isLiteral && found.class == classNull {
			classes |= classNull
		}
	}
	return classes
}

func (c *conditions) subject(e ast.Expr) (int, bool) {
	at := e.Span().Start
	if assign, plain := plainAssign(e); plain {
		e, at = assign.Target(), assign.Span().End
	}
	variable, isVariable := ast.As[ast.Variable](e)
	if !isVariable {
		return 0, false
	}
	name := c.scope.name(variable)
	segment, stable := c.scope.segment(name, at)
	if !stable {
		return 0, false
	}
	return c.at(name, segment), true
}

func (c *conditions) at(name string, segment int) int {
	key := fmt.Sprintf(subjectFormat, name, segment)
	known, found := c.subjects[key]
	if !found {
		known = len(c.initial)
		c.subjects[key] = known
		c.initial = append(c.initial, value{})
		c.initial[known] = c.start(name, segment)
	}
	return known
}

func (c *conditions) literal(e ast.Expr) (literal, bool) {
	src := c.scope.file.src
	switch e.Kind() {
	case ast.KindConstFetch:
		name := strings.ToLower(strings.TrimPrefix(e.Span().Text(src), namespaceSeparator))
		if known := namedClasses[name]; known == classNull || known == classTrue || known == classFalse {
			return literal{class: known, text: name}, true
		}
		return literal{}, false
	case ast.KindArray:
		return literal{class: classEmptyArray, text: emptyArray}, ast.Narrow[ast.Array](e).Items().Len() == 0
	case ast.KindLiteral:
	case ast.KindUnary:
		if ast.Narrow[ast.Unary](e).Operand().Kind() != ast.KindLiteral {
			return literal{}, false
		}
	default:
		return literal{}, false
	}
	evaluator := consteval.New(src, nil, consteval.Options{})
	evaluated := evaluator.Eval(e)
	if number, isInt := evaluated.Int(); isInt {
		kind := classInt
		if number == 0 {
			kind = classZero
		}
		return literal{class: kind, text: intText + strconv.FormatInt(number, decimalBase)}, true
	}
	if text, isText := evaluated.Text(); isText {
		kind := classString
		switch text {
		case "":
			kind = classEmptyString
		case zeroString:
			kind = classStringZero
		}
		return literal{class: kind, text: stringText + text}, true
	}
	return literal{}, false
}

func (c *conditions) truthy(e ast.Expr) *condition {
	if known, found := c.known[e.ID()]; found {
		return known
	}
	made := c.make(e)
	c.known[e.ID()] = made
	return made
}

func (c *conditions) make(e ast.Expr) *condition {
	if subject, stable := c.subject(e); stable {
		read := c.check(subject, truthTest)
		if given, known := c.origin(e); known && c.boolean(given) {
			return c.node(recalled, c.truthy(given), read)
		}
		return read
	}
	switch e.Kind() {
	case ast.KindUnary:
		if unary := ast.Narrow[ast.Unary](e); unary.Op() == token.Bang {
			return c.node(not, c.truthy(unary.Operand()), nil)
		}
	case ast.KindBinary:
		return c.binary(ast.Narrow[ast.Binary](e))
	case ast.KindInstanceOf:
		return c.instanceOf(ast.Narrow[ast.InstanceOf](e))
	case ast.KindIsset:
		if vars := ast.Narrow[ast.Isset](e).Vars(); vars.Len() == 1 {
			return c.present(vars.At(0))
		}
	case ast.KindEmpty:
		return c.node(not, c.truthy(ast.Narrow[ast.Empty](e).Operand()), nil)
	case ast.KindCall:
		return c.call(ast.Narrow[ast.Call](e))
	}
	return c.node(opaque, nil, nil)
}

func (c *conditions) present(e ast.Expr) *condition {
	if subject, stable := c.subject(e); stable {
		return c.check(subject, classTest{yes: anyClass &^ classNull, no: classNull})
	}
	return c.node(opaque, nil, nil)
}

func (c *conditions) instanceOf(e ast.InstanceOf) *condition {
	subject, stable := c.subject(e.Operand())
	if !stable || e.Class().Kind() != ast.KindConstFetch {
		return c.node(opaque, nil, nil)
	}
	name := strings.ToLower(e.Class().Span().Text(c.scope.file.src))
	return c.check(subject, answerTest{question: fmt.Sprintf(questionFormat, token.TextInstanceOf, name), onlyWhenIs: classObject, onceTrue: true})
}

func (c *conditions) call(call ast.Call) *condition {
	name, named := c.scope.file.builtin(call)
	yes, isCheck := typeChecks[name]
	args := call.Args().Args()
	if !named || !isCheck || args.Len() != 1 || args.At(0).Unpack() || args.At(0).Placeholder() {
		return c.node(opaque, nil, nil)
	}
	subject, stable := c.subject(args.At(0).Value())
	if !stable {
		return c.node(opaque, nil, nil)
	}
	no := anyClass &^ yes
	if yes == classResource {
		no = anyClass
	}
	return c.check(subject, classTest{yes: yes, no: no})
}

func (c *conditions) binary(e ast.Binary) *condition {
	switch e.Op() {
	case token.BooleanAnd, token.And:
		return c.node(and, c.truthy(e.Left()), c.truthy(e.Right()))
	case token.BooleanOr, token.Or:
		return c.node(or, c.truthy(e.Left()), c.truthy(e.Right()))
	case token.IsIdentical, token.IsNotIdentical, token.IsEqual, token.IsNotEqual:
		return c.equality(e)
	case token.LessThan, token.IsSmallerOrEqual, token.GreaterThan, token.IsGreaterOrEqual:
		return c.ordering(e)
	}
	return c.node(opaque, nil, nil)
}

func (c *conditions) equality(e ast.Binary) *condition {
	subject, stable := c.subject(e.Left())
	other := e.Right()
	if !stable {
		subject, stable = c.subject(e.Right())
		other = e.Left()
	}
	if !stable {
		return c.node(opaque, nil, nil)
	}
	how := loose
	if e.Op() == token.IsIdentical || e.Op() == token.IsNotIdentical {
		how = strict
	}
	made := c.compares(subject, other, how)
	if made == nil {
		return c.node(opaque, nil, nil)
	}
	if e.Op() == token.IsNotIdentical || e.Op() == token.IsNotEqual {
		return c.node(not, made, nil)
	}
	return made
}

func (c *conditions) compares(subject int, other ast.Expr, how comparison) *condition {
	text := other.Span().Text(c.scope.file.src)
	found, isLiteral := c.literal(other)
	switch {
	case how == strict && isLiteral:
		return c.check(subject, literalTest{literals: []literal{found}})
	case how == strict && (other.Kind() == ast.KindConstFetch || other.Kind() == ast.KindClassConstFetch && ast.Narrow[ast.ClassConstFetch](other).Class().Kind() == ast.KindConstFetch):
		return c.check(subject, answerTest{question: fmt.Sprintf(questionFormat, token.TextIsIdentical, text), unstable: anyArray})
	case how == loose && isLiteral:
		return c.check(subject, equals(found))
	}
	return nil
}

func equals(l literal) test {
	switch l.class {
	case classTrue:
		return truthTest
	case classFalse:
		return classTest{yes: truthTest.no, no: truthTest.yes}
	case classNull:
		return classTest{yes: falsy &^ classStringZero, no: truthy | classStringZero}
	}
	return looseTest{literal: l, alike: alike(l), answer: answerTest{question: fmt.Sprintf(questionFormat, token.TextIsEqual, l.text), unstable: classObject}}
}

func alike(l literal) class {
	switch l.class {
	case classInt:
		return anyInt | classNull
	case classZero:
		return anyInt
	case classEmptyString:
		return anyInt | anyString
	case classString:
		if !strings.ContainsRune(numericStart, rune(strings.TrimPrefix(l.text, stringText)[0])) {
			return anyInt | anyString | classNull
		}
	}
	return 0
}

func (c *conditions) ordering(e ast.Binary) *condition {
	made := c.compared(e.Left(), e.Op(), e.Right(), rightOperand)
	if made == nil {
		made = c.compared(e.Right(), e.Op(), e.Left(), leftOperand)
	}
	if made == nil {
		return c.node(opaque, nil, nil)
	}
	return made
}

func (c *conditions) compared(operand ast.Expr, op token.Kind, other ast.Expr, side string) *condition {
	found, isLiteral := c.literal(other)
	if !isLiteral {
		return nil
	}
	subject, stable := c.subject(operand)
	if !stable {
		return nil
	}
	return c.check(subject, answerTest{question: fmt.Sprintf(orderingFormat, op, side, found.text), unstable: classObject})
}

func (c *conditions) arm(match ast.Match, arm int) []assertion {
	subject, stable := c.subject(match.Subject())
	if !stable || arm >= 0 && !c.numbersEveryArm(match) {
		return nil
	}
	if arm >= 0 {
		if conds := match.Arms().At(arm).Conds(); conds.Len() > 0 {
			return []assertion{{condition: c.check(subject, literalTest{literals: c.literals(conds)}), value: true}}
		}
	}
	return []assertion{{condition: c.check(subject, literalTest{literals: c.armLiterals(match)}), value: false}}
}

func (c *conditions) armLiterals(match ast.Match) []literal {
	var found []literal
	for _, arm := range match.Arms().All() {
		found = append(found, c.literals(arm.Conds())...)
	}
	return found
}

func (c *conditions) numbersEveryArm(match ast.Match) bool {
	distinct := map[string]bool{}
	conds := 0
	for _, arm := range match.Arms().All() {
		conds += arm.Conds().Len()
		for _, l := range c.literals(arm.Conds()) {
			distinct[l.text] = true
		}
	}
	return len(distinct) == conds
}

func (c *conditions) literals(conds ast.Nodes[ast.Expr]) []literal {
	found := make([]literal, 0, conds.Len())
	for _, cond := range conds.All() {
		if l, isLiteral := c.literal(cond); isLiteral {
			found = append(found, l)
		}
	}
	return found
}

func (c *conditions) origin(e ast.Expr) (ast.Expr, bool) {
	if assign, plain := plainAssign(e); plain {
		return assign.Value(), true
	}
	variable, isVariable := ast.As[ast.Variable](e)
	if !isVariable {
		return ast.Expr{}, false
	}
	name := c.scope.name(variable)
	segment, _ := c.scope.segment(name, e.Span().Start)
	return c.scope.given(name, segment)
}

func (c *conditions) boolean(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindInstanceOf, ast.KindIsset, ast.KindEmpty:
		return true
	case ast.KindUnary:
		return ast.Narrow[ast.Unary](e).Op() == token.Bang
	case ast.KindBinary:
		return booleanOperators[ast.Narrow[ast.Binary](e).Op()]
	case ast.KindCast:
		return ast.Narrow[ast.Cast](e).Token() == token.BoolCast
	case ast.KindCall:
		name, named := c.scope.file.builtin(ast.Narrow[ast.Call](e))
		_, isCheck := typeChecks[name]
		return named && isCheck
	case ast.KindAssign:
		assign, plain := plainAssign(e)
		return plain && c.boolean(assign.Value())
	}
	return false
}

func (c *conditions) result(e ast.Expr) value {
	if assign, plain := plainAssign(e); plain {
		return c.result(assign.Value())
	}
	if found, isLiteral := c.literal(e); isLiteral {
		return value{classes: found.class, only: []string{found.text}}
	}
	if c.boolean(e) {
		return value{classes: anyBool}
	}
	switch e.Kind() {
	case ast.KindNew, ast.KindClosure, ast.KindArrowFunction:
		return value{classes: classObject}
	case ast.KindInterpolatedString:
		return value{classes: anyString}
	case ast.KindArray:
		return value{classes: anyArray}
	case ast.KindCast:
		if classes, known := castClasses[ast.Narrow[ast.Cast](e).Token()]; known {
			return value{classes: classes}
		}
	}
	return value{classes: anyClass}
}
