package analyzer

import (
	"fmt"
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
	k         codex.Class
	look      codex.Lookup
	owner     codex.Class
	prototype codex.Lookup
	inherited string
	head      ast.Span
	broken    bool
}

func (a *Analyzer) overrideSignature(k codex.Class, look codex.Lookup, head ast.Span) bool {
	if !a.reports(overrideCodes) {
		return false
	}
	owner, prototype, fromTrait, ok := a.prototype(k, look)
	if !ok {
		return false
	}
	o := &overriding{k: k, look: look, owner: owner, prototype: prototype, inherited: prototype.Declaring().Name(), head: head}
	child, parent := look.Member(), prototype.Member()
	if !fromTrait && child.Visibility() > parent.Visibility() {
		a.reportFormatted(LessVisibleOverride, head, []any{k.Name(), look.Name(), child.Visibility(), o.inherited, parent.Visibility()})
		o.broken = true
	}
	switch childStatic, parentStatic := child.Flags()&symbols.Static != 0, parent.Flags()&symbols.Static != 0; {
	case childStatic && !parentStatic:
		a.brokenOverride(o, overrideStatic)
	case !childStatic && parentStatic:
		a.brokenOverride(o, overrideNotStatic)
	}
	if k.Decl().Kind() != symbols.Interface && abstract(look) && !abstract(prototype) {
		a.brokenOverride(o, overrideAbstract)
	}
	if parent.Flags()&symbols.ByRef != 0 && child.Flags()&symbols.ByRef == 0 {
		a.brokenOverride(o, overrideReturnsByValue)
	}
	if a.cb.Builtin(parent.File()) && strings.Contains(overloadedBuiltins, overloadSeparator+strings.ToLower(o.inherited+token.TextDoubleColon+look.Name())+overloadSeparator) {
		return true
	}
	a.overrideParams(o)
	a.overrideNames(o)
	a.overridePurity(o)
	a.overrideAsserts(o)
	a.overrideContract(o)
	a.overrideReturn(o)
	return o.broken
}

func (a *Analyzer) brokenOverride(o *overriding, format string, values ...any) {
	o.broken = true
	a.reportFormatted(IncompatibleOverride, o.head, []any{o.k.Name(), o.look.Name(), fmt.Sprintf(format, values...), o.inherited})
}

func (a *Analyzer) prototype(k codex.Class, look codex.Lookup) (codex.Class, codex.Lookup, bool, bool) {
	name, m := look.Name(), look.Member()
	if owner, prototype, ok := a.interfacePrototype(k, name); ok {
		return owner, prototype, false, true
	}
	if a.cb.Version() >= token.PHP80 {
		for name := range k.Decl().Traits() {
			trait, ok := a.classNamed(name)
			if !ok {
				continue
			}
			if prototype, ok := trait.Method(look.Name()); ok && prototype.Member() != m && prototype.Member().Flags()&symbols.Abstract != 0 {
				return trait, prototype, true, true
			}
		}
	}
	parent, ok := a.classNamed(k.Decl().Parent())
	if !ok {
		return codex.Class{}, codex.Lookup{}, false, false
	}
	prototype, ok := parent.Method(name)
	if !ok || prototype.Member().Origin() != codex.Declared || prototype.Visibility() == symbols.Private {
		return codex.Class{}, codex.Lookup{}, false, false
	}
	owner, ok := a.classNamed(prototype.Declaring().Name())
	if !ok {
		return codex.Class{}, codex.Lookup{}, false, false
	}
	if strings.EqualFold(name, token.TextConstructor) {
		if from, root := a.rootPrototype(owner, prototype); abstract(root) {
			return from, root, false, true
		}
		return codex.Class{}, codex.Lookup{}, false, false
	}
	return owner, prototype, false, true
}

func (a *Analyzer) interfacePrototype(k codex.Class, name string) (codex.Class, codex.Lookup, bool) {
	parent, extends := a.classNamed(k.Decl().Parent())
	for listed := range k.Decl().Interfaces() {
		of, ok := a.classNamed(listed)
		if !ok || extends && parent.Extends(of.Name()) || a.inheritedInterface(k, of.Name()) {
			continue
		}
		prototype, ok := of.Method(name)
		if !ok || prototype.Member().Origin() != codex.Declared {
			continue
		}
		if owner, ok := a.classNamed(prototype.Declaring().Name()); ok {
			return owner, prototype, true
		}
	}
	return codex.Class{}, codex.Lookup{}, false
}

func (a *Analyzer) inheritedInterface(k codex.Class, name string) bool {
	for other := range k.Decl().Interfaces() {
		if of, ok := a.classNamed(other); ok && !strings.EqualFold(of.Name(), name) && of.Extends(name) {
			return true
		}
	}
	return false
}

func (a *Analyzer) rootPrototype(owner codex.Class, look codex.Lookup) (codex.Class, codex.Lookup) {
	for !abstract(look) {
		if from, prototype, ok := a.interfacePrototype(owner, look.Name()); ok {
			return from, prototype
		}
		parent, ok := a.classNamed(owner.Decl().Parent())
		if !ok {
			break
		}
		prototype, ok := parent.Method(look.Name())
		if !ok || prototype.Visibility() == symbols.Private {
			break
		}
		from, ok := a.classNamed(prototype.Declaring().Name())
		if !ok || from.Extends(owner.Name()) {
			break
		}
		owner, look = from, prototype
	}
	return owner, look
}

func (a *Analyzer) overrideParams(o *overriding) {
	child, parent := o.look.Member(), o.prototype.Member()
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
	c, p := o.look.Member().Param(i), o.prototype.Member().Param(j)
	if c.Native().IsNil() || isUnknown(c.Native()) {
		return
	}
	own, inherited := o.look.InClass(a.arena, c.Native()), a.prototypeNative(o, p.Native())
	if a.mayRefuse(own, inherited) {
		a.brokenOverride(o, overrideParameterType, own.Describe(), i+1, c.Name(), inherited.Describe())
	}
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
	from, root := a.rootPrototype(o.k, o.look)
	overridesBuiltin := a.cb.Builtin(o.prototype.Member().File())
	if a.cb.Builtin(root.Member().File()) && (overridesBuiltin || !unenforcedReturn(o.prototype.Member())) && a.overrideReturns(o, from, root) {
		return
	}
	if !overridesBuiltin || root.Member().Native().IsNil() {
		a.overrideReturns(o, o.owner, o.prototype)
	}
}

func unenforcedReturn(m codex.Member) bool { return m.Doc()&codex.ReturnTypeWillChange != 0 }

func (a *Analyzer) overrideReturns(o *overriding, owner codex.Class, from codex.Lookup) bool {
	native := from.Member().Native()
	if native.IsNil() {
		return false
	}
	own := a.arena.Mixed(types.MixedAny)
	if declared := o.look.Member().Native(); !declared.IsNil() {
		own = o.look.InClass(a.arena, declared)
	}
	inherited := a.inContext(o.k, owner, native)
	if inherited.Kind() == types.KindMixed {
		if !o.look.Member().Native().IsNil() && own.Kind() != types.KindVoid {
			return false
		}
	} else if !a.mayRefuse(inherited, own) {
		return false
	}
	returned := undeclaredReturn
	if !o.look.Member().Native().IsNil() {
		returned = own.Describe()
	}
	if a.cb.Builtin(from.Member().File()) && unenforcedReturn(from.Member()) {
		o.broken = true
		a.reportFormatted(IncompatibleTentativeReturn, o.head, []any{subject{class: o.k.Name(), name: o.look.Name()}, returned, native})
	} else {
		a.brokenOverride(o, overrideReturnType, returned, inherited.Describe())
	}
	return true
}
