package consteval

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

type compiler struct {
	src   string
	names *names.Table
	self  string
	code  *code
}

type mark struct{ ops, kids, entries, values, constants, variables, keys int }

func (c compiler) mark() mark {
	return mark{
		len(c.code.ops), len(c.code.kids), len(c.code.entries), len(c.code.values),
		len(c.code.constants), len(c.code.variables), len(c.code.keys),
	}
}

func (c compiler) truncate(m mark) {
	clear(c.code.values[m.values:])
	clear(c.code.constants[m.constants:])
	clear(c.code.variables[m.variables:])
	c.code.ops, c.code.kids, c.code.entries = c.code.ops[:m.ops], c.code.kids[:m.kids], c.code.entries[:m.entries]
	c.code.values, c.code.constants, c.code.keys = c.code.values[:m.values], c.code.constants[:m.constants], c.code.keys[:m.keys]
	c.code.variables = c.code.variables[:m.variables]
}

func (c compiler) variable(name string) int32 {
	c.code.variables = append(c.code.variables, name)
	return int32(len(c.code.variables) - 1)
}

func (c compiler) emit(o op) int32 {
	c.code.ops = append(c.code.ops, o)
	return int32(len(c.code.ops) - 1)
}

func (c compiler) constant(v Value) int32 {
	c.code.values = append(c.code.values, v)
	return c.emit(op{kind: opConst, a: int32(len(c.code.values) - 1)})
}

func (c compiler) unknown() int32 { return c.constant(UnknownValue()) }

func (c compiler) isConst(i int32) bool { return i == noOp || c.code.ops[i].kind == opConst }

func (c compiler) foldIf(pure bool, start mark, i int32) int32 {
	if !pure {
		return i
	}
	m := machine{limit: arrayLimit(c.src)}
	v := m.eval(c.code, i)
	if m.undecided {
		return i
	}
	c.truncate(start)
	return c.constant(v)
}

func (c compiler) push(i int32) { c.code.stack = append(c.code.stack, i) }

func (c compiler) pushedConst(base int) bool {
	for _, k := range c.code.stack[base:] {
		if !c.isConst(k) {
			return false
		}
	}
	return true
}

func (c compiler) pop(base int) (from, n int32) {
	from = int32(len(c.code.kids))
	c.code.kids = append(c.code.kids, c.code.stack[base:]...)
	n = int32(len(c.code.stack) - base)
	c.code.stack = c.code.stack[:base]
	return from, n
}

func (c compiler) compile(x ast.Expr) int32 {
	if x.IsNil() {
		return c.unknown()
	}
	switch x.Kind() {
	case ast.KindLiteral:
		return c.constant(literal(ast.Narrow[ast.Literal](x), c.src))
	case ast.KindInterpolatedString:
		return c.interpolated(ast.Narrow[ast.InterpolatedString](x))
	case ast.KindMagicConst:
		return c.magic(ast.Narrow[ast.MagicConst](x))
	case ast.KindConstFetch:
		return c.constFetch(ast.Narrow[ast.ConstFetch](x))
	case ast.KindClassConstFetch:
		return c.classConstant(ast.Narrow[ast.ClassConstFetch](x))
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](x)
		return c.ofThis(MemberProperty, fetch.Object(), fetch.Name(), ast.ArgList{})
	case ast.KindStaticPropertyFetch:
		return c.staticProperty(ast.Narrow[ast.StaticPropertyFetch](x))
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](x)
		return c.ofThis(MemberMethod, call.Object(), call.Name(), call.Args())
	case ast.KindArray:
		return c.array(ast.Narrow[ast.Array](x))
	case ast.KindVariable:
		return c.emit(op{kind: opVariable, a: c.variable(ast.VariableName(c.src, ast.Narrow[ast.Variable](x)))})
	case ast.KindArrayDimFetch:
		return c.dim(ast.Narrow[ast.ArrayDimFetch](x))
	case ast.KindAssign:
		return c.assign(ast.Narrow[ast.Assign](x))
	case ast.KindBinary:
		return c.binary(ast.Narrow[ast.Binary](x))
	case ast.KindUnary:
		return c.unary(ast.Narrow[ast.Unary](x))
	case ast.KindCast:
		return c.cast(ast.Narrow[ast.Cast](x))
	case ast.KindTernary:
		return c.ternary(ast.Narrow[ast.Ternary](x))
	case ast.KindCall:
		return c.call(ast.Narrow[ast.Call](x))
	case ast.KindStaticCall:
		return c.staticCall(ast.Narrow[ast.StaticCall](x))
	case ast.KindMatch:
		return c.match(ast.Narrow[ast.Match](x))
	}
	return c.unknown()
}

func literal(lit ast.Literal, src string) Value {
	switch lit.Token() {
	case token.ConstantString:
		if s, ok := ast.StringValue(lit.Expr(), src); ok {
			return StringValue(s)
		}
	case token.IntegerLiteral:
		digits := literalDigits(lit, src)
		if n, err := strconv.ParseInt(digits, anyBase, floatBits); err == nil {
			return IntValue(n)
		}
		if whole, ok := new(big.Int).SetString(digits, anyBase); ok {
			f, _ := new(big.Float).SetInt(whole).Float64()
			return FloatValue(f)
		}
	case token.FloatLiteral:
		if f, err := strconv.ParseFloat(literalDigits(lit, src), floatBits); err == nil {
			return FloatValue(f)
		}
	case token.Identifier:
		return StringValue(lit.Span().Text(src))
	case token.NumString:
		offset := lit.Span().Text(src)
		if n, ok := canonicalInt(offset); ok {
			return IntValue(n)
		}
		return StringValue(offset)
	}
	return UnknownValue()
}

func literalDigits(lit ast.Literal, src string) string {
	return strings.ReplaceAll(lit.Span().Text(src), string(rune(token.CharUnderscore)), token.TextNone)
}

func (c compiler) interpolated(s ast.InterpolatedString) int32 {
	switch s.Token() {
	case token.DoubleQuote:
	case token.StartHeredoc:
		if text, ok := lexer.UnquoteHeredoc(s.Span().Text(c.src)); ok {
			return c.constant(StringValue(text))
		}
		return c.unknown()
	default:
		return c.unknown()
	}
	start, base := c.mark(), len(c.code.stack)
	for _, part := range s.Parts().All() {
		if part.Kind() != ast.KindStringPart {
			c.push(c.compile(part))
			continue
		}
		text, ok := lexer.Unquote(doubleQuote + part.Span().Text(c.src) + doubleQuote)
		if !ok {
			c.code.stack = c.code.stack[:base]
			c.truncate(start)
			return c.unknown()
		}
		c.push(c.constant(StringValue(text)))
	}
	pure := c.pushedConst(base)
	from, n := c.pop(base)
	return c.foldIf(pure, start, c.emit(op{kind: opInterpolated, a: from, b: n}))
}

func (c compiler) magic(m ast.MagicConst) int32 {
	switch m.Token() {
	case token.DirConst:
		return c.emit(op{kind: opDir})
	case token.FileConst:
		return c.emit(op{kind: opFile})
	case token.NamespaceConst:
		return c.constant(StringValue(c.names.Namespace(m.Span().Start)))
	}
	return c.unknown()
}

func (c compiler) constFetch(fetch ast.ConstFetch) int32 {
	r := resolvedName(c.names, c.src, fetch.Name())
	if v, ok := knownConstant(r.Effective()); ok {
		return c.constant(v)
	}
	c.code.constants = append(c.code.constants, r)
	return c.emit(op{kind: opConstant, a: int32(len(c.code.constants) - 1)})
}

func (c compiler) array(a ast.Array) int32 {
	if a.Unclosed() {
		return c.unknown()
	}
	start, base := c.mark(), len(c.code.pending)
	for _, item := range a.Items().All() {
		if item.IsNil() {
			continue
		}
		if item.ByRef() {
			return c.discardPending(base)
		}
		e := pendingEntry{key: noOp, value: c.compile(item.Value()), slot: noSlot, unpack: item.Unpack()}
		if !e.unpack && !item.Key().IsNil() {
			e.key, e.constKey, e.keyed = c.compileKey(item.Key())
		}
		c.code.pending = append(c.code.pending, e)
	}
	pending := c.code.pending[base:]
	defer func() {
		clear(pending)
		c.code.pending = c.code.pending[:base]
	}()
	pure, laid := true, true
	for _, e := range pending {
		pure = pure && c.isConst(e.key) && c.isConst(e.value)
		laid = laid && !e.unpack && e.key == noOp
	}
	if laid && !pure {
		if i, ok := c.layout(pending); ok {
			return i
		}
	}
	from, n := int32(len(c.code.entries)), int32(len(pending))
	for _, e := range pending {
		if e.keyed {
			e.key = c.constant(e.constKey)
		}
		c.code.entries = append(c.code.entries, e.entry)
	}
	return c.foldIf(pure, start, c.emit(op{kind: opArray, a: from, b: n}))
}

func (c compiler) compileKey(x ast.Expr) (int32, Value, bool) {
	start := c.mark()
	key := c.compile(x)
	if !c.isConst(key) {
		return key, Value{}, false
	}
	v := c.code.values[c.code.ops[key].a]
	c.truncate(start)
	return noOp, v, true
}

func (c compiler) layout(pending []pendingEntry) (int32, bool) {
	b := NewArrayBuilder(len(pending), IndexRuleUnknown)
	for i, e := range pending {
		if e.keyed {
			pending[i].slot = int32(b.slot(e.constKey))
		} else {
			pending[i].slot = int32(b.nextSlot())
		}
	}
	if b.undecided {
		return noOp, false
	}
	from := int32(len(c.code.entries))
	for _, e := range pending {
		c.code.entries = append(c.code.entries, e.entry)
	}
	c.code.values = append(c.code.values, b.Value())
	return c.emit(op{kind: opLayout, a: from, b: int32(len(pending)), c: int32(len(c.code.values) - 1)}), true
}

func (c compiler) discardPending(base int) int32 {
	stackBase := len(c.code.stack)
	for _, e := range c.code.pending[base:] {
		c.push(e.value)
		if e.key != noOp {
			c.push(e.key)
		}
	}
	clear(c.code.pending[base:])
	c.code.pending = c.code.pending[:base]
	from, n := c.pop(stackBase)
	return c.emit(op{kind: opDiscard, a: from, b: n})
}

func (c compiler) dim(fetch ast.ArrayDimFetch) int32 {
	if fetch.Dim().IsNil() {
		return c.unknown()
	}
	start := c.mark()
	container, key := c.compile(fetch.Array()), c.compile(fetch.Dim())
	return c.foldIf(c.isConst(container) && c.isConst(key), start, c.emit(op{kind: opDim, a: container, b: key}))
}

func (c compiler) assign(a ast.Assign) int32 {
	name, ok := assignedName(c.src, a.Target())
	if !ok {
		return c.emit(op{kind: opTaint})
	}
	value := noOp
	if a.Op() == token.Equals && !a.ByRef() && a.Target().Kind() == ast.KindVariable {
		value = c.compile(a.Value())
	}
	return c.emit(op{kind: opAssign, a: value, b: c.variable(name)})
}

func assignedName(src string, target ast.Expr) (string, bool) {
	switch target.Kind() {
	case ast.KindVariable:
		return ast.VariableName(src, ast.Narrow[ast.Variable](target)), true
	case ast.KindArrayDimFetch:
		return assignedName(src, ast.Narrow[ast.ArrayDimFetch](target).Array())
	}
	return token.TextNone, false
}

func (c compiler) binary(b ast.Binary) int32 {
	o := op{}
	switch logic, isLogic := logicOps[b.Op()]; {
	case isLogic:
		o = op{kind: opLogic, logic: logic}
	case b.Op() == token.Coalesce:
		o.kind = opCoalesce
	case b.Op() == token.Dot:
		o.kind = opConcat
	case binaryOps[b.Op().Canonical()] != nil:
		o = op{kind: opBinary, apply: b.Op().Canonical()}
	default:
		return c.unknown()
	}
	start := c.mark()
	o.a, o.b = c.compile(b.Left()), c.compile(b.Right())
	return c.foldIf(c.isConst(o.a) && c.isConst(o.b), start, c.emit(o))
}

func (c compiler) unary(u ast.Unary) int32 {
	start := c.mark()
	operand := c.compile(u.Operand())
	if u.Op() == token.At {
		return operand
	}
	if unaryOps[u.Op()] == nil {
		return c.discard(operand)
	}
	return c.foldIf(c.isConst(operand), start, c.emit(op{kind: opUnary, apply: u.Op(), a: operand}))
}

func (c compiler) discard(i int32) int32 {
	if c.isConst(i) {
		return c.unknown()
	}
	base := len(c.code.stack)
	c.push(i)
	from, n := c.pop(base)
	return c.emit(op{kind: opDiscard, a: from, b: n})
}

func (c compiler) cast(x ast.Cast) int32 {
	if casts[x.Token()] == nil {
		return c.unknown()
	}
	start := c.mark()
	operand := c.compile(x.Operand())
	return c.foldIf(c.isConst(operand), start, c.emit(op{kind: opCast, apply: x.Token(), a: operand}))
}

func (c compiler) ternary(t ast.Ternary) int32 {
	start := c.mark()
	o := op{kind: opTernary, a: c.compile(t.Cond()), b: noOp}
	if !t.Then().IsNil() {
		o.b = c.compile(t.Then())
	}
	o.c = c.compile(t.Else())
	return c.foldIf(c.isConst(o.a) && c.isConst(o.b) && c.isConst(o.c), start, c.emit(o))
}

func (c compiler) match(m ast.Match) int32 {
	start, base := c.mark(), len(c.code.stack)
	subject := c.compile(m.Subject())
	c.push(subject)
	fallback, arms, pure := noOp, int32(0), c.isConst(subject)
	for _, arm := range m.Arms().All() {
		if arm.Conds().Len() == 0 {
			fallback = c.compile(arm.Body())
			pure = pure && c.isConst(fallback)
			continue
		}
		c.push(int32(arm.Conds().Len()))
		for _, cond := range arm.Conds().All() {
			pure = c.pushCompiled(cond) && pure
		}
		pure = c.pushCompiled(arm.Body()) && pure
		arms++
	}
	from, _ := c.pop(base)
	return c.foldIf(pure, start, c.emit(op{kind: opMatch, a: from, b: arms, c: fallback}))
}

func (c compiler) pushCompiled(x ast.Expr) bool {
	i := c.compile(x)
	c.push(i)
	return c.isConst(i)
}

func (c compiler) call(x ast.Call) int32 {
	name, ok := calleeName(c.names, c.src, x)
	if !ok {
		return c.unknown()
	}
	from := int32(len(c.code.keys))
	c.code.keys = token.AppendLowerASCII(c.code.keys, name)
	return c.callTo(op{kind: opCall, c: from, d: int32(len(c.code.keys))}, x.Args())
}

func (c compiler) staticCall(x ast.StaticCall) int32 {
	class, ok := c.memberClass(x.Class())
	name, named := ast.As[ast.IdentifierExpr](x.Name())
	if !ok || !named {
		return c.unknown()
	}
	return c.member(Member{Kind: MemberStaticMethod, Class: class, Name: name.Span().Text(c.src)}, x.Args())
}

func (c compiler) callTo(call op, list ast.ArgList) int32 {
	base := len(c.code.stack)
	call.whole = !list.RestPlaceholder()
	for _, arg := range list.Args().All() {
		if !arg.Name().IsNil() || arg.Unpack() || arg.Placeholder() {
			call.whole = false
			break
		}
		c.push(c.compile(arg.Value()))
	}
	call.a, call.b = c.pop(base)
	return c.emit(call)
}
