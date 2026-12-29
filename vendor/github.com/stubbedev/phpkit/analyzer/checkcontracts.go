package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgLooserThanParent  = "%s may change more than its parent %s allows"
	msgLooserThanMethod  = "%s may change more than %s, which it overrides, allows"
	msgStricterThan      = "%s promises to change less than %s, which it inherits from"
	msgInterfaceContract = "interface %s does not say what its implementations may change"
	msgMethodContract    = "abstract method %s::%s() does not say what its implementations may change"
	msgCircular          = "%s inherits from itself"
	msgGenericNewStatic  = "new static() in generic %s is unsafe: a subclass can fix the type arguments"
	msgDynamicNew        = "the class instantiated here may be a subclass of %s, which can change the constructor"
)

var contractCodes = codes(ImmutableDependency, MutableDependency)

func (a *Analyzer) contracts(k codex.Class, head ast.Span) {
	a.contractWithAncestors(k, head)
	a.usedContracts(k, head)
	a.missingContract(k.Decl(), head)
	if a.enabled.has(CircularInheritance) && !k.Whole() && a.inheritsItself(k.Decl()) {
		a.breach(CircularInheritance, head, msgCircular, k.Name())
	}
}

func (a *Analyzer) contractWithAncestors(k codex.Class, head ast.Span) {
	if !a.reports(contractCodes) {
		return
	}
	own := k.Decl().Capabilities()
	if parent, ok := a.classNamed(k.Decl().Parent()); ok {
		switch allows := parent.Decl().Capabilities(); {
		case !allows.Allows(own):
			a.breach(ImmutableDependency, head, msgLooserThanParent, k.Name(), parent.Name())
		case !own.Allows(allows):
			a.breach(MutableDependency, head, msgStricterThan, k.Name(), parent.Name())
		}
	}
	for name := range k.Decl().Interfaces() {
		if parent, ok := a.classNamed(name); ok && !parent.Decl().Capabilities().Allows(own) {
			a.breach(ImmutableDependency, head, msgLooserThanParent, k.Name(), parent.Name())
		}
	}
	for name := range k.Decl().Traits() {
		if trait, ok := a.classNamed(name); ok && !own.Allows(trait.Decl().Capabilities()) {
			a.breach(MutableDependency, head, msgStricterThan, k.Name(), trait.Name())
		}
	}
}

func (a *Analyzer) overrideContract(o *overriding) {
	a.overrideHandling(o)
	a.overrideKeeping(o)
	if !a.enabled.has(ImmutableDependency) || constructor(o.look.Member()) {
		return
	}
	fromTrait := o.look.Declaring().Kind() == symbols.Trait
	ancestor, m, broken := a.looserThan(o.k, o.look, func(kind symbols.ClassKind) bool { return !fromTrait || kind != symbols.Interface })
	if !broken {
		return
	}
	at := o.head
	if ancestor.Kind() == symbols.Interface {
		at = headOf(o.k.Decl())
	}
	a.breach(ImmutableDependency, at, msgLooserThanMethod, subject{class: o.k.Name(), name: o.look.Name()}, subject{class: ancestor.Name(), name: m.Name()})
}

// usedContracts compares the methods that a class has from traits with those of its
// interfaces. That is told at the class, which may be in another file than the trait.
func (a *Analyzer) usedContracts(k codex.Class, head ast.Span) {
	if !a.enabled.has(ImmutableDependency) {
		return
	}
	for look := range a.unchecked(k, usedInheritance) {
		if look.Member().Kind() != symbols.Method || look.Declaring().Kind() != symbols.Trait || constructor(look.Member()) {
			continue
		}
		if ancestor, m, broken := a.looserThan(k, look, func(kind symbols.ClassKind) bool { return kind == symbols.Interface }); broken {
			a.breach(ImmutableDependency, head, msgLooserThanMethod, subject{class: k.Name(), name: look.Name()}, subject{class: ancestor.Name(), name: m.Name()})
		}
	}
}

// looserThan gives the first ancestor of a kind that is compared whose method of the same
// name may change less.
func (a *Analyzer) looserThan(k codex.Class, look codex.Lookup, compared func(symbols.ClassKind) bool) (codex.ClassLike, codex.Member, bool) {
	own := contractOf(look.Member(), look.Declaring())
	for ancestor, m := range k.DeclaredAbove(look.Name()) {
		if !compared(ancestor.Kind()) || m == look.Member() || m.Visibility() == symbols.Private || a.cb.Builtin(m.File()) && m.Capabilities() == 0 || contractOf(m, ancestor).Allows(own) {
			continue
		}
		return ancestor, m, true
	}
	return codex.ClassLike{}, codex.Member{}, false
}

const mutationFree = codex.Restricted | codex.ReadsProperties

func contractOf(m codex.Member, owner codex.ClassLike) codex.Capabilities {
	if allows := m.Capabilities(); allows != 0 {
		return allows
	}
	switch doc := m.Doc(); {
	case doc&codex.Pure != 0:
		return codex.Restricted
	case doc&codex.MutationFree != 0:
		return mutationFree
	case doc&codex.Impure != 0:
		return codex.Unrestricted
	}
	return owner.Capabilities()
}

const statedContract = codex.Pure | codex.Impure | codex.MutationFree | codex.Immutable

func (a *Analyzer) missingContract(decl codex.ClassLike, head ast.Span) {
	if decl.Capabilities() != 0 || !a.reports(codes(MissingInterfaceContract, MissingMethodContract)) {
		return
	}
	unstated := false
	for m := range decl.Members(a) {
		if m.Origin() != codex.Declared || m.Kind() != symbols.Method || m.Doc()&statedContract != 0 || m.Capabilities() != 0 || decl.Kind() != symbols.Interface && m.Flags()&symbols.Abstract == 0 {
			continue
		}
		unstated = true
		a.breach(MissingMethodContract, memberHead(m), msgMethodContract, decl.Name(), m.Name())
	}
	if unstated && decl.Kind() == symbols.Interface {
		a.breach(MissingInterfaceContract, head, msgInterfaceContract, decl.Name())
	}
}

func (a *Analyzer) inheritsItself(decl codex.ClassLike) bool {
	mark := len(a.textBuf)
	defer func() { a.textBuf = a.textBuf[:mark] }()
	a.inheritedNames(decl, mark)
	for i := mark; i < len(a.textBuf); i++ {
		if strings.EqualFold(a.textBuf[i], decl.Name()) {
			return true
		}
		if k, ok := a.classNamed(a.textBuf[i]); ok {
			a.inheritedNames(k.Decl(), mark)
		}
	}
	return false
}

func (a *Analyzer) inheritedNames(decl codex.ClassLike, mark int) {
	a.namesInherited++
	add := func(name string) {
		if name != token.TextNone && !slices.Contains(a.textBuf[mark:], name) {
			a.textBuf = append(a.textBuf, name)
		}
	}
	add(decl.Parent())
	for name := range decl.Interfaces() {
		add(name)
	}
}

func (a *Analyzer) genericNewStatic(k codex.Class, at ast.Span) {
	if !a.enabled.has(UnsafeGenericInstantiation) || a.finalClass(k) || k.Decl().NumTemplates() == 0 || k.Decl().Templating() == codex.ConsistentTemplates {
		return
	}
	if a.fn.member != (codex.Member{}) && mentionsStatic(a.fn.member.Type()) {
		a.breach(UnsafeGenericInstantiation, at, msgGenericNewStatic, a.declaringName(k))
	}
}

func (a *Analyzer) dynamicNew(source types.Type, at ast.Span) {
	if !a.enabled.has(UnsafeDynamicInstantiation) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for i := range source.NumAtoms() {
		created, byName := source.Atom(i), false
		if created.Kind() == types.KindClassString {
			created, byName = created.Of(), true
		}
		a.typeBuf = a.receivers(created, a.typeBuf[:mark])
		for _, object := range a.typeBuf[mark:] {
			if name, unsafe := a.changeableConstructor(object, byName); unsafe {
				a.breach(UnsafeDynamicInstantiation, at, msgDynamicNew, name)
				return
			}
		}
	}
}

func (a *Analyzer) changeableConstructor(object types.Type, byName bool) (string, bool) {
	changeable := token.TextNone
	fixes := func(part types.Type) bool {
		k, ok := a.classNamed(part.Class())
		if !ok {
			return false
		}
		if k.Decl().Kind() == symbols.Class && (byName || !a.cb.Builtin(k.Decl().File())) {
			changeable = k.Name()
		}
		ctor, hasCtor := k.Method(token.TextConstructor)
		return a.consistentConstructor(k, ctor, hasCtor)
	}
	fixed := false
	switch {
	case isIntersection(object):
		fixed = anyPart(object, func(part types.Type) bool { return part.Kind() == types.KindNamed && fixes(part) })
	case object.Kind() == types.KindNamed:
		fixed = fixes(object)
	}
	return changeable, !fixed && changeable != token.TextNone
}

func mentionsStatic(t types.Type) bool {
	return mentionsAtom(t, func(atom types.Type) bool { return atom.Kind() == types.KindNamed && atom.Late() != types.Exact })
}

func mentionsAtom(t types.Type, which func(types.Type) bool) bool {
	found := false
	if !t.IsNil() {
		t.Walk(func(atom types.Type) bool {
			found = found || which(atom)
			return !found
		})
	}
	return found
}
