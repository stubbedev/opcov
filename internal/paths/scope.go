package paths

import (
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

type parameter struct {
	name  string
	byRef bool
	rest  bool
}

var builtinParameters = sync.OnceValue(func() map[string][]parameter {
	found := map[string][]parameter{}
	for function := range builtins.Table(grammar).Functions() {
		var params []parameter
		for param := range function.Params() {
			params = append(params, parameter{name: param.Name(), byRef: param.Flags()&symbols.ByRef != 0, rest: param.Flags()&symbols.Variadic != 0})
		}
		found[strings.ToLower(function.Name())] = params
	}
	return found
})

func isFunction(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindFunctionDecl, ast.KindMethod, ast.KindClosure, ast.KindArrowFunction, ast.KindPropertyHook:
		return true
	}
	return false
}

func isClass(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		return true
	}
	return false
}

func walkBody(n ast.Node, visit func(ast.Node)) {
	ast.Children(n, func(child ast.Node) {
		switch {
		case isFunction(child):
			visit(child)
		case child.Kind() == ast.KindClassDecl:
			if args := ast.Narrow[ast.ClassDecl](child).Args(); !args.IsNil() {
				walkBody(args.Node(), visit)
			}
		case isClass(child):
		default:
			visit(child)
			walkBody(child, visit)
		}
	})
}

type scope struct {
	file       *File
	class      ast.Node
	params     map[string]ast.Param
	writes     map[string][]uint32
	volatile   map[string]bool
	unreliable bool
	repeated   []ast.Span
	guarded    []ast.Span
	settled    map[written]ast.Expr
}

func paramsOf(n ast.Node) ast.Nodes[ast.Param] {
	switch n.Kind() {
	case ast.KindFunctionDecl:
		return ast.Narrow[ast.FunctionDecl](n).Params()
	case ast.KindMethod:
		return ast.Narrow[ast.Method](n).Params()
	case ast.KindClosure:
		return ast.Narrow[ast.Closure](n).Params()
	case ast.KindArrowFunction:
		return ast.Narrow[ast.ArrowFunction](n).Params()
	case ast.KindPropertyHook:
		return ast.Narrow[ast.PropertyHook](n).Params()
	}
	return ast.Nodes[ast.Param]{}
}

func newScope(file *File, declared declaration) *scope {
	s := &scope{
		file:       file,
		class:      declared.class,
		params:     map[string]ast.Param{},
		writes:     map[string][]uint32{},
		volatile:   map[string]bool{},
		unreliable: !isFunction(declared.node),
	}
	for _, param := range paramsOf(declared.node).All() {
		name := s.name(param.Var())
		s.params[name] = param
		if param.ByRef() {
			s.volatile[name] = true
		}
	}
	if declared.node.Kind() == ast.KindClosure {
		for _, use := range ast.Narrow[ast.Closure](declared.node).Uses().All() {
			if use.ByRef() {
				s.volatile[s.name(use.Var())] = true
			}
		}
	}
	walkBody(declared.node, s.collect)
	ast.Children(declared.node, func(child ast.Node) {
		if child.Kind() == ast.KindBlock {
			s.settled = s.unconditional(child)
		}
	})
	for name, writes := range s.writes {
		slices.Sort(writes)
		if slices.ContainsFunc(writes, s.repeats) {
			s.volatile[name] = true
		}
	}
	return s
}

func within(spans []ast.Span, at uint32) bool {
	return slices.ContainsFunc(spans, func(span ast.Span) bool { return span.Start < at && at <= span.End })
}

func (s *scope) repeats(at uint32) bool {
	return within(s.repeated, at)
}

func (s *scope) interruptible(at uint32) bool {
	return within(s.guarded, at)
}

func (s *scope) given(name string, segment int) (ast.Expr, bool) {
	if segment == 0 {
		return ast.Expr{}, false
	}
	value, settled := s.settled[written{name: name, at: s.writes[name][segment-1]}]
	return value, settled
}

func (s *scope) name(v ast.Variable) string {
	return ast.VariableName(s.file.src, v)
}

func (s *scope) wrote(target ast.Expr, at uint32) {
	if target.IsNil() {
		return
	}
	switch target.Kind() {
	case ast.KindVariable:
		name := s.name(ast.Narrow[ast.Variable](target))
		s.writes[name] = append(s.writes[name], at)
	case ast.KindArrayDimFetch:
		s.wrote(ast.Narrow[ast.ArrayDimFetch](target).Array(), at)
	case ast.KindPropertyFetch:
		s.wrote(ast.Narrow[ast.PropertyFetch](target).Object(), at)
	case ast.KindArray:
		s.wroteItems(ast.Narrow[ast.Array](target).Items(), at)
	case ast.KindList:
		s.wroteItems(ast.Narrow[ast.List](target).Items(), at)
	}
}

func (s *scope) wroteItems(items ast.Nodes[ast.ArrayItem], at uint32) {
	for _, item := range items.All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		if item.ByRef() {
			s.referenced(item.Value())
		}
		s.wrote(item.Value(), at)
	}
}

func (s *scope) referenced(e ast.Expr) {
	if e.IsNil() {
		return
	}
	if e.Kind() == ast.KindVariable {
		s.volatile[s.name(ast.Narrow[ast.Variable](e))] = true
	}
	ast.Children(e.Node(), func(child ast.Node) {
		if inner, isExpr := ast.As[ast.Expr](child); isExpr {
			s.referenced(inner)
		}
	})
}

//nolint:gocyclo
func (s *scope) collect(n ast.Node) {
	end := n.Span().End
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindGoto, ast.KindInclude, ast.KindEval:
		s.unreliable = true
	case ast.KindGlobal:
		s.unreliable = true
	case ast.KindFor, ast.KindForeach, ast.KindWhile, ast.KindDoWhile, ast.KindSwitch, ast.KindMatch:
		s.repeated = append(s.repeated, n.Span())
		if n.Kind() == ast.KindForeach {
			s.foreach(ast.Narrow[ast.Foreach](n), end)
		}
	case ast.KindTry:
		if !ast.Narrow[ast.Try](n).Finally().IsNil() {
			s.guarded = append(s.guarded, n.Span())
		}
	case ast.KindStaticVar:
		s.volatile[s.name(ast.Narrow[ast.StaticVar](n).Var())] = true
	case ast.KindCatch:
		if caught := ast.Narrow[ast.Catch](n).Var(); !caught.IsNil() {
			s.wrote(caught.Expr(), caught.Span().End)
		}
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		if assign.ByRef() {
			s.referenced(assign.Target())
			s.referenced(assign.Value())
		}
		s.wrote(assign.Target(), end)
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); !item.IsNil() && item.ByRef() {
			s.referenced(item.Value())
		}
	case ast.KindUnary:
		if unary := ast.Narrow[ast.Unary](n); steps(unary.Op()) {
			s.wrote(unary.Operand(), end)
		}
	case ast.KindPostfix:
		s.wrote(ast.Narrow[ast.Postfix](n).Operand(), end)
	case ast.KindUnset:
		ast.Children(n, func(child ast.Node) {
			if target, isExpr := ast.As[ast.Expr](child); isExpr {
				s.wrote(target, end)
			}
		})
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			if use.ByRef() {
				s.volatile[s.name(use.Var())] = true
			}
		}
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		s.call(n)
	}
}

func steps(op token.Kind) bool {
	return op == token.Increment || op == token.Decrement
}

func (s *scope) foreach(loop ast.Foreach, end uint32) {
	if loop.ByRef() {
		s.referenced(loop.Value())
		s.referenced(loop.Subject())
	}
	s.wrote(loop.Key(), end)
	s.wrote(loop.Value(), end)
}

func (s *scope) call(n ast.Node) {
	params, known := s.parameters(n)
	if n.Kind() == ast.KindCall {
		name, named := s.file.builtin(ast.Narrow[ast.Call](n))
		if !named {
			name = strings.ToLower(ast.FunctionName(s.file.src, ast.Narrow[ast.Call](n)))
		}
		bare := name[strings.LastIndex(name, namespaceSeparator)+1:]
		s.unreliable = s.unreliable || bare == token.TextExtract || bare == token.TextParseStr
	}
	for position, arg := range ast.ArgsOf(n).Args().All() {
		if arg.Placeholder() || arg.Value().IsNil() {
			continue
		}
		if !known || !arg.Name().IsNil() || arg.Unpack() || byRef(params, position) {
			s.passed(arg.Value())
		}
	}
}

func (s *scope) passed(e ast.Expr) {
	switch e.Kind() {
	case ast.KindVariable, ast.KindArrayDimFetch, ast.KindPropertyFetch:
		s.referenced(e)
	}
}

func byRef(params []parameter, position int) bool {
	if position < len(params) {
		return params[position].byRef
	}
	return len(params) > 0 && params[len(params)-1].rest && params[len(params)-1].byRef
}

func declaredParameters(params ast.Nodes[ast.Param]) []parameter {
	found := make([]parameter, 0, params.Len())
	for _, param := range params.All() {
		found = append(found, parameter{byRef: param.ByRef(), rest: param.Variadic()})
	}
	return found
}

func (s *scope) parameters(n ast.Node) ([]parameter, bool) {
	switch n.Kind() {
	case ast.KindCall:
		name, named := s.file.builtin(ast.Narrow[ast.Call](n))
		if !named {
			return nil, false
		}
		params, found := builtinParameters()[name]
		return params, found
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		object, isVariable := ast.As[ast.Variable](call.Object())
		if !isVariable || s.name(object) != token.TextThis {
			return nil, false
		}
		return s.method(ast.MethodName(s.file.src, call.Expr()))
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		if class := strings.ToLower(ast.ClassName(s.file.src, call.Class())); class != token.TextSelf && class != token.TextStatic {
			return nil, false
		}
		return s.method(ast.MethodName(s.file.src, call.Expr()))
	}
	return nil, false
}

func (s *scope) method(name string) ([]parameter, bool) {
	if s.class.IsNil() || name == "" || s.class.Kind() == ast.KindTraitDecl {
		return nil, false
	}
	var params []parameter
	found := false
	ast.Children(s.class, func(child ast.Node) {
		if method, isMethod := ast.As[ast.Method](child); isMethod && strings.EqualFold(method.Name().Span().Text(s.file.src), name) {
			params, found = declaredParameters(method.Params()), true
		}
	})
	return params, found
}

func (s *scope) segment(name string, at uint32) (int, bool) {
	if s.unreliable || s.volatile[name] || name == token.TextThis {
		return 0, false
	}
	past := 0
	for _, written := range s.writes[name] {
		if written <= at {
			past++
		}
	}
	return past, true
}
