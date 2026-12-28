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
	methodOffsetExists  = "offsetExists"
	methodOffsetUnset   = "offsetUnset"
	methodGetIterator   = "getIterator"
	methodJSONSerialize = "jsonSerialize"
	methodRewind        = "rewind"
	methodValid         = "valid"
	methodNext          = "next"
	functionSerialize   = "serialize"
)

type accessed uint8

const (
	accessRead accessed = iota
	accessWrite
	accessTest
	accessUnset
	accesses
)

var (
	propertyMethods = [accesses]string{accessRead: token.TextGet, accessWrite: token.TextSet, accessTest: token.TextIssetMethod, accessUnset: token.TextUnsetMethod}
	offsetMethods   = [accesses]string{accessRead: methodOffsetGet, accessWrite: methodOffsetSet, accessTest: methodOffsetExists, accessUnset: methodOffsetUnset}
)

var iteratorMethods = [...]string{methodRewind, methodValid, methodCurrent, methodNext}

// convertingFunctions run a method of the object they are given.
var convertingFunctions = map[string]string{
	functionCount: functionCount, functionSizeof: functionCount, functionJSONEncode: methodJSONSerialize, functionSerialize: token.TextSerializeMethod,
}

// implicitThrows checks what the methods throw that PHP runs for an expression
// that does not name them.
func (a *Analyzer) implicitThrows(e ast.Expr, mark int, s *scope) {
	if array, ok := ast.As[ast.Array](e); ok {
		a.spreadThrows(array, mark, s)
	}
	if !a.reports(codes(UncaughtError)) {
		return
	}
	switch e.Kind() {
	case ast.KindPropertyFetch, ast.KindArrayDimFetch:
		a.readThrows(e, mark, s)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		if codex.Destructured(as.Target()).Len() > 0 {
			a.methodThrows(a.heldOperand(as.Value(), mark, s), methodOffsetGet, as.Value().Span())
		}
		a.accessThrows(as.Target(), accessWrite, mark, s)
	case ast.KindPostfix, ast.KindUnary:
		if operand, _, steps := stepped(e); steps {
			a.accessThrows(operand, accessWrite, mark, s)
		}
	case ast.KindClone:
		if operand := ast.Narrow[ast.Clone](e).Operand(); !operand.IsNil() {
			a.methodThrows(a.heldOperand(operand, mark, s), token.TextCloneMethod, e.Span())
		}
	case ast.KindBinary:
		a.comparisonThrows(ast.Narrow[ast.Binary](e), mark, s)
	case ast.KindYieldFrom:
		operand := ast.Narrow[ast.YieldFrom](e).Operand()
		a.traversalThrows(a.heldOperand(operand, mark, s), false, operand.Span())
	}
}

func (a *Analyzer) spreadThrows(array ast.Array, mark int, s *scope) {
	for _, item := range array.Items().All() {
		if !item.IsNil() && item.Unpack() {
			spread := a.heldOperand(item.Value(), mark, s)
			a.traversalThrows(spread, false, item.Span())
			a.traversedWhole(item.Value(), spread, s)
		}
	}
}

func (a *Analyzer) heldOperand(e ast.Expr, mark int, s *scope) types.Type {
	if t, ok := a.evaluatedType(e, mark); ok {
		return t
	}
	if v, ok := ast.As[ast.Variable](e); ok {
		held, _ := s.get(ast.VariableName(a.src.Text, v))
		return held.typ
	}
	return types.Type{}
}

func (a *Analyzer) readThrows(e ast.Expr, mark int, s *scope) {
	switch whole := e.ID() == a.testedWhole; {
	case a.undefinedRead == issetRead && whole:
		a.accessThrows(e, accessTest, mark, s)
	case a.undefinedRead == issetRead:
		a.accessThrows(e, accessTest, mark, s)
		a.accessThrows(e, accessRead, mark, s)
	case a.undefinedRead.unsets() && whole:
		a.accessThrows(e, accessUnset, mark, s)
	default:
		a.accessThrows(e, accessRead, mark, s)
	}
}

func (a *Analyzer) accessThrows(e ast.Expr, by accessed, mark int, s *scope) {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		a.magicThrows(p, a.heldOperand(p.Object(), mark, s), propertyMethods[by])
	case ast.KindArrayDimFetch:
		a.methodThrows(a.heldOperand(ast.Narrow[ast.ArrayDimFetch](e).Array(), mark, s), offsetMethods[by], e.Span())
	}
}

func (a *Analyzer) magicThrows(p ast.PropertyFetch, object types.Type, method string) {
	if codex.IsThis(p.Object(), a.src.Text) && a.fn.inClass && strings.EqualFold(a.fn.subject.name, method) {
		return
	}
	name, named := codex.MemberName(p.Name(), a.src.Text)
	a.eachMethod(object, method, func(k codex.Class, look codex.Lookup) {
		if held, ok := k.Property(name); !named || !ok ||
			!a.visible(visibilityQuery{receiver: k, owner: held.Declaring(), kind: symbols.Property, name: name}, held.Visibility()) {
			a.declaredThrows(a.inheritedThrows(look), p.Span())
		}
	})
}

// unnamedThrows checks the method PHP runs for a call of one the class does not have.
func (a *Analyzer) unnamedThrows(object types.Type, name, method string, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	a.eachMethod(object, method, func(k codex.Class, look codex.Lookup) {
		if _, ok := k.Method(name); !ok {
			a.declaredThrows(a.inheritedThrows(look), at)
		}
	})
}

// unnamedStaticThrows does so for a static call, which runs __call where there is
// an object of the class.
func (a *Analyzer) unnamedStaticThrows(k codex.Class, onThis bool, name string, at ast.Span) {
	kind := StaticCall
	if _, ok := k.Method(magicCalls[MethodCall]); ok && onThis {
		kind = MethodCall
	}
	a.unnamedThrows(a.arena.Named(k.Name(), types.Exact), name, magicCalls[kind], at)
}

func (a *Analyzer) methodThrows(object types.Type, method string, at ast.Span) {
	a.eachMethod(object, method, func(_ codex.Class, look codex.Lookup) {
		a.declaredThrows(a.inheritedThrows(look), at)
	})
}

func (a *Analyzer) eachMethod(object types.Type, method string, visit func(k codex.Class, look codex.Lookup)) {
	if object.IsNil() {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(object, a.typeBuf)
	for _, atom := range a.typeBuf[mark:] {
		if atom.Kind() != types.KindNamed {
			continue
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			continue
		}
		if look, ok := k.Method(method); ok && !a.cb.Builtin(look.Member().File()) {
			visit(k, look)
		}
	}
}

// traversalThrows checks what the iterator throws that a foreach, a spread or a
// yield from runs, or the method that gives it.
func (a *Analyzer) traversalThrows(iterated types.Type, keyed bool, at ast.Span) {
	if iterated.IsNil() || !a.reports(codes(UncaughtError)) {
		return
	}
	iterator := iterated
	a.eachMethod(iterated, methodGetIterator, func(k codex.Class, look codex.Lookup) {
		a.declaredThrows(a.inheritedThrows(look), at)
		iterator = a.expand(a.arena.Import(look.Member().Type()))
	})
	for _, method := range iteratorMethods {
		a.methodThrows(iterator, method, at)
	}
	if keyed {
		a.methodThrows(iterator, methodKey, at)
	}
}

// comparisonThrows checks the __toString that a loose comparison with a string runs.
func (a *Analyzer) comparisonThrows(b ast.Binary, mark int, s *scope) {
	if op := b.Op(); !comparisonOperators[op] && op != token.IsEqual && op != token.IsNotEqual {
		return
	}
	left, right := a.heldOperand(b.Left(), mark, s), a.heldOperand(b.Right(), mark, s)
	for _, pair := range [...][2]types.Type{{left, right}, {right, left}} {
		if !pair[0].IsNil() && a.anyOf(pair[0], stringLike) {
			a.methodThrows(pair[1], token.TextToString, b.Span())
		}
	}
}

// convertedThrows checks the methods a builtin runs on the objects it is given.
func (a *Analyzer) convertedThrows(d declared, args []argument, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	for _, arg := range args {
		if arg.unpack {
			a.traversalThrows(arg.typ, false, arg.span)
		}
	}
	if d.kind != FunctionCall || !a.cb.Builtin(d.member.File()) {
		return
	}
	if method, converts := convertingFunctions[d.member.Name()]; converts && len(args) > 0 {
		a.methodThrows(args[firstArg].typ, method, at)
	}
	for i, arg := range args {
		if p, ok := memberParam(d.member, i, arg.name); ok && !arg.typ.IsNil() && a.anyOf(a.arena.Import(p.Type()), isString) &&
			!a.check.Contains(a.arena.Import(p.Type()), arg.typ) {
			a.methodThrows(arg.typ, token.TextToString, arg.span)
		}
	}
}
