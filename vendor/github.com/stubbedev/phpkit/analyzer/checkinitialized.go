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

func (a *Analyzer) uninitializedProperties(k codex.Class, members ast.Nodes[ast.Member], head ast.Span) {
	if !a.reports(initializationCodes) || k.Decl().Kind() != symbols.Class || anonymousClass(k) || !a.ancestorsKnown(k) {
		return
	}
	constructor, constructed := k.Method(token.TextConstructor)
	own := constructed && constructor.Declaring().Name() == k.Name()
	if constructed && constructor.Member().Flags()&symbols.Abstract != 0 || k.Decl().Flags()&symbols.Abstract != 0 && !own {
		return
	}
	run := constructorReach{class: k, sealed: a.cb.Final(k.Name()), ownOnly: a.awaitsPrivately(k)}
	if constructed = constructed && !a.cb.Builtin(constructor.Declaring().File()); constructed {
		run.follow(constructor.Member())
	}
	body, _ := a.ownConstructor(k, members)
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() != symbols.Property || !a.awaitsValue(look) {
			continue
		}
		if run.writes(m.Name()) && (body.IsNil() || run.writesBesides(constructor.Member(), m.Name()) || !a.skips(body, look)) {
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

// skips tells whether the constructor can end without setting the property. A
// private property that is unset where it returns early may be one that the class
// only reads once it is set.
func (a *Analyzer) skips(constructor ast.Block, property codex.Lookup) bool {
	a.quiet++
	defer func() { a.quiet-- }()
	run := constructorRun{a: a, property: property.Name(), callsSettled: true}
	state := run.run(constructor.Stmts())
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
	for look := range k.Members() {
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
	for look := range k.Members() {
		m := look.Member()
		if m.Kind() == symbols.Property && look.Visibility() == symbols.Private && (look.Declaring().Name() == k.Name() || look.Declaring().Kind() == symbols.Trait) &&
			startsUnset(m) && (!m.Native().IsNil() || m.DocType().IsNil() || !a.anyOf(m.DocType(), isNull)) {
			return true
		}
	}
	return false
}

type constructorReach struct {
	class    codex.Class
	sealed   bool
	ownOnly  bool
	followed []codex.Member
}

func (r *constructorReach) follow(m codex.Member) {
	if slices.Contains(r.followed, m) {
		return
	}
	r.followed = append(r.followed, m)
	for name := range m.CallsAnywhere() {
		if look, ok := r.class.Method(name); ok {
			if r.ownOnly && !r.settles(look) {
				continue
			}
			r.follow(look.Member())
		}
	}
	for name := range m.ParentCalls() {
		r.followAncestors(name)
	}
}

func (r *constructorReach) settles(look codex.Lookup) bool {
	return look.Visibility() == symbols.Private || look.Member().Flags()&symbols.Final != 0 || r.sealed && look.Declaring().Name() == r.class.Name()
}

func (r *constructorReach) followAncestors(name string) {
	for ancestor := range r.class.Ancestors() {
		for m := range ancestor.Members() {
			if m.Kind() == symbols.Method && strings.EqualFold(m.Name(), name) {
				r.follow(m)
			}
		}
	}
}

func (r *constructorReach) writes(property string) bool {
	return slices.ContainsFunc(r.followed, func(m codex.Member) bool { return writesNamed(m, property) })
}

func (r *constructorReach) writesBesides(constructor codex.Member, property string) bool {
	return slices.ContainsFunc(r.followed, func(m codex.Member) bool { return m != constructor && writesNamed(m, property) })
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
