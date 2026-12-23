package ast

import (
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func FunctionName(src string, call Call) string {
	return ClassName(src, call.Callee())
}

func VariableName(src string, v Variable) string {
	return strings.TrimPrefix(v.Span().Text(src), token.TextVariablePrefix)
}

func ArgsOf(n Node) ArgList {
	switch n.Kind() {
	case KindCall:
		return Narrow[Call](n).Args()
	case KindMethodCall:
		return Narrow[MethodCall](n).Args()
	case KindStaticCall:
		return Narrow[StaticCall](n).Args()
	case KindNew:
		return Narrow[New](n).Args()
	}
	return ArgList{}
}

func (l ArgList) CreatesClosure() bool {
	if l.RestPlaceholder() {
		return true
	}
	for _, arg := range l.Args().All() {
		if arg.Placeholder() {
			return true
		}
	}
	return false
}

func (l ArgList) Find(position int, name string, src string) (Expr, bool) {
	for at, arg := range l.Args().All() {
		if !arg.Name().IsNil() {
			if arg.Name().Span().Text(src) == name {
				return arg.Value(), true
			}
			continue
		}
		if at == position && !arg.Unpack() && !arg.Placeholder() {
			return arg.Value(), true
		}
	}
	return Expr{}, false
}

func ClassName(src string, e Expr) string {
	name, ok := As[ConstFetch](e)
	if !ok {
		return token.TextNone
	}
	return lexer.TrimLeadingSeparator(name.Name().Span().Text(src))
}

func MethodName(src string, call Expr) string {
	_, name, _ := MemberAccess(call.Node())
	if id, ok := As[IdentifierExpr](name); ok {
		return id.Span().Text(src)
	}
	return token.TextNone
}
