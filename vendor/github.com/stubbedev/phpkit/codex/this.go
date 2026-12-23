package codex

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

type ThisUse uint8

const (
	ThisHeld ThisUse = iota
	ThisLetOut
)

func IsThis(e ast.Expr, src string) bool {
	v, ok := ast.As[ast.Variable](e)
	return ok && ast.VariableName(src, v) == token.TextThis
}

func MemberName(e ast.Expr, src string) (string, bool) {
	if e.Kind() != ast.KindIdentifierExpr {
		return token.TextNone, false
	}
	return e.Span().Text(src), true
}

func IsHook(h ast.PropertyHook, name, src string) bool {
	return strings.EqualFold(h.Name().Span().Text(src), name)
}

func BackingFetch(n ast.Node, property, src string) (ast.PropertyFetch, bool) {
	f, ok := ast.As[ast.PropertyFetch](n)
	if !ok || f.Nullsafe() || !IsThis(f.Object(), src) {
		return ast.PropertyFetch{}, false
	}
	name, named := MemberName(f.Name(), src)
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

func WalkOwnCode(root ast.Node, enter func(ast.Node) bool) {
	var own func(ast.Node) bool
	own = func(n ast.Node) bool {
		if _, ok := symbols.ClassDeclOf(n); !ok || n.ID() == root.ID() {
			return enter(n)
		}
		if decl, ok := ast.As[ast.ClassDecl](n); ok && !decl.Args().IsNil() {
			ast.Walk(decl.Args(), own)
		}
		return false
	}
	ast.Walk(root, own)
}
