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
	overrideMissing        = "misses parameter #%d $%s"
	overrideByRef          = "takes parameter #%d $%s by reference"
	overrideNotByRef       = "takes parameter #%d $%s by value, not by reference"
	overrideRequired       = "requires parameter #%d $%s"
	overrideVariadic       = "makes parameter #%d $%s variadic"
	overrideNotVariadic    = "makes parameter #%d $%s not variadic"
	overrideParameterType  = "takes %s as parameter #%d $%s, which does not cover %s"
	undeclaredReturn       = "an undeclared type"
	overrideReturnType     = "returns %s, which %s does not cover"
	overrideNotYetDeclared = "names %s, which is only declared further down when PHP compares the two"
	overrideReturnsByValue = "returns by value, not by reference"
	overrideStatic         = "is static"
	overrideNotStatic      = "is not static"
	overrideAbstract       = "is abstract"

	overloadedBuiltins = "|pdo::query|pdostatement::fetchall|pdostatement::setfetchmode|intlcalendar::set|memcache::get|memcachepool::get" +
		"|reflectionproperty::setvalue|snmp::get|snmp::getnext|snmp::set|xsltprocessor::setparameter|zmqsocket::send|"
	overloadSeparator = "|"
)

var overrideCodes = codes(IncompatibleOverride, LessVisibleOverride, IncompatibleTentativeReturn, ParameterNameMismatch, ImpureOverride, ImmutableDependency)

type overriding struct {
	k    codex.Class
	look codex.Lookup
	prototype
	head   ast.Span
	broken bool
}

// prototype is a method another one must be compatible with, and the type that
// declares it.
type prototype struct {
	owner codex.Class
	look  codex.Lookup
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
		o := &overriding{k: k, look: look, prototype: p, head: head}
		if a.breaksSignature(o) {
			return true
		}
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
			if o := (&overriding{k: k, look: look, prototype: p, head: head}); a.breaksSignature(o) {
				break
			}
		}
	}
}

func (a *Analyzer) requiredSignatures(k, of codex.Class, head ast.Span) {
	for required := range of.Members() {
		if required.Member().Kind() != symbols.Method || required.Member().Origin() != codex.Declared || !abstract(required) {
			continue
		}
		look, ok := k.Method(required.Name())
		if !ok || look.Member() == required.Member() || look.Declaring() == k.Decl() || look.Declaring().Kind() == symbols.Trait {
			continue
		}
		if owner, ok := a.classNamed(required.Declaring().Name()); ok {
			a.breaksSignature(&overriding{k: k, look: look, prototype: prototype{owner: owner, look: required}, head: head})
		}
	}
}

func (a *Analyzer) breaksSignature(o *overriding) bool {
	child, parent := o.look.Member(), o.prototype.look.Member()
	if o.owner.Decl().Kind() != symbols.Trait && o.look.Visibility() > o.prototype.look.Visibility() {
		a.reportFormatted(LessVisibleOverride, o.head, []any{o.k.Name(), o.look.Name(), o.look.Visibility(), o.inherited(), o.prototype.look.Visibility()})
		o.broken = true
	}
	switch childStatic, parentStatic := child.Flags()&symbols.Static != 0, parent.Flags()&symbols.Static != 0; {
	case childStatic && !parentStatic:
		a.brokenOverride(o, overrideStatic)
	case !childStatic && parentStatic:
		a.brokenOverride(o, overrideNotStatic)
	}
	if o.k.Decl().Kind() != symbols.Interface && abstract(o.look) && !abstract(o.prototype.look) {
		a.brokenOverride(o, overrideAbstract)
	}
	if parent.Flags()&symbols.ByRef != 0 && child.Flags()&symbols.ByRef == 0 {
		a.brokenOverride(o, overrideReturnsByValue)
	}
	if a.cb.Builtin(parent.File()) && strings.Contains(overloadedBuiltins, overloadSeparator+strings.ToLower(o.inherited()+token.TextDoubleColon+o.look.Name())+overloadSeparator) {
		return true
	}
	a.overrideParams(o)
	a.overrideReturn(o)
	return o.broken
}

func (a *Analyzer) brokenOverride(o *overriding, format string, values ...any) {
	o.broken = true
	a.reportFormatted(IncompatibleOverride, o.head, []any{o.k.Name(), o.look.Name(), fmt.Sprintf(format, values...), o.inherited()})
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
		return p, abstract(p.look)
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
	for !abstract(p.look) {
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

func (a *Analyzer) overrideParams(o *overriding) {
	child, parent := o.look.Member(), o.prototype.look.Member()
	afterVariadic := false
	for i := range parent.NumParams() {
		p := parent.Param(i)
		if i >= child.NumParams() {
			a.brokenOverride(o, overrideMissing, i+1, p.Name())
			continue
		}
		c := child.Param(i)
		switch childRef, parentRef := c.Flags()&symbols.ByRef != 0, p.Flags()&symbols.ByRef != 0; {
		case childRef && !parentRef:
			a.brokenOverride(o, overrideByRef, i+1, c.Name())
		case !childRef && parentRef:
			a.brokenOverride(o, overrideNotByRef, i+1, c.Name())
		}
		childVariadic, optional := c.Flags()&symbols.Variadic != 0, optionalFrom(child, i)
		if p.Flags()&symbols.Variadic != 0 {
			afterVariadic = true
			if !childVariadic {
				last := child.NumParams() == i+1
				switch {
				case !optional && last:
					a.brokenOverride(o, overrideNotVariadic, i+1, c.Name())
					continue
				case !optional:
					a.brokenOverride(o, overrideRequired, i+1, c.Name())
					continue
				case last:
					a.brokenOverride(o, overrideNotVariadic, i+1, c.Name())
				}
			}
		} else if childVariadic {
			if a.cb.Version() < token.PHP80 {
				a.brokenOverride(o, overrideVariadic, i+1, c.Name())
				continue
			}
			for j := i; j < parent.NumParams(); j++ {
				a.overrideParam(o, i, j)
			}
			break
		}
		if optionalFrom(parent, i) && !optional {
			a.brokenOverride(o, overrideRequired, i+1, c.Name())
		}
		a.overrideParam(o, i, i)
	}
	for i := parent.NumParams(); i < child.NumParams(); i++ {
		c := child.Param(i)
		switch {
		case i == child.NumParams()-1 && afterVariadic && c.Flags()&symbols.Variadic == 0:
			a.brokenOverride(o, overrideNotVariadic, i+1, c.Name())
		case !optionalFrom(child, i):
			a.brokenOverride(o, overrideRequired, i+1, c.Name())
		}
	}
}

func optionalFrom(m codex.Member, i int) bool {
	for ; i < m.NumParams(); i++ {
		if m.Param(i).Flags()&symbols.Optional == 0 {
			return false
		}
	}
	return true
}

func (a *Analyzer) overrideParam(o *overriding, i, j int) {
	c, p := o.look.Member().Param(i), o.prototype.look.Member().Param(j)
	if c.Native().IsNil() || isUnknown(c.Native()) {
		return
	}
	own, inherited := o.look.InClass(a.arena, c.Native()), a.prototypeNative(o, p.Native())
	if a.mayRefuse(own, inherited) {
		a.brokenOverride(o, overrideParameterType, own.Describe(), i+1, c.Name(), inherited.Describe())
		return
	}
	a.overrideUnavailable(o, inherited, own)
}

// overrideUnavailable reports a class PHP has to load to compare two types while
// the file that declares both the class and the overriding type has not yet
// reached it.
func (a *Analyzer) overrideUnavailable(o *overriding, narrow, wide types.Type) bool {
	if isUnknown(wide) {
		return false
	}
	for atom := range narrow.Atoms() {
		if atom.Kind() != types.KindNamed || atom.Late() != types.Exact || a.anyOf(wide, func(t types.Type) bool {
			return t.Kind() == types.KindNamed && strings.EqualFold(t.Class(), atom.Class())
		}) {
			continue
		}
		if named, ok := a.classNamed(atom.Class()); ok && a.declaredFurtherDown(named, o.k) {
			a.brokenOverride(o, overrideNotYetDeclared, named.Name())
			return true
		}
	}
	return false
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

func (a *Analyzer) mayRefuse(container, input types.Type) bool {
	return !a.anyOf(container, a.unknownClass) && !a.anyOf(input, a.unknownClass) && !a.check.Contains(container, input)
}

func (a *Analyzer) prototypeNative(o *overriding, native types.Type) types.Type {
	if native.IsNil() {
		return a.arena.Mixed(types.MixedAny)
	}
	return a.inContext(o.k, o.owner, native)
}

func (a *Analyzer) overrideReturn(o *overriding) {
	if unenforcedReturn(o.look.Member()) {
		return
	}
	root := a.rootPrototype(prototype{o.k, o.look})
	overridesBuiltin := a.cb.Builtin(o.prototype.look.Member().File())
	if a.cb.Builtin(root.look.Member().File()) && (overridesBuiltin || !unenforcedReturn(o.prototype.look.Member())) && a.overrideReturns(o, root) {
		return
	}
	if !overridesBuiltin || root.look.Member().Native().IsNil() {
		a.overrideReturns(o, o.prototype)
	}
}

func unenforcedReturn(m codex.Member) bool { return m.Doc()&codex.ReturnTypeWillChange != 0 }

func (a *Analyzer) overrideReturns(o *overriding, from prototype) bool {
	native := from.look.Member().Native()
	if native.IsNil() {
		return false
	}
	own := a.arena.Mixed(types.MixedAny)
	if declared := o.look.Member().Native(); !declared.IsNil() {
		own = o.look.InClass(a.arena, declared)
	}
	inherited := a.inContext(o.k, from.owner, native)
	if inherited.Kind() == types.KindMixed {
		if !o.look.Member().Native().IsNil() && own.Kind() != types.KindVoid {
			return false
		}
	} else if !a.mayRefuse(inherited, own) {
		return a.overrideUnavailable(o, own, inherited)
	}
	returned := undeclaredReturn
	if !o.look.Member().Native().IsNil() {
		returned = own.Describe()
	}
	if a.cb.Builtin(from.look.Member().File()) && unenforcedReturn(from.look.Member()) {
		o.broken = true
		a.reportFormatted(IncompatibleTentativeReturn, o.head, []any{subject{class: o.k.Name(), name: o.look.Name()}, returned, native})
	} else {
		a.brokenOverride(o, overrideReturnType, returned, inherited.Describe())
	}
	return true
}
