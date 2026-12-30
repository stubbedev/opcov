package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// ownUseKind is what is asked about a method: which properties of its own object it
// writes, which it reads, which of them a walk of its body may find assigned, or those it is
// seen to write: by what the class inherits too, and also where not all it writes is known.
// What it is declared to write counts what its body names, whatever else that may do.
type ownUseKind uint8

const (
	propertiesWritten ownUseKind = iota
	propertiesRead
	onlyReading
	propertiesAssigned
	propertiesSeenWritten
	propertiesDeclaredWritten
)

// useAsk is what is asked about a method, and the one file whose bodies may be read to
// learn what it lends, if there is such a limit. With a view it is asked for all classes that
// inherit the method and have that in common, and what replaces the methods called is left to
// each.
type useAsk struct {
	kind ownUseKind
	in   *codex.File
	view heirView
}

type methodUseKey struct {
	calleeKey
	useAsk
}

// methodUse is what a method and those it calls write or read, or what their bodies do
// if they only read. It gives $this where a caller may get its object from it. The methods
// that a class has in place of those called are replacements. While the methods it calls are
// walked, lowest is the oldest method still walked that they reach.
type methodUse struct {
	ownUse
	replacements []string
	bodies       codex.BodyFlags
	lends        bool
	givesThis    bool
	lowest       int
}

func (w *methodUse) walked() bool { return w.lowest == missing }

type methodUses struct {
	places    map[methodUseKey]int
	found     []methodUse
	walking   []int
	inherited inheritedUses
	// lambdas holds what the closures of a class write, by its name.
	lambdas map[string]propertySet
}

func (w *methodUses) reset() {
	clear(w.places)
	clear(w.found)
	w.found = w.found[:0]
	w.inherited.reset()
	clear(w.lambdas)
}

func (w *ownUse) join(x ownUse) {
	if x.unknown {
		*w = ownUse{unknown: true}
		return
	}
	w.escapes = w.escapes || x.escapes
	w.properties = w.properties.with(x.properties)
}

// callsWrite adds what calls to methods of a class come to write.
func (a *Analyzer) callsWrite(class codex.Class, calls []ownCall, in *codex.File, own *ownUse) {
	for _, call := range calls {
		if own.unknown {
			return
		}
		look, ok := runBy(class, call.look)
		if !ok || !walkable(class, look) && !a.inheritedCode(look) {
			own.escapes = true
			continue
		}
		own.escapes = own.escapes || !call.exact && !runsExactly(declared{member: look.Member(), class: class})
		own.join(a.methodUses.found[a.useOf(class, look, useAsk{kind: propertiesWritten, in: in})].ownUse)
	}
}

// methodRunFrom gives the method that runs when the body of another calls one of its own
// object: __call() where the class has none of that name, or only a documented one.
func (a *Analyzer) methodRunFrom(class codex.Class, caller codex.Lookup, name string) (codex.Lookup, bool) {
	if look, ok := a.methodCalledFrom(class, caller, name); ok {
		return runBy(class, look)
	}
	return class.Method(token.TextCall)
}

// methodCalledFrom gives the method of the name that the body of another reaches on its own
// object: a private one of the class that has the body comes first.
func (a *Analyzer) methodCalledFrom(class codex.Class, caller codex.Lookup, name string) (codex.Lookup, bool) {
	return reachedFrom(a.classWithBody(class, caller), class, name, codex.Class.Method).Method(name)
}

// classWithBody gives the one of a class and its ancestors that a method comes from, itself or
// by a trait.
func (a *Analyzer) classWithBody(class codex.Class, look codex.Lookup) codex.Class {
	for k, ok := class, true; ok; k, ok = a.cb.Class(k.Decl().Parent()) {
		if ownCode(k, look) {
			return k
		}
	}
	return class
}

// inheritedCode tells whether the body of a method that a class inherits, which cannot
// write the private properties of that class, is followed to the methods it calls.
func (a *Analyzer) inheritedCode(look codex.Lookup) bool {
	m := look.Member()
	return m.Flags()&symbols.Abstract == 0 && m.Origin() != codex.PseudoMethod && !a.cb.Builtin(m.File()) && a.analysed(m.File().Path())
}

func runBy(class codex.Class, look codex.Lookup) (codex.Lookup, bool) {
	if look.Member().Origin() != codex.PseudoMethod {
		return look, true
	}
	return class.Method(token.TextCall)
}

func walkable(class codex.Class, look codex.Lookup) bool {
	m := look.Member()
	return ownCode(class, look) && m.Flags()&symbols.Abstract == 0 && m.Origin() != codex.PseudoMethod
}

func (a *Analyzer) useOf(class codex.Class, look codex.Lookup, ask useAsk) int {
	w, m := &a.methodUses, look.Member()
	key := methodUseKey{class: class.Name(), member: m, useAsk: ask}
	if ask.view != noView {
		key.class = token.TextNone
	}
	if at, ok := w.places[key]; ok {
		if w.found[at].lends {
			a.readsTwin(class.Decl().File())
		}
		return at
	}
	at, depth := len(w.found), len(w.walking)
	w.places[key], w.found, w.walking = at, append(w.found, methodUse{lowest: depth}), append(w.walking, at)
	own, body := methodUse{lowest: depth}, m.Body(a)
	own.givesThis = body.GivesThis()
	var calls calledNames
	shared := false
	switch ask.kind {
	case propertiesWritten:
		if !ownCode(class, look) {
			own.escapes = true
			if calls.more, shared = a.sharedUse(class, look, ask, &own); !shared {
				calls = a.callsAndAccesses(class, look, ask.in)
			}
			break
		}
		calls = a.callsAndAccesses(class, look, ask.in)
		own.lends = body.LendsProperties()
		a.bodyWrites(&own.ownUse, class, look, a.lentWithin(ask.in))
		own.escapes = own.escapes || body.Flags()&codex.RunsOutside != 0
	case propertiesRead:
		calls, own.lends = ownCalls(body), true
		own.ownUse = a.bodyReads(class, look)
	case onlyReading:
		if !ownCode(class, look) {
			if calls.more, shared = a.sharedUse(class, look, ask, &own); shared {
				break
			}
		}
		calls = ownCalls(body)
		own.unknown, own.bodies = body.Flags()&codex.OnlyReads == 0, body.Flags()
	case propertiesAssigned:
		calls = calledNames{body: body, of: calledAnywhere}
		own.lends = body.LendsProperties()
		a.bodyWrites(&own.ownUse, class, look, a.calleeWritesOf)
		own.properties = a.withProperties(own.properties, body.LambdaWrites())
		own.unknown = own.unknown || body.Flags()&codex.WritesUnnamed != 0
	case propertiesSeenWritten:
		if !ownCode(class, look) {
			calls.more, shared = a.sharedUse(class, look, ask, &own)
		}
		if shared {
			break
		}
		calls = a.callsAndAccesses(class, look, ask.in)
		own.lends = body.LendsProperties()
		a.bodyWrites(&own.ownUse, class, look, a.lentWithin(ask.in))
		own.escapes, own.unknown = own.escapes || own.unknown, false
		a.parentWrites(class, look, ask, &own)
	case propertiesDeclaredWritten:
		own = a.declaredUse(class, look, ask, own)
	}
	w.found[at] = own
	own = a.callsFollowed(useWalk{class: class, look: look, ask: ask, at: at, shared: shared}, calls, own)
	if own.lowest < depth {
		return at
	}
	own.lowest = missing
	for _, together := range w.walking[depth:] {
		w.found[together] = own
	}
	w.walking = w.walking[:depth]
	return at
}

// declaredUse adds what a body names as written, and what the methods do that it calls on its
// object. Where they may write more, what is named is kept.
func (a *Analyzer) declaredUse(class codex.Class, look codex.Lookup, ask useAsk, own methodUse) methodUse {
	m := look.Member()
	if a.cb.Builtin(m.File()) {
		a.builtinOwnWrites(&own.ownUse, class, m)
		return own
	}
	if !ownCode(class, look) {
		if replacing, shared := a.sharedUse(class, look, ask, &own); shared {
			for _, name := range replacing {
				if called, ok := a.calledBy(class, look, name, shared); ok {
					a.declaredFollowed(class, called, ask, &own)
				}
			}
			return own
		}
	}
	body := m.Body(a)
	own.replaced = a.withProperties(own.replaced, slices.Values(a.bodyWrites(&own.ownUse, class, look, a.calleeWritesAnalysed)))
	own.replaced = a.withProperties(own.replaced, body.Replaces())
	for name := range body.Calls() {
		if ask.view != noView {
			if replaced, ok := a.replacedCall(class, look, name, ask.view); ok {
				own.replacements = addName(own.replacements, replaced)
				continue
			}
		}
		if called, ok := a.methodRunFrom(class, look, name); ok {
			a.declaredFollowed(class, called, ask, &own)
		}
	}
	for name := range body.ParentCalls() {
		if called, ok := a.parentMethod(class, look, name); ok {
			a.declaredFollowed(class, called, ask, &own)
		}
	}
	return own
}

func (a *Analyzer) declaredFollowed(class codex.Class, called codex.Lookup, ask useAsk, own *methodUse) {
	next := &a.methodUses.found[a.useOf(class, called, ask)]
	if !next.walked() {
		own.lowest = min(own.lowest, next.lowest)
	}
	own.unknown = own.unknown || next.unknown
	own.replacements = addNames(own.replacements, next.replacements)
	own.properties, own.replaced = own.properties.with(next.properties), own.replaced.with(next.replaced)
}

// lentWithin gives what the callees of a method write of what it lends them, of the one file
// if there is such a limit.
func (a *Analyzer) lentWithin(in *codex.File) lentWrites {
	return func(k codex.Class, method codex.Lookup) calleeWrites {
		if in != nil && method.Member().File() != in {
			return calleeWrites{unnamed: true}
		}
		return a.calleeWritesOf(k, method)
	}
}

// parentWrites adds what the methods of the parent write that a body names as such.
func (a *Analyzer) parentWrites(class codex.Class, look codex.Lookup, ask useAsk, own *methodUse) {
	for name := range look.Member().Body(a).ParentCalls() {
		called, ok := a.parentMethod(class, look, name)
		if !ok || !a.inheritedCode(called) {
			own.escapes = true
			continue
		}
		next := &a.methodUses.found[a.useOf(class, called, ask)]
		if !next.walked() {
			own.lowest = min(own.lowest, next.lowest)
		}
		own.replacements = addNames(own.replacements, next.replacements)
		own.join(next.ownUse)
	}
}

// resultUsed notes that a method has another name for its object where a method that it calls
// on it gives it that object: what it writes by that name is not known.
func (a *Analyzer) resultUsed(class codex.Class, look codex.Lookup, called string, givesThis bool, ask useAsk, own *methodUse) {
	if !givesThis || ask.kind != propertiesWritten && ask.kind != propertiesSeenWritten {
		return
	}
	own.givesThis = own.givesThis || a.mayGiveObject(look.Member())
	if ask.kind == propertiesWritten && !ownCode(class, look) || a.onlyChains(class, look, called) {
		return
	}
	if ask.kind == propertiesSeenWritten {
		own.escapes = true
		own.properties = a.withProperties(own.properties, a.writtenOnOthers(class, look))
		return
	}
	own.ownUse = ownUse{unknown: true}
}

// writtenOnOthers names the properties that a method writes on what it does not name $this.
func (a *Analyzer) writtenOnOthers(class codex.Class, look codex.Lookup) iter.Seq[string] {
	return func(yield func(string) bool) {
		site, ok := a.followedSite(class, look)
		if !ok {
			return
		}
		more := true
		written := func(target ast.Expr) {
			fetch, ok := ast.As[ast.PropertyFetch](offsetBase(target))
			if !ok || codex.IsThis(fetch.Object(), site.src.Text) {
				return
			}
			if name, named := codex.PropertyName(fetch, site.src.Text); named {
				more = more && yield(name)
			}
		}
		ast.WalkOwnCode(site.body, func(n ast.Node) bool {
			codex.WriteTargets(n, written)
			return more
		})
	}
}

func (a *Analyzer) followedSite(class codex.Class, look codex.Lookup) (bodySite, bool) {
	if !a.followable(look.Member().File()) {
		return bodySite{}, false
	}
	return a.methodSite(class, look)
}

func (a *Analyzer) mayGiveObject(m codex.Member) bool {
	native := m.Native()
	return native.IsNil() || a.anyOf(native, func(atom types.Type) bool {
		return atom.Kind() == types.KindMixed || atom.Kind() == types.KindObject || a.carriesObject(atom, 0)
	})
}

// onlyChains tells whether a method does nothing with what a method of its object gives but
// call another on it, return it or drop it.
func (a *Analyzer) onlyChains(class codex.Class, look codex.Lookup, called string) bool {
	site, ok := a.followedSite(class, look)
	if !ok {
		return false
	}
	chained := map[ast.NodeID]bool{}
	chains := func(e ast.Expr) {
		if !e.IsNil() {
			chained[e.ID()] = true
		}
	}
	only := true
	ast.Walk(site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindExprStmt:
			chains(ast.Narrow[ast.ExprStmt](n).Expr())
		case ast.KindReturn:
			chains(ast.Narrow[ast.Return](n).Value())
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			chains(call.Object())
			only = only && (chained[n.ID()] || !strings.EqualFold(call.Name().Span().Text(site.src.Text), called))
		case ast.KindStaticCall:
			only = only && (chained[n.ID()] || !strings.EqualFold(ast.Narrow[ast.StaticCall](n).Name().Span().Text(site.src.Text), called))
		}
		return only
	})
	return only
}

// useWalk is the walk of one method for what is asked about it, which is found at a place.
type useWalk struct {
	class  codex.Class
	look   codex.Lookup
	ask    useAsk
	at     int
	shared bool
}

// calledNames names methods of its own object that a body calls: those that codex tells of the
// body, and more.
type calledNames struct {
	body codex.Body
	of   calledPart
	more []string
}

// calledPart is the part of a body of which the calls are meant.
type calledPart uint8

const (
	calledNowhere calledPart = iota
	calledItself
	calledAnywhere
)

// callsFollowed adds what the methods do that a body calls on its object.
func (a *Analyzer) callsFollowed(u useWalk, calls calledNames, own methodUse) methodUse {
	if calls.of != calledNowhere {
		for name := range calls.body.Calls() {
			own = a.callFollowed(u, name, own)
		}
	}
	if calls.of == calledAnywhere {
		for name := range calls.body.LambdaCalls() {
			own = a.callFollowed(u, name, own)
		}
	}
	for _, name := range calls.more {
		own = a.callFollowed(u, name, own)
	}
	return own
}

func (a *Analyzer) callFollowed(u useWalk, name string, own methodUse) methodUse {
	if own.unknown {
		return own
	}
	own = a.joinedCall(u, name, own)
	a.methodUses.found[u.at] = own
	return own
}

func (a *Analyzer) joinedCall(u useWalk, name string, own methodUse) methodUse {
	class, look, ask := u.class, u.look, u.ask
	if ask.view != noView {
		if replaced, ok := a.replacedCall(class, look, name, ask.view); ok {
			own.replacements = addName(own.replacements, replaced)
			return own
		}
	}
	called, ok := a.calledBy(class, look, name, u.shared)
	if ask.kind == propertiesAssigned && ok && !walkable(class, called) || ask.kind == propertiesSeenWritten && !ok {
		return own
	}
	followsInherited := ask.kind == propertiesWritten || ask.kind == propertiesSeenWritten
	if !ok || ask.kind != onlyReading && !walkable(class, called) && (!followsInherited || !a.inheritedCode(called)) {
		own.escapes, own.unknown = true, !followsInherited
		return own
	}
	own.escapes = own.escapes || ask.kind != propertiesSeenWritten && !runsExactly(declared{member: called.Member(), class: class})
	next := &a.methodUses.found[a.useOf(class, called, ask)]
	if !next.walked() {
		own.lowest = min(own.lowest, next.lowest)
	}
	own.lends = own.lends || next.lends
	own.bodies |= next.bodies
	own.replacements = addNames(own.replacements, next.replacements)
	own.join(next.ownUse)
	a.resultUsed(class, look, name, next.givesThis, ask, &own)
	return own
}

// calledBy gives the method that runs for a call: of the class itself where its inherited
// code was followed for all classes alike.
func (a *Analyzer) calledBy(class codex.Class, look codex.Lookup, name string, shared bool) (codex.Lookup, bool) {
	if !shared {
		return a.methodRunFrom(class, look, name)
	}
	if look, ok := class.Method(name); ok {
		return runBy(class, look)
	}
	return class.Method(token.TextCall)
}

// ownCalls gives the methods that a body calls on its object.
func ownCalls(body codex.Body) calledNames { return calledNames{body: body, of: calledItself} }

// callsAndAccesses names the methods of its own object that a method calls, also by the
// name of its class, and __set() and __get() where it writes or may read a property that
// the class does not declare.
func (a *Analyzer) callsAndAccesses(class codex.Class, look codex.Lookup, in *codex.File) calledNames {
	calls := ownCalls(look.Member().Body(a))
	sets, gets := a.writesThrough(class, token.TextSet), a.writesThrough(class, token.TextGet)
	if calls.body.Flags()&codex.CallsNamedClass != 0 && a.mayNameOwnClass(class, look) && (in == nil || in == look.Member().File()) {
		calls.more = slices.Clip(a.calleeWritesAnalysed(class, look).named)
	}
	if sets && writesUndeclared(class, calls.body) {
		calls.more = append(calls.more, token.TextSet)
	}
	if gets && a.bodyReads(class, look).unknown {
		calls.more = append(calls.more, token.TextGet)
	}
	return calls
}

// mayNameOwnClass tells whether a method can name the class of its object other than as
// the class that declares it.
func (a *Analyzer) mayNameOwnClass(class codex.Class, look codex.Lookup) bool {
	return !strings.EqualFold(look.Declaring().Name(), class.Name()) || a.cb.HasAliases()
}

func (a *Analyzer) writesThrough(class codex.Class, handler string) bool {
	look, ok := class.Method(handler)
	return ok && (walkable(class, look) || a.inheritedCode(look)) && a.methodUses.found[a.useOf(class, look, useAsk{kind: onlyReading})].unknown
}

func writesUndeclared(class codex.Class, body codex.Body) bool {
	for name := range body.Writes() {
		if _, ok := class.Property(name); !ok {
			return true
		}
	}
	return false
}

// bodyReads gives the properties a body names. They are not known when it reaches its
// object in a way that does not name them.
func (a *Analyzer) bodyReads(class codex.Class, look codex.Lookup) ownUse {
	m := look.Member()
	if m.Body(a).Flags()&codex.WritesUnnamed != 0 {
		return ownUse{unknown: true}
	}
	site, ok := a.followedSite(class, look)
	if !ok {
		return ownUse{unknown: true}
	}
	var own ownUse
	ast.WalkOwnCode(site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindPropertyFetch:
			if fetch := ast.Narrow[ast.PropertyFetch](n); codex.IsThis(fetch.Object(), site.src.Text) {
				name, named := codex.PropertyName(fetch, site.src.Text)
				own.unknown = !named || !storedIn(class, name)
				own.properties = a.withProperty(own.properties, name)
			}
		case ast.KindStaticCall:
			own.unknown = a.callsAncestorMethod(site, ast.Narrow[ast.StaticCall](n))
		}
		return !own.unknown
	})
	return own
}

// storedIn tells whether reading the property runs no code.
func storedIn(class codex.Class, property string) bool {
	look, ok := class.Property(property)
	return ok && look.Member().Stated()&codex.HookedProperty == 0
}

// readsAny tells whether a method is known to read one of the properties.
func (a *Analyzer) readsAny(class codex.Class, method string, properties propertySet) bool {
	look, ok := class.Method(method)
	if !ok || !walkable(class, look) {
		return false
	}
	read := a.methodUses.found[a.useOf(class, look, useAsk{kind: propertiesRead})]
	return !read.unknown && read.properties.meets(properties)
}

// assignsNothing tells whether walking a method and those it calls is known to find no
// property of $this assigned.
func (a *Analyzer) assignsNothing(class codex.Class, look codex.Lookup) bool {
	assigned := a.methodUses.found[a.useOf(class, look, useAsk{kind: propertiesAssigned})]
	return !assigned.unknown && assigned.properties.empty()
}
