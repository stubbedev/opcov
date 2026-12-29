package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	getterPrefix  = "get"
	tellingLength = 3

	namesReverse    = "revers"
	namesInverse    = "inver"
	namesSwap       = "swap"
	namesFlip       = "flip"
	namesUnless     = "unless"
	namesReciprocal = "reciproc"
	namesMirror     = "mirror"
	namesOpposite   = "opposite"
	namesTranspose  = "transpos"
	namesTrade      = "exchang"

	msgSwappedArguments = "%s takes $%s and $%s here in the place of each other"
)

// exchanging are parts of names of functions that exchange two values on purpose.
var exchanging = [...]string{
	namesReverse, namesInverse, namesSwap, namesFlip, namesUnless, namesReciprocal, namesMirror, namesOpposite, namesTranspose, namesTrade,
}

// swappedArguments reports two arguments that are named exactly as the parameters of
// each other.
func (a *Analyzer) swappedArguments(c callee, matched []pairing, at ast.Span) {
	if !a.reports(codes(SwappedArguments)) {
		return
	}
	for i, first := range matched {
		name := a.positionalName(first)
		if len(name) < tellingLength || sameWords(name, first.param.name) {
			continue
		}
		for _, second := range matched[i+1:] {
			if !sameWords(name, second.param.name) || !sameWords(a.positionalName(second), first.param.name) {
				continue
			}
			if !a.reportedWithin(at, codes(SwappedArguments), at) && !a.exchanges(c) && !a.callsInOrder(c, first, second, at) {
				a.breach(SwappedArguments, at, msgSwappedArguments, c.subject, first.param.name, second.param.name)
			}
			return
		}
	}
}

func (a *Analyzer) positionalName(m pairing) string {
	if m.arg.unpack || m.arg.name != token.TextNone || m.param.flags&symbols.Variadic != 0 {
		return token.TextNone
	}
	return a.valueName(m.arg.value)
}

// valueName is what the code calls a value: the name of its variable, property or getter.
func (a *Analyzer) valueName(e ast.Expr) string {
	if e.IsNil() {
		return token.TextNone
	}
	var name ast.Expr
	switch e.Kind() {
	case ast.KindVariable:
		return ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))
	case ast.KindPropertyFetch:
		name = ast.Narrow[ast.PropertyFetch](e).Name()
	case ast.KindStaticPropertyFetch:
		name = ast.Narrow[ast.StaticPropertyFetch](e).Name()
	case ast.KindMethodCall:
		name = ast.Narrow[ast.MethodCall](e).Name()
	default:
		return token.TextNone
	}
	if name.Kind() == ast.KindVariable && e.Kind() == ast.KindStaticPropertyFetch {
		return ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](name))
	}
	if name.Kind() != ast.KindIdentifierExpr {
		return token.TextNone
	}
	text := name.Span().Text(a.src.Text)
	if len(text) > len(getterPrefix) && e.Kind() == ast.KindMethodCall && strings.EqualFold(text[:len(getterPrefix)], getterPrefix) {
		return text[len(getterPrefix):]
	}
	return text
}

// sameWords compares two names whether they are written in camel case or with underscores.
func sameWords(one, other string) bool {
	i, j := 0, 0
	for {
		for i < len(one) && one[i] == token.CharUnderscore {
			i++
		}
		for j < len(other) && other[j] == token.CharUnderscore {
			j++
		}
		if i == len(one) || j == len(other) {
			return i == len(one) && j == len(other)
		}
		if token.LowerASCII(one[i]) != token.LowerASCII(other[j]) {
			return false
		}
		i, j = i+1, j+1
	}
}

func (a *Analyzer) exchanges(c callee) bool {
	return namesExchange(c.subject) || namesExchange(a.fn.subject)
}

func namesExchange(s subject) bool {
	class, name := token.ToLowerASCII(shortName(s.class)), token.ToLowerASCII(shortName(s.name))
	return slices.ContainsFunc(exchanging[:], func(part string) bool { return strings.Contains(class, part) || strings.Contains(name, part) })
}

// callsInOrder tells whether the function also passes the two arguments to a callee of
// the same name the way round that the parameters ask for.
func (a *Analyzer) callsInOrder(c callee, first, second pairing, at ast.Span) bool {
	around, name, found := a.innermost(at, declaresCode), shortSubject(c), false
	ast.Walk(around, func(n ast.Node) bool {
		if found || around.Kind() == ast.KindProgram && declaresCode(n) {
			return false
		}
		if args := ast.ArgsOf(n); !args.IsNil() && args.Args().Len() >= second.position && strings.EqualFold(a.calledName(n), name) {
			found = sameWords(a.valueName(args.Args().At(first.position-1).Value()), first.param.name) &&
				sameWords(a.valueName(args.Args().At(second.position-1).Value()), second.param.name)
		}
		return true
	})
	return found
}

func declaresCode(n ast.Node) bool {
	return n.Kind() == ast.KindFunctionDecl || n.Kind() == ast.KindMethod || n.Kind() == ast.KindPropertyHook
}

// innermost gives the innermost code around the place that a function, method or the like
// holds, or the whole file for a place outside of them.
func (a *Analyzer) innermost(at ast.Span, holds func(ast.Node) bool) ast.Node {
	around := a.tree.Program().Node()
	ast.Walk(around, func(n ast.Node) bool {
		within := n.Span().Start <= at.Start && n.Span().End >= at.End
		if within && holds(n) {
			around = n
		}
		return within
	})
	return around
}

func shortSubject(c callee) string {
	if strings.EqualFold(c.subject.name, token.TextConstructor) {
		return shortName(c.subject.class)
	}
	return shortName(c.subject.name)
}

func (a *Analyzer) calledName(n ast.Node) string {
	var name ast.Expr
	switch n.Kind() {
	case ast.KindCall:
		name = ast.Narrow[ast.Call](n).Callee()
	case ast.KindMethodCall:
		name = ast.Narrow[ast.MethodCall](n).Name()
	case ast.KindStaticCall:
		name = ast.Narrow[ast.StaticCall](n).Name()
	case ast.KindNew:
		name = ast.Narrow[ast.New](n).Class()
	}
	if name.IsNil() {
		return token.TextNone
	}
	text := name.Span().Text(a.src.Text)
	if n.Kind() == ast.KindNew && a.fn.inClass && (strings.EqualFold(text, token.TextSelf) || strings.EqualFold(text, token.TextStatic)) {
		text = a.fn.class.Name()
	}
	return shortName(text)
}
