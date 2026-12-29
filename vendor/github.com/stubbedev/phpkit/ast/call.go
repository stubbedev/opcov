package ast

import (
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// FunctionName gives the name of a called function as written, without a leading backslash,
// and none when the callee is an expression.
func FunctionName(src string, call Call) string {
	return ClassName(src, call.Callee())
}

// VariableName gives the source of a variable without its $, which is a name only when that
// is not computed.
func VariableName(src string, v Variable) string {
	return strings.TrimPrefix(v.Span().Text(src), token.TextVariablePrefix)
}

// ArgsOf gives the arguments of a call or a new, and an empty list for any other node.
func ArgsOf(n Node) ArgList {
	switch n.Kind() {
	case KindCall:
		return Narrow[Call](n).Args()
	case KindMethodCall:
		return Narrow[MethodCall](n).Args()
	case KindStaticCall:
		return Narrow[StaticCall](n).Args()
	case KindNew:
		created := Narrow[New](n)
		if anonymous := created.Anonymous(); !anonymous.IsNil() {
			return anonymous.Args()
		}
		return created.Args()
	}
	return ArgList{}
}

// ParamsOf gives the parameters of code that takes any, and an empty list for any other node.
func ParamsOf(n Node) Nodes[Param] {
	switch n.Kind() {
	case KindFunctionDecl:
		return Narrow[FunctionDecl](n).Params()
	case KindMethod:
		return Narrow[Method](n).Params()
	case KindPropertyHook:
		return Narrow[PropertyHook](n).Params()
	case KindClosure:
		return Narrow[Closure](n).Params()
	case KindArrowFunction:
		return Narrow[ArrowFunction](n).Params()
	}
	return Nodes[Param]{}
}

// ReturnsReference tells of code that is declared with a & before its name or parameters.
func ReturnsReference(n Node) bool {
	switch n.Kind() {
	case KindFunctionDecl:
		return Narrow[FunctionDecl](n).ByRef()
	case KindMethod:
		return Narrow[Method](n).ByRef()
	case KindPropertyHook:
		return Narrow[PropertyHook](n).ByRef()
	case KindClosure:
		return Narrow[Closure](n).ByRef()
	case KindArrowFunction:
		return Narrow[ArrowFunction](n).ByRef()
	}
	return false
}

// CreatesClosure tells that the arguments are those of f(...), or leave some open with ?, so
// that nothing is called.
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

// Find gives the argument for the parameter with a name at a position, by either. It does
// not look into what is unpacked.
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

// ClassName gives a name as written, without a leading backslash, and none for any other
// expression. names.Table resolves it.
func ClassName(src string, e Expr) string {
	name, ok := As[ConstFetch](e)
	if !ok {
		return token.TextNone
	}
	return lexer.TrimLeadingSeparator(name.Name().Span().Text(src))
}

// MethodName gives the name of the member that an expression calls or fetches, and none when
// that is computed.
func MethodName(src string, call Expr) string {
	_, name, _ := MemberAccess(call.Node())
	if id, ok := As[IdentifierExpr](name); ok {
		return id.Span().Text(src)
	}
	return token.TextNone
}
