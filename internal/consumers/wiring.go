package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodMakeWith = "makewith"
	parametersName = "parameters"
	methodSetValue = "setValue"

	reflectionProperty = "ReflectionProperty"

	anyNumber = -1
)

var (
	makers            = []string{methodMake, methodMakeWith, functionMake}
	makingFunctions   = []string{functionApp, functionMake}
	containerFacades  = []string{laravelAppFacade, laravelAppAlias, `Illuminate\Container\Container`}
	reflectiveWriters = []string{
		"newinstancewithoutconstructor", "newlazyghost", "newlazyproxy", "resetaslazyghost", "resetaslazyproxy", "setrawvalue", "setrawvaluewithoutlazyinitialization",
	}
	branching = []ast.Kind{
		ast.KindIf, ast.KindTernary, ast.KindSwitch, ast.KindMatch, ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach, ast.KindClosure, ast.KindArrowFunction,
	}
)

type supplied struct {
	arguments int
	objects   []Classes
}

type making struct {
	supplied
	class   string
	below   bool
	names   []string
	partial bool
}

func (m making) builds(h *index.Hierarchy, runtime string) bool {
	if m.class == "" {
		return true
	}
	return strings.EqualFold(m.class, runtime) || m.below && h.Is(runtime, m.class)
}

func (m making) gives(h *index.Hierarchy, constructor codex.Member, at int) bool {
	if m.partial {
		return slices.Contains(m.names, bareName(constructor.Param(at).Name()))
	}
	return m.class != "" || m.fits(h, constructor)
}

func (s supplied) fits(h *index.Hierarchy, constructor codex.Member) bool {
	i := 0
	for param := range constructor.Params() {
		optional := param.Flags()&(symbols.Optional|symbols.Variadic) != 0
		if s.arguments != anyNumber && i >= s.arguments && !optional {
			return false
		}
		if i < len(s.objects) && !accepts(h, param.Type(), s.objects[i]) {
			return false
		}
		i++
	}
	return true
}

func (s supplied) forCopy(user, parent string) supplied {
	objects := make([]Classes, len(s.objects))
	for i, object := range s.objects {
		objects[i] = object.forCopy(user, parent)
	}
	s.objects = objects
	return s
}

func (s supplied) constructs(h *index.Hierarchy, class string) bool {
	constructor, ok := h.Lookup(target.Method, class, token.TextConstructor)
	return !ok || s.fits(h, constructor.Member())
}

func (r NewUse) mayRun(h *index.Hierarchy, class, method string) bool {
	return slices.ContainsFunc(h.Runtimes(class), func(runtime string) bool {
		return extension.HasPrefixFold(runtime, r.Prefix) && h.Runs(runtime, class, method) && r.Supplied.constructs(h, runtime)
	})
}

func (c *collector) supplied(args ast.ArgList) supplied {
	s := supplied{arguments: argumentCount(args)}
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !arg.Name().IsNil() {
			break
		}
		s.objects = append(s.objects, c.types(arg.Value().ID()))
	}
	return s
}

func accepts(h *index.Hierarchy, declared types.Type, given Classes) bool {
	if declared.IsNil() || given.Open {
		return true
	}
	if len(given.Known) == 0 {
		for atom := range declared.Atoms() {
			if atom.Kind() != types.KindNamed {
				return true
			}
		}
		return false
	}
	return slices.ContainsFunc(given.Known, func(class string) bool {
		for atom := range declared.Atoms() {
			if acceptsObject(h, atom, class) {
				return true
			}
		}
		return false
	})
}

func acceptsObject(h *index.Hierarchy, atom types.Type, given string) bool {
	switch atom.Kind() {
	case types.KindNamed:
		return mayBe(h, given, atom.Class())
	case types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit, types.KindScalar, types.KindNumeric, types.KindArrayKey:
		return stringable(h, given)
	case types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit,
		types.KindArray, types.KindList, types.KindShape, types.KindNull, types.KindResource, types.KindNever, types.KindVoid:
		return false
	}
	return true
}

func mayBe(h *index.Hierarchy, given, wanted string) bool {
	return slices.ContainsFunc(h.Runtimes(given), func(runtime string) bool { return h.Is(runtime, wanted) }) || h.Is(wanted, given)
}

func stringable(h *index.Hierarchy, class string) bool {
	return slices.ContainsFunc(h.Runtimes(class), func(runtime string) bool {
		_, ok := h.Declaring(target.Method, runtime, token.TextToString)
		return ok
	})
}

type propertyWrites struct {
	names       map[string]bool
	any         bool
	constructed map[string]int
}

func newPropertyWrites() *propertyWrites {
	return &propertyWrites{names: map[string]bool{}, constructed: map[string]int{}}
}

func (w *propertyWrites) covers(property string) bool { return w.any || w.names[property] }

type parameterRef struct{ class, parameter string }

func parameterOf(class, parameter string) parameterRef {
	return parameterRef{class: strings.ToLower(class), parameter: parameter}
}

type parameterAttribute struct {
	class string
	text  string
}

type parameterUse struct {
	handed int
	read   bool
}

type wiring struct {
	makings    []making
	typed      bool
	writes     map[string]*propertyWrites
	everywhere *propertyWrites
	getters    map[memberRef]string
	attributed map[parameterRef][]parameterAttribute
	uses       map[parameterRef]parameterUse
	forwarded  map[string][]string
	given      map[uint32]bool
	bindings
}

type wiringScan struct {
	source      *index.Source
	scanned     map[uint32]codex.ClassLike
	class       codex.ClassLike
	in          codex.Enclosing
	constructor bool
	within      string
	nested      bool
	conditional bool
	parameters  map[string]bool
	free        map[ast.NodeID]bool
	root        ast.Node
	flow        *classFlow
	rebinds     bool
	found       wiring
}

func scanWiring(source *index.Source) *wiring {
	s := &wiringScan{source: source, root: source.Tree.Program().Node(), flow: &classFlow{}, scanned: map[uint32]codex.ClassLike{}, free: map[ast.NodeID]bool{}, found: wiring{
		writes: map[string]*propertyWrites{}, everywhere: newPropertyWrites(), getters: map[memberRef]string{}, attributed: map[parameterRef][]parameterAttribute{}, uses: map[parameterRef]parameterUse{}, forwarded: map[string][]string{}, given: map[uint32]bool{},
	}}
	for class := range source.Scan.Classes() {
		s.scanned[class.Span().Start] = class
		s.found.writes[strings.ToLower(class.Name())] = newPropertyWrites()
	}
	s.visit(source.Tree.Program().Node())
	if s.rebinds {
		for _, writes := range s.found.writes {
			s.found.everywhere.any = s.found.everywhere.any || writes.any
			for name := range writes.names {
				s.found.everywhere.names[name] = true
			}
		}
	}
	return &s.found
}

func (s *wiringScan) src() codex.Source {
	return codex.Source{Text: s.source.Src, Names: s.source.Names, In: s.in}
}

func (s *wiringScan) visit(n ast.Node) {
	outer := *s
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		s.classLike(n)
	case ast.KindMethod:
		s.method(ast.Narrow[ast.Method](n))
	case ast.KindClosure, ast.KindArrowFunction:
		s.nested = true
	case ast.KindNew:
		s.created(ast.Narrow[ast.New](n))
	case ast.KindCall:
		s.call(ast.Narrow[ast.Call](n))
	case ast.KindClone:
		s.cloned(ast.Narrow[ast.Clone](n).Args().Args())
	case ast.KindMethodCall:
		s.methodCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindStaticCall:
		s.staticCall(ast.Narrow[ast.StaticCall](n))
	case ast.KindAssign:
		s.assign(ast.Narrow[ast.Assign](n))
	case ast.KindProperty:
		s.property(ast.Narrow[ast.Property](n))
	case ast.KindVariable:
		s.variable(ast.Narrow[ast.Variable](n))
	default:
		index.Rewrites(n, s.rewritten)
	}
	s.conditional = s.conditional || slices.Contains(branching, n.Kind())
	ast.Children(n, s.visit)
	outer.found, outer.rebinds = s.found, s.rebinds
	*s = outer
}

func (s *wiringScan) classLike(n ast.Node) {
	declared, ok := s.scanned[n.Span().Start]
	if !ok {
		return
	}
	s.class, s.constructor, s.nested, s.conditional, s.parameters, s.root, s.flow = declared, false, false, false, nil, n, &classFlow{}
	s.in = codex.Enclosing{Self: declared.Name(), Parent: declared.Parent(), Kind: declared.Kind()}
	switch n.Kind() {
	case ast.KindClassDecl:
		s.classAttributes(ast.Narrow[ast.ClassDecl](n).Attrs())
	case ast.KindInterfaceDecl:
		s.classAttributes(ast.Narrow[ast.InterfaceDecl](n).Attrs())
	}
}

func (s *wiringScan) writes() *propertyWrites {
	if s.in.Self == "" {
		return s.found.everywhere
	}
	return s.found.writes[strings.ToLower(s.in.Self)]
}

func (s *wiringScan) method(m ast.Method) {
	name := m.Name().Span().Text(s.source.Src)
	s.constructor, s.within, s.parameters = strings.EqualFold(name, token.TextConstructor), strings.ToLower(name), map[string]bool{}
	if property, ok := s.returnedProperty(m.Body()); ok {
		s.found.getters[refOf(s.in.Self, name)] = property
	}
	if !s.constructor {
		return
	}
	for _, param := range m.Params().All() {
		parameter := ast.VariableName(s.source.Src, param.Var())
		s.free[param.Var().ID()] = true
		s.parameters[parameter] = true
		at := parameterOf(s.in.Self, parameter)
		s.found.attributed[at] = s.attribution(param.Attrs())
		if param.Modifiers().Len() > 0 {
			s.hand(at)
			s.modifiers(parameter, param.Modifiers())
		}
	}
}

func (s *wiringScan) returnedProperty(body ast.Block) (string, bool) {
	if body.IsNil() || body.Stmts().Len() != 1 {
		return "", false
	}
	returned, ok := ast.As[ast.Return](body.Stmts().At(0))
	if !ok {
		return "", false
	}
	return ownProperty(returned.Value(), s.source.Src)
}

func ownProperty(e ast.Expr, src string) (string, bool) {
	fetch, ok := ast.As[ast.PropertyFetch](e)
	if !ok || !codex.IsThis(fetch.Object(), src) {
		return "", false
	}
	return memberName(fetch.Name(), src)
}

func (s *wiringScan) modifiers(property string, modifiers ast.Nodes[ast.Modifier]) {
	for _, m := range modifiers.All() {
		if m.Token() == token.PublicSet {
			s.writes().names[property] = true
		}
	}
}

func (s *wiringScan) property(p ast.Property) {
	for _, item := range p.Items().All() {
		name := ast.VariableName(s.source.Src, item.Var())
		s.modifiers(name, p.Modifiers())
		if shared, ok := providerProperties[name]; ok {
			s.pairs(item.Default(), shared)
		}
	}
}

func (s *wiringScan) variable(v ast.Variable) {
	name := ast.VariableName(s.source.Src, v)
	if s.parameters[name] && !s.free[v.ID()] {
		at := parameterOf(s.in.Self, name)
		use := s.found.uses[at]
		use.read = true
		s.found.uses[at] = use
	}
}

func (s *wiringScan) hand(at parameterRef) {
	use := s.found.uses[at]
	use.handed++
	s.found.uses[at] = use
}

func (s *wiringScan) hands(e ast.Expr) string {
	v, ok := ast.As[ast.Variable](e)
	if !ok || s.nested || !s.parameters[ast.VariableName(s.source.Src, v)] {
		return ""
	}
	name := ast.VariableName(s.source.Src, v)
	s.free[v.ID()] = true
	s.hand(parameterOf(s.in.Self, name))
	return name
}

func (s *wiringScan) assign(assign ast.Assign) {
	if property, ok := ownProperty(assign.Target(), s.source.Src); ok && s.constructor && !s.nested && !assign.ByRef() && assign.Op() == token.Equals {
		s.writes().constructed[property]++
		s.hands(assign.Value())
		return
	}
	s.bindsKey(assign)
	index.Rewrites(assign.Node(), s.rewritten)
}

func (s *wiringScan) rewritten(target ast.Expr) {
	fetch, ok := ast.As[ast.PropertyFetch](target)
	if !ok {
		return
	}
	if name, ok := memberName(fetch.Name(), s.source.Src); ok {
		s.writes().names[name] = true
	} else {
		s.writes().any = true
	}
}

func (s *wiringScan) cloned(args ast.Nodes[ast.Arg]) {
	for i, arg := range args.All() {
		if i == 0 && !arg.Unpack() {
			continue
		}
		names, ok := literalKeys(arg.Value(), s.source.Src)
		s.found.everywhere.any = s.found.everywhere.any || !ok
		for _, name := range names {
			s.found.everywhere.names[name] = true
		}
	}
}

func literalKeys(e ast.Expr, src string) ([]string, bool) {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	names := []string{}
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Key().IsNil() {
			return nil, false
		}
		name, ok := ast.StringValue(item.Key(), src)
		if !ok {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

func argumentCount(args ast.ArgList) int {
	if unpacks(args) {
		return anyNumber
	}
	return args.Args().Len()
}

func namesClass(e ast.Expr) bool { return e.Kind() == ast.KindConstFetch || e.Kind() == ast.KindName }

func (s *wiringScan) created(created ast.New) {
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		if declared, ok := s.scanned[anonymous.Span().Start]; ok {
			s.found.makings = append(s.found.makings, making{class: declared.Name()})
		}
		return
	}
	if !namesClass(created.Class()) {
		s.found.typed = true
		return
	}
	m := making{arguments: argumentCount(created.Args())}
	if ref, ok := codex.ClassOf(created.Class(), s.src()); ok && s.in.Kind != symbols.Trait {
		m.class, m.below = ref.Name, ref.Late == types.Static
	} else if ok && ref.Late == types.Exact && !codex.ClassKeyword(created.Class(), s.source.Src) {
		m.class = ref.Name
	}
	s.found.makings = append(s.found.makings, m)
}

func (s *wiringScan) call(call ast.Call) {
	if listed(makingFunctions, ast.FunctionName(s.source.Src, call)) {
		s.makes(call.Args())
	}
}

func madeWith(args ast.ArgList, src string) (class, parameters ast.Expr, ok bool) {
	list := args.Args()
	if list.Len() < 2 {
		return ast.Expr{}, ast.Expr{}, false
	}
	for i, arg := range list.All() {
		if i == 1 && arg.Name().IsNil() || !arg.Name().IsNil() && arg.Name().Span().Text(src) == parametersName {
			return list.At(0).Value(), arg.Value(), true
		}
	}
	return ast.Expr{}, ast.Expr{}, false
}

func makingOf(parameters ast.Expr, src string) making {
	names, partial := literalKeys(parameters, src)
	return making{names: names, partial: partial, arguments: anyNumber}
}

func (s *wiringScan) makes(args ast.ArgList) {
	class, parameters, ok := madeWith(args, s.source.Src)
	if !ok {
		return
	}
	m := makingOf(parameters, s.source.Src)
	if m.class, ok = s.classText(class); !ok {
		s.found.typed = true
		return
	}
	s.found.makings = append(s.found.makings, m)
}

func writtenClass(src codex.Source, e ast.Expr) (string, bool) {
	if text, ok := ast.StringValue(e, src.Text); ok {
		return strings.TrimPrefix(text, nsSeparator), true
	}
	ref, ok := classFetched(src, e)
	return ref.Name, ok && ref.Late == types.Exact
}

func (s *wiringScan) classText(e ast.Expr) (string, bool) { return writtenClass(s.src(), e) }

func (s *wiringScan) methodCall(call ast.MethodCall) {
	name, ok := memberName(call.Name(), s.source.Src)
	if !ok {
		return
	}
	switch {
	case listed(makers, name):
		s.makes(call.Args())
	case strings.EqualFold(name, methodSetValue):
		s.found.typed = true
	case listed(reflectiveWriters, name):
		s.found.everywhere.any = true
	case strings.EqualFold(name, methodBindTo), strings.EqualFold(name, methodCall):
		s.rebinds = true
	}
	switch strings.ToLower(name) {
	case methodTag:
		s.tags(call.Args())
	case methodHandles:
		s.handles(call.Args())
	}
	s.gives(call, name)
	s.binding(name, call.Args(), s.containerExpr(call.Object()))
}

func (s *wiringScan) staticCall(call ast.StaticCall) {
	name, ok := memberName(call.Name(), s.source.Src)
	if !ok {
		return
	}
	if strings.EqualFold(name, token.TextConstructor) {
		s.constructs(call)
		return
	}
	ref, ok := codex.ClassOf(call.Class(), s.src())
	if !ok {
		return
	}
	if strings.EqualFold(ref.Name, closureClass) && strings.EqualFold(name, methodBind) {
		s.rebinds = true
	}
	if !listed(containerFacades, ref.Name) {
		return
	}
	if listed(makers, name) {
		s.makes(call.Args())
	}
	if strings.EqualFold(name, methodTag) {
		s.tags(call.Args())
	}
	s.binding(name, call.Args(), true)
}

func (s *wiringScan) constructs(call ast.StaticCall) {
	if !s.constructor || !strings.EqualFold(call.Class().Span().Text(s.source.Src), token.TextParent) {
		s.writes().any = true
		return
	}
	at := strings.ToLower(s.in.Self)
	if _, again := s.found.forwarded[at]; again || s.conditional {
		s.writes().any = true
		return
	}
	handed := []string{}
	for _, arg := range call.Args().Args().All() {
		if !arg.Name().IsNil() || arg.Unpack() {
			break
		}
		handed = append(handed, s.hands(arg.Value()))
	}
	s.found.forwarded[at] = handed
}

type constructorStore struct {
	class, property string
	value           Classes
}

type configuring struct {
	class, property string
	member          string
	arguments       []Classes
}

type wired struct {
	bindings
	reflects   bool
	builders   []uint32
	makings    []making
	stores     []constructorStore
	configures []configuring
	delegates  map[string]bool
}

func (c *collector) constructing() bool {
	e := c.enclosing()
	return strings.EqualFold(e.method, token.TextConstructor) && !c.frame().inTrait && c.frame().class != ""
}

func (c *collector) stated(n ast.Node) bool {
	method, ok := ast.As[ast.Method](c.enclosing().body)
	if !ok || method.Body().IsNil() {
		return false
	}
	for _, statement := range method.Body().Stmts().All() {
		if expression, ok := ast.As[ast.ExprStmt](statement); ok && expression.Expr().ID() == n.ID() {
			return true
		}
	}
	return false
}

func (c *collector) storesInConstructor(assign ast.Assign) {
	if property, ok := ownProperty(assign.Target(), c.source.Src); ok && c.constructing() {
		c.wired.stores = append(c.wired.stores, constructorStore{class: c.frame().class, property: property, value: c.types(assign.Value().ID())})
	}
}

func (c *collector) configures(call ast.MethodCall, member string) bool {
	property, ok := ownProperty(call.Object(), c.source.Src)
	if !ok || !c.constructing() || !c.stated(call.Node()) || unpacks(call.Args()) {
		return false
	}
	configured := configuring{class: c.frame().class, property: property, member: member}
	for _, arg := range call.Args().Args().All() {
		if !arg.Name().IsNil() || arg.Placeholder() {
			return false
		}
		configured.arguments = append(configured.arguments, c.types(arg.Value().ID()))
	}
	c.wired.configures = append(c.wired.configures, configured)
	return true
}

func (c *collector) delegatesConstruction(call ast.StaticCall, member string) {
	if strings.EqualFold(member, token.TextConstructor) && c.constructing() && c.stated(call.Node()) {
		c.wired.delegates[strings.ToLower(c.frame().class)] = true
	}
}

func (c *collector) makesDynamic(classes Classes, m making) {
	for _, class := range classes.Known {
		m.class, m.below = class, true
		c.wired.makings = append(c.wired.makings, m)
	}
	if classes.Open {
		m.class, m.below = "", false
		c.wired.makings = append(c.wired.makings, m)
	}
}

func (c *collector) createsDynamic(created ast.New, classes Classes, given supplied) {
	if namesClass(created.Class()) {
		return
	}
	c.makesDynamic(classes, making{supplied: given})
}

func (c *collector) makesWith(args ast.ArgList) {
	class, parameters, ok := madeWith(args, c.source.Src)
	if !ok {
		return
	}
	if _, read := writtenClass(c.codexSource(), class); !read {
		c.makesDynamic(c.classes(class.ID()), makingOf(parameters, c.source.Src))
	}
}

func (c *collector) makesThrough(member string, receivers Classes, args ast.ArgList) {
	if listed(makers, member) && c.mayContain(receivers) {
		c.makesWith(args)
	}
}

func (c *collector) mayContain(receivers Classes) bool {
	return receivers.Open || slices.ContainsFunc(receivers.Known, func(class string) bool {
		return c.isA(class, laravelContainer) || listed(containerFacades, class)
	})
}

func (c *collector) rebindsThrough(member string, receivers Classes, args ast.ArgList) {
	if !registersBinding(member) || !c.mayContain(receivers) {
		return
	}
	abstract, ok := abstractOf(member, args)
	if !ok || isCallback(abstract) {
		return
	}
	if _, read := writtenClass(c.codexSource(), abstract); read {
		return
	}
	classes := c.classes(abstract.ID())
	if classes.Open {
		c.wired.opaque = true
		c.wired.unnamed = append(c.wired.unnamed, unnamedBinding{concrete: c.boundConcrete(member, args), at: abstract.Span().Start})
	}
	for _, class := range classes.Known {
		c.wired.altered = append(c.wired.altered, c.h.Runtimes(class)...)
	}
}

func (c *collector) boundConcrete(member string, args ast.ArgList) Classes {
	at := 1
	if strings.EqualFold(member, methodAlias) {
		at = 0
	}
	if args.Args().Len() <= at {
		return unknownClasses()
	}
	value := args.Args().At(at).Value()
	_, returned := callbackReturns(value)
	if len(returned) == 0 {
		return c.classes(value.ID())
	}
	found := Classes{}
	for _, value := range returned {
		found = found.and(c.types(value.ID()))
	}
	return found
}

func (c *collector) givesThrough(call ast.MethodCall, member string, receivers Classes) {
	if !listed(giving, member) {
		return
	}
	if needs, ok := ast.As[ast.MethodCall](call.Object()); ok {
		if name, ok := c.memberName(needs.Name()); ok && strings.EqualFold(name, methodNeeds) {
			return
		}
	}
	if _, builds := receivers.matching(func(class string) bool { return c.isA(class, contextualBuilderContract) }); builds {
		c.wired.builders = append(c.wired.builders, call.Span().Start)
	}
}

func (c *collector) setsReflected(member string, receivers Classes) {
	c.wired.reflects = c.wired.reflects || strings.EqualFold(member, methodSetValue) &&
		(receivers.Open || slices.ContainsFunc(receivers.Known, func(class string) bool { return c.isA(class, reflectionProperty) }))
}
