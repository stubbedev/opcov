package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
)

const (
	propertyApp               = "app"
	methodAlias               = index.MethodAlias
	methodNeeds               = index.MethodNeeds
	methodGive                = index.MethodGive
	methodGiveTagged          = index.MethodTagged
	methodTag                 = index.MethodTag
	methodHandles             = index.MethodHandles
	contextualAttribute       = `Illuminate\Contracts\Container\ContextualAttribute`
	attributeTag              = `Illuminate\Container\Attributes\Tag`
	attributeGive             = `Illuminate\Container\Attributes\Give`
	contextualBuilderContract = `Illuminate\Contracts\Container\ContextualBindingBuilder`
	attributeBind             = `Illuminate\Container\Attributes\Bind`
)

var (
	conditionalBinders = []string{"bindif", "singletonif", "scopedif"}
	providerProperties = map[string]bool{"bindings": false, "singletons": true}
	sharedAttributes   = []string{`Illuminate\Container\Attributes\Singleton`, `Illuminate\Container\Attributes\Scoped`}
	giving             = []string{methodGive, methodGiveTagged, index.MethodConfig}
	resolvingMethods   = append([]string{methodGet}, makers...)
)

type product struct {
	class    string
	built    bool
	tag      string
	returned []ast.Expr `frozen:"-"`
}

type containerBinding struct {
	abstract    string
	product     product
	owner       string
	shared      bool
	conditional bool
}

type contextualBinding struct {
	consumer string
	containerBinding
}

type extending struct {
	abstract    string
	returned    []product
	input       bool
	owner       string
	conditional bool
}

type tagging struct {
	tag      string
	abstract string
	owner    string
}

type unnamedBinding struct {
	concrete Classes
	at       uint32
}

type bindings struct {
	unnamed    []unnamedBinding
	bound      []containerBinding
	annotated  []containerBinding
	handled    []containerBinding
	contextual []contextualBinding
	extenders  []extending
	tagged     []tagging
	untagged   bool
	altered    []string
	shared     []string
	opaque     bool
	unread     bool
	kept       []keptBinding
}

type keptBinding struct {
	containerBinding
	key     index.StaticProperty
	extends bool
	at      uint32
}

func registersBinding(member string) bool {
	_, binds := fold.Lookup(index.Binders, member)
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
	if shared, ok := index.PairBinders[name]; ok && args.Args().Len() > 0 {
		s.pairs(args.Args().At(0).Value(), shared)
		return
	}
	shared, binds := index.Binders[name]
	extends := name == methodExtend
	if !binds && !extends || args.Args().Len() == 0 {
		return
	}
	b := containerBinding{owner: s.in.Self, shared: shared, conditional: s.conditional || !container || listed(conditionalBinders, name)}
	first := args.Args().At(0).Value()
	if hinted := s.hinted(first); binds && len(hinted) > 0 {
		b.product = s.produced(first)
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
	key, static := index.ReadStaticProperty(at, s.src())
	if b.abstract, ok = s.classText(at); !ok && !static {
		s.found.typed, s.found.unread = true, true
		return
	}
	switch {
	case static && extends:
		s.found.kept = append(s.found.kept, keptBinding{containerBinding: b, key: key, extends: true, at: at.Span().Start})
		return
	case extends:
		if args.Args().Len() > 1 {
			s.extends(b, args.Args().At(1).Value())
		}
		return
	case args.Args().Len() == 1:
		b.product = product{class: b.abstract}
	case name == methodAlias:
		b.product.class, _ = s.classText(first)
	case name == methodInstance:
		b.product = s.instantiated(args.Args().At(1).Value())
	default:
		b.product = s.produced(args.Args().At(1).Value())
	}
	if static {
		s.found.kept = append(s.found.kept, keptBinding{containerBinding: b, key: key, at: at.Span().Start})
		return
	}
	s.found.bound = append(s.found.bound, b)
}

func (s *wiringScan) bindsKey(assign ast.Assign) {
	fetch, ok := ast.As[ast.ArrayDimFetch](assign.Target())
	if !ok || fetch.Dim().IsNil() || !s.containerExpr(fetch.Array()) {
		return
	}
	if abstract, ok := s.classText(fetch.Dim()); ok {
		s.found.altered = append(s.found.altered, abstract)
		return
	}
	s.found.opaque = true
	concrete := unknownClasses()
	if produced := s.produced(assign.Value()); produced.class != "" {
		concrete = knownClasses(produced.class)
	}
	s.found.unnamed = append(s.found.unnamed, unnamedBinding{concrete: concrete, at: assign.Span().Start})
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

func (s *wiringScan) extends(b containerBinding, extender ast.Expr) {
	found := extending{abstract: b.abstract, owner: b.owner, conditional: b.conditional}
	params, returned := callbackReturns(extender)
	given := ""
	if params.Len() > 0 {
		given = ast.VariableName(s.source.Src, params.At(0).Var())
	}
	for _, value := range returned {
		if v, ok := ast.As[ast.Variable](value); ok && ast.VariableName(s.source.Src, v) == given {
			found.input = true
		} else {
			found.returned = append(found.returned, s.made(value))
		}
	}
	if len(returned) == 0 {
		found.returned = []product{{}}
	}
	s.found.extenders = append(s.found.extenders, found)
}

func callbackReturns(e ast.Expr) (params ast.Nodes[ast.Param], returned []ast.Expr) {
	switch e.Kind() {
	case ast.KindArrowFunction:
		fn := ast.Narrow[ast.ArrowFunction](e)
		return fn.Params(), []ast.Expr{fn.Body()}
	case ast.KindClosure:
		fn := ast.Narrow[ast.Closure](e)
		return fn.Params(), returnsOf(fn.Body().Node())
	}
	return ast.Nodes[ast.Param]{}, nil
}

func returnsOf(body ast.Node) []ast.Expr {
	var returned []ast.Expr
	codex.WalkOwnCode(body, func(n ast.Node) bool {
		if ret, ok := ast.As[ast.Return](n); ok && !ret.Value().IsNil() {
			returned = append(returned, ret.Value())
		}
		return n.Kind() != ast.KindClosure && n.Kind() != ast.KindArrowFunction
	})
	return returned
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

func (s *wiringScan) produced(e ast.Expr) product {
	if class, ok := s.classText(e); ok {
		return product{class: class}
	}
	_, returned := callbackReturns(e)
	if len(returned) == 1 {
		if made := s.made(returned[0]); made.class != "" {
			return made
		}
	}
	if hinted := s.hinted(e); len(hinted) == 1 {
		return product{class: hinted[0], built: true}
	}
	return product{returned: returned}
}

func (s *wiringScan) instantiated(e ast.Expr) product {
	created, ok := ast.As[ast.New](e)
	if !ok {
		return product{}
	}
	ref, _ := codex.ClassOf(created.Class(), s.src())
	return product{class: ref.Name, built: ref.Name != ""}
}

func (s *wiringScan) made(e ast.Expr) product {
	var args ast.ArgList
	switch e.Kind() {
	case ast.KindNew:
		return s.instantiated(e)
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if !listed(makingFunctions, ast.FunctionName(s.source.Src, call)) {
			return product{}
		}
		args = call.Args()
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if name, ok := memberName(call.Name(), s.source.Src); !ok || !listed(resolvingMethods, name) {
			return product{}
		}
		args = call.Args()
	default:
		return product{}
	}
	if args.Args().Len() == 0 {
		return product{}
	}
	class, _ := s.classText(args.Args().At(0).Value())
	return product{class: class}
}

func (s *wiringScan) tags(args ast.ArgList) {
	if args.Args().Len() < 2 {
		return
	}
	abstracts, read := s.texts(args.Args().At(0).Value())
	var tags []string
	for i, arg := range args.Args().All() {
		if i == 0 {
			continue
		}
		named, ok := s.texts(arg.Value())
		s.found.untagged = s.found.untagged || !ok || arg.Unpack()
		tags = append(tags, named...)
	}
	if !read {
		abstracts = []string{""}
	}
	for _, tag := range tags {
		for _, abstract := range abstracts {
			s.found.tagged = append(s.found.tagged, tagging{tag: tag, abstract: abstract, owner: s.in.Self})
		}
	}
}

func (s *wiringScan) handles(args ast.ArgList) {
	if args.Args().Len() < 2 {
		return
	}
	attribute, _ := s.classText(args.Args().At(0).Value())
	s.found.handled = append(s.found.handled, containerBinding{abstract: attribute, product: s.produced(args.Args().At(1).Value()), owner: s.in.Self})
}

func (s *wiringScan) texts(e ast.Expr) ([]string, bool) {
	if text, ok := s.classText(e); ok {
		return []string{text}, true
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
		text, ok := s.classText(item.Value())
		if !ok {
			return nil, false
		}
		found = append(found, text)
	}
	return found, true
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
			s.found.bound = append(s.found.bound, containerBinding{abstract: abstract, product: product{class: concrete}, owner: s.in.Self, shared: shared})
		}
	}
}

func (s *wiringScan) attribution(groups ast.Nodes[ast.AttributeGroup]) []parameterAttribute {
	var found []parameterAttribute
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			ref, ok := codex.ClassNamed(attribute.Name(), s.src())
			if !ok {
				continue
			}
			text := ""
			if args := attribute.Args().Args(); args.Len() > 0 {
				text, _ = s.classText(args.At(0).Value())
			}
			found = append(found, parameterAttribute{class: ref.Name, text: text})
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
				s.found.annotated = append(s.found.annotated, containerBinding{abstract: s.in.Self, product: product{class: concrete}, conditional: args.Len() > 1})
			}
		}
	}
}
