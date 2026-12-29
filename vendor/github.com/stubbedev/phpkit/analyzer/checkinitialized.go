package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgInitializationCheck   = "property %s::$%s cannot be null, so the check only finds out whether it was ever set"
	msgUninitializedProperty = "property %s::$%s has no default value and the constructor does not always set it"

	neverAwaitsValue = symbols.Static | symbols.Promoted | symbols.Abstract | symbols.Unreadable | symbols.Unwritable
)

func (a *Analyzer) initializationCheck(e ast.Expr, s *scope) {
	if e.Kind() != ast.KindPropertyFetch && e.Kind() != ast.KindStaticPropertyFetch || a.inLoop() || e.ID() == a.flow.returnedTest || a.inAnonymousClass() ||
		strings.EqualFold(a.fn.subject.name, token.TextConstructor) || strings.EqualFold(a.fn.subject.name, token.TextUnserializeMethod) {
		return
	}
	defer a.unrecorded()()
	p, ok := a.fetchedProperty(e, s)
	if !ok || !a.fetchable(e, p) || !a.mayBeUninitialized(e, p, s) {
		return
	}
	if t := a.expand(a.propertyType(p.class, p.look, p.receiver)); a.nullness(t) == alwaysSet && !declaredTwice(p.look.Declaring()) {
		a.quiet--
		a.breach(InitializationCheck, e.Span(), msgInitializationCheck, p.look.Declaring().Name(), p.look.Name())
		a.quiet++
	}
}

var initializationCodes = codes(UninitializedProperty, UnsetProperty)

func (a *Analyzer) uninitializedProperties(k codex.Class, head ast.Span) {
	if !a.reports(initializationCodes) || k.Decl().Kind() != symbols.Class || !a.initializable(k) || !a.ancestorsKnown(k) {
		return
	}
	constructor, constructed := k.Method(token.TextConstructor)
	own := constructed && constructor.Declaring().Name() == k.Name()
	if constructed && constructor.Member().Flags()&symbols.Abstract != 0 || k.Decl().Flags()&symbols.Abstract != 0 && !own {
		return
	}
	run := constructorReach{a: a, class: k, sealed: a.cb.Final(k.Name()), ownOnly: a.awaitsPrivately(k), followed: a.reachBuf[:0]}
	defer func() { a.reachBuf = run.followed }()
	if constructed = constructed && !a.cb.Builtin(constructor.Declaring().File()); constructed {
		run.follow(constructor)
	}
	for look := range a.unchecked(k, unsetInheritance) {
		m := look.Member()
		if awaits := a.awaitsValue(look) || own && run.leavesPromoted(look); m.Kind() != symbols.Property || !awaits {
			continue
		}
		if run.writes(look) && !a.skips(&run, constructor, look) {
			continue
		}
		switch declared := look.Declaring().Name() == k.Name(); {
		case declared && !m.Native().IsNil():
			a.breach(UninitializedProperty, memberHead(m), msgUninitializedProperty, k.Name(), m.Name())
		case declared:
			a.breach(UnsetProperty, memberHead(m), msgUninitializedProperty, k.Name(), m.Name())
		case look.Visibility() != symbols.Private || look.Declaring().Kind() == symbols.Trait:
			a.breach(UnsetProperty, head, msgUninitializedProperty, k.Name(), m.Name())
		}
	}
}

func (a *Analyzer) initializable(k codex.Class) bool {
	return !anonymousClass(k) || a.infersAsPsalm() && a.insideKnownClasses(k.Decl())
}

func (a *Analyzer) skips(reach *constructorReach, constructor, property codex.Lookup) bool {
	a.quiet++
	defer func() { a.quiet-- }()
	run := constructorRun{a: a, property: property.Name(), path: &constructorPath{reach: reach, look: property, left: map[codex.Member]initState{}, abandoned: map[codex.Member]bool{}}}
	state := run.called(constructor)
	return state == uninitialized || state == leaves && property.Visibility() != symbols.Private
}

func (a *Analyzer) readBeforeSet(k codex.Class, members ast.Nodes[ast.Member]) {
	if !a.reports(codes(UninitializedRead)) || k.Decl().Kind() != symbols.Class {
		return
	}
	constructor, _ := a.ownConstructor(k, members)
	if constructor.IsNil() {
		return
	}
	for look := range a.unchecked(k, unsetInheritance) {
		if look.Member().Kind() == symbols.Property && a.awaitsValue(look) {
			run := constructorRun{a: a, read: UninitializedRead, message: msgUninitializedRead, class: k.Name(), property: look.Name()}
			run.run(constructor.Stmts())
		}
	}
}

func (a *Analyzer) awaitsValue(look codex.Lookup) bool {
	m := look.Member()
	if m.Origin() != codex.Declared || !startsUnset(m) || readonlyMember(look) || a.cb.Builtin(look.Declaring().File()) {
		return false
	}
	return !m.Native().IsNil() || !m.DocType().IsNil() && !isUnknown(m.DocType()) && !a.anyOf(m.DocType(), isNull)
}

func startsUnset(m codex.Member) bool { return m.Flags()&neverAwaitsValue == 0 && m.Value().IsNil() }

func (a *Analyzer) awaitsPrivately(k codex.Class) bool {
	for look := range a.unchecked(k, unsetInheritance) {
		m := look.Member()
		if m.Kind() == symbols.Property && look.Visibility() == symbols.Private && (look.Declaring().Name() == k.Name() || look.Declaring().Kind() == symbols.Trait) &&
			a.staysUnset(m) {
			return true
		}
	}
	return false
}

func (a *Analyzer) staysUnset(m codex.Member) bool {
	return startsUnset(m) && (!m.Native().IsNil() || m.DocType().IsNil() || !a.anyOf(m.DocType(), isNull))
}

func (a *Analyzer) initializesProperties() bool {
	if a.inClosure() || !a.fn.head.constructs {
		return false
	}
	for look := range a.unchecked(a.fn.class, unsetInheritance) {
		if m := look.Member(); m.Kind() == symbols.Property && a.staysUnset(m) {
			return true
		}
	}
	return false
}

type constructorReach struct {
	a        *Analyzer
	class    codex.Class
	sealed   bool
	ownOnly  bool
	followed []reachedMethod
}

type reachedMethod struct {
	member codex.Member
	of     codex.ClassLike
}

func (r *constructorReach) sets(m reachedMethod, property codex.Lookup) bool {
	if r.outside(m.of, property) {
		return false
	}
	for name := range m.member.Body(r.a).Writes() {
		if name == property.Name() {
			return true
		}
	}
	return false
}

func (r *constructorReach) outside(of codex.ClassLike, property codex.Lookup) bool {
	return property.Visibility() == symbols.Private && of.Kind() != symbols.Trait && of.Name() != r.class.Name()
}

func (r *constructorReach) follow(look codex.Lookup) { r.reach(look.Member(), look.Declaring()) }

func (r *constructorReach) reach(m codex.Member, of codex.ClassLike) {
	if r.reaches(m) {
		return
	}
	r.followed = append(r.followed, reachedMethod{m, of})
	for name := range m.Body(r.a).ParentCalls() {
		r.followAncestors(name)
	}
	mayNotCall := constructor(m) && of.Name() != r.class.Name() && m.Body(r.a).Flags()&codex.AlwaysCallsThis == 0
	for name := range m.Body(r.a).CallsAnywhere() {
		look, ok := r.method(of, name)
		if !ok || r.ownOnly && !r.settles(look) {
			continue
		}
		if mayNotCall && !r.a.followable(m.File()) {
			return
		}
		r.follow(look)
	}
}

func (r *constructorReach) method(caller codex.ClassLike, name string) (codex.Lookup, bool) {
	if k, ok := r.a.cb.Class(caller.Name()); ok {
		if look, ok := k.Method(name); ok && look.Visibility() == symbols.Private && look.Declaring() == caller {
			return look, true
		}
	}
	return r.class.Method(name)
}

func (r *constructorReach) user(of codex.ClassLike) codex.ClassLike {
	if of.Kind() != symbols.Trait {
		return of
	}
	for ancestor := range r.class.Ancestors() {
		for name := range ancestor.Traits() {
			if strings.EqualFold(name, of.Name()) {
				return ancestor
			}
		}
	}
	return r.class.Decl()
}

func (r *constructorReach) settles(look codex.Lookup) bool {
	return look.Visibility() == symbols.Private || look.Member().Flags()&symbols.Final != 0 || r.sealed
}

func (r *constructorReach) followAncestors(name string) {
	for ancestor := range r.class.Ancestors() {
		for m := range ancestor.Members(r.a) {
			if m.Kind() == symbols.Method && strings.EqualFold(m.Name(), name) {
				r.reach(m, ancestor)
			}
		}
	}
}

func (r *constructorReach) reaches(m codex.Member) bool {
	return slices.ContainsFunc(r.followed, func(reached reachedMethod) bool { return reached.member == m })
}

func (r *constructorReach) writes(property codex.Lookup) bool {
	return slices.ContainsFunc(r.followed, func(m reachedMethod) bool { return r.sets(m, property) })
}

func (r *constructorReach) leavesPromoted(property codex.Lookup) bool {
	if property.Member().Flags()&symbols.Promoted == 0 || property.Declaring().Name() == r.class.Name() {
		return false
	}
	return !slices.ContainsFunc(r.followed, func(m reachedMethod) bool {
		return m.of.Name() == property.Declaring().Name() && constructor(m.member)
	})
}

func (a *Analyzer) ancestorsKnown(k codex.Class) bool {
	if !a.inheritedNamesKnown(k.Decl()) {
		return false
	}
	for ancestor := range k.Ancestors() {
		if !a.inheritedNamesKnown(ancestor) {
			return false
		}
	}
	return true
}

func (a *Analyzer) inheritedNamesKnown(decl codex.ClassLike) bool {
	if parent := decl.Parent(); parent != token.TextNone {
		if _, ok := a.classNamed(parent); !ok {
			return false
		}
	}
	for name := range decl.Traits() {
		if _, ok := a.classNamed(name); !ok {
			return false
		}
	}
	return true
}

func (a *Analyzer) inLoop() bool {
	return slices.ContainsFunc(a.exits[a.fn.exits:], func(e exit) bool { return e.loop })
}

func returnedTest(value ast.Expr) ast.NodeID {
	if not, ok := ast.As[ast.Unary](value); ok && not.Op() == token.Bang {
		value = not.Operand()
	}
	if test, ok := ast.As[ast.Isset](value); ok && test.Vars().Len() == 1 {
		return test.Vars().At(0).ID()
	}
	return 0
}

func declaredTwice(decl codex.ClassLike) bool {
	for other := range decl.File().Classes() {
		if other != decl && strings.EqualFold(other.Name(), decl.Name()) {
			return true
		}
	}
	return false
}

func (a *Analyzer) inAnonymousClass() bool { return a.fn.inClass && anonymousClass(a.fn.class) }
