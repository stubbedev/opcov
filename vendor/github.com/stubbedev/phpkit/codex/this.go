package codex

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// ThisUse tells whether code keeps $this to itself.
type ThisUse uint8

const (
	ThisHeld ThisUse = iota
	ThisLetOut
)

// IsThis tells whether an expression is $this.
func IsThis(e ast.Expr, src string) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && ast.VariableName(src, v) == token.TextThis
}

// MemberName gives the name of a member where the code writes it out.
func MemberName(e ast.Expr, src string) (string, bool) {
	if e.Kind() != ast.KindIdentifierExpr {
		return token.TextNone, false
	}
	return e.Span().Text(src), true
}

// PropertyName gives the name of a property that is written as a name, or as a
// string that could have been written as one: $object->{'name'}.
func PropertyName(f ast.PropertyFetch, src string) (string, bool) {
	if name, ok := MemberName(f.Name(), src); ok {
		return name, true
	}
	name, ok := ast.StringValue(f.Name(), src)
	if !ok || !lexer.IsLabel(name) {
		return token.TextNone, false
	}
	return name, true
}

func IsHook(h ast.PropertyHook, name, src string) bool {
	return strings.EqualFold(h.Name().Span().Text(src), name)
}

func BackingFetch(n ast.Node, property, src string) (ast.PropertyFetch, bool) {
	f, ok := ast.As[ast.PropertyFetch](n)
	if !ok || f.Nullsafe() || !IsThis(f.Object(), src) {
		return ast.PropertyFetch{}, false
	}
	name, named := PropertyName(f, src)
	return f, named && name == property
}

func ClassKeyword(e ast.Expr, src string) bool {
	fetch, ok := ast.As[ast.ConstFetch](e)
	if !ok {
		return false
	}
	text := fetch.Name().Span().Text(src)
	return token.IsClassFetchWord(text)
}

func ThisOperands(n ast.Node, src Source, use func(ast.Expr, ThisUse)) {
	held := func(e ast.Expr) {
		if IsThis(e, src.Text) {
			use(e, ThisHeld)
		}
	}
	letOut := func(args ast.ArgList) {
		for _, arg := range args.Args().All() {
			if !arg.Unpack() && IsThis(arg.Value(), src.Text) {
				use(arg.Value(), ThisLetOut)
			}
		}
	}
	e := ast.Narrow[ast.Expr](n)
	switch n.Kind() {
	case ast.KindPropertyFetch:
		held(ast.Narrow[ast.PropertyFetch](e).Object())
	case ast.KindInstanceOf:
		held(ast.Narrow[ast.InstanceOf](e).Operand())
	case ast.KindBinary:
		switch bin := ast.Narrow[ast.Binary](e); bin.Op() {
		case token.IsIdentical, token.IsNotIdentical, token.IsEqual, token.IsNotEqual:
			held(bin.Left())
			held(bin.Right())
		}
	case ast.KindClassConstFetch:
		held(ast.Narrow[ast.ClassConstFetch](e).Class())
	case ast.KindStaticPropertyFetch:
		held(ast.Narrow[ast.StaticPropertyFetch](e).Class())
	case ast.KindMethodCall:
		held(ast.Narrow[ast.MethodCall](e).Object())
	case ast.KindStaticCall:
		held(ast.Narrow[ast.StaticCall](e).Class())
	case ast.KindCall:
		if call := ast.Narrow[ast.Call](e); call.Callee().Kind() == ast.KindConstFetch {
			letOut(call.Args())
		}
	case ast.KindNew:
		created := ast.Narrow[ast.New](e)
		if _, self := SelfNamed(created.Class(), src); !self && !ClassKeyword(created.Class(), src.Text) {
			letOut(ConstructorArgs(created))
		}
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](e); as.Op() == token.Equals && !as.ByRef() && as.Target().Kind() == ast.KindStaticPropertyFetch && IsThis(as.Value(), src.Text) {
			use(as.Value(), ThisLetOut)
		}
	}
}

func ConstructorArgs(n ast.New) ast.ArgList {
	if anonymous := n.Anonymous(); !anonymous.IsNil() {
		return anonymous.Args()
	}
	return n.Args()
}
