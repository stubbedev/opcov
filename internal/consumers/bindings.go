package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
)

const (
	propertyApp       = "app"
	methodAlias       = index.MethodAlias
	methodNeeds       = "needs"
	methodGive        = index.MethodGive
	attributeGive     = `Illuminate\Container\Attributes\Give`
	contextualBuilder = `Illuminate\Contracts\Container\ContextualBindingBuilder`
	attributeBind     = `Illuminate\Container\Attributes\Bind`
	builderBinds      = "withbindings"
	builderSingleton  = "withsingletons"
)

var (
	conditionalBinders = []string{"bindif", "singletonif", "scopedif"}
	providerProperties = map[string]bool{"bindings": false, "singletons": true}
	pairBinders        = map[string]bool{builderBinds: false, builderSingleton: true}
	sharedAttributes   = []string{`Illuminate\Container\Attributes\Singleton`, `Illuminate\Container\Attributes\Scoped`}
	giving             = []string{methodGive, "givetagged", "giveconfig"}
)

type containerBinding struct {
	abstract    string
	concrete    string
	shared      bool
	conditional bool
}

type contextualBinding struct {
	consumer string
	containerBinding
}

type bindings struct {
	bound      []containerBinding
	contextual []contextualBinding
	extenders  []containerBinding
	altered    []string
	shared     []string
	opaque     bool
}

func registersBinding(member string) bool {
	_, binds := index.Binders[strings.ToLower(member)]
	return binds || strings.EqualFold(member, methodExtend)
}

func (s *wiringScan) containerExpr(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable:
		return ast.VariableName(s.source.Src, ast.Narrow[ast.Variable](e)) == propertyApp
	case ast.KindPropertyFetch:
		name, ok := ownProperty(e, s.source.Src)
		return ok && name == propertyApp
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		return call.Args().Args().Len() == 0 && strings.EqualFold(ast.FunctionName(s.source.Src, call), functionApp)
	}
	return false
}

func (s *wiringScan) binding(member string, args ast.ArgList, container bool) {
	name := strings.ToLower(member)
	if shared, ok := pairBinders[name]; ok && args.Args().Len() > 0 {
		s.pairs(args.Args().At(0).Value(), shared)
		return
	}
	shared, binds := index.Binders[name]
	extends := name == methodExtend
	if !binds && !extends || args.Args().Len() == 0 {
		return
	}
	b := containerBinding{shared: shared, conditional: s.conditional || !container || listed(conditionalBinders, name)}
	first := args.Args().At(0).Value()
	if hinted := s.hinted(first); binds && len(hinted) > 0 {
		b.concrete = s.produced(first, false)
		b.conditional = b.conditional || len(hinted) > 1
		for _, b.abstract = range hinted {
			s.found.bound = append(s.found.bound, b)
		}
		return
	}
	at, ok := abstractOf(member, args)
	if !ok {
		return
	}
	if b.abstract, ok = s.classText(at); !ok {
		s.found.typed = true
		return
	}
	switch {
	case extends:
		if args.Args().Len() > 1 && !s.returnsGiven(args.Args().At(1).Value()) {
			b.concrete = s.produced(args.Args().At(1).Value(), false)
			s.found.extenders = append(s.found.extenders, b)
		}
		return
	case args.Args().Len() == 1:
		b.concrete = b.abstract
	case name == methodAlias:
		b.concrete, _ = s.classText(first)
	default:
		b.concrete = s.produced(args.Args().At(1).Value(), name == methodInstance)
	}
	s.found.bound = append(s.found.bound, b)
}

func (s *wiringScan) bindsKey(target ast.Expr) {
	fetch, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok || fetch.Dim().IsNil() || !s.containerExpr(fetch.Array()) {
		return
	}
	if abstract, ok := s.classText(fetch.Dim()); ok {
		s.found.altered = append(s.found.altered, abstract)
	} else {
		s.found.opaque = true
	}
}

func abstractOf(member string, args ast.ArgList) (ast.Expr, bool) {
	at := 0
	if strings.EqualFold(member, methodAlias) {
		at = 1
	}
	if args.Args().Len() <= at {
		return ast.Expr{}, false
	}
	return args.Args().At(at).Value(), true
}

func (s *wiringScan) returnsGiven(extender ast.Expr) bool {
	var params ast.Nodes[ast.Param]
	var returned []ast.Expr
	switch extender.Kind() {
	case ast.KindArrowFunction:
		fn := ast.Narrow[ast.ArrowFunction](extender)
		params, returned = fn.Params(), []ast.Expr{fn.Body()}
	case ast.KindClosure:
		fn := ast.Narrow[ast.Closure](extender)
		params = fn.Params()
		codex.WalkOwnCode(fn.Body().Node(), func(n ast.Node) bool {
			if ret, ok := ast.As[ast.Return](n); ok {
				returned = append(returned, ret.Value())
			}
			return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
		})
	}
	if params.Len() == 0 || len(returned) == 0 {
		return false
	}
	given := ast.VariableName(s.source.Src, params.At(0).Var())
	return !slices.ContainsFunc(returned, func(value ast.Expr) bool {
		v, ok := ast.As[ast.Variable](value)
		return !ok || ast.VariableName(s.source.Src, v) != given
	})
}

func (s *wiringScan) hinted(e ast.Expr) []string {
	var hint ast.Type
	switch e.Kind() {
	case ast.KindClosure:
		hint = ast.Narrow[ast.Closure](e).ReturnType()
	case ast.KindArrowFunction:
		hint = ast.Narrow[ast.ArrowFunction](e).ReturnType()
	}
	if hint.IsNil() {
		return nil
	}
	alternatives := []ast.Type{hint}
	if union, ok := ast.As[ast.UnionType](hint); ok {
		alternatives = alternatives[:0]
		for _, alternative := range union.Types().All() {
			alternatives = append(alternatives, alternative)
		}
	}
	var found []string
	for _, alternative := range alternatives {
		if named, ok := ast.As[ast.NamedType](alternative); ok {
			if ref, ok := codex.ClassNamed(named.Name(), s.src()); ok {
				found = append(found, ref.Name)
			}
		}
	}
	return found
}

func (s *wiringScan) produced(e ast.Expr, instance bool) string {
	if class, ok := s.classText(e); ok && !instance {
		return class
	}
	switch e.Kind() {
	case ast.KindNew:
		if ref, ok := codex.ClassOf(ast.Narrow[ast.New](e).Class(), s.src()); ok {
			return ref.Name
		}
	case ast.KindArrowFunction:
		return s.made(ast.Narrow[ast.ArrowFunction](e).Body())
	case ast.KindClosure:
		body := ast.Narrow[ast.Closure](e).Body()
		if body.Stmts().Len() == 1 {
			if returned, ok := ast.As[ast.Return](body.Stmts().At(0)); ok && !returned.Value().IsNil() {
				return s.made(returned.Value())
			}
		}
	}
	return ""
}

func (s *wiringScan) made(e ast.Expr) string {
	var args ast.ArgList
	switch e.Kind() {
	case ast.KindNew:
		return s.produced(e, false)
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if !listed(makingFunctions, ast.FunctionName(s.source.Src, call)) {
			return ""
		}
		args = call.Args()
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if name, ok := memberName(call.Name(), s.source.Src); !ok || !listed(append(makers, methodGet), name) {
			return ""
		}
		args = call.Args()
	}
	if args.IsNil() || args.Args().Len() == 0 {
		return ""
	}
	class, _ := s.classText(args.Args().At(0).Value())
	return class
}

func (s *wiringScan) pairs(e ast.Expr, shared bool) {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		s.found.opaque = s.found.opaque || !e.IsNil() && e.Kind() != ast.KindConstFetch
		return
	}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		concrete, _ := s.classText(item.Value())
		abstract := concrete
		if !item.Key().IsNil() {
			abstract, _ = s.classText(item.Key())
		}
		if abstract == "" {
			s.found.opaque = true
		} else {
			s.found.bound = append(s.found.bound, containerBinding{abstract: abstract, concrete: concrete, shared: shared})
		}
	}
}

func (s *wiringScan) contextual(call ast.MethodCall, member string) {
	if !listed(giving, member) {
		return
	}
	needs, ok := s.calledWithin(call.Object(), methodNeeds)
	if !ok {
		s.found.typed = true
		return
	}
	abstract, ok := s.classText(needs.first)
	if !ok {
		s.found.opaque = true
		return
	}
	var consumers []string
	when, read := s.calledWithin(needs.on, methodWhen)
	if read {
		consumers, read = s.consumers(when.first)
	}
	if !read {
		s.found.altered = append(s.found.altered, abstract)
		return
	}
	b := containerBinding{abstract: abstract, conditional: s.conditional}
	if strings.EqualFold(member, methodGive) && call.Args().Args().Len() > 0 {
		b.concrete = s.produced(call.Args().Args().At(0).Value(), false)
	}
	for _, consumer := range consumers {
		s.found.contextual = append(s.found.contextual, contextualBinding{consumer: consumer, containerBinding: b})
	}
}

type builderCall struct {
	on    ast.Expr
	first ast.Expr
}

func (s *wiringScan) calledWithin(e ast.Expr, method string) (builderCall, bool) {
	if v, ok := ast.As[ast.Variable](e); ok {
		e = s.builders[ast.VariableName(s.source.Src, v)]
	}
	if e.IsNil() {
		return builderCall{}, false
	}
	var found builderCall
	var member ast.Expr
	var args ast.ArgList
	switch e.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		found.on, member, args = call.Object(), call.Name(), call.Args()
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		member, args = call.Name(), call.Args()
	default:
		return builderCall{}, false
	}
	if args.Args().Len() == 0 {
		return builderCall{}, false
	}
	found.first = args.Args().At(0).Value()
	name, ok := memberName(member, s.source.Src)
	return found, ok && strings.EqualFold(name, method)
}

func (s *wiringScan) keepsBuilder(assign ast.Assign) {
	v, ok := ast.As[ast.Variable](assign.Target())
	if !ok {
		return
	}
	name := ast.VariableName(s.source.Src, v)
	if _, again := s.builders[name]; again || s.conditional || assign.ByRef() || assign.Op() != token.Equals {
		s.builders[name] = ast.Expr{}
		return
	}
	s.builders[name] = assign.Value()
}

func (s *wiringScan) consumers(e ast.Expr) ([]string, bool) {
	if class, ok := s.classText(e); ok {
		return []string{class}, true
	}
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	var found []string
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		class, ok := s.classText(item.Value())
		if !ok {
			return nil, false
		}
		found = append(found, class)
	}
	return found, true
}

func (s *wiringScan) attribution(groups ast.Nodes[ast.AttributeGroup]) attribution {
	var found attribution
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			found.resolves = true
			ref, ok := codex.ClassNamed(attribute.Name(), s.src())
			if args := attribute.Args().Args(); ok && strings.EqualFold(ref.Name, attributeGive) && args.Len() > 0 {
				found.gives, _ = s.classText(args.At(0).Value())
			}
		}
	}
	return found
}

func (s *wiringScan) classAttributes(groups ast.Nodes[ast.AttributeGroup]) {
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			ref, ok := codex.ClassNamed(attribute.Name(), s.src())
			if !ok {
				continue
			}
			switch args := attribute.Args().Args(); {
			case listed(sharedAttributes, ref.Name):
				s.found.shared = append(s.found.shared, s.in.Self)
			case strings.EqualFold(ref.Name, attributeBind) && args.Len() > 0:
				concrete, _ := s.classText(args.At(0).Value())
				s.found.bound = append(s.found.bound, containerBinding{abstract: s.in.Self, concrete: concrete, conditional: args.Len() > 1})
			}
		}
	}
}

type consumerNeed struct{ consumer, needs string }

type container struct {
	h          *index.Hierarchy
	bound      map[string][]containerBinding
	contextual map[consumerNeed][]containerBinding
	altered    map[string]bool
	roots      map[string]Classes
	shared     map[string]bool
	opaque     bool
}

func newContainer(h *index.Hierarchy, all []bindings) *container {
	c := &container{h: h, bound: map[string][]containerBinding{}, contextual: map[consumerNeed][]containerBinding{}, altered: map[string]bool{}, roots: map[string]Classes{}, shared: map[string]bool{}}
	extenders := map[string][]containerBinding{}
	for _, w := range all {
		c.opaque = c.opaque || w.opaque
		for _, b := range w.bound {
			at := c.key(b.abstract)
			c.bound[at] = append(c.bound[at], b)
			c.shared[at] = c.shared[at] || b.shared
		}
		for _, b := range w.contextual {
			at := consumerNeed{consumer: c.key(b.consumer), needs: c.key(b.abstract)}
			c.contextual[at] = append(c.contextual[at], b.containerBinding)
		}
		for _, b := range w.extenders {
			at := c.key(b.abstract)
			c.altered[at] = true
			extenders[at] = append(extenders[at], b)
		}
		for _, abstract := range w.altered {
			c.altered[c.key(abstract)] = true
		}
		for _, class := range w.shared {
			c.shared[c.key(class)] = true
		}
	}
	c.rebound(extenders)
	return c
}

func (c *container) rebound(extenders map[string][]containerBinding) {
	several := map[string][]containerBinding{}
	for at, bound := range c.bound {
		if len(bound) > 1 {
			several[at] = slices.Clone(bound)
		}
	}
	for at, extending := range extenders {
		several[at] = slices.Concat(c.bound[at], extending)
	}
	for _, alternatives := range several {
		root, ok := c.h.Bound(alternatives[0].abstract)
		if !ok {
			continue
		}
		at := c.key(root)
		for _, b := range alternatives {
			reached := unknownClasses()
			if class, ok := c.h.Bound(b.concrete); ok {
				reached = knownClasses(class)
			}
			c.roots[at] = c.roots[at].and(reached)
		}
	}
}

func (c *container) facadeRoots(facades Classes) Classes {
	roots := facades.facadeRoots(c.h)
	for _, root := range roots.Known {
		roots = roots.and(c.roots[c.key(root)])
	}
	return roots
}

func (c *container) key(name string) string { return strings.ToLower(c.h.Canonical(name)) }

func (c *container) binds(consumer, needs string) bool {
	return len(c.contextual[consumerNeed{consumer: c.key(consumer), needs: c.key(needs)}]) > 0 || len(c.bound[c.key(needs)]) > 0
}

func (c *container) received(consumer, needs string) (string, bool) {
	given := c.contextual[consumerNeed{consumer: c.key(consumer), needs: c.key(needs)}]
	if len(given) == 0 {
		given = c.bound[c.key(needs)]
	}
	return c.resolve(needs, given, nil)
}

func (c *container) given(class string) (string, bool) {
	if class == "" {
		return "", false
	}
	return c.resolve(class, c.bound[c.key(class)], nil)
}

func (c *container) resolve(abstract string, given []containerBinding, through []string) (string, bool) {
	at := c.key(abstract)
	if c.opaque || c.altered[at] || slices.Contains(through, at) {
		return "", false
	}
	if len(given) == 0 {
		return c.h.Canonical(abstract), c.h.Instantiable(abstract)
	}
	b := given[0]
	if len(given) > 1 || b.conditional || b.concrete == "" {
		return "", false
	}
	if c.key(b.concrete) == at {
		return c.resolve(abstract, nil, through)
	}
	return c.resolve(b.concrete, c.bound[c.key(b.concrete)], append(through, at))
}

func (c *container) builds(class string) bool {
	at := c.key(class)
	return !c.opaque && len(c.bound[at]) == 0 && !c.altered[at] && c.h.Instantiable(class) && c.h.Declares(class)
}

func (c *container) shares(class string) bool { return c.shared[c.key(class)] }
