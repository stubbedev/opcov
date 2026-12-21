package consumers

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classGateFacade          = `Illuminate\Support\Facades\Gate`
	classGateAlias           = "Gate"
	classGateContract        = `Illuminate\Contracts\Auth\Access\Gate`
	classGate                = `Illuminate\Auth\Access\Gate`
	classUsePolicy           = `Illuminate\Database\Eloquent\Attributes\UsePolicy`
	classAuthServiceProvider = `Illuminate\Foundation\Support\Providers\AuthServiceProvider`
	classAuthorizesRequests  = `Illuminate\Foundation\Auth\Access\AuthorizesRequests`

	functionApp           = "app"
	methodMake            = "make"
	methodDefine          = "define"
	methodResource        = "resource"
	methodPolicy          = "policy"
	methodBefore          = "before"
	methodAfter           = "after"
	methodGuess           = "guessPolicyNamesUsing"
	methodResourceMap     = "resourceAbilityMap"
	propertyPolicies      = "policies"
	laravelCallback       = "@"
	staticCallback        = "::"
	resourceSeparator     = "."
	segmentModels         = `\Models\`
	segmentPolicies       = `\Policies\`
	segmentModelPolicies  = `\Models\Policies\`
	policySuffix          = "Policy"
	abilityWordSeparators = "-_ "
	abilityStudlyMarker   = "-"
)

type abilityPair struct{ key, ability string }

var (
	resourceAbilities = []abilityPair{
		{"viewAny", "viewAny"}, {"view", "view"}, {"create", "create"}, {"update", "update"}, {"delete", "delete"},
	}
	resourceAbilityDefaults = []abilityPair{
		{"index", "viewAny"},
		{"show", "view"},
		{"create", "create"},
		{"store", "create"},
		{"edit", "update"},
		{"update", "update"},
		{"destroy", "delete"},
	}
	gateClasses = []string{classGateContract, classGate}
)

type namedClass struct {
	class string
	known bool
}

func unknownNamed() namedClass { return namedClass{} }

func compareNamed(a, b namedClass) int {
	if a.known != b.known {
		if a.known {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.class, b.class)
}

type abilityKind uint8

const (
	abilityLiteral abilityKind = iota
	abilityCase
	abilityUnknown
)

type abilityName struct {
	kind  abilityKind
	class string
	name  string
}

func literalAbility(name string) abilityName { return abilityName{kind: abilityLiteral, name: name} }

func (a abilityName) resolved(h *index.Hierarchy) (string, bool) {
	switch a.kind {
	case abilityLiteral:
		return a.name, true
	case abilityCase:
		return caseValue(h, a.class, a.name)
	}
	return "", false
}

func compareAbility(a, b abilityName) int {
	return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.class, b.class), cmp.Compare(a.name, b.name))
}

func caseValue(h *index.Hierarchy, class, name string) (string, bool) {
	k, ok := h.Class(class)
	if !ok {
		return "", false
	}
	found, ok := k.Case(name)
	if !ok {
		return "", false
	}
	return literalText(found.Member().Value())
}

type invocation uint8

const (
	invokedAsPolicy invocation = iota
	invokedDirectly
)

type callback struct {
	class      string
	method     string
	invocation invocation
}

func compareCallback(a, b callback) int {
	return cmp.Or(cmp.Compare(a.class, b.class), cmp.Compare(a.method, b.method), cmp.Compare(a.invocation, b.invocation))
}

type defined struct {
	ability  abilityName
	callback callback
}

type mapped struct {
	holder  string
	subject namedClass
	policy  namedClass
}

func compareMapped(a, b mapped) int {
	return cmp.Or(cmp.Compare(a.holder, b.holder), compareNamed(a.subject, b.subject), compareNamed(a.policy, b.policy))
}

type attributed struct{ subject, policy string }

type resourceMap struct {
	read  bool
	pairs []abilityPair
}

func (m resourceMap) equal(other resourceMap) bool {
	return m.read == other.read && slices.Equal(m.pairs, other.pairs)
}

type gate struct {
	mapped       []mapped
	attributed   []attributed
	defined      []defined
	callbacks    []callback
	guesses      bool
	resourceMaps map[string]resourceMap
}

func mergeGates(all []*hooks) gate {
	g := gate{resourceMaps: map[string]resourceMap{}}
	for _, found := range all {
		part := found.gate
		g.mapped = append(g.mapped, part.mapped...)
		g.attributed = append(g.attributed, part.attributed...)
		g.defined = append(g.defined, part.defined...)
		g.callbacks = append(g.callbacks, part.callbacks...)
		g.guesses = g.guesses || part.guesses
		for class, m := range part.resourceMaps {
			if _, ok := g.resourceMaps[class]; !ok {
				g.resourceMaps[class] = m
			}
		}
	}
	slices.SortFunc(g.mapped, compareMapped)
	g.mapped = slices.CompactFunc(g.mapped, func(a, b mapped) bool { return compareMapped(a, b) == 0 })
	slices.SortFunc(g.attributed, func(a, b attributed) int {
		return cmp.Or(cmp.Compare(a.subject, b.subject), cmp.Compare(a.policy, b.policy))
	})
	g.attributed = slices.Compact(g.attributed)
	slices.SortFunc(g.defined, func(a, b defined) int {
		return cmp.Or(compareAbility(a.ability, b.ability), compareCallback(a.callback, b.callback))
	})
	g.defined = slices.Compact(g.defined)
	slices.SortFunc(g.callbacks, compareCallback)
	g.callbacks = slices.Compact(g.callbacks)
	return g
}

func abilityMethod(ability string) string {
	if !strings.Contains(ability, abilityStudlyMarker) {
		return ability
	}
	var studly strings.Builder
	for _, word := range strings.FieldsFunc(ability, func(r rune) bool { return strings.ContainsRune(abilityWordSeparators, r) }) {
		first, size := utf8.DecodeRuneInString(word)
		studly.WriteString(strings.ToUpper(string(first)) + word[size:])
	}
	method := studly.String()
	first, size := utf8.DecodeRuneInString(method)
	if size == 0 {
		return method
	}
	return strings.ToLower(string(first)) + method[size:]
}

func publicMethod(h *index.Hierarchy, class, method string) bool {
	found, ok := realMethod(h, class, method)
	return ok && found.Visibility() == symbols.Public
}

func realMethod(h *index.Hierarchy, class, method string) (codex.Lookup, bool) {
	found, ok := h.Lookup(target.Method, class, method)
	if !ok || found.Member().Origin() != codex.Declared {
		return codex.Lookup{}, false
	}
	return found, true
}

func realDeclaring(h *index.Hierarchy, class, method, declaring string) bool {
	found, ok := realMethod(h, class, method)
	return ok && strings.EqualFold(found.Declaring().Name(), declaring)
}

func guessedPolicies(class string) []string {
	class = lexer.TrimLeadingSeparator(class)
	dirname, base := ".", class
	if at := strings.LastIndex(class, nsSeparator); at >= 0 {
		dirname, base = class[:at], class[at+1:]
	}
	var candidates []string
	prefix := ""
	for segment := range strings.SplitSeq(dirname, nsSeparator) {
		if prefix != "" {
			prefix += nsSeparator
		}
		prefix += segment
		candidates = append(candidates, prefix+segmentPolicies+base+policySuffix)
	}
	if strings.Contains(dirname, segmentModels) {
		candidates = append(candidates,
			strings.ReplaceAll(dirname, segmentModels, segmentPolicies)+nsSeparator+base+policySuffix,
			strings.ReplaceAll(dirname, segmentModels, segmentModelPolicies)+nsSeparator+base+policySuffix,
		)
	}
	slices.Reverse(candidates)
	return candidates
}

type policyKind uint8

const (
	policyOf policyKind = iota
	policyAny
)

type policy struct {
	kind  policyKind
	class string
}

type foundPolicy struct {
	policy     policy
	resolution target.Resolution
}

func namedPolicy(n namedClass) policy {
	if n.known {
		return policy{kind: policyOf, class: n.class}
	}
	return policy{kind: policyAny}
}

func (g *gate) mappings(h *index.Hierarchy) []mapped {
	return slices.DeleteFunc(slices.Clone(g.mapped), func(m mapped) bool {
		return m.holder != "" && (!h.Exists(m.holder) || !h.Is(m.holder, classAuthServiceProvider))
	})
}

func (g *gate) attributeOf(class string) (string, bool) {
	i := slices.IndexFunc(g.attributed, func(a attributed) bool { return strings.EqualFold(a.subject, class) })
	if i < 0 {
		return "", false
	}
	return g.attributed[i].policy, true
}

func (g *gate) policiesFor(h *index.Hierarchy, subject string) []foundPolicy {
	var found []foundPolicy
	mappings := g.mappings(h)
	for _, m := range mappings {
		switch {
		case m.subject.known && strings.EqualFold(m.subject.class, subject):
			return append(found, foundPolicy{namedPolicy(m.policy), target.Typed})
		case !m.subject.known:
			found = append(found, foundPolicy{namedPolicy(m.policy), target.ByName})
		}
	}
	if attributed, ok := g.attributeOf(subject); ok {
		return append(found, foundPolicy{policy{kind: policyOf, class: attributed}, target.Typed})
	}
	resolution := target.Typed
	if g.guesses {
		resolution = target.ByName
		found = append(found, foundPolicy{policy{kind: policyAny}, target.ByName})
	} else if guessed := guessedPolicies(subject); slices.ContainsFunc(guessed, h.Exists) {
		i := slices.IndexFunc(guessed, h.Exists)
		return append(found, foundPolicy{policy{kind: policyOf, class: guessed[i]}, target.Typed})
	}
	for _, m := range mappings {
		if m.subject.known && h.Exists(m.subject.class) && !strings.EqualFold(m.subject.class, subject) && h.Is(subject, m.subject.class) {
			return append(found, foundPolicy{namedPolicy(m.policy), resolution})
		}
	}
	k, ok := h.Class(subject)
	if !ok {
		return found
	}
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() != symbols.Class || strings.EqualFold(ancestor.Name(), k.Name()) {
			continue
		}
		if attributed, ok := g.attributeOf(ancestor.Name()); ok {
			return append(found, foundPolicy{policy{kind: policyOf, class: attributed}, resolution})
		}
	}
	return found
}

func (g *gate) mayBePolicy(h *index.Hierarchy, class string) bool {
	if g.guesses || slices.ContainsFunc(g.mappings(h), func(m mapped) bool { return !m.policy.known || strings.EqualFold(m.policy.class, class) }) ||
		slices.ContainsFunc(g.attributed, func(a attributed) bool { return strings.EqualFold(a.policy, class) }) {
		return true
	}
	base, ok := strings.CutSuffix(shortName(class), policySuffix)
	if !ok {
		return false
	}
	for _, name := range h.Classes() {
		if strings.EqualFold(shortName(name), base) && slices.ContainsFunc(guessedPolicies(name), func(candidate string) bool { return strings.EqualFold(candidate, class) }) {
			return true
		}
	}
	return false
}

func bestOf(found []foundPolicy, reaches func(class string) bool) (target.Resolution, bool) {
	best, ok := target.Resolution(0), false
	for _, f := range found {
		r := f.resolution
		switch {
		case f.policy.kind == policyAny:
			r = target.ByName
		case !reaches(f.policy.class):
			continue
		}
		if !ok || r < best {
			best, ok = r, true
		}
	}
	return best, ok
}

func (g *gate) policyReaches(h *index.Hierarchy, subject, class string) (target.Resolution, bool) {
	return bestOf(g.policiesFor(h, subject), func(policy string) bool { return strings.EqualFold(policy, class) })
}

func (g *gate) takesOver(h *index.Hierarchy, subject, ability string) (target.Resolution, bool) {
	method := abilityMethod(ability)
	return bestOf(g.policiesFor(h, subject), func(policy string) bool { return publicMethod(h, policy, method) })
}

func (g *gate) abilitiesCalling(h *index.Hierarchy, class, method string) []abilityName {
	var found []abilityName
	for _, d := range g.defined {
		if strings.EqualFold(d.callback.method, method) && h.Exists(d.callback.class) && realDeclaring(h, d.callback.class, d.callback.method, class) {
			found = append(found, d.ability)
		}
	}
	return found
}

func (g *gate) defines(h *index.Hierarchy, ability string) bool {
	return slices.ContainsFunc(g.defined, func(d defined) bool {
		name, ok := d.ability.resolved(h)
		return ok && name == ability
	})
}

func (g *gate) abilitiesThroughPolicy(class string) []abilityName {
	var found []abilityName
	for _, d := range g.defined {
		if d.callback.invocation == invokedAsPolicy && strings.EqualFold(d.callback.class, class) {
			found = append(found, d.ability)
		}
	}
	return found
}

func (g *gate) intercepts(h *index.Hierarchy, class, method string) bool {
	return slices.ContainsFunc(g.callbacks, func(c callback) bool {
		return strings.EqualFold(c.method, method) && h.Exists(c.class) && realDeclaring(h, c.class, c.method, class)
	})
}

func (g *gate) resourceAbilities(h *index.Hierarchy, controller string) ([]abilityPair, bool) {
	declaring, ok := h.Declaring(target.Method, controller, methodResourceMap)
	if !ok || strings.EqualFold(declaring, classAuthorizesRequests) {
		return resourceAbilityDefaults, true
	}
	for class, m := range g.resourceMaps {
		if strings.EqualFold(class, declaring) {
			return m.pairs, m.read
		}
	}
	return nil, false
}

type Gate struct {
	h *index.Hierarchy
	g *gate
}

func (s *Searcher) Gate() Gate { return Gate{h: s.x.Hierarchy(), g: &s.framework().gate} }

func (g Gate) Bound(class, method, parameter string) (string, bool) {
	return boundParameter(g.h, class, method, parameter)
}

func (g Gate) Checked(ability, subject string) []target.Target {
	h := g.h
	reached := make([]target.Target, 0, len(g.g.callbacks))
	enter := func(class, method string) {
		reached = append(reached, target.Target{Kind: target.Method, Class: class, Member: method})
	}
	before := func(class string) {
		if publicMethod(h, class, methodBefore) {
			enter(class, methodBefore)
		}
	}
	for _, c := range g.g.callbacks {
		enter(c.class, c.method)
	}
	method := abilityMethod(ability)
	var policies []string
	if subject != "" && h.Exists(subject) {
		for _, f := range g.g.policiesFor(h, subject) {
			if f.policy.kind == policyOf && f.resolution == target.Typed && publicMethod(h, f.policy.class, method) {
				policies = append(policies, f.policy.class)
			}
		}
	}
	for _, p := range policies {
		enter(p, method)
		before(p)
	}
	if len(policies) == 0 {
		for _, d := range g.g.defined {
			if name, ok := d.ability.resolved(h); !ok || name != ability {
				continue
			}
			enter(d.callback.class, d.callback.method)
			if d.callback.invocation == invokedAsPolicy {
				before(d.callback.class)
			}
		}
	}
	slices.SortFunc(reached, func(a, b target.Target) int {
		return cmp.Or(cmp.Compare(a.Class, b.Class), cmp.Compare(a.Member, b.Member))
	})
	return slices.Compact(reached)
}

func snake(name string) string {
	var snaked strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			snaked.WriteByte('_')
		}
		snaked.WriteRune(unicode.ToLower(r))
	}
	return snaked.String()
}

func boundParameter(h *index.Hierarchy, class, method, model string) (string, bool) {
	found, ok := h.Lookup(target.Method, class, method)
	if !ok {
		return "", false
	}
	for param := range found.Params() {
		name := strings.TrimPrefix(param.Name(), token.TextVariablePrefix)
		if name != model && snake(name) != model {
			continue
		}
		for atom := range param.Type().Atoms() {
			if atom.Kind() == types.KindNamed {
				return atom.Class(), true
			}
		}
		return "", false
	}
	return "", false
}

func boundByActions(h *index.Hierarchy, controller, model string) []string {
	k, ok := h.Class(controller)
	if !ok {
		return nil
	}
	var bound []string
	for m := range k.Members() {
		if m.Member().Kind() != symbols.Method || !publicMethod(h, controller, m.Name()) {
			continue
		}
		if class, ok := boundParameter(h, controller, m.Name(), model); ok {
			bound = append(bound, class)
		}
	}
	return sortedSet(bound)
}

type gateScan struct {
	source  *index.Source
	scanned map[uint32]codex.ClassLike
	classes []string
	method  string
	gates   [][]string
	found   gate
}

func scanGate(source *index.Source, scanned map[uint32]codex.ClassLike) gate {
	s := &gateScan{source: source, scanned: scanned, found: gate{resourceMaps: map[string]resourceMap{}}}
	s.walk(source.Tree.Program().Node())
	return s.found
}

func (s *gateScan) current() string {
	if len(s.classes) == 0 {
		return ""
	}
	return s.classes[len(s.classes)-1]
}

func (s *gateScan) src() codex.Source {
	return codex.Source{Text: s.source.Src, Names: s.source.Names, In: codex.Enclosing{Self: s.current()}}
}

func (s *gateScan) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			s.classLike(n)
			return false
		case ast.KindMethod:
			s.methodDecl(ast.Narrow[ast.Method](n))
			return false
		case ast.KindFunctionDecl:
			s.function(n, ast.Narrow[ast.FunctionDecl](n).Params(), false)
			return false
		case ast.KindClosure:
			s.function(n, ast.Narrow[ast.Closure](n).Params(), false)
			return false
		case ast.KindArrowFunction:
			s.function(n, ast.Narrow[ast.ArrowFunction](n).Params(), true)
			return false
		case ast.KindReturn:
			s.returned(ast.Narrow[ast.Return](n).Value())
		case ast.KindProperty:
			s.property(ast.Narrow[ast.Property](n))
		case ast.KindMethodCall:
			s.instanceCall(ast.Narrow[ast.MethodCall](n))
		case ast.KindStaticCall:
			s.staticCall(ast.Narrow[ast.StaticCall](n))
		}
		return true
	})
}

func (s *gateScan) classLike(n ast.Node) {
	name := ""
	if declared, ok := s.scanned[n.Span().Start]; ok {
		name = declared.Name()
	}
	if decl, ok := ast.As[ast.ClassDecl](n); ok && decl.Name().IsNil() {
		name = ""
	}
	s.classes = append(s.classes, name)
	if decl, ok := ast.As[ast.ClassDecl](n); ok && name != "" {
		s.attributes(decl.Attrs(), name)
	}
	ast.Children(n, s.walk)
	s.classes = s.classes[:len(s.classes)-1]
}

func (s *gateScan) methodDecl(m ast.Method) {
	s.method = m.Name().Span().Text(s.source.Src)
	s.gates = append(s.gates, s.gatesOf(m.Params()))
	ast.Children(m.Node(), s.walk)
	s.gates = s.gates[:len(s.gates)-1]
	s.method = ""
}

func (s *gateScan) function(n ast.Node, params ast.Nodes[ast.Param], inherits bool) {
	gates := s.gatesOf(params)
	if inherits && len(s.gates) > 0 {
		gates = append(gates, s.gates[len(s.gates)-1]...)
	}
	s.gates = append(s.gates, gates)
	ast.Children(n, s.walk)
	s.gates = s.gates[:len(s.gates)-1]
}

func (s *gateScan) gatesOf(params ast.Nodes[ast.Param]) []string {
	var gates []string
	for _, param := range params.All() {
		hint, ok := ast.As[ast.NamedType](param.Type())
		if !ok || !isGate(s.resolvedName(hint.Name())) {
			continue
		}
		gates = append(gates, ast.VariableName(s.source.Src, param.Var()))
	}
	return gates
}

func (s *gateScan) resolvedName(name ast.Name) string {
	if resolved, ok := s.source.Names.Lookup(name.ID()); ok {
		return resolved.Name
	}
	return lexer.TrimLeadingSeparator(name.Span().Text(s.source.Src))
}

func isGate(class string) bool {
	return slices.ContainsFunc(gateClasses, func(g string) bool { return strings.EqualFold(g, class) })
}

func (s *gateScan) attributes(groups ast.Nodes[ast.AttributeGroup], class string) {
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			if !strings.EqualFold(s.resolvedName(attribute.Name()), classUsePolicy) {
				continue
			}
			args := attribute.Args().Args()
			if args.Len() == 0 {
				continue
			}
			if p := s.classOf(args.At(0).Value()); p.known {
				s.found.attributed = append(s.found.attributed, attributed{subject: class, policy: p.class})
			}
		}
	}
}

func (s *gateScan) className(e ast.Expr) (string, bool) {
	if ref, ok := codex.ClassOf(e, s.src()); ok && ref.Name != "" {
		return ref.Name, true
	}
	if fetch, ok := ast.As[ast.ClassConstFetch](e); ok {
		if name, literal := memberName(fetch.Name(), s.source.Src); literal && strings.EqualFold(name, token.TextClass) {
			return s.className(fetch.Class())
		}
	}
	if text, ok := ast.StringValue(e, s.source.Src); ok {
		return lexer.TrimLeadingSeparator(text), true
	}
	return "", false
}

func (s *gateScan) classOf(e ast.Expr) namedClass {
	if fetch, ok := ast.As[ast.ClassConstFetch](e); ok {
		name, literal := memberName(fetch.Name(), s.source.Src)
		if !literal || !strings.EqualFold(name, token.TextClass) {
			return unknownNamed()
		}
		if class, ok := s.className(fetch.Class()); ok {
			return namedClass{class: class, known: true}
		}
		return unknownNamed()
	}
	if text, ok := ast.StringValue(e, s.source.Src); ok {
		return namedClass{class: lexer.TrimLeadingSeparator(text), known: true}
	}
	return unknownNamed()
}

func (s *gateScan) ability(e ast.Expr) abilityName {
	if text, ok := ast.StringValue(e, s.source.Src); ok {
		return literalAbility(text)
	}
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return abilityName{kind: abilityUnknown}
	}
	holder, named := ast.As[ast.ConstFetch](fetch.Class())
	member, literal := memberName(fetch.Name(), s.source.Src)
	if !named || !literal {
		return abilityName{kind: abilityUnknown}
	}
	return abilityName{kind: abilityCase, class: s.resolvedName(holder.Name()), name: member}
}

func textCallback(text string, named invocation) (callback, bool) {
	text = lexer.TrimLeadingSeparator(text)
	if class, method, ok := strings.Cut(text, laravelCallback); ok {
		return callback{class: class, method: method, invocation: invokedAsPolicy}, true
	}
	if class, method, ok := strings.Cut(text, staticCallback); ok {
		return callback{class: class, method: method, invocation: invokedDirectly}, true
	}
	if named == invokedAsPolicy {
		return callback{class: text, method: methodInvoke, invocation: invokedAsPolicy}, true
	}
	return callback{}, false
}

func (s *gateScan) callback(e ast.Expr, named invocation) (callback, bool) {
	if list, ok := ast.As[ast.Array](e); ok {
		items := list.Items()
		if items.Len() != 2 || items.At(0).IsNil() || items.At(1).IsNil() || !items.At(0).Key().IsNil() || !items.At(1).Key().IsNil() {
			return callback{}, false
		}
		holder := items.At(0).Value()
		method, ok := ast.StringValue(items.At(1).Value(), s.source.Src)
		if !ok {
			return callback{}, false
		}
		if codex.IsThis(holder, s.source.Src) {
			return callback{class: s.current(), method: method, invocation: invokedDirectly}, s.current() != ""
		}
		if created, ok := ast.As[ast.New](holder); ok {
			class, ok := s.className(created.Class())
			return callback{class: class, method: method, invocation: invokedDirectly}, ok
		}
		class := s.classOf(holder)
		return callback{class: class.class, method: method, invocation: named}, class.known
	}
	if created, ok := ast.As[ast.New](e); ok {
		class, ok := s.className(created.Class())
		return callback{class: class, method: methodInvoke, invocation: invokedDirectly}, ok
	}
	if call, ok := ast.As[ast.MethodCall](e); ok && call.Args().RestPlaceholder() {
		method, literal := memberName(call.Name(), s.source.Src)
		if !literal || !codex.IsThis(call.Object(), s.source.Src) {
			return callback{}, false
		}
		return callback{class: s.current(), method: method, invocation: invokedDirectly}, s.current() != ""
	}
	if call, ok := ast.As[ast.StaticCall](e); ok && call.Args().RestPlaceholder() {
		method, literal := memberName(call.Name(), s.source.Src)
		class, named := s.className(call.Class())
		return callback{class: class, method: method, invocation: invokedDirectly}, literal && named
	}
	if class := s.classOf(e); class.known {
		return textCallback(class.class, named)
	}
	return callback{}, false
}

func argumentValues(args ast.ArgList) []ast.Expr {
	values := make([]ast.Expr, 0, args.Args().Len())
	for _, arg := range args.Args().All() {
		values = append(values, arg.Value())
	}
	return values
}

func textPairs(e ast.Expr, src string) ([]abilityPair, bool) {
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil, false
	}
	pairs := make([]abilityPair, 0, list.Items().Len())
	for _, item := range list.Items().All() {
		if item.IsNil() || item.Key().IsNil() {
			return nil, false
		}
		key, keyed := ast.StringValue(item.Key(), src)
		value, valued := ast.StringValue(item.Value(), src)
		if !keyed || !valued {
			return nil, false
		}
		pairs = append(pairs, abilityPair{key, value})
	}
	return pairs, true
}

func (s *gateScan) register(method string, args ast.ArgList) {
	values := argumentValues(args)
	switch {
	case strings.EqualFold(method, methodDefine) && len(values) >= 2:
		if c, ok := s.callback(values[1], invokedAsPolicy); ok {
			s.found.defined = append(s.found.defined, defined{ability: s.ability(values[0]), callback: c})
		}
	case strings.EqualFold(method, methodResource) && len(values) >= 2:
		s.resource(values)
	case strings.EqualFold(method, methodPolicy) && len(values) >= 2:
		s.found.mapped = append(s.found.mapped, mapped{subject: s.classOf(values[0]), policy: s.classOf(values[1])})
	case (strings.EqualFold(method, methodBefore) || strings.EqualFold(method, methodAfter)) && len(values) >= 1:
		if c, ok := s.callback(values[0], invokedDirectly); ok {
			s.found.callbacks = append(s.found.callbacks, c)
		}
	case strings.EqualFold(method, methodGuess):
		s.found.guesses = true
	}
}

func (s *gateScan) resource(values []ast.Expr) {
	class := s.classOf(values[1])
	if !class.known {
		return
	}
	abilities := resourceAbilities
	if len(values) > 2 {
		pairs, ok := textPairs(values[2], s.source.Src)
		if !ok {
			return
		}
		abilities = pairs
	}
	name, named := ast.StringValue(values[0], s.source.Src)
	for _, pair := range abilities {
		ability := abilityName{kind: abilityUnknown}
		if named {
			ability = literalAbility(name + resourceSeparator + pair.key)
		}
		s.found.defined = append(s.found.defined, defined{ability: ability, callback: callback{class: class.class, method: pair.ability, invocation: invokedAsPolicy}})
	}
}

func (s *gateScan) namesGate(object ast.Expr) bool {
	if v, ok := ast.As[ast.Variable](object); ok {
		return len(s.gates) > 0 && slices.Contains(s.gates[len(s.gates)-1], ast.VariableName(s.source.Src, v))
	}
	if call, ok := ast.As[ast.Call](object); ok {
		return strings.EqualFold(ast.FunctionName(s.source.Src, call), functionApp) && s.resolvesGate(call.Args())
	}
	if call, ok := ast.As[ast.MethodCall](object); ok {
		name, literal := memberName(call.Name(), s.source.Src)
		return literal && strings.EqualFold(name, methodMake) && s.resolvesGate(call.Args())
	}
	return false
}

func (s *gateScan) resolvesGate(args ast.ArgList) bool {
	if args.Args().Len() == 0 {
		return false
	}
	class := s.classOf(args.Args().At(0).Value())
	return class.known && isGate(class.class)
}

func (s *gateScan) instanceCall(call ast.MethodCall) {
	method, literal := memberName(call.Name(), s.source.Src)
	if literal && s.namesGate(call.Object()) {
		s.register(method, call.Args())
	}
}

func (s *gateScan) staticCall(call ast.StaticCall) {
	holder, named := ast.As[ast.ConstFetch](call.Class())
	method, literal := memberName(call.Name(), s.source.Src)
	if !named || !literal {
		return
	}
	class := s.resolvedName(holder.Name())
	if strings.EqualFold(class, classGateFacade) || strings.EqualFold(class, classGateAlias) {
		s.register(method, call.Args())
	}
}

func (s *gateScan) returned(value ast.Expr) {
	class := s.current()
	if class == "" || len(s.gates) != 1 || !strings.EqualFold(s.method, methodResourceMap) {
		return
	}
	pairs, read := textPairs(value, s.source.Src)
	m := resourceMap{read: read, pairs: pairs}
	if kept, ok := s.found.resourceMaps[class]; ok && !kept.equal(m) {
		m = resourceMap{}
	}
	s.found.resourceMaps[class] = m
}

func (s *gateScan) property(p ast.Property) {
	class := s.current()
	if class == "" {
		return
	}
	for _, item := range p.Items().All() {
		if ast.VariableName(s.source.Src, item.Var()) != propertyPolicies || item.Default().IsNil() {
			continue
		}
		list, ok := ast.As[ast.Array](item.Default())
		if !ok {
			continue
		}
		for _, pair := range list.Items().All() {
			if pair.IsNil() || pair.Key().IsNil() {
				continue
			}
			s.found.mapped = append(s.found.mapped, mapped{holder: class, subject: s.classOf(pair.Key()), policy: s.classOf(pair.Value())})
		}
	}
}
