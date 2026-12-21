package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"

	"github.com/stubbedev/opcov/internal/index"
)

const (
	propertyApp      = "app"
	methodAlias      = "alias"
	methodNeeds      = "needs"
	methodGive       = "give"
	attributeBind    = `Illuminate\Container\Attributes\Bind`
	builderBinds     = "withbindings"
	builderSingleton = "withsingletons"
)

var (
	binders = map[string]bool{
		methodBind: false, "bindif": false, "singleton": true, "singletonif": true, "scoped": true, "scopedif": true, methodInstance: true, methodAlias: false,
	}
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
	extended   []string
	shared     []string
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
	shared, binds := binders[name]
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
	abstract, ok := s.classText(first)
	if !ok {
		return
	}
	if extends {
		s.found.extended = append(s.found.extended, abstract)
		return
	}
	b.abstract = abstract
	switch {
	case args.Args().Len() == 1:
		b.concrete = abstract
	case name == methodAlias:
		b.concrete = abstract
		if b.abstract, ok = s.classText(args.Args().At(1).Value()); !ok {
			return
		}
	default:
		b.concrete = s.produced(args.Args().At(1).Value(), name == methodInstance)
	}
	s.found.bound = append(s.found.bound, b)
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
		return
	}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		concrete, _ := s.classText(item.Value())
		abstract := concrete
		if !item.Key().IsNil() {
			if key, ok := s.classText(item.Key()); ok {
				abstract = key
			}
		}
		if abstract != "" {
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
		return
	}
	abstract, ok := s.classText(needs.Args().Args().At(0).Value())
	if !ok {
		return
	}
	when, ok := s.calledWithin(needs.Object(), methodWhen)
	if !ok {
		return
	}
	b := containerBinding{abstract: abstract, conditional: s.conditional}
	if strings.EqualFold(member, methodGive) && call.Args().Args().Len() > 0 {
		b.concrete = s.produced(call.Args().Args().At(0).Value(), false)
	}
	for _, consumer := range s.consumers(when.Args().Args().At(0).Value()) {
		s.found.contextual = append(s.found.contextual, contextualBinding{consumer: consumer, containerBinding: b})
	}
}

func (s *wiringScan) calledWithin(e ast.Expr, method string) (ast.MethodCall, bool) {
	call, ok := ast.As[ast.MethodCall](e)
	if !ok || call.Args().Args().Len() == 0 {
		return ast.MethodCall{}, false
	}
	name, ok := memberName(call.Name(), s.source.Src)
	return call, ok && strings.EqualFold(name, method)
}

func (s *wiringScan) consumers(e ast.Expr) []string {
	if class, ok := s.classText(e); ok {
		return []string{class}
	}
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return nil
	}
	var found []string
	for _, item := range array.Items().All() {
		if !item.IsNil() {
			found = append(found, s.consumers(item.Value())...)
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
	extended   map[string]bool
	shared     map[string]bool
}

func newContainer(h *index.Hierarchy, all []*wiring) *container {
	c := &container{h: h, bound: map[string][]containerBinding{}, contextual: map[consumerNeed][]containerBinding{}, extended: map[string]bool{}, shared: map[string]bool{}}
	for _, w := range all {
		for _, b := range w.bound {
			at := c.key(b.abstract)
			c.bound[at] = append(c.bound[at], b)
			c.shared[at] = c.shared[at] || b.shared
		}
		for _, b := range w.contextual {
			at := consumerNeed{consumer: c.key(b.consumer), needs: c.key(b.abstract)}
			c.contextual[at] = append(c.contextual[at], b.containerBinding)
		}
		for _, abstract := range w.extended {
			c.extended[c.key(abstract)] = true
		}
		for _, class := range w.shared {
			c.shared[c.key(class)] = true
		}
	}
	return c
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

func (c *container) resolve(abstract string, given []containerBinding, through []string) (string, bool) {
	at := c.key(abstract)
	if c.extended[at] || slices.Contains(through, at) {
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
	return len(c.bound[at]) == 0 && !c.extended[at] && c.h.Instantiable(class) && c.h.Declares(class)
}

func (c *container) shares(class string) bool { return c.shared[c.key(class)] }
