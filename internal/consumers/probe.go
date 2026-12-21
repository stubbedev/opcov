package consumers

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classMockery    = "Mockery"
	classURLFacade  = `Illuminate\Support\Facades\URL`
	classURLAlias   = "URL"
	maxAlternatives = 64

	functionRoute  = "route"
	functionAction = "action"
	functionURL    = "url"
	methodTo       = "to"

	methodNamedMock         = "namedmock"
	methodShouldReceive     = "shouldreceive"
	methodCreatePartialMock = "createpartialmock"
	methodInstance          = "instance"
	phpunitMethod           = "method"
	phpunitExpects          = "expects"
	pestTest                = "test"

	demeter         = "->"
	mockAlias       = "alias:"
	mockOverload    = "overload:"
	mockNull        = "null"
	mockAlternative = "|"
	mockList        = ","
	mockMethods     = "["
	mockMethodsEnd  = "]"
)

var (
	expectations       = []string{methodShouldReceive, "shouldnotreceive", "allows", phpunitExpects, "shouldhavereceived", "shouldnothavereceived"}
	facadeExpectations = []string{methodShouldReceive, phpunitExpects}
	facadeMocks        = []string{"partialmock", "spy"}
	firstOnly          = []string{phpunitExpects, "shouldhavereceived", "shouldnothavereceived"}
	functionMocks      = []string{"mock", "spy"}
	mockeryMocks       = []string{"mock", "spy", methodNamedMock, "instancemock"}
	containerMocks     = []string{"mock", "partialmock", "spy"}
	phpunitMocks       = []string{"createmock", "createstub", methodCreatePartialMock, "createconfiguredmock", "getmockbuilder"}
	listedMethods      = []string{methodCreatePartialMock, "onlymethods"}
	pestHooks          = []string{pestTest, "it", "describe", "beforeeach", "aftereach"}
	staysMock          = []string{
		"makepartial", "shouldignoremissing", "shouldallowmockingprotectedmethods", "shouldallowmockingmethod",
		"shoulddefermissing", "onlymethods", "addmethods", "disableoriginalconstructor", "enableoriginalconstructor",
		"disableoriginalclone", "disableargumentcloning", "setconstructorargs", "setmockclassname", "getmock",
		"disableautoreturnvaluegeneration",
	}
)

type uri interface {
	destinations() []routes.Aimed
	patched(properties map[string][]binding) uri
	weight() int
}

type uriLiteral struct{ text string }

type uriTexts struct{ texts []string }

type uriRoute struct{ names []string }

type uriAction struct{ actions []routes.Action }

type uriPieces struct{ parts []uri }

type uriAlternatives struct{ options []uri }

type uriProperty struct {
	name     string
	fallback uriTexts
}

var unknownDestination = []routes.Aimed{{Destination: routes.Destination{Kind: routes.ToUnknown}, Resolution: target.ByName}}

func pathTo(pieces ...routes.Piece) routes.Destination {
	return routes.Destination{Kind: routes.ToPath, Pieces: pieces}
}

func (u uriLiteral) destinations() []routes.Aimed {
	return []routes.Aimed{{Destination: pathTo(routes.Text(u.text)), Resolution: target.Typed}}
}

func (u uriTexts) destinations() []routes.Aimed {
	if len(u.texts) == 0 {
		return unknownDestination
	}
	found := make([]routes.Aimed, len(u.texts))
	for i, text := range u.texts {
		found[i] = routes.Aimed{Destination: pathTo(routes.Text(text)), Resolution: target.Typed}
	}
	return found
}

func (u uriRoute) destinations() []routes.Aimed {
	if len(u.names) == 0 {
		return unknownDestination
	}
	found := make([]routes.Aimed, len(u.names))
	for i, name := range u.names {
		found[i] = routes.Aimed{Destination: routes.Destination{Kind: routes.ToName, Name: name}, Resolution: target.Typed}
	}
	return found
}

func (u uriAction) destinations() []routes.Aimed {
	if len(u.actions) == 0 {
		return unknownDestination
	}
	found := make([]routes.Aimed, len(u.actions))
	for i, action := range u.actions {
		found[i] = routes.Aimed{Destination: routes.Destination{Kind: routes.ToAction, Action: action}, Resolution: target.Typed}
	}
	return found
}

func (u uriAlternatives) destinations() []routes.Aimed {
	var found []routes.Aimed
	for _, option := range u.options {
		for _, aimed := range option.destinations() {
			if len(u.options) > 1 {
				aimed.Resolution = target.ByName
			}
			found = append(found, aimed)
		}
	}
	return found
}

func (u uriProperty) destinations() []routes.Aimed { return u.fallback.destinations() }

type joinedPath struct {
	pieces     []routes.Piece
	resolution target.Resolution
}

func isGenerated(u uri) bool {
	switch u.(type) {
	case uriRoute, uriAction:
		return true
	}
	return false
}

func (u uriPieces) destinations() []routes.Aimed {
	if first := u.parts[0]; isGenerated(first) {
		if len(u.parts) > 1 {
			next, literal := u.parts[1].(uriLiteral)
			if !literal || !routes.StartsQuery(next.text) {
				return unknownDestination
			}
		}
		return first.destinations()
	}
	paths := []joinedPath{{resolution: target.Typed}}
	for _, part := range u.parts {
		var options []joinedPath
		if literal, ok := part.(uriLiteral); ok {
			options = []joinedPath{{pieces: []routes.Piece{routes.Text(literal.text)}, resolution: target.Typed}}
		} else {
			for _, aimed := range part.destinations() {
				if aimed.Destination.Kind == routes.ToPath {
					options = append(options, joinedPath{pieces: aimed.Destination.Pieces, resolution: aimed.Resolution})
					continue
				}
				options = append(options, joinedPath{pieces: []routes.Piece{routes.Hole}, resolution: target.Typed})
			}
		}
		extended := make([]joinedPath, 0, len(paths)*len(options))
		for _, p := range paths {
			for _, option := range options {
				extended = append(extended, joinedPath{pieces: slices.Concat(p.pieces, option.pieces), resolution: p.resolution.Max(option.resolution)})
			}
		}
		if len(extended) > maxAlternatives {
			return unknownDestination
		}
		paths = extended
	}
	found := make([]routes.Aimed, len(paths))
	for i, p := range paths {
		found[i] = routes.Aimed{Destination: pathTo(p.pieces...), Resolution: p.resolution}
	}
	return found
}

func (u uriLiteral) patched(map[string][]binding) uri { return u }
func (u uriTexts) patched(map[string][]binding) uri   { return u }
func (u uriRoute) patched(map[string][]binding) uri   { return u }
func (u uriAction) patched(map[string][]binding) uri  { return u }

func patchedAll(parts []uri, properties map[string][]binding) []uri {
	patched := make([]uri, len(parts))
	for i, part := range parts {
		patched[i] = part.patched(properties)
	}
	return patched
}

func (u uriPieces) patched(properties map[string][]binding) uri {
	return uriPieces{parts: patchedAll(u.parts, properties)}
}

func (u uriAlternatives) patched(properties map[string][]binding) uri {
	return uriAlternatives{options: patchedAll(u.options, properties)}
}

func (u uriProperty) patched(properties map[string][]binding) uri {
	var assigned []uri
	for _, b := range properties[u.name] {
		if sent, ok := b.(uriBinding); ok {
			assigned = append(assigned, sent.uri)
		}
	}
	if len(assigned) == 0 {
		return u
	}
	return uriAlternatives{options: assigned}
}

func (uriLiteral) weight() int  { return 1 }
func (uriTexts) weight() int    { return 1 }
func (uriRoute) weight() int    { return 1 }
func (uriAction) weight() int   { return 1 }
func (uriProperty) weight() int { return 1 }

func totalWeight(parts []uri) int {
	total := 0
	for _, part := range parts {
		total += part.weight()
	}
	return total
}

func (u uriPieces) weight() int       { return totalWeight(u.parts) }
func (u uriAlternatives) weight() int { return totalWeight(u.options) }

type mocked interface {
	mocks() (Classes, Mocking, bool)
}

type mockedClasses struct{ spelled []string }

type mockedFacade struct{ facades Classes }

type mockedProperty struct{ name string }

func (m mockedClasses) mocks() (Classes, Mocking, bool) {
	var classes []string
	for _, spelled := range m.spelled {
		classes = append(classes, mockedClassNames(spelled)...)
	}
	return knownClasses(classes...), MocksClasses, len(classes) > 0
}

func (m mockedFacade) mocks() (Classes, Mocking, bool) {
	return m.facades, MocksFacadeRoots, len(m.facades.Known) > 0
}

func (mockedProperty) mocks() (Classes, Mocking, bool) { return Classes{}, MocksClasses, false }

type binding interface{ isBinding() }

type mockBinding struct{ mocked mocked }

type uriBinding struct{ uri uri }

func (mockBinding) isBinding() {}
func (uriBinding) isBinding()  {}

func lastMock(bindings []binding) (mocked, bool) {
	for _, b := range slices.Backward(bindings) {
		if m, ok := b.(mockBinding); ok {
			return m.mocked, true
		}
	}
	return nil, false
}

func assignedURI(bindings []binding) (uri, bool) {
	var options []uri
	total := 0
	for _, b := range bindings {
		sent, ok := b.(uriBinding)
		if !ok {
			continue
		}
		each := []uri{sent.uri}
		if alternatives, several := sent.uri.(uriAlternatives); several {
			each = alternatives.options
		}
		for _, option := range each {
			if slices.ContainsFunc(options, func(kept uri) bool { return reflect.DeepEqual(kept, option) }) {
				continue
			}
			options = append(options, option)
			total += option.weight()
			if total > maxAlternatives {
				return nil, false
			}
		}
	}
	return uriAlternatives{options: options}, len(options) > 0
}

type probe interface {
	patched(properties map[string][]binding) probe
	references() []Reference
}

type requestProbe struct {
	member string
	sender sender
	verbs  []string
	uri    uri
}

type expectedProbe struct {
	mocked mocked
	names  []string
}

func (p requestProbe) patched(properties map[string][]binding) probe {
	p.uri = p.uri.patched(properties)
	return p
}

func (p expectedProbe) patched(properties map[string][]binding) probe {
	property, ok := p.mocked.(mockedProperty)
	if !ok {
		return p
	}
	if found, assigned := lastMock(properties[property.name]); assigned {
		p.mocked = found
	}
	return p
}

func compareAimed(a, b routes.Aimed) int {
	return cmp.Or(routes.CompareDestinations(a.Destination, b.Destination), cmp.Compare(a.Resolution, b.Resolution))
}

func (p requestProbe) references() []Reference {
	aimed := p.uri.destinations()
	destinations := make([]routes.Aimed, 0, len(aimed))
	for _, a := range aimed {
		if a.Destination.Kind == routes.ToPath {
			pieces := routes.Normalized(a.Destination.Pieces)
			if len(pieces) == 1 && pieces[0] == routes.Hole {
				destinations = append(destinations, unknownDestination...)
				continue
			}
			a.Destination.Pieces = pieces
		}
		destinations = append(destinations, a)
	}
	slices.SortFunc(destinations, compareAimed)
	destinations = slices.CompactFunc(destinations, func(a, b routes.Aimed) bool { return compareAimed(a, b) == 0 })
	return []Reference{RequestUse{Member: p.member, Sender: p.sender, Request: routes.Request{Verbs: p.verbs, Destinations: destinations}}}
}

func mockedClassNames(spelled string) []string {
	var classes []string
	for listed := range strings.SplitSeq(spelled, mockAlternative) {
		if listed == mockNull {
			continue
		}
		if strings.Contains(listed, mockList) && !strings.Contains(listed, mockMethodsEnd) {
			for class := range strings.SplitSeq(listed, mockList) {
				classes = append(classes, strings.TrimLeft(strings.TrimSpace(class), nsSeparator))
			}
			continue
		}
		class := listed
		if rest, ok := strings.CutPrefix(class, mockAlias); ok {
			class = rest
		} else if rest, ok := strings.CutPrefix(class, mockOverload); ok {
			class = rest
		}
		class, _, _ = strings.Cut(class, mockMethods)
		classes = append(classes, strings.TrimLeft(strings.TrimSpace(class), nsSeparator))
	}
	return slices.DeleteFunc(classes, func(class string) bool { return class == "" })
}

func (p expectedProbe) references() []Reference {
	receivers, mocking, ok := p.mocked.mocks()
	if !ok {
		return nil
	}
	var members []string
	for _, name := range p.names {
		first, _, _ := strings.Cut(name, demeter)
		if first = strings.TrimSpace(first); first != "" {
			members = append(members, first)
		}
	}
	members = sortedSet(members)
	found := make([]Reference, len(members))
	for i, member := range members {
		found[i] = ExpectedUse{Member: member, Receivers: receivers, Mocking: mocking}
	}
	return found
}

type read struct {
	variables  map[string]bool
	properties map[string]bool
}

type probeFrame struct{ properties map[string][]binding }

type probed struct {
	probe  probe
	offset uint32
	class  string
	trait  bool
	owner  int
}

type prober struct {
	c             *collector
	read          read
	found         []probed
	frames        []probeFrame
	scopes        []map[string][]binding
	pest          []string
	callbacks     map[uint32]mocked
	pestCallbacks map[uint32]string
}

func (c *collector) probes() []located {
	p := &prober{
		c: c, read: c.sentRead(), scopes: []map[string][]binding{{}}, pest: []string{""},
		callbacks: map[uint32]mocked{}, pestCallbacks: map[uint32]string{},
	}
	p.walk(c.source.Tree.Program().Node())
	var found []located
	for _, at := range p.found {
		for _, reference := range at.probe.references() {
			found = append(found, located{offset: at.offset, class: at.class, inTrait: at.trait, reference: reference, floor: target.Typed})
		}
	}
	return found
}

func (c *collector) src() string { return c.source.Src }

func (c *collector) thisProperty(e ast.Expr) (string, bool) {
	fetch, ok := ast.As[ast.PropertyFetch](e)
	if !ok || !codex.IsThis(fetch.Object(), c.src()) || fetch.Name().Kind() != ast.KindIdentifierExpr {
		return "", false
	}
	return c.text(fetch.Name().Node()), true
}

func (c *collector) variable(e ast.Expr) (string, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return "", false
	}
	return ast.VariableName(c.src(), v), true
}

func (r read) reads(c *collector, e ast.Expr) bool {
	if name, ok := c.variable(e); ok {
		return r.variables[name]
	}
	property, ok := c.thisProperty(e)
	return ok && r.properties[property]
}

func (r read) add(c *collector, e ast.Expr) bool {
	before := len(r.variables) + len(r.properties)
	ast.Walk(e.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariable:
			r.variables[ast.VariableName(c.src(), ast.Narrow[ast.Variable](n))] = true
		case ast.KindPropertyFetch:
			if property, ok := c.thisProperty(ast.Narrow[ast.PropertyFetch](n).Expr()); ok {
				r.properties[property] = true
			}
		}
		return true
	})
	return len(r.variables)+len(r.properties) != before
}

func identifierName(name ast.Expr, src string) (string, bool) {
	if name.Kind() != ast.KindIdentifierExpr {
		return "", false
	}
	return name.Span().Text(src), true
}

func sentURI(member string, values []ast.Expr) (ast.Expr, bool) {
	sending, ok := routes.Sends(member)
	if !ok {
		return ast.Expr{}, false
	}
	at := 0
	if sending.VerbArgument {
		at = 1
	}
	if at >= len(values) {
		return ast.Expr{}, false
	}
	return values[at], true
}

func (c *collector) sentRead() read {
	r := read{variables: map[string]bool{}, properties: map[string]bool{}}
	type assignment struct{ target, value ast.Expr }
	var assignments []assignment
	ast.Walk(c.source.Tree.Program().Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			if assign := ast.Narrow[ast.Assign](n); assign.Op() == token.Equals {
				assignments = append(assignments, assignment{assign.Target(), assign.Value()})
			}
		case ast.KindCall:
			call := ast.Narrow[ast.Call](n)
			fetch, ok := ast.As[ast.ConstFetch](call.Callee())
			if !ok {
				break
			}
			if _, resolved := pestFunction(c.source.Names, fetch, c.src()); fromPestPlugin(resolved) {
				if sent, ok := sentURI(index.ShortName(resolved), nonSpreadValues(call.Args())); ok {
					r.add(c, sent)
				}
			}
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			if member, ok := identifierName(call.Name(), c.src()); ok {
				if sent, ok := sentURI(member, nonSpreadValues(call.Args())); ok {
					r.add(c, sent)
				}
			}
		}
		return true
	})
	for changed := true; changed; {
		changed = false
		for _, a := range assignments {
			if r.reads(c, a.target) && r.add(c, a.value) {
				changed = true
			}
		}
	}
	return r
}

func (p *prober) push(pr probe, offset uint32) {
	f := p.c.frame()
	p.found = append(p.found, probed{probe: pr, offset: offset, class: f.class, trait: f.inTrait, owner: len(p.frames)})
}

func (p *prober) bindings(name string) []binding { return p.scopes[len(p.scopes)-1][name] }

func (p *prober) property(name string) []binding {
	if len(p.frames) == 0 {
		return nil
	}
	return p.frames[len(p.frames)-1].properties[name]
}

func (p *prober) classLike(n ast.Node) {
	var declaring frame
	if declared, ok := p.c.scanned[n.Span().Start]; ok {
		declaring = frame{class: declared.Name(), parent: declared.Parent(), inTrait: declared.Kind() == symbols.Trait}
	}
	p.c.frames = append(p.c.frames, declaring)
	p.frames = append(p.frames, probeFrame{properties: map[string][]binding{}})
	ast.Children(n, p.walk)
	p.c.frames = p.c.frames[:len(p.c.frames)-1]
	depth := len(p.frames)
	left := p.frames[depth-1]
	p.frames = p.frames[:depth-1]
	for i := range p.found {
		if p.found[i].owner == depth {
			p.found[i].probe = p.found[i].probe.patched(left.properties)
		}
	}
}

func (p *prober) scope(n ast.Node, inherited map[string][]binding, params ast.Nodes[ast.Param]) {
	start := n.Span().Start
	function, registered := p.pestCallbacks[start]
	if registered {
		delete(p.pestCallbacks, start)
	} else {
		function = p.pest[len(p.pest)-1]
	}
	if m, ok := p.callbacks[start]; ok {
		delete(p.callbacks, start)
		if params.Len() > 0 {
			inherited[ast.VariableName(p.c.src(), params.At(0).Var())] = []binding{mockBinding{mocked: m}}
		}
	}
	p.scopes = append(p.scopes, inherited)
	p.pest = append(p.pest, function)
	ast.Children(n, p.walk)
	p.scopes = p.scopes[:len(p.scopes)-1]
	p.pest = p.pest[:len(p.pest)-1]
}

func (p *prober) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			p.classLike(n)
			return false
		case ast.KindMethod:
			p.scope(n, map[string][]binding{}, ast.Narrow[ast.Method](n).Params())
			return false
		case ast.KindFunctionDecl:
			p.scope(n, map[string][]binding{}, ast.Narrow[ast.FunctionDecl](n).Params())
			return false
		case ast.KindClosure:
			closure := ast.Narrow[ast.Closure](n)
			captured := map[string][]binding{}
			for _, used := range closure.Uses().All() {
				name := ast.VariableName(p.c.src(), used.Var())
				if b := p.bindings(name); len(b) > 0 {
					captured[name] = slices.Clone(b)
				}
			}
			p.scope(n, captured, closure.Params())
			return false
		case ast.KindArrowFunction:
			inherited := map[string][]binding{}
			for name, b := range p.scopes[len(p.scopes)-1] {
				inherited[name] = slices.Clone(b)
			}
			p.scope(n, inherited, ast.Narrow[ast.ArrowFunction](n).Params())
			return false
		case ast.KindAssign:
			p.assigned(ast.Narrow[ast.Assign](n))
		case ast.KindCall:
			p.functionCall(ast.Narrow[ast.Call](n))
		case ast.KindStaticCall:
			p.staticCall(ast.Narrow[ast.StaticCall](n))
		case ast.KindMethodCall:
			p.methodCall(ast.Narrow[ast.MethodCall](n))
		}
		return true
	})
}

func (p *prober) assigned(assign ast.Assign) {
	if assign.Op() != token.Equals {
		return
	}
	var b binding
	if m, ok := p.mockSource(assign.Value()); ok {
		b = mockBinding{mocked: m}
	} else if p.read.reads(p.c, assign.Target()) {
		b = uriBinding{uri: p.uri(assign.Value())}
	} else {
		return
	}
	if name, ok := p.c.variable(assign.Target()); ok {
		scope := p.scopes[len(p.scopes)-1]
		scope[name] = append(scope[name], b)
		return
	}
	if property, ok := p.c.thisProperty(assign.Target()); ok && len(p.frames) > 0 {
		f := p.frames[len(p.frames)-1]
		f.properties[property] = append(f.properties[property], b)
	}
}

func (p *prober) spelled(e ast.Expr) []string {
	var found []string
	for atom := range p.c.typeOf(e.ID()).Atoms() {
		if text, ok := literalText(atom); ok {
			found = append(found, text)
		}
	}
	if literal, ok := ast.StringValue(e, p.c.src()); ok {
		found = append(found, literal)
	} else if class, ok := classConstant(p.c.codexSource(), e); ok {
		found = append(found, class)
	}
	return sortedSet(found)
}

func (c *collector) codexSource() codex.Source {
	return codex.Source{Text: c.source.Src, Names: c.source.Names, In: codex.Enclosing{Self: c.frame().class}}
}

func (p *prober) namedClass(class ast.Expr, wanted ...string) bool {
	if _, ok := ast.As[ast.ConstFetch](class); !ok {
		if _, isName := ast.As[ast.Name](class); !isName {
			return false
		}
	}
	ref, ok := codex.ClassOf(class, p.c.codexSource())
	return ok && listed(wanted, ref.Name)
}

func (p *prober) called(e ast.Expr) uriAction {
	if holder, method, ok := callablePair(e, p.c.src()); ok {
		class, classed := p.literalName(holder)
		name, named := ast.StringValue(method, p.c.src())
		if classed && named {
			return uriAction{actions: []routes.Action{{Class: strings.TrimLeft(class, nsSeparator), Method: name}}}
		}
	}
	var actions []routes.Action
	for _, text := range p.spelled(e) {
		actions = append(actions, routes.CalledAction(text))
	}
	return uriAction{actions: actions}
}

func (p *prober) literalName(e ast.Expr) (string, bool) {
	if literal, ok := ast.StringValue(e, p.c.src()); ok {
		return literal, true
	}
	return classConstant(p.c.codexSource(), e)
}

func (p *prober) generated(method string, args ast.ArgList) (uri, bool) {
	values := nonSpreadValues(args)
	if len(values) == 0 {
		return nil, false
	}
	switch strings.ToLower(method) {
	case functionRoute:
		return uriRoute{names: p.spelled(values[0])}, true
	case functionAction:
		return p.called(values[0]), true
	case functionURL, methodTo:
		return p.uri(values[0]), true
	}
	return nil, false
}

func (p *prober) texts(e ast.Expr) uriTexts {
	var texts []string
	for atom := range p.c.typeOf(e.ID()).Atoms() {
		if text, ok := literalText(atom); ok {
			texts = append(texts, text)
		}
	}
	return uriTexts{texts: texts}
}

func (p *prober) uri(e ast.Expr) uri {
	if literal, ok := ast.StringValue(e, p.c.src()); ok {
		return uriLiteral{text: literal}
	}
	if property, ok := p.c.thisProperty(e); ok {
		return uriProperty{name: property, fallback: p.texts(e)}
	}
	if found, ok := p.generatedURI(e); ok {
		return found
	}
	return p.texts(e)
}

func (p *prober) generatedURI(e ast.Expr) (uri, bool) {
	switch e.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() != token.Dot {
			return nil, false
		}
		var parts []uri
		for _, side := range []ast.Expr{b.Left(), b.Right()} {
			sideURI := p.uri(side)
			if inner, ok := sideURI.(uriPieces); ok {
				parts = append(parts, inner.parts...)
				continue
			}
			parts = append(parts, sideURI)
		}
		return uriPieces{parts: parts}, true
	case ast.KindInterpolatedString:
		var parts []uri
		for _, part := range ast.Narrow[ast.InterpolatedString](e).Parts().All() {
			if part.Kind() != ast.KindStringPart {
				parts = append(parts, p.texts(part))
				continue
			}
			text, ok := scripts.StringPart(part, p.c.src())
			if !ok {
				return nil, false
			}
			parts = append(parts, uriLiteral{text: text})
		}
		return uriPieces{parts: parts}, len(parts) > 0
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		fetch, ok := ast.As[ast.ConstFetch](call.Callee())
		if !ok {
			return nil, false
		}
		written, _ := pestFunction(p.c.source.Names, fetch, p.c.src())
		return p.generated(written, call.Args())
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		method, ok := identifierName(call.Name(), p.c.src())
		if !ok || !p.namedClass(call.Class(), classURLFacade, classURLAlias) {
			return nil, false
		}
		return p.generated(method, call.Args())
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		method, ok := identifierName(call.Name(), p.c.src())
		if !ok || !p.urlGenerator(call.Object()) {
			return nil, false
		}
		return p.generated(method, call.Args())
	case ast.KindVariable:
		name, _ := p.c.variable(e)
		return assignedURI(p.bindings(name))
	}
	return nil, false
}

func (p *prober) urlGenerator(e ast.Expr) bool {
	call, ok := ast.As[ast.Call](e)
	if !ok || call.Args().Args().Len() > 0 {
		return false
	}
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return false
	}
	written, _ := pestFunction(p.c.source.Names, fetch, p.c.src())
	return strings.EqualFold(written, functionURL)
}

func isCallback(e ast.Expr) bool {
	return e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction
}

func (p *prober) targets(values []ast.Expr) mockedClasses {
	var spelled []string
	for _, value := range values {
		if isCallback(value) || value.Kind() == ast.KindArray {
			continue
		}
		spelled = append(spelled, p.spelled(value)...)
	}
	return mockedClasses{spelled: spelled}
}

func (p *prober) keys(e ast.Expr) ([]string, bool) {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	var keys []string
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Key().IsNil() {
			continue
		}
		if key, ok := ast.StringValue(item.Key(), p.c.src()); ok {
			keys = append(keys, key)
		}
	}
	return keys, true
}

func (p *prober) created(m mocked, values []ast.Expr, offset uint32) {
	if len(values) >= 2 && isCallback(values[len(values)-1]) {
		p.callbacks[values[len(values)-1].Span().Start] = m
	}
	var quick []string
	for _, value := range values {
		keys, _ := p.keys(value)
		quick = append(quick, keys...)
	}
	if len(quick) > 0 {
		p.push(expectedProbe{mocked: m, names: quick}, offset)
	}
}

func (p *prober) functionFactory(call ast.Call) (mocked, []ast.Expr, bool) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return nil, nil, false
	}
	written, _ := pestFunction(p.c.source.Names, fetch, p.c.src())
	values := nonSpreadValues(call.Args())
	switch {
	case listed(functionMocks, written):
		return p.targets(values), values, true
	case strings.EqualFold(written, methodNamedMock):
		return p.targets(values[min(1, len(values)):]), values, true
	}
	return nil, nil, false
}

func (p *prober) staticFactory(call ast.StaticCall) (mocked, []ast.Expr, bool) {
	method, ok := identifierName(call.Name(), p.c.src())
	if !ok {
		return nil, nil, false
	}
	values := nonSpreadValues(call.Args())
	switch {
	case !p.namedClass(call.Class(), classMockery):
		if !listed(facadeMocks, method) || len(values) > 0 {
			return nil, nil, false
		}
		return p.facade(call), values, true
	case !listed(mockeryMocks, method):
		return nil, nil, false
	}
	classes := values
	if strings.EqualFold(method, methodNamedMock) {
		classes = values[min(1, len(values)):]
	}
	return p.targets(classes), values, true
}

func (p *prober) facade(call ast.StaticCall) mockedFacade {
	return mockedFacade{facades: p.c.classReference(call.Class()).classes}
}

func (p *prober) methodFactory(call ast.MethodCall) (mocked, []ast.Expr, bool) {
	method, ok := identifierName(call.Name(), p.c.src())
	if !ok || !codex.IsThis(call.Object(), p.c.src()) || !listed(containerMocks, method) && !listed(phpunitMocks, method) {
		return nil, nil, false
	}
	values := nonSpreadValues(call.Args())
	return p.targets(values[:min(1, len(values))]), values, true
}

func (p *prober) mockSource(e ast.Expr) (mocked, bool) {
	if property, ok := p.c.thisProperty(e); ok {
		if m, assigned := lastMock(p.property(property)); assigned {
			return m, true
		}
		return mockedProperty{name: property}, true
	}
	switch e.Kind() {
	case ast.KindVariable:
		name, _ := p.c.variable(e)
		return lastMock(p.bindings(name))
	case ast.KindStaticCall:
		m, _, ok := p.staticFactory(ast.Narrow[ast.StaticCall](e))
		return m, ok
	case ast.KindCall:
		m, _, ok := p.functionFactory(ast.Narrow[ast.Call](e))
		return m, ok
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if m, _, ok := p.methodFactory(call); ok {
			return m, true
		}
		method, ok := identifierName(call.Name(), p.c.src())
		if !ok {
			return nil, false
		}
		if codex.IsThis(call.Object(), p.c.src()) && strings.EqualFold(method, methodInstance) {
			values := nonSpreadValues(call.Args())
			if len(values) < 2 {
				return nil, false
			}
			return p.mockSource(values[1])
		}
		if listed(staysMock, method) {
			return p.mockSource(call.Object())
		}
	}
	return nil, false
}

func (p *prober) sender(object ast.Expr) sender {
	root := object
	for root.Kind() == ast.KindMethodCall {
		root = ast.Narrow[ast.MethodCall](root).Object()
	}
	if function := p.pest[len(p.pest)-1]; function != "" && codex.IsThis(root, p.c.src()) {
		return pestSender{function: function, file: p.c.source.Path}
	}
	if call, ok := ast.As[ast.Call](root); ok {
		if fetch, ok := ast.As[ast.ConstFetch](call.Callee()); ok {
			written, resolved := pestFunction(p.c.source.Names, fetch, p.c.src())
			if strings.EqualFold(written, pestTest) && call.Args().Args().Len() == 0 {
				return pestSender{function: written, file: p.c.source.Path}
			}
			if fromPestPlugin(resolved) {
				return pestSender{function: resolved, file: p.c.source.Path}
			}
		}
	}
	receivers, _ := p.c.receiver(object)
	return objectSender{receivers: receivers}
}

func (p *prober) request(s sender, member string, values []ast.Expr, offset uint32) {
	sending, ok := routes.Sends(member)
	if !ok {
		return
	}
	sent, ok := sentURI(member, values)
	if !ok {
		return
	}
	var verbs []string
	switch {
	case !sending.VerbArgument:
		verbs = []string{sending.Verb}
	default:
		for _, verb := range p.spelled(values[0]) {
			verbs = append(verbs, strings.ToUpper(verb))
		}
	}
	p.push(requestProbe{member: member, sender: s, verbs: verbs, uri: p.uri(sent)}, offset)
}

func (p *prober) listedNames(m mocked, methods []ast.Expr, at int, offset uint32) {
	if at >= len(methods) {
		return
	}
	list, ok := ast.As[ast.Array](methods[at])
	if !ok {
		return
	}
	var names []string
	for _, item := range list.Items().All() {
		if !item.IsNil() && item.Key().IsNil() && !item.Unpack() {
			names = append(names, p.spelled(item.Value())...)
		}
	}
	if len(names) > 0 {
		p.push(expectedProbe{mocked: m, names: names}, offset)
	}
}

func (p *prober) expectationNames(method string, values []ast.Expr) []string {
	if listed(firstOnly, method) {
		values = values[:min(1, len(values))]
	}
	var names []string
	for _, value := range values {
		if keys, ok := p.keys(value); ok {
			names = append(names, keys...)
			continue
		}
		names = append(names, p.spelled(value)...)
	}
	return names
}

func (p *prober) higherOrder(object ast.Expr) (mocked, bool) {
	if call, ok := ast.As[ast.StaticCall](object); ok {
		method, named := identifierName(call.Name(), p.c.src())
		expects := named && call.Args().Args().Len() == 0 && listed(facadeExpectations, method)
		return p.facade(call), expects && !p.namedClass(call.Class(), classMockery)
	}
	call, ok := ast.As[ast.MethodCall](object)
	if !ok || call.Args().Args().Len() > 0 {
		return nil, false
	}
	method, ok := identifierName(call.Name(), p.c.src())
	if !ok || !listed(expectations, method) {
		return nil, false
	}
	return p.mockSource(call.Object())
}

func (p *prober) functionCall(call ast.Call) {
	offset := call.Span().Start
	if m, values, ok := p.functionFactory(call); ok {
		p.created(m, values, offset)
		return
	}
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return
	}
	written, resolved := pestFunction(p.c.source.Names, fetch, p.c.src())
	values := nonSpreadValues(call.Args())
	if listed(pestHooks, written) {
		if len(values) > 0 && isCallback(values[len(values)-1]) {
			p.pestCallbacks[values[len(values)-1].Span().Start] = written
		}
		return
	}
	if !fromPestPlugin(resolved) {
		return
	}
	p.request(pestSender{function: resolved, file: p.c.source.Path}, index.ShortName(resolved), values, offset)
}

func (p *prober) staticCall(call ast.StaticCall) {
	offset := call.Span().Start
	if p.namedClass(call.Class(), classMockery) {
		if m, values, ok := p.staticFactory(call); ok {
			p.created(m, values, offset)
		}
		return
	}
	method, ok := identifierName(call.Name(), p.c.src())
	values := nonSpreadValues(call.Args())
	if !ok || !listed(facadeExpectations, method) || len(values) == 0 {
		return
	}
	p.push(expectedProbe{mocked: p.facade(call), names: p.expectationNames(method, values)}, offset)
}

func (p *prober) methodCall(call ast.MethodCall) {
	offset := call.Span().Start
	member, ok := identifierName(call.Name(), p.c.src())
	if !ok {
		return
	}
	values := nonSpreadValues(call.Args())
	if m, ok := p.higherOrder(call.Object()); ok {
		p.push(expectedProbe{mocked: m, names: []string{member}}, offset)
		return
	}
	if listed(expectations, member) && len(values) > 0 {
		if m, ok := p.mockSource(call.Object()); ok {
			p.push(expectedProbe{mocked: m, names: p.expectationNames(member, values)}, offset)
		}
		return
	}
	if m, factory, ok := p.methodFactory(call); ok {
		if strings.EqualFold(member, methodCreatePartialMock) {
			p.listedNames(m, factory, 1, offset)
		}
		p.created(m, factory, offset)
		return
	}
	if listed(listedMethods, member) {
		if m, ok := p.mockSource(call.Object()); ok {
			p.listedNames(m, values, 0, offset)
		}
		return
	}
	if strings.EqualFold(member, phpunitMethod) && len(values) > 0 {
		source := call.Object()
		if expects, ok := ast.As[ast.MethodCall](source); ok {
			if name, named := identifierName(expects.Name(), p.c.src()); named && strings.EqualFold(name, phpunitExpects) {
				source = expects.Object()
			}
		}
		if m, ok := p.mockSource(source); ok {
			p.push(expectedProbe{mocked: m, names: p.expectationNames(phpunitExpects, values)}, offset)
			return
		}
	}
	p.request(p.sender(call.Object()), member, values, offset)
}

func nonSpreadValues(args ast.ArgList) []ast.Expr {
	values := make([]ast.Expr, 0, args.Args().Len())
	for _, arg := range args.Args().All() {
		if !arg.Unpack() {
			values = append(values, arg.Value())
		}
	}
	return values
}
