package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
)

const deepestFlow = 16

type flowSite struct {
	args        ast.ArgList
	within      string
	conditional bool
}

type flowAssignment struct {
	value       ast.Expr
	conditional bool
}

type classFlow struct {
	methods  map[string]ast.Method
	assigned map[variableIn][]flowAssignment
	called   map[string][]flowSite
}

type variableIn struct{ method, name string }

type flowFrame struct {
	method string
	given  map[string]flowValue
	depth  int
}

type flowValue struct {
	value ast.Expr
	in    *flowFrame
}

type contextualBuilder struct {
	consumers   []string
	needs       string
	conditional bool
}

func (s *wiringScan) flows() *classFlow {
	if s.flow.methods == nil {
		*s.flow = classFlow{methods: map[string]ast.Method{}, assigned: map[variableIn][]flowAssignment{}, called: map[string][]flowSite{}}
		ast.Children(s.root, func(n ast.Node) { s.follow(n, "", false) })
	}
	return s.flow
}

func (s *wiringScan) follow(n ast.Node, method string, conditional bool) {
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		return
	case ast.KindMethod:
		m := ast.Narrow[ast.Method](n)
		method, conditional = strings.ToLower(m.Name().Span().Text(s.source.Src)), false
		s.flow.methods[method] = m
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		if v, ok := ast.As[ast.Variable](assign.Target()); ok {
			at := variableIn{method, ast.VariableName(s.source.Src, v)}
			known := flowAssignment{value: assign.Value(), conditional: conditional}
			if assign.ByRef() || assign.Op() != token.Equals {
				known.value = ast.Expr{}
			}
			s.flow.assigned[at] = append(s.flow.assigned[at], known)
		}
	case ast.KindMethodCall, ast.KindStaticCall:
		if called, args, ok := s.ownCall(ast.Narrow[ast.Expr](n)); ok {
			s.flow.called[called] = append(s.flow.called[called], flowSite{args: args, within: method, conditional: conditional})
		}
	}
	conditional = conditional || slices.Contains(branching, n.Kind())
	ast.Children(n, func(child ast.Node) { s.follow(child, method, conditional) })
}

func (s *wiringScan) ownCall(e ast.Expr) (string, ast.ArgList, bool) {
	switch e.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		name, ok := memberName(call.Name(), s.source.Src)
		return strings.ToLower(name), call.Args(), ok && codex.IsThis(call.Object(), s.source.Src)
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		name, ok := memberName(call.Name(), s.source.Src)
		return strings.ToLower(name), call.Args(), ok && codex.ClassKeyword(call.Class(), s.source.Src)
	}
	return "", ast.ArgList{}, false
}

func parameterAt(m ast.Method, src, name string) int {
	at := 0
	for _, param := range m.Params().All() {
		if ast.VariableName(src, param.Var()) == name {
			return at
		}
		at++
	}
	return -1
}

func bareArgument(args ast.ArgList, at int) (ast.Expr, bool) {
	for i, arg := range args.Args().All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			return ast.Expr{}, false
		}
		if i == at {
			return arg.Value(), true
		}
	}
	return ast.Expr{}, false
}

func (s *wiringScan) held(e ast.Expr, in *flowFrame) (values []flowValue, conditional, ok bool) {
	v, isVariable := ast.As[ast.Variable](e)
	if !isVariable || in.depth > deepestFlow {
		return nil, false, false
	}
	flow, name := s.flows(), ast.VariableName(s.source.Src, v)
	assigned := flow.assigned[variableIn{in.method, name}]
	method, declared := flow.methods[in.method]
	at := -1
	if declared {
		at = parameterAt(method, s.source.Src, name)
	}
	switch {
	case at < 0 && len(assigned) == 1 && !assigned[0].conditional && !assigned[0].value.IsNil():
		return []flowValue{{assigned[0].value, &flowFrame{method: in.method, given: in.given, depth: in.depth + 1}}}, false, true
	case at < 0 || len(assigned) > 0:
		return nil, false, false
	}
	if given, ok := in.given[name]; ok {
		return []flowValue{given}, false, !given.value.IsNil()
	}
	if in.given != nil || !isPrivate(method.Modifiers()) {
		return nil, false, false
	}
	for _, site := range flow.called[in.method] {
		value, ok := bareArgument(site.args, at)
		if !ok {
			return nil, false, false
		}
		conditional = conditional || site.conditional
		values = append(values, flowValue{value, &flowFrame{method: site.within, depth: in.depth + 1}})
	}
	return values, conditional, true
}

func isPrivate(modifiers ast.Nodes[ast.Modifier]) bool {
	for _, m := range modifiers.All() {
		if m.Token() == token.Private {
			return true
		}
	}
	return false
}

func (s *wiringScan) flowTexts(e ast.Expr, in *flowFrame) ([]string, bool) {
	if texts, ok := s.texts(e); ok {
		return texts, true
	}
	values, _, ok := s.held(e, in)
	var found []string
	for _, held := range values {
		texts, read := s.flowTexts(held.value, held.in)
		found, ok = append(found, texts...), ok && read
	}
	return found, ok
}

func (s *wiringScan) contextualBuilders(e ast.Expr, in *flowFrame) ([]contextualBuilder, bool) {
	if in.depth > deepestFlow {
		return nil, false
	}
	if e.Kind() == ast.KindVariable {
		values, conditional, ok := s.held(e, in)
		var found []contextualBuilder
		for _, held := range values {
			built, read := s.contextualBuilders(held.value, held.in)
			for _, b := range built {
				b.conditional = b.conditional || conditional
				found = append(found, b)
			}
			ok = ok && read
		}
		return found, ok
	}
	if called, args, ok := s.ownCall(e); ok {
		return s.returnedBuilders(called, args, in)
	}
	member, args, on := builderCall(e)
	name, ok := memberName(member, s.source.Src)
	if !ok || args.IsNil() || args.Args().Len() == 0 {
		return nil, false
	}
	first := args.Args().At(0).Value()
	switch strings.ToLower(name) {
	case methodWhen:
		consumers, ok := s.flowTexts(first, in)
		return []contextualBuilder{{consumers: consumers}}, ok
	case methodNeeds:
		if on.IsNil() {
			return nil, false
		}
		needs, read := s.flowTexts(first, in)
		builders, ok := s.contextualBuilders(on, in)
		var found []contextualBuilder
		for _, b := range builders {
			for _, b.needs = range needs {
				found = append(found, b)
			}
		}
		return found, ok && read
	}
	return nil, false
}

func builderCall(e ast.Expr) (member ast.Expr, args ast.ArgList, on ast.Expr) {
	switch e.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		return call.Name(), call.Args(), call.Object()
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		return call.Name(), call.Args(), ast.Expr{}
	}
	return e, ast.ArgList{}, ast.Expr{}
}

func (s *wiringScan) returnedBuilders(called string, args ast.ArgList, in *flowFrame) ([]contextualBuilder, bool) {
	method, ok := s.flows().methods[called]
	if !ok || method.Body().IsNil() {
		return nil, false
	}
	frame := &flowFrame{method: called, given: map[string]flowValue{}, depth: in.depth + 1}
	at := 0
	for _, param := range method.Params().All() {
		value, _ := bareArgument(args, at)
		frame.given[ast.VariableName(s.source.Src, param.Var())] = flowValue{value, in}
		at++
	}
	returned := index.Returned(method.Body())
	var found []contextualBuilder
	for _, value := range returned {
		built, read := s.contextualBuilders(value, frame)
		found, ok = append(found, built...), ok && read
	}
	return found, ok && len(returned) > 0
}

func (s *wiringScan) gives(call ast.MethodCall, member string) {
	if !listed(giving, member) {
		return
	}
	builders, read := s.contextualBuilders(call.Object(), &flowFrame{method: s.within})
	for _, b := range builders {
		read = read && b.needs != ""
	}
	if !read {
		s.givesUnread(call.Object())
		return
	}
	s.found.given[call.Span().Start] = true
	for _, b := range builders {
		bound := containerBinding{abstract: b.needs, owner: s.in.Self, conditional: s.conditional || b.conditional}
		if args := call.Args().Args(); args.Len() > 0 {
			switch strings.ToLower(member) {
			case methodGive:
				bound.product = s.produced(args.At(0).Value())
			case methodGiveTagged:
				bound.product.tag, _ = s.classText(args.At(0).Value())
			}
		}
		for _, consumer := range b.consumers {
			s.found.contextual = append(s.found.contextual, contextualBinding{consumer: consumer, containerBinding: bound})
		}
	}
}

func (s *wiringScan) givesUnread(object ast.Expr) {
	member, args, _ := builderCall(object)
	if name, ok := memberName(member, s.source.Src); !ok || !strings.EqualFold(name, methodNeeds) || args.Args().Len() == 0 {
		s.found.typed, s.found.unread = true, true
		return
	}
	needs, ok := s.flowTexts(args.Args().At(0).Value(), &flowFrame{method: s.within})
	s.found.opaque = s.found.opaque || !ok
	s.found.altered = append(s.found.altered, needs...)
}
