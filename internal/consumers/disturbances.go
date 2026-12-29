package consumers

import (
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	functionClone       = "clone"
	functionUnserialize = "unserialize"
	allowedClasses      = "allowed_classes"
	unserializeOptions  = "options"
	uopzPrefix          = "uopz_"

	methodHydrate         = "hydrate"
	methodOffsetSet       = "offsetset"
	methodNewInstance     = "newinstance"
	methodNewInstanceArgs = "newinstanceargs"
	methodInvoke          = "invoke"
	methodInvokeArgs      = "invokeargs"
	methodGetClosure      = "getclosure"

	offsetKey        = "key"
	argumentsName    = "args"
	invokedName      = "object"
	mangledSeparator = "\x00"
	settlingBatch    = 32

	reflectionClass  = "ReflectionClass"
	reflectionMethod = "ReflectionMethod"
)

var (
	constructorSkips = []string{
		"newinstancewithoutconstructor", "newlazyghost", "newlazyproxy", "resetaslazyghost", "resetaslazyproxy", "setrawvalue", "setrawvaluewithoutlazyinitialization",
	}
	propertySetters   = append([]string{index.MethodSetValue, "denormalize", "deserialize", methodHydrate, "instantiate"}, constructorSkips...)
	holderStores      = []string{strings.ToLower(index.MethodExchangeArray), token.TextConstructor}
	reflectedMakers   = []string{methodNewInstance, methodNewInstanceArgs}
	reflectedInvokers = []string{methodInvoke, methodInvokeArgs, methodGetClosure}
	trailingCallables = map[string]int{
		"array_diff_uassoc": 1, "array_diff_ukey": 1, "array_intersect_uassoc": 1, "array_intersect_ukey": 1,
		"array_udiff": 1, "array_udiff_assoc": 1, "array_udiff_uassoc": 2,
		"array_uintersect": 1, "array_uintersect_assoc": 1, "array_uintersect_uassoc": 2,
	}
	modelHydration = []string{
		token.TextCall, token.TextCallStatic,
		"newQuery", "newQueryWithoutScopes", "newModelQuery", "newEloquentBuilder", "newInstance", "newFromBuilder",
	}
	builderHydration = []string{methodHydrate, "newModelInstance"}
)

type opening struct {
	holders Classes
	from    index.Scope
}

var opensAny = opening{holders: unknownClasses(), from: index.Scope{Kind: index.Unbound}}

type openings struct {
	stored   []opening
	unproven []opening
}

func (o *openings) merge(other openings) {
	o.stored, o.unproven = append(o.stored, other.stored...), append(o.unproven, other.unproven...)
}

type memberCallee struct{ class, member string }

func setsProperties(name string) bool {
	return strings.EqualFold(name, functionClone) || strings.EqualFold(name, functionUnserialize) ||
		len(name) >= len(uopzPrefix) && strings.EqualFold(name[:len(uopzPrefix)], uopzPrefix) || listed(propertySetters, name)
}

func calledName(text string) string {
	text = strings.TrimPrefix(text, nsSeparator)
	if _, member, ok := strings.CutLast(text, token.TextDoubleColon); ok {
		return member
	}
	return text
}

func mayNameSetter(t types.Type) bool {
	return t.IsNil() || anyAtom(t, func(atom types.Type) bool {
		if text, ok := literalText(atom); ok {
			return setsProperties(calledName(text))
		}
		switch atom.Kind() {
		case types.KindClassString:
			return false
		case types.KindCallable:
			_, known := atom.Origin()
			return !known && atom.Form() != types.Closure
		case types.KindTemplate:
			return mayNameSetter(atom.Bound())
		case types.KindShape:
			_, method, ok := shapePair(atom)
			return ok && mayNameSetter(method)
		case types.KindArray, types.KindList, types.KindIterable:
			return mayNameSetter(atom.Value())
		}
		return mayBeTextAtom(atom)
	})
}

type nameTakers struct{ methods map[string][]codex.Member }

func readNameTakers(h *index.Hierarchy) *nameTakers {
	found := &nameTakers{methods: map[string][]codex.Member{}}
	add := func(class codex.ClassLike) {
		for m := range class.Members(codex.Unnoted{}) {
			if m.Kind() == symbols.Method && takesNames(m) {
				name := strings.ToLower(m.Name())
				found.methods[name] = append(found.methods[name], m)
			}
		}
	}
	for class := range h.Codebase().Builtins().Classes() {
		add(class)
	}
	for _, name := range h.Classes() {
		if class, ok := h.Declaration(name); ok && !h.Declares(name) {
			add(class)
		}
	}
	return found
}

func namesTaken(class codex.ClassLike) iter.Seq[string] {
	return func(yield func(string) bool) {
		for m := range class.Members(codex.Unnoted{}) {
			if m.Kind() == symbols.Method && takesNames(m) && !yield(m.Name()) {
				return
			}
		}
		for function := range class.File().Functions() {
			if takesNames(function) && !yield(index.ShortName(function.Name())) {
				return
			}
		}
	}
}

func takesNames(m codex.Member) bool {
	for param := range m.Params() {
		if takesName(param) {
			return true
		}
	}
	return false
}

func takesName(param codex.Param) bool {
	native, documented := param.Native(), param.Type()
	named := func(atom types.Type) bool {
		return atom.Kind() == types.KindCallable && atom.Form() != types.Closure || atom.Kind() == types.KindString && callableAtom(atom)
	}
	if !native.IsNil() {
		if !anyAtom(native, func(atom types.Type) bool {
			switch atom.Kind() {
			case types.KindNamed, types.KindObject, types.KindNull:
				return false
			}
			return atom.Kind() != types.KindCallable || named(atom)
		}) {
			return false
		}
		if anyAtom(native, named) {
			return true
		}
	}
	return !documented.IsNil() && takesCallable(documented) &&
		!anyAtom(documented, func(atom types.Type) bool { return atom.Kind() != types.KindNull && !callableAtom(atom) })
}

func unspelled(e ast.Expr, src string) bool {
	if _, method, ok := callablePair(e, src); ok {
		return method.Kind() != ast.KindLiteral
	}
	return mayBeText(e, src) && e.Kind() != ast.KindLiteral && e.Kind() != ast.KindNew && !partiallyApplied(e) && !codex.IsThis(e, src)
}

func (s *wiringScan) unspelledArgument(args ast.ArgList) bool {
	for _, arg := range args.Args().All() {
		if !arg.Placeholder() && (arg.Unpack() || unspelled(arg.Value(), s.source.Src)) {
			return true
		}
	}
	return false
}

func (s *wiringScan) disturbs(n ast.Node) {
	walked, walks := s.source.WalkedByReference(n)
	s.found.disturbs = s.found.disturbs || walks
	s.found.reaches = s.found.reaches || walks && !codex.IsThis(walked, s.source.Src)
	switch n.Kind() {
	case ast.KindLiteral:
		if s.free[n.ID()] {
			return
		}
		if text, ok := ast.StringValue(ast.Narrow[ast.Literal](n).Expr(), s.source.Src); ok {
			s.spelledCallee(calledName(text))
		}
	case ast.KindCall:
		s.callsFunction(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall, ast.KindStaticCall:
		s.callsMethod(n)
	case ast.KindNew:
		s.constructsStorage(ast.Narrow[ast.New](n))
	}
}

func (s *wiringScan) spelledCallee(name string) {
	switch {
	case setsProperties(name):
		s.found.everywhere.any = true
	case listed(index.ArrayWalkers, name), listed(holderStores, name), listed(reflectedInvokers, name):
		s.found.opened.stored = append(s.found.opened.stored, opensAny)
	case listed(reflectedMakers, name):
		s.found.opened.unproven = append(s.found.opened.unproven, opensAny)
	case strings.EqualFold(name, methodOffsetSet):
		s.found.through.any = true
	}
}

func (s *wiringScan) callsFunction(call ast.Call) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		s.found.disturbs = s.found.disturbs || unspelled(call.Callee(), s.source.Src)
		return
	}
	candidates, _ := s.source.Candidates(fetch.Name(), names.Function)
	partial := partiallyApplied(call.Expr())
	for _, name := range candidates {
		switch {
		case strings.EqualFold(name, functionClone) && !partial:
			s.cloned(call.Args())
		case strings.EqualFold(name, functionUnserialize) && !partial:
			s.unserialized(call.Args())
		case setsProperties(name) && !listed(propertySetters, name):
			s.found.everywhere.any = true
		case listed(index.ArrayWalkers, name) && (partial || unpacks(call.Args())):
			s.spelledCallee(name)
		}
	}
	if s.found.disturbs || !s.unspelledArgument(call.Args()) {
		return
	}
	name, function, ok := functionAmong(s.h, candidates)
	s.found.disturbs = ok && (fold.Get(trailingCallables, name) > 0 || !s.h.Owns(function) && takesNames(function))
}

func (s *wiringScan) unserialized(args ast.ArgList) {
	classes, ok := s.allowed(args)
	s.found.everywhere.any = s.found.everywhere.any || !ok
	for _, class := range classes {
		s.found.restored = append(s.found.restored, strings.ToLower(class))
	}
}

func (s *wiringScan) allowed(args ast.ArgList) ([]string, bool) {
	options, ok := args.Find(1, unserializeOptions, s.source.Src)
	if !ok {
		return nil, false
	}
	array, ok := ast.As[ast.Array](options)
	if !ok {
		return nil, false
	}
	var classes ast.Expr
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Unpack() || item.Key().IsNil() {
			return nil, false
		}
		key, ok := ast.StringValue(item.Key(), s.source.Src)
		if !ok {
			return nil, false
		}
		if key == allowedClasses {
			classes = item.Value()
		}
	}
	if classes.IsNil() {
		return nil, false
	}
	if strings.EqualFold(ast.ClassName(s.source.Src, classes), token.TextFalse) {
		return nil, true
	}
	return s.texts(classes)
}

func (s *wiringScan) callsMethod(n ast.Node) {
	object, name, static := ast.MemberAccess(n)
	args := ast.ArgsOf(n)
	member, ok := memberName(name, s.source.Src)
	s.free[name.ID()] = true
	switch {
	case !ok:
		s.found.disturbs = true
		return
	case listed(constructorSkips, member):
		s.found.everywhere.any = true
		return
	}
	lower := strings.ToLower(member)
	switch {
	case slices.Contains(propertySetters, lower), slices.Contains(reflectedMakers, lower), slices.Contains(reflectedInvokers, lower):
		s.found.disturbs = true
	case slices.Contains(holderStores, lower), lower == methodOffsetSet:
		stores := !static || s.maySelfStore(object)
		s.found.disturbs = s.found.disturbs || stores
		s.found.reaches = s.found.reaches || stores && lower == methodOffsetSet
	case len(s.takers.methods[lower]) > 0:
		s.found.disturbs = s.found.disturbs || s.unspelledArgument(args)
	}
}

func (s *wiringScan) maySelfStore(class ast.Expr) bool {
	ref, ok := codex.ClassOf(class, s.src())
	return !ok || s.in.Kind == symbols.Trait || s.h.StoresArrays(ref.Name)
}

func (s *wiringScan) constructsStorage(created ast.New) {
	if created.Args().IsNil() || created.Args().Args().Len() == 0 {
		return
	}
	class := created.Class()
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		s.found.disturbs = s.found.disturbs || s.h.StoresArrays(s.scanned[anonymous.Span().Start].Name())
		return
	}
	s.found.disturbs = s.found.disturbs || s.nested && codex.ClassKeyword(class, s.source.Src) || s.maySelfStore(class)
}

func (c *collector) disturbing(n ast.Node) {
	if walked, ok := c.source.WalkedByReference(n); ok {
		holders := c.concrete(c.objects(walked))
		from := index.Scope{Kind: index.Unbound}
		if n.Kind() == ast.KindForeach {
			from = c.iterates()
		}
		c.opens(&c.wired.opened.stored, holders, from)
		if holders.Open {
			c.reachedThrough().any = true
		}
	}
	index.RewritesOrLends(n, c.wrote)
	switch n.Kind() {
	case ast.KindCall:
		c.namesCallee(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall, ast.KindStaticCall:
		c.disturbedBy(n)
	case ast.KindNew:
		c.fillsStorage(ast.Narrow[ast.New](n))
	}
}

func (c *collector) objects(e ast.Expr) Classes {
	held, _ := c.receiver(e)
	return held
}

func (c *collector) iterates() index.Scope {
	body := c.enclosing().body
	switch {
	case body.IsNil(), c.frame().inTrait:
		return index.Scope{Kind: index.Unbound}
	case body.Kind() == ast.KindMethod:
		return index.ScopeOf(c.frame().class)
	}
	return index.ScopeOf("")
}

func (c *collector) opens(into *[]opening, holders Classes, from index.Scope) {
	if holders.Open || len(holders.Known) > 0 {
		*into = append(*into, opening{holders: holders, from: from})
	}
}

func (c *collector) opensArguments(into *[]opening, args ast.ArgList, skipped int) {
	if args.CreatesClosure() {
		*into = append(*into, opensAny)
		return
	}
	unbound := index.Scope{Kind: index.Unbound}
	for i, arg := range args.Args().All() {
		switch {
		case arg.Unpack():
			c.opens(into, c.spreadObjects(arg.Value()), unbound)
		case i >= skipped && (skipped == 0 || arg.Name().IsNil() || c.text(arg.Name().Node()) != invokedName):
			c.opens(into, c.concrete(c.objects(arg.Value())), unbound)
		}
	}
}

func (c *collector) opensArray(into *[]opening, args ast.ArgList, position int) {
	array, ok := args.Find(position, argumentsName, c.source.Src)
	switch {
	case ok:
		c.opens(into, c.spreadObjects(array), index.Scope{Kind: index.Unbound})
	case unpacks(args), args.CreatesClosure():
		*into = append(*into, opensAny)
	}
}

func (c *collector) spreadObjects(e ast.Expr) Classes {
	t := c.typeOf(e.ID())
	if t.IsNil() {
		return unknownClasses()
	}
	found := Classes{}
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape, types.KindArray, types.KindList, types.KindIterable:
			for _, value := range arrayValues(atom) {
				found = found.and(classesOf(value, c.this(), readObjects))
			}
		case types.KindNull:
		default:
			return unknownClasses()
		}
	}
	return c.concrete(found)
}

func (c *collector) reachedThrough() *propertyWrites {
	if c.wired.through == nil {
		c.wired.through = newPropertyWrites()
	}
	return c.wired.through
}

func (c *collector) writtenThrough(e ast.Expr) {
	switch e.Kind() {
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		if c.mayStore(c.concrete(c.objects(fetch.Array()))) {
			c.reachedThrough().keyed(c.optionalType(fetch.Dim()))
		}
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		if !c.mayStore(c.concrete(c.objects(fetch.Object()))) {
			return
		}
		if name, ok := c.memberName(fetch.Name()); ok {
			c.reachedThrough().names[name] = true
		} else {
			c.reachedThrough().keyed(c.typeOf(fetch.Name().ID()))
		}
	}
}

func (c *collector) optionalType(e ast.Expr) types.Type {
	if e.IsNil() {
		return types.Type{}
	}
	return c.typeOf(e.ID())
}

func (w *propertyWrites) keyed(key types.Type) {
	if key.IsNil() {
		w.any = true
		return
	}
	for atom := range key.Atoms() {
		if text, ok := literalText(atom); ok {
			if _, name, mangled := strings.CutLast(text, mangledSeparator); mangled {
				text = name
			}
			w.names[text] = true
			continue
		}
		switch atom.Kind() {
		case types.KindInt, types.KindIntLit, types.KindNull, types.KindBool, types.KindTrue, types.KindFalse, types.KindFloat, types.KindFloatLit:
		default:
			w.any = true
		}
	}
}

func (c *collector) mayStore(classes Classes) bool {
	return classes.Open || slices.ContainsFunc(classes.Known, c.h.MayStoreArrays)
}

func (c *collector) stores(class classReference) bool {
	classes := c.concrete(class.classes)
	if class.dispatch == Late {
		return c.mayStore(classes)
	}
	return classes.Open || slices.ContainsFunc(classes.Known, c.h.StoresArrays)
}

func (c *collector) namesCallee(call ast.Call) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		c.wired.rewrites = c.wired.rewrites || mayNameSetter(c.typeOf(call.Callee().ID()))
		return
	}
	candidates, _ := c.source.Candidates(fetch.Name(), names.Function)
	name, function, declared := c.declaredFunction(candidates)
	if declared && !c.h.Owns(function) {
		c.handsNames([]codex.Member{function}, call.Args())
	}
	args := call.Args().Args()
	for i := max(0, args.Len()-fold.Get(trailingCallables, name)); i < args.Len(); i++ {
		c.wired.rewrites = c.wired.rewrites || mayNameSetter(c.typeOf(args.At(i).Value().ID()))
	}
}

func (c *collector) handsNames(takers []codex.Member, args ast.ArgList) {
	for i, arg := range args.Args().All() {
		if c.wired.rewrites || arg.Placeholder() {
			return
		}
		s := slot{position: i}
		if !arg.Name().IsNil() {
			s.name = c.text(arg.Name().Node())
		}
		if !slices.ContainsFunc(takers, func(m codex.Member) bool {
			if arg.Unpack() {
				return takesNames(m)
			}
			param, ok := s.param(m)
			return ok && takesName(param)
		}) {
			continue
		}
		c.wired.rewrites = mayNameSetter(c.typeOf(arg.Value().ID()))
	}
}

func (c *collector) disturbedBy(n ast.Node) {
	object, name, static := ast.MemberAccess(n)
	args := ast.ArgsOf(n)
	member, named := c.memberName(name)
	on := classReference{dispatch: Late}
	if static {
		on = c.classReference(object)
	} else {
		on.classes = c.objects(object)
	}
	classes := c.concrete(on.classes).withFacadeRoots(c.h)
	lower := strings.ToLower(member)
	if !named || slices.Contains(propertySetters, lower) {
		c.wired.rewrites = c.wired.rewrites || classes.Open
		for _, class := range classes.Known {
			c.wired.reached = append(c.wired.reached, memberCallee{class: class, member: lower})
		}
	}
	if takers := c.takers.methods[lower]; named && len(takers) > 0 {
		called, open := c.methods(on.classes, member, true)()
		called = slices.DeleteFunc(called, c.h.Owns)
		if open {
			called = append(called, takers...)
		}
		c.handsNames(called, args)
	}
	if (!named || slices.Contains(holderStores, lower)) && c.stores(on) {
		c.opensArguments(&c.wired.opened.stored, args, 0)
	}
	if (!named || lower == methodOffsetSet) && c.stores(on) {
		key, _ := args.Find(0, offsetKey, c.source.Src)
		c.reachedThrough().keyed(c.optionalType(key))
	}
	switch lower {
	case methodInvoke, methodInvokeArgs, methodGetClosure:
		c.invokesReflected(lower, classes, args)
	case methodNewInstance, methodNewInstanceArgs:
		c.makesReflected(lower, object, args)
	}
}

func (c *collector) invokesReflected(member string, receivers Classes, args ast.ArgList) {
	if _, reflects := receivers.matching(func(class string) bool { return c.mayReflect(class, reflectionMethod) }); !reflects {
		return
	}
	switch member {
	case methodInvoke:
		c.opensArguments(&c.wired.opened.stored, args, 1)
	case methodInvokeArgs:
		c.opensArray(&c.wired.opened.stored, args, 1)
	case methodGetClosure:
		c.wired.opened.stored = append(c.wired.opened.stored, opensAny)
	}
}

func (c *collector) mayReflect(class, reflector string) bool {
	return !c.h.Exists(class) || c.h.Is(class, reflector) || c.h.Is(reflector, class)
}

func (c *collector) makesReflected(member string, object ast.Expr, args ast.ArgList) {
	into, ok := c.filled(c.reflectedClasses(c.typeOf(object.ID())))
	switch {
	case !ok:
	case member == methodNewInstance:
		c.opensArguments(into, args, 0)
	default:
		c.opensArray(into, args, 0)
	}
}

func (c *collector) reflectedClasses(t types.Type) Classes {
	if t.IsNil() {
		return unknownClasses()
	}
	found := Classes{}
	for atom := range t.Atoms() {
		switch {
		case atom.Kind() != types.KindNamed:
			found = found.and(classesOf(atom, c.this(), readObjects))
		case strings.EqualFold(atom.Class(), reflectionClass) && atom.Len() > 0:
			found = found.and(classesOf(atom.At(0), c.this(), readObjects))
		case c.mayReflect(atom.Class(), reflectionClass):
			found.Open = true
		}
	}
	return found
}

func (c *collector) filled(constructed Classes) (*[]opening, bool) {
	switch {
	case slices.ContainsFunc(constructed.Known, c.h.MayStoreArrays):
		return &c.wired.opened.stored, true
	case constructed.Open:
		return &c.wired.opened.unproven, true
	}
	return nil, false
}

func (c *collector) fillsStorage(created ast.New) {
	if created.Args().IsNil() || created.Args().Args().Len() == 0 {
		return
	}
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		if c.h.StoresArrays(c.scanned[anonymous.Span().Start].Name()) {
			c.opensArguments(&c.wired.opened.stored, created.Args(), 0)
		}
		return
	}
	if !namesClass(created.Class()) {
		if into, ok := c.filled(c.classes(created.Class().ID())); ok {
			c.opensArguments(into, created.Args(), 0)
		}
		return
	}
	bound := c.enclosing().body.IsNil() && len(c.within) > 0 && c.relative(created.Class())
	if bound || c.stores(c.classReference(created.Class())) {
		c.opensArguments(&c.wired.opened.stored, created.Args(), 0)
	}
}

type disturbances struct {
	openings
	rewrites bool
}

func (s *Searcher) eachWired(wirings []*wiring, wanted func(*wiring) bool, visit func(wired) (settled bool)) {
	var found []int
	for i, w := range wirings {
		if wanted(w) {
			found = append(found, i)
		}
	}
	for batch := range slices.Chunk(found, settlingBatch) {
		parallel.For(len(batch), func(at int) { s.facts(batch[at]) })
		for _, i := range batch {
			if visit(s.facts(i).wired) {
				return
			}
		}
	}
}

func (s *Searcher) disturbances(wirings []*wiring, given *supply) *disturbances {
	found := &disturbances{}
	for _, w := range wirings {
		found.merge(w.opened)
	}
	reached := map[memberCallee]bool{}
	s.eachWired(wirings, func(w *wiring) bool { return w.disturbs }, func(w wired) bool {
		found.merge(w.opened)
		found.rewrites = found.rewrites || w.rewrites
		for _, callee := range w.reached {
			if !reached[callee] {
				reached[callee] = true
				found.rewrites = found.rewrites || given.setsUnread(callee)
			}
		}
		return found.rewrites
	})
	return found
}

func (s *Searcher) writtenThrough(wirings []*wiring) *propertyWrites {
	found := newPropertyWrites()
	for _, w := range wirings {
		found.any = found.any || w.through.any
	}
	if found.any {
		return found
	}
	s.eachWired(wirings, func(w *wiring) bool { return w.reaches }, func(w wired) bool {
		if w.through != nil {
			found.any = found.any || w.through.any
			maps.Copy(found.names, w.through.names)
		}
		return found.any
	})
	return found
}

func (s *supply) disturbed(property codex.Lookup, class string, runtimes []string) bool {
	disturbances := s.disturbances()
	if disturbances.rewrites {
		return true
	}
	if slices.ContainsFunc(runtimes, func(runtime string) bool { return s.restored[strings.ToLower(runtime)] }) {
		return true
	}
	if isReadonly(property) {
		return false
	}
	name := bareName(property.Name())
	reaches := func(o opening) bool { return s.opensHolder(o, class, name, runtimes) }
	return slices.ContainsFunc(disturbances.stored, reaches) || slices.ContainsFunc(disturbances.unproven, reaches) && s.through().covers(name)
}

func (s *supply) opensHolder(o opening, class, property string, runtimes []string) bool {
	if !s.reaches(o.holders, class) && !slices.ContainsFunc(runtimes, func(runtime string) bool { return s.reaches(o.holders, runtime) }) {
		return false
	}
	return s.h.Sees(o.from, s.h.Audience(target.Property, class, property)) ||
		slices.ContainsFunc(runtimes, func(runtime string) bool { return s.h.Is(runtime, interfaceTraversable) })
}

func (s *supply) setsUnread(callee memberCallee) bool {
	if !s.h.Exists(callee.class) {
		return true
	}
	if callee.member == "" {
		return slices.ContainsFunc(s.h.Runtimes(callee.class), s.runsUnread)
	}
	_, declared := s.h.Lookup(target.Method, callee.class, callee.member)
	constructs := s.hydratesThroughConstructor(callee.class)
	for _, runtime := range s.h.Runtimes(callee.class) {
		found, ok := s.h.Lookup(target.Method, runtime, callee.member)
		switch {
		case !ok, s.h.Owns(found.Member()), constructs && strings.EqualFold(found.Declaring().Name(), index.EloquentBuilder):
		case callee.member != index.MethodSetValue || s.h.Is(runtime, index.ReflectionProperty):
			return true
		}
	}
	return !declared && !constructs && slices.ContainsFunc(s.h.Runtimes(callee.class), s.runsUnread)
}

func (s *supply) runsUnread(class string) bool {
	k, ok := s.h.Class(class)
	if !ok || !s.h.Declares(class) {
		return true
	}
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() != symbols.Interface && !s.h.Declares(ancestor.Name()) {
			return true
		}
	}
	return false
}

func (s *supply) hydratesThroughConstructor(class string) bool {
	switch {
	case s.h.Is(class, index.EloquentModel):
		return s.keepsHydration(class, index.EloquentBuilder)
	case s.h.Is(class, index.EloquentBuilder):
		return s.keepsHydration(index.EloquentModel, class)
	}
	return false
}

func (s *supply) keepsHydration(model, builder string) bool {
	return s.runsOwn(model, index.EloquentModel, modelHydration) && s.runsOwn(builder, index.EloquentBuilder, builderHydration)
}

func (s *supply) runsOwn(class, base string, steps []string) bool {
	return !slices.ContainsFunc(s.h.Runtimes(class), func(runtime string) bool {
		return slices.ContainsFunc(steps, func(step string) bool {
			found, ok := s.h.Lookup(target.Method, runtime, step)
			return !ok || !strings.EqualFold(found.Declaring().Name(), base) && !s.h.Owns(found.Member())
		})
	})
}
