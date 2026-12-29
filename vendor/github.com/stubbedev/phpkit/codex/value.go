package codex

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	intBase         = 0
	numberBits      = 64
	maxShapeItems   = 64
	minJoinSize     = 64 << 10
	compactedGrowth = 2
	negation        = -1
	identity        = 1
	textUnderscore  = string(rune(token.CharUnderscore))
)

func (s *scanner) value(e ast.Expr) types.ID {
	if e.IsNil() {
		return 0
	}
	t := s.valueType(e)
	return t.ID()
}

func (s *scanner) valueType(e ast.Expr) types.Type {
	a := s.arena
	switch e.Kind() {
	case ast.KindLiteral:
		return LiteralType(a, ast.Narrow[ast.Literal](e), s.src)
	case ast.KindInterpolatedString:
		if ast.Narrow[ast.InterpolatedString](e).Token() == token.StartHeredoc {
			if text, ok := lexer.UnquoteHeredoc(e.Span().Text(s.src)); ok {
				return a.StringLit(text)
			}
		}
		return a.String(0)
	case ast.KindMagicConst:
		return MagicConstType(a, ast.Narrow[ast.MagicConst](e), s.source())
	case ast.KindConstFetch:
		return s.constFetch(ast.Narrow[ast.ConstFetch](e))
	case ast.KindClassConstFetch:
		return s.classConstFetch(ast.Narrow[ast.ClassConstFetch](e))
	case ast.KindPropertyFetch:
		return s.propertyFetch(ast.Narrow[ast.PropertyFetch](e))
	case ast.KindArray:
		return s.array(ast.Narrow[ast.Array](e))
	case ast.KindArrayDimFetch:
		return s.item(ast.Narrow[ast.ArrayDimFetch](e))
	case ast.KindUnary:
		return s.unary(ast.Narrow[ast.Unary](e))
	case ast.KindBinary:
		return s.binary(ast.Narrow[ast.Binary](e))
	case ast.KindCast:
		return s.cast(ast.Narrow[ast.Cast](e))
	case ast.KindClosure:
		return s.closure(ast.Narrow[ast.Closure](e))
	case ast.KindCall:
		return s.firstClassCallable(ast.Narrow[ast.Call](e).Args())
	case ast.KindStaticCall:
		return s.firstClassCallable(ast.Narrow[ast.StaticCall](e).Args())
	case ast.KindTernary:
		return s.ternary(ast.Narrow[ast.Ternary](e))
	case ast.KindNew:
		if ref, ok := ClassOf(ast.Narrow[ast.New](e).Class(), s.source()); ok {
			return a.Named(ref.Name, types.Exact)
		}
	}
	return types.Type{}
}

func (s *scanner) ternary(t ast.Ternary) types.Type {
	then := t.Then()
	if then.IsNil() {
		then = t.Cond()
	}
	chosen, other := s.valueType(then), s.valueType(t.Else())
	if chosen.IsNil() || other.IsNil() {
		return types.Type{}
	}
	return s.arena.Union(chosen, other)
}

func MagicConstType(a *types.Arena, c ast.MagicConst, src Source) types.Type {
	switch c.Token() {
	case token.LineConst:
		return a.IntLit(int64(token.NumLines(src.Text[:c.Span().Start])))
	case token.NamespaceConst:
		namespace := src.Names.Namespace(c.Span().Start)
		if src.In.Kind == symbols.Trait {
			return a.Prefixed(a.String(types.Literal), namespace)
		}
		return a.StringLit(namespace)
	case token.DirConst, token.FileConst:
		return a.String(types.Literal | types.NonFalsy)
	case token.ClassConst:
		switch {
		case src.In.Kind == symbols.Trait:
		case src.In.Self == token.TextNone:
			return a.StringLit(token.TextNone)
		default:
			return a.ClassStringLit(src.In.Self)
		}
	}
	return a.String(0)
}

func LiteralType(a *types.Arena, lit ast.Literal, src string) types.Type {
	text := lit.Span().Text(src)
	switch lit.Token() {
	case token.IntegerLiteral:
		if v, err := strconv.ParseInt(text, intBase, numberBits); err == nil {
			return a.IntLit(v)
		}
		return a.Float()
	case token.FloatLiteral:
		if v, err := strconv.ParseFloat(strings.ReplaceAll(text, textUnderscore, token.TextNone), numberBits); err == nil {
			return a.FloatLit(v)
		}
		return a.Float()
	case token.ConstantString:
		var buf [keyBuffer]byte
		if v, ok := lexer.AppendUnquoted(buf[:0], text); ok {
			return a.StringLit(packed.Text(v))
		}
		return a.String(0)
	case token.StringVarname:
		return a.StringLit(text)
	case token.Identifier:
		return a.StringLit(text)
	case token.NumString:
		return a.ArrayKeyLit(text)
	}
	return types.Type{}
}

func KeywordConstant(a *types.Arena, name string) (types.Type, bool) {
	name = lexer.TrimLeadingSeparator(name)
	switch {
	case strings.EqualFold(name, token.TextTrue):
		return a.True(), true
	case strings.EqualFold(name, token.TextFalse):
		return a.False(), true
	case strings.EqualFold(name, token.TextNull):
		return a.Null(), true
	case name == token.TextInf:
		return a.FloatLit(math.Inf(1)), true
	case name == token.TextNan:
		return a.FloatLit(math.NaN()), true
	}
	return types.Type{}, false
}

func (s *scanner) constFetch(fetch ast.ConstFetch) types.Type {
	text := fetch.Name().Span().Text(s.src)
	if t, ok := KeywordConstant(s.arena, text); ok {
		return t
	}
	r, ok := s.names.Lookup(fetch.Name().ID())
	switch {
	case !ok:
	case s.path == builtins.Path && r.Name == builtins.UnknownDefault:
		return s.arena.Mixed(types.MixedAny)
	case r.Fallback:
		return s.arena.FallbackConstant(r.Name)
	default:
		return s.arena.ClassConst(token.TextNone, types.Exact, r.Name)
	}
	return s.arena.ClassConst(token.TextNone, types.Exact, text)
}

func (s *scanner) source() Source {
	return Source{s.path, s.src, s.names, Enclosing{Self: s.scope.self, Parent: s.scope.parent, Kind: s.scope.kind}}
}

// Enclosing is the class around a node, which self and parent stand for.
type Enclosing struct {
	Self   string
	Parent string
	Kind   symbols.ClassKind
}

func (c ClassLike) Enclosing() Enclosing {
	return Enclosing{Self: c.Name(), Parent: c.Parent(), Kind: c.Kind()}
}

func (e Enclosing) ParentType(a *types.Arena) (types.Type, bool) {
	switch {
	case e.Parent != token.TextNone:
		return a.Named(e.Parent, types.Exact), true
	case e.Kind == symbols.Trait:
		return a.Template(token.TextParent, e.Self, a.Object()), true
	}
	return types.Type{}, false
}

// ClassRef is a class that is named in code. Late tells that it is that of static or $this.
type ClassRef struct {
	Name string
	Late types.Late
}

// ClassOf gives the class that an expression names before a double colon, and false for one that
// is computed.
func ClassOf(e ast.Expr, src Source) (ClassRef, bool) {
	if fetch, ok := ast.As[ast.ConstFetch](e); ok && !e.Parenthesized() {
		return ClassNamed(fetch.Name(), src)
	}
	if name, ok := ast.As[ast.Name](e); ok {
		return ClassNamed(name, src)
	}
	return ClassRef{}, false
}

func SelfNamed(e ast.Expr, src Source) (types.Late, bool) {
	r, ok := ClassOf(e, src)
	return r.Late, ok && src.In.Self != token.TextNone && strings.EqualFold(r.Name, src.In.Self) && (src.In.Kind != symbols.Trait || ClassKeyword(e, src.Text))
}

func ParentNamed(e ast.Expr, src Source) bool {
	if r, ok := ClassOf(e, src); ok {
		return src.In.Parent != token.TextNone && strings.EqualFold(r.Name, src.In.Parent)
	}
	return ClassKeyword(e, src.Text)
}

// ClassNamed gives the class that a name stands for, with self, static and parent.
func ClassNamed(name ast.Name, src Source) (ClassRef, bool) {
	if r, ok := src.Names.Lookup(name.ID()); ok {
		return ClassRef{Name: r.Name}, true
	}
	in := src.In
	var buf [keyBuffer]byte
	switch string(token.AppendLowerASCII(buf[:0], name.Span().Text(src.Text))) {
	case token.TextSelf:
		return ClassRef{Name: in.Self}, in.Self != token.TextNone
	case token.TextStatic:
		return ClassRef{Name: in.Self, Late: types.Static}, in.Self != token.TextNone
	case token.TextParent:
		return ClassRef{Name: in.Parent}, in.Parent != token.TextNone
	}
	return ClassRef{}, false
}

func (s *scanner) classConstFetch(fetch ast.ClassConstFetch) types.Type {
	ref, ok := ClassOf(fetch.Class(), s.source())
	class := ref.Name
	if !ok {
		return types.Type{}
	}
	constant := fetch.Name().Span().Text(s.src)
	if strings.EqualFold(constant, token.TextClass) {
		return s.arena.ClassStringLit(class)
	}
	return s.arena.ClassConst(class, types.Exact, constant)
}

func (s *scanner) propertyFetch(fetch ast.PropertyFetch) types.Type {
	name := fetch.Name()
	if name.Kind() != ast.KindIdentifierExpr {
		return types.Type{}
	}
	var op types.Operator
	switch name.Span().Text(s.src) {
	case token.TextEnumValue:
		op = types.ValueOf
	case token.TextEnumName:
		op = types.CaseName
	default:
		return types.Type{}
	}
	object := s.valueType(fetch.Object())
	if object.IsNil() {
		return types.Type{}
	}
	return s.arena.Operator(op, object)
}

func (s *scanner) firstClassCallable(args ast.ArgList) types.Type {
	if !args.RestPlaceholder() {
		return types.Type{}
	}
	return s.arena.Callable(types.CallableSpec{Form: types.Closure})
}

func (s *scanner) cast(c ast.Cast) types.Type {
	operand := s.valueType(c.Operand())
	if operand.IsNil() || deferredValue(operand) {
		return types.Type{}
	}
	switch c.Token() {
	case token.IntCast:
		return s.arena.ToInt(operand)
	case token.FloatCast:
		return s.arena.ToFloat(operand)
	case token.StringCast:
		return s.arena.ToString(operand)
	case token.BoolCast:
		return s.arena.ToBool(operand)
	}
	return types.Type{}
}

func (s *scanner) closure(c ast.Closure) types.Type {
	a := s.arena
	params := make([]types.Type, 0, c.Params().Len())
	for _, p := range c.Params().All() {
		t, _ := NativeType(a, p.Type(), s.source())
		params = append(params, a.Param(types.ParamSpec{
			Type: s.orMixed(ParamNative(a, t, p.Default(), s.src)), Name: ast.VariableName(s.src, p.Var()),
			ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: !p.Default().IsNil(),
		}))
	}
	returns, _ := NativeType(a, c.ReturnType(), s.source())
	return a.Callable(types.CallableSpec{Form: types.Closure, Static: c.Static(), Signature: true, Params: params, Return: s.orMixed(returns)})
}

func (s *scanner) unary(u ast.Unary) types.Type {
	switch u.Op() {
	case token.Minus:
		return s.folded(types.Product, s.arena.IntLit(negation), s.valueType(u.Operand()))
	case token.Plus:
		return s.folded(types.Product, s.arena.IntLit(identity), s.valueType(u.Operand()))
	case token.Bang:
		return s.arena.Bool()
	}
	return types.Type{}
}

func (s *scanner) binary(b ast.Binary) types.Type {
	op, ok := types.BinaryOperator(b.Op())
	if !ok {
		return types.Type{}
	}
	return s.folded(op, s.valueType(b.Left()), s.valueType(b.Right()))
}

func (s *scanner) folded(op types.Operator, l, r types.Type) types.Type {
	if deferredValue(l) || deferredValue(r) || op == types.Sum && l.Kind() == types.KindShape && r.Kind() == types.KindShape {
		return s.arena.Operator(op, l, r)
	}
	t, _ := s.arena.Binary(op, l, r)
	return t
}

func deferredValue(t types.Type) bool {
	return t.Kind() == types.KindClassConst || t.Kind() == types.KindOperator
}

func (s *scanner) item(fetch ast.ArrayDimFetch) types.Type {
	array, key := s.valueType(fetch.Array()), s.valueType(fetch.Dim())
	if array.IsNil() || key.IsNil() {
		return types.Type{}
	}
	if deferredValue(array) || deferredValue(key) {
		return s.arena.Operator(types.Item, array, key)
	}
	return s.arena.Item(array, key)
}

func (s *scanner) array(arr ast.Array) types.Type {
	items := arr.Items()
	if items.Len() > maxShapeItems {
		return s.generalArray(items)
	}
	var array types.Type
	for at := 0; at < items.Len() || array.IsNil(); {
		if item, ok := unpackedAt(items, at); ok {
			spread := s.valueType(item.Value())
			if spread.IsNil() {
				return s.generalArray(items)
			}
			if array.IsNil() {
				array = s.arena.Shape(types.ShapeSpec{})
			}
			array = s.spread(array, spread)
			at++
			continue
		}
		run, ok := s.shapeRun(items, at)
		switch {
		case !ok:
			return s.generalArray(items)
		case array.IsNil():
			array = run.shape
		case run.numbered:
			return s.generalArray(items)
		default:
			array = s.spread(array, run.shape)
		}
		at = run.end
	}
	return array
}

func unpackedAt(items ast.Nodes[ast.ArrayItem], at int) (ast.ArrayItem, bool) {
	if at >= items.Len() {
		return ast.ArrayItem{}, false
	}
	item := items.At(at)
	return item, !item.IsNil() && item.Unpack()
}

func (s *scanner) spread(array, spread types.Type) types.Type {
	if deferredValue(array) || deferredValue(spread) || keyedByConstant(array) || keyedByConstant(spread) {
		return s.arena.Operator(types.Spread, array, spread)
	}
	return s.arena.Spread(array, spread)
}

func keyedByConstant(t types.Type) bool {
	if t.Kind() != types.KindShape {
		return false
	}
	for item := range t.Elems() {
		if constantKey(item) {
			return true
		}
	}
	return false
}

type shapeRun struct {
	shape    types.Type
	end      int
	numbered bool
}

func (s *scanner) shapeRun(items ast.Nodes[ast.ArrayItem], from int) (shapeRun, bool) {
	a := s.arena
	mark := len(s.items)
	defer func() { s.items = s.items[:mark] }()
	run := shapeRun{end: from}
	next, list, constants := int64(0), true, false
	for ; run.end < items.Len(); run.end++ {
		item := items.At(run.end)
		if item.IsNil() || item.ByRef() {
			return shapeRun{}, false
		}
		if item.Unpack() {
			break
		}
		key := a.IntLit(next)
		if k := item.Key(); !k.IsNil() {
			key = s.shapeKey(k)
			run.numbered = run.numbered || key.Kind() == types.KindIntLit || key.Kind() == types.KindClassConst
		} else if constants {
			return shapeRun{}, false
		}
		switch key.Kind() {
		case types.KindIntLit:
			list = list && key.IntValue() == next
			next = max(next, key.IntValue()+1)
		case types.KindStringLit, types.KindClassStringLit:
			list = false
		case types.KindClassConst:
			list, constants = false, true
		default:
			return shapeRun{}, false
		}
		value := s.orMixed(s.valueType(item.Value()))
		s.items = append(s.items, a.ShapeItem(key, value, false))
	}
	shape := s.items[mark:]
	run.shape = a.Shape(types.ShapeSpec{Items: shape, List: list && len(shape) > 0})
	return run, true
}

func (s *scanner) shapeKey(k ast.Expr) types.Type {
	t := s.valueType(k)
	if t.Kind() == types.KindClassConst {
		return t
	}
	return s.arena.CastKey(t)
}

func (s *scanner) orMixed(t types.Type) types.Type {
	if t.IsNil() {
		return s.arena.Mixed(types.MixedAny)
	}
	return t
}

func (s *scanner) generalArray(items ast.Nodes[ast.ArrayItem]) types.Type {
	keys, values := len(s.joinedKeys), len(s.joinedValues)
	defer func() { s.joinedKeys, s.joinedValues = s.joinedKeys[:keys], s.joinedValues[:values] }()
	j := arrayJoin{keys: keys, values: values, list: true, size: types.MaybeEmpty, limit: minJoinSize}
	if s.arena == s.joining {
		for _, item := range items.All() {
			j.add(s, item)
		}
		return j.array(s)
	}
	outer := s.arena
	s.joining.Reset()
	s.arena = s.joining
	for _, item := range items.All() {
		j.add(s, item)
		j.compact(s)
	}
	t := outer.Import(j.array(s))
	s.arena = outer
	return t
}

type arrayJoin struct {
	keys, values int
	list         bool
	size         types.Size
	limit        int
}

func (j *arrayJoin) add(s *scanner, item ast.ArrayItem) {
	if item.IsNil() {
		return
	}
	a := s.arena
	if item.Unpack() {
		j.list = false
		s.joinedKeys = append(s.joinedKeys, a.ArrayKey())
		s.joinedValues = append(s.joinedValues[:j.values], a.UnresolvedMixed())
		return
	}
	j.size = types.NonEmptySize
	k := a.IntRange(types.Range{HasMin: true})
	if !item.Key().IsNil() {
		j.list = false
		if k = a.CastKey(s.valueType(item.Key())); k.IsNil() {
			k = a.ArrayKey()
		}
	}
	v := s.orMixed(s.valueType(item.Value()))
	s.joinedKeys, s.joinedValues = append(s.joinedKeys, k), append(s.joinedValues, v)
}

func (j *arrayJoin) joined(s *scanner) (key, value types.Type) {
	return s.arena.Union(s.joinedKeys[j.keys:]...), s.arena.Union(s.joinedValues[j.values:]...)
}

func (j *arrayJoin) compact(s *scanner) {
	if s.joining.Size() < j.limit {
		return
	}
	key, value := j.joined(s)
	s.joining, s.spare = s.spare, s.joining
	s.joining.Reset()
	s.arena = s.joining
	s.joinedKeys = append(s.joinedKeys[:j.keys], s.joining.Import(key))
	s.joinedValues = append(s.joinedValues[:j.values], s.joining.Import(value))
	j.limit = max(minJoinSize, compactedGrowth*s.joining.Size())
}

func (j *arrayJoin) array(s *scanner) types.Type {
	key, value := j.joined(s)
	if j.list {
		return s.arena.List(s.orMixed(value), j.size)
	}
	return s.arena.Array(s.orMixed(key), s.orMixed(value), j.size)
}
