package analyzer

import (
	"fmt"
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	overrideNotYetDeclared = "names %s, which is only declared further down when PHP compares the two"

	overloadedBuiltins = "|pdo::query|pdostatement::fetchall|pdostatement::setfetchmode|intlcalendar::set|memcache::get|memcachepool::get" +
		"|reflectionproperty::setvalue|snmp::get|snmp::getnext|snmp::set|xsltprocessor::setparameter|zmqsocket::send|"
	overloadSeparator = "|"
)

var overrideCodes = codes(IncompatibleOverride, LessVisibleOverride, IncompatibleTentativeReturn, ParameterNameMismatch, ImpureOverride, ImmutableDependency)

type overriding struct {
	a    *Analyzer
	k    codex.Class
	look codex.Lookup
	prototype
	head                  ast.Span
	broken                bool
	inheriting, returning seenPrototype
}

// prototype is a method another one must be compatible with, and the type that
// declares it.
type prototype struct {
	owner codex.Class
	look  codex.Lookup
}

// overridingOf reuses the one that was compared before.
func (a *Analyzer) overridingOf(k codex.Class, look codex.Lookup, p prototype, head ast.Span) *overriding {
	a.overriding = overriding{a: a, k: k, look: look, prototype: p, head: head, inheriting: seenPrototype{a, k, p}}
	return &a.overriding
}

func (o *overriding) inherited() string { return o.prototype.look.Declaring().Name() }

// overrideSignature compares a method a type declares with those it overrides,
// and reports whether they are at odds.
func (a *Analyzer) overrideSignature(k codex.Class, look codex.Lookup, head ast.Span) bool {
	if !a.reports(overrideCodes) {
		return false
	}
	documented := false
	for p := range a.methodPrototypes(k, look) {
		o := a.overridingOf(k, look, p, head)
		if a.breaksSignature(o) {
			return true
		}
		a.overrideThrows(o)
		if documented {
			continue
		}
		documented = true
		a.overrideNames(o)
		a.overridePurity(o)
		a.overrideAsserts(o)
		a.overrideContract(o)
	}
	return false
}

// inheritedSignatures compares the methods a type gets from elsewhere with those
// its interfaces, its parent and the abstract methods of its traits ask for.
func (a *Analyzer) inheritedSignatures(k codex.Class, head ast.Span) {
	if !a.reports(overrideCodes) {
		return
	}
	decl := k.Decl()
	parent, extends := a.classNamed(decl.Parent())
	for name := range decl.Interfaces() {
		if of, ok := a.classNamed(name); ok && (!extends || !parent.Extends(of.Name())) {
			a.requiredSignatures(k, of, head)
		}
	}
	for name := range decl.Traits() {
		if of, ok := a.classNamed(name); ok && a.cb.Version() >= token.PHP80 {
			a.requiredSignatures(k, of, head)
		}
	}
	for rule := range decl.Adaptations() {
		look, ok := k.Method(rule.Alias())
		if !ok || rule.Alias() == token.TextNone || look.Declaring().Kind() != symbols.Trait {
			continue
		}
		a.finalOverride(k, look, head)
		for p := range a.methodPrototypes(k, look) {
			if o := a.overridingOf(k, look, p, head); a.breaksSignature(o) {
				break
			}
		}
	}
}

func (a *Analyzer) requiredSignatures(k, of codex.Class, head ast.Span) {
	for required := range of.Members() {
		if required.Member().Kind() != symbols.Method || required.Member().Origin() != codex.Declared || !required.Abstract() {
			continue
		}
		look, ok := k.Method(required.Name())
		if !ok || look.Member() == required.Member() || look.Declaring() == k.Decl() || look.Declaring().Kind() == symbols.Trait {
			continue
		}
		if owner, ok := a.classNamed(required.Declaring().Name()); ok {
			o := a.overridingOf(k, look, prototype{owner, required}, head)
			a.breaksSignature(o)
			a.overrideThrows(o)
		}
	}
}

func (a *Analyzer) breaksSignature(o *overriding) bool {
	parent := o.prototype.look.Member()
	given, wanted := o.look.Signature(), o.inheriting.signature()
	given.Abstract = given.Abstract && o.k.Decl().Kind() != symbols.Interface
	if o.owner.Decl().Kind() == symbols.Trait {
		wanted.Visibility = symbols.Private
	}
	fitting := codex.Fitting{Arena: a.arena, Version: a.cb.Version(), Types: o}
	for m := range fitting.Modifiers(given, wanted) {
		if m.Kind == codex.LessVisible {
			a.reportFormatted(LessVisibleOverride, o.head, []any{o.k.Name(), o.look.Name(), given.Visibility, o.inherited(), wanted.Visibility})
			o.broken = true
		} else {
			a.brokenOverride(o, m.String())
		}
	}
	if a.cb.Builtin(parent.File()) && strings.Contains(overloadedBuiltins, overloadSeparator+strings.ToLower(o.inherited()+token.TextDoubleColon+o.look.Name())+overloadSeparator) {
		return true
	}
	for m := range fitting.Parameters(given, wanted) {
		a.brokenOverride(o, m.String())
	}
	a.overrideReturn(o, fitting, given)
	return o.broken
}

// Refuses leaves out classes that are not known.
func (o *overriding) Refuses(wanted, given types.Type) bool {
	if o.a.anyOf(wanted, o.a.unknownClass) || o.a.anyOf(given, o.a.unknownClass) || o.a.check.Contains(wanted, given) {
		o.a.overrideUnavailable(o, given, wanted)
		return false
	}
	return true
}

// seenPrototype is a method as the class sees it that overrides it.
type seenPrototype struct {
	a *Analyzer
	k codex.Class
	prototype
}

func (s *seenPrototype) InClass(_ *types.Arena, declared types.Type) types.Type {
	return s.a.inContext(s.k, s.owner, declared)
}

func (s *seenPrototype) signature() codex.Signature {
	signature := s.look.Signature()
	signature.Seen = s
	return signature
}

func (a *Analyzer) brokenOverride(o *overriding, how string) {
	o.broken = true
	a.reportFormatted(IncompatibleOverride, o.head, []any{o.k.Name(), o.look.Name(), how, o.inherited()})
}

// methodPrototypes gives the methods of its interfaces, of the traits it uses and
// of its parent that the method of a type must be compatible with.
func (a *Analyzer) methodPrototypes(k codex.Class, look codex.Lookup) iter.Seq[prototype] {
	return func(yield func(prototype) bool) {
		for p := range a.interfacePrototypes(k, look.Name()) {
			if p.look.Member() != look.Member() && !yield(p) {
				return
			}
		}
		if a.cb.Version() >= token.PHP80 {
			for name := range k.Decl().Traits() {
				trait, ok := a.classNamed(name)
				if !ok {
					continue
				}
				if required, ok := trait.Method(look.Name()); ok && required.Member() != look.Member() && required.Member().Flags()&symbols.Abstract != 0 && !yield(prototype{trait, required}) {
					return
				}
			}
		}
		if p, ok := a.parentPrototype(k, look.Name()); ok {
			yield(p)
		}
	}
}

func (a *Analyzer) parentPrototype(k codex.Class, method string) (prototype, bool) {
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return prototype{}, false
	}
	inherited, ok := parent.Method(method)
	if !ok || inherited.Member().Origin() != codex.Declared || inherited.Visibility() == symbols.Private {
		return prototype{}, false
	}
	owner, ok := a.classNamed(inherited.Declaring().Name())
	if !ok {
		return prototype{}, false
	}
	if owner.Decl().Kind() == symbols.Trait {
		owner = parent
	}
	p := prototype{owner, inherited}
	if strings.EqualFold(method, token.TextConstructor) {
		p = a.rootPrototype(p)
		return p, p.look.Abstract()
	}
	return p, true
}

func (a *Analyzer) interfacePrototypes(k codex.Class, name string) iter.Seq[prototype] {
	return func(yield func(prototype) bool) {
		parent, extends := a.classNamed(k.Decl().Parent())
		for listed := range k.Decl().Interfaces() {
			of, ok := a.classNamed(listed)
			if !ok || extends && parent.Extends(of.Name()) || a.inheritedInterface(k, of.Name()) {
				continue
			}
			required, ok := of.Method(name)
			if !ok || required.Member().Origin() != codex.Declared {
				continue
			}
			if owner, ok := a.classNamed(required.Declaring().Name()); ok && !yield(prototype{owner, required}) {
				return
			}
		}
	}
}

func (a *Analyzer) inheritedInterface(k codex.Class, name string) bool {
	for other := range k.Decl().Interfaces() {
		if of, ok := a.classNamed(other); ok && !strings.EqualFold(of.Name(), name) && of.Extends(name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) rootPrototype(p prototype) prototype {
climb:
	for !p.look.Abstract() {
		for from := range a.interfacePrototypes(p.owner, p.look.Name()) {
			p = from
			break climb
		}
		parent, ok := a.classNamed(p.owner.Decl().Parent())
		if !ok {
			break
		}
		inherited, ok := parent.Method(p.look.Name())
		if !ok || inherited.Visibility() == symbols.Private {
			break
		}
		from, ok := a.classNamed(inherited.Declaring().Name())
		if !ok || from.Extends(p.owner.Name()) {
			break
		}
		p = prototype{from, inherited}
	}
	return p
}

// overrideUnavailable reports a class PHP has to load to compare two types while
// the file that declares both the class and the overriding type has not yet
// reached it.
func (a *Analyzer) overrideUnavailable(o *overriding, narrow, wide types.Type) {
	if isUnknown(wide) {
		return
	}
	for atom := range narrow.Atoms() {
		if atom.Kind() != types.KindNamed || atom.Late() != types.Exact || a.anyOf(wide, func(t types.Type) bool {
			return t.Kind() == types.KindNamed && strings.EqualFold(t.Class(), atom.Class())
		}) {
			continue
		}
		if named, ok := a.classNamed(atom.Class()); ok && a.declaredFurtherDown(named, o.k) {
			a.brokenOverride(o, fmt.Sprintf(overrideNotYetDeclared, named.Name()))
			return
		}
	}
}

func (a *Analyzer) declaredFurtherDown(of, overriding codex.Class) bool {
	later, earlier := of.Decl(), overriding.Decl()
	if later.File() != earlier.File() || later.Span().Start <= earlier.Span().Start || !of.Extends(overriding.Name()) && a.declaredWhenCompiled(later) {
		return false
	}
	found := 0
	for s := range a.tree.Program().TopLevel() {
		if at := s.Span(); at == later.Span() || at == earlier.Span() {
			found++
		}
	}
	return found == 2
}

// declaredWhenCompiled tells whether PHP may declare a type before it runs the
// file, which it does for one that needs nothing declared at run time.
func (a *Analyzer) declaredWhenCompiled(c codex.ClassLike) bool {
	for range c.Interfaces() {
		return false
	}
	if c.NumTraits() > 0 || c.Kind() == symbols.Enum {
		return false
	}
	if c.Parent() == token.TextNone {
		return true
	}
	parent, ok := a.classNamed(c.Parent())
	return !ok || parent.Decl().File() != c.File() || parent.Decl().Span().Start < c.Span().Start && a.declaredWhenCompiled(parent.Decl())
}

func (a *Analyzer) overrideReturn(o *overriding, fitting codex.Fitting, given codex.Signature) {
	if unenforcedReturn(o.look.Member()) {
		return
	}
	root := a.rootPrototype(prototype{o.k, o.look})
	overridesBuiltin := a.cb.Builtin(o.prototype.look.Member().File())
	if a.cb.Builtin(root.look.Member().File()) && (overridesBuiltin || !unenforcedReturn(o.prototype.look.Member())) && a.overrideReturns(o, root, fitting, given) {
		return
	}
	if !overridesBuiltin || root.look.Member().Native().IsNil() {
		a.overrideReturns(o, o.prototype, fitting, given)
	}
}

func unenforcedReturn(m codex.Member) bool { return m.Doc()&codex.ReturnTypeWillChange != 0 }

// overrideReturns tells whether something was reported of the type that is returned.
func (a *Analyzer) overrideReturns(o *overriding, from prototype, fitting codex.Fitting, given codex.Signature) bool {
	broken := o.broken
	o.broken = false
	o.returning = seenPrototype{a, o.k, from}
	wanted := o.returning.signature()
	for m := range fitting.Returns(given, wanted) {
		if a.cb.Builtin(wanted.Member.File()) && unenforcedReturn(wanted.Member) {
			o.broken = true
			a.reportFormatted(IncompatibleTentativeReturn, o.head, []any{subject{class: o.k.Name(), name: o.look.Name()}, m.ReturnedText(), wanted.Member.Native()})
		} else {
			a.brokenOverride(o, m.String())
		}
	}
	reported := o.broken
	o.broken = o.broken || broken
	return reported
}
