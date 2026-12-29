package analyzer

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	relationExtends    = "extends"
	relationImplements = "implements"
	relationUses       = "uses"
	enumMethod         = "the method %s()"
	enumInterface      = "the interface %s"

	msgEnumProperty      = "enum %s declares the property $%s, but enums cannot have properties"
	msgTraversable       = "%s implements Traversable, which only Iterator and IteratorAggregate can"
	msgAmbiguousConstant = "%s inherits the constant %s from both %s and %s"
	msgRepeatedInterface = "%s implements %s more than once"
	msgBothIterators     = "%s implements both Iterator and IteratorAggregate"
	msgEnumInterface     = "%s implements %s, which only enums can"
	msgBackedInterface   = "%s implements BackedEnum, but its cases have no values"
	msgClosedInterface   = "%s implements %s, which only %s can"
	instantsOnly         = "DateTime and DateTimeImmutable"
	throwablesOnly       = "Exception and Error"
)

func (a *Analyzer) classShape(k codex.Class, head ast.Span) {
	a.ancestorKinds(k, head)
	a.deprecatedAncestors(k, head)
	a.readonlyMismatch(k, head)
	a.magicSerialization(k, head)
	a.traversableDirectly(k, head)
	a.implementations(k, head)
	a.ambiguousConstants(k, head)
	a.contracts(k, head)
	a.uninitializedProperties(k, head)
	if k.Decl().Kind() == symbols.Enum {
		a.enumShape(k, head)
	}
}

func (a *Analyzer) ancestorKinds(k codex.Class, head ast.Span) {
	decl := k.Decl()
	a.ancestorKind(k, decl.Parent(), relationExtends, symbols.Class, head)
	relation := relationImplements
	if decl.Kind() == symbols.Interface {
		relation = relationExtends
	}
	for name := range decl.Interfaces() {
		a.ancestorKind(k, name, relation, symbols.Interface, head)
	}
}

// deprecatedAncestors reports the interfaces a class names itself, and for Psalm those too that
// it has from others, but none of an interface.
func (a *Analyzer) deprecatedAncestors(k codex.Class, head ast.Span) {
	if !a.reports(deprecatedUsage) {
		return
	}
	parent, _ := a.classNamed(k.Decl().Parent())
	a.deprecatedClassNamed(parent, head)
	if a.infersAsPsalm() {
		for ancestor := range k.Ancestors() {
			if k.Decl().Kind() != symbols.Interface && ancestor.Kind() == symbols.Interface {
				a.deprecatedNamed(ancestor, head)
			}
		}
		return
	}
	for name := range k.Decl().Interfaces() {
		implemented, _ := a.classNamed(name)
		a.deprecatedClassNamed(implemented, head)
	}
}

func (a *Analyzer) usedTraits(k codex.Class, use ast.TraitUse) {
	for _, name := range use.Traits().All() {
		r, ok := codex.ClassNamed(name, a.src)
		if !ok {
			continue
		}
		trait, ok := a.classNamed(r.Name)
		kind := symbols.Trait
		if ok {
			kind = trait.Decl().Kind()
		}
		if k.Decl().Kind() == symbols.Interface || kind != symbols.Trait {
			a.reportFormatted(InvalidAncestorKind, use.Span(), []any{k.Name(), relationUses, kind, r.Name})
		} else if !ok {
			a.report(named(NonExistentClass, name.Span(), r.Name))
		}
		if !ok {
			a.prefixedClass(r.Name, name.Span())
			continue
		}
		a.classNameCase(trait, r.Name, name.Span())
		a.classUsed(trait, use.Span())
		a.inheritsGeneric(k.Decl(), trait.Name(), use.Span())
		a.traitsCompose(k, trait, name.Span())
	}
}

func (a *Analyzer) ancestorKind(k codex.Class, name, relation string, want symbols.ClassKind, head ast.Span) {
	if anc, ok := a.classNamed(name); ok && anc.Decl().Kind() != want {
		a.reportFormatted(InvalidAncestorKind, head, []any{k.Name(), relation, anc.Decl().Kind(), anc.Name()})
	}
}

func (a *Analyzer) readonlyMismatch(k codex.Class, head ast.Span) {
	parent, ok := a.classNamed(k.Decl().Parent())
	if ok && parent.Decl().Kind() == symbols.Class && (parent.Decl().Flags()^k.Decl().Flags())&symbols.Readonly != 0 {
		a.reportFormatted(ReadonlyMismatch, head, []any{k.Name(), parent.Name()})
	}
}

var serializationMethods = [...]string{token.TextSerializeMethod, token.TextUnserializeMethod}

func (a *Analyzer) magicSerialization(k codex.Class, head ast.Span) {
	decl := k.Decl()
	if a.cb.Version() < token.PHP81 || decl.Kind() != symbols.Class || decl.Flags()&symbols.Abstract != 0 || !k.Extends(token.TextSerializable) {
		return
	}
	for _, name := range serializationMethods {
		if _, ok := k.Method(name); !ok {
			a.report(member(MissingMagicSerialization, head, k.Name(), name))
		}
	}
}

func (a *Analyzer) enumShape(k codex.Class, head ast.Span) {
	if k.Decl().NumTemplates() > 0 {
		a.report(named(GenericEnum, head, k.Name()))
	}
	if k.Extends(token.TextSerializable) {
		a.reportFormatted(InvalidEnumMember, head, []any{k.Name(), fmt.Sprintf(enumInterface, token.TextSerializable)})
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for m := range k.Decl().Members(a) {
		switch {
		case m.Origin() != codex.Declared:
		case m.Kind() == symbols.Property:
			a.breach(NoEnumProperties, memberHead(m), msgEnumProperty, k.Name(), m.Name())
		case m.Kind() == symbols.Case && !m.Value().IsNil() && a.enabled.has(DuplicateEnumValue):
			a.enumValue(k, m, mark, head)
		case m.Kind() == symbols.Method && a.forbiddenInEnum(k.Decl(), m.Name()):
			a.reportFormatted(InvalidEnumMember, memberHead(m), []any{k.Name(), fmt.Sprintf(enumMethod, m.Name())})
		}
	}
}

func (a *Analyzer) enumValue(k codex.Class, m codex.Member, mark int, head ast.Span) {
	value := m.Value()
	if value.Kind() != types.KindIntLit && value.Kind() != types.KindStringLit {
		return
	}
	seen := a.typeBuf[mark:]
	at, repeated := slices.BinarySearchFunc(seen, value, compareLiterals)
	if repeated && (at+1 == len(seen) || compareLiterals(seen[at+1], value) != 0) {
		a.report(typed(DuplicateEnumValue, head, memberSubject(k.Name(), m), value))
	}
	a.typeBuf = slices.Insert(a.typeBuf, mark+at, value)
}

func compareLiterals(x, y types.Type) int {
	switch {
	case x.Kind() != y.Kind():
		return cmp.Compare(x.Kind(), y.Kind())
	case x.Kind() == types.KindIntLit:
		return cmp.Compare(x.IntValue(), y.IntValue())
	}
	return strings.Compare(x.Literal(), y.Literal())
}

var forbiddenEnumMethods = [...]string{
	token.TextConstructor, token.TextDestructor, token.TextGet, token.TextSet, token.TextIssetMethod, token.TextUnsetMethod, token.TextSleep, token.TextWakeup,
	token.TextToString, token.TextSetState, token.TextCloneMethod, token.TextSerializeMethod, token.TextUnserializeMethod,
}

func (a *Analyzer) forbiddenInEnum(decl codex.ClassLike, method string) bool {
	switch {
	case strings.EqualFold(method, token.TextCases):
		return true
	case strings.EqualFold(method, token.TextFrom), strings.EqualFold(method, token.TextTryFrom):
		return !decl.Backing().IsNil()
	}
	return a.forbiddenMagicInEnum(method)
}

func (a *Analyzer) forbiddenMagicInEnum(method string) bool {
	if strings.EqualFold(method, token.TextDebugInfo) {
		return a.cb.Version() < token.PHP86
	}
	return slices.ContainsFunc(forbiddenEnumMethods[:], func(name string) bool { return strings.EqualFold(name, method) })
}

var traversableInterfaces = [...]string{token.TextIterator, token.TextIteratorAggregate}

func (a *Analyzer) traversableDirectly(k codex.Class, head ast.Span) {
	if !a.enabled.has(InvalidTraversableImplementation) || k.Decl().Kind() == symbols.Interface || k.Decl().Flags()&symbols.Abstract != 0 || !k.Extends(token.TextTraversable) {
		return
	}
	for anc := range k.Ancestors() {
		if a.cb.Builtin(anc.File()) && anc.Kind() == symbols.Class {
			return
		}
	}
	if !slices.ContainsFunc(traversableInterfaces[:], k.Extends) {
		a.breach(InvalidTraversableImplementation, head, msgTraversable, k.Name())
	}
}

var closedInterfaces = [...]struct {
	name, only string
	classes    [2]string
}{
	{token.TextThrowable, throwablesOnly, [...]string{token.TextException, token.TextError}},
	{token.TextDateTimeInterface, instantsOnly, [...]string{token.TextDateTime, token.TextDateTimeImmutable}},
}

func (a *Analyzer) implementations(k codex.Class, head ast.Span) {
	if !a.enabled.has(InvalidImplementation) {
		return
	}
	a.repeatedInterfaces(k, head)
	decl := k.Decl()
	if decl.Kind() == symbols.Interface {
		return
	}
	if k.Extends(token.TextIterator) && k.Extends(token.TextIteratorAggregate) {
		a.breach(InvalidImplementation, head, msgBothIterators, k.Name())
	}
	for _, closed := range closedInterfaces {
		if k.Extends(closed.name) && !slices.ContainsFunc(closed.classes[:], k.Extends) {
			a.breach(InvalidImplementation, head, msgClosedInterface, k.Name(), closed.name, closed.only)
		}
	}
	switch {
	case decl.Kind() != symbols.Enum && k.Extends(token.TextUnitEnum):
		a.breach(InvalidImplementation, head, msgEnumInterface, k.Name(), token.TextUnitEnum)
	case decl.Kind() == symbols.Enum && decl.Backing().IsNil() && k.Extends(token.TextBackedEnum):
		a.breach(InvalidImplementation, head, msgBackedInterface, k.Name())
	}
}

func (a *Analyzer) repeatedInterfaces(k codex.Class, head ast.Span) {
	var seen []string
	if decl := k.Decl(); decl.Kind() == symbols.Enum {
		for _, name := range [...]string{token.TextUnitEnum, token.TextBackedEnum} {
			if of, ok := a.classNamed(name); ok && impliedByEnum(decl, name) {
				seen = append(seen, of.Name())
			}
		}
	}
	for name := range k.Decl().Interfaces() {
		of, ok := a.classNamed(name)
		if !ok {
			continue
		}
		if slices.Contains(seen, of.Name()) {
			a.breach(InvalidImplementation, head, msgRepeatedInterface, k.Name(), of.Name())
			return
		}
		seen = append(seen, of.Name())
	}
}

func impliedByEnum(decl codex.ClassLike, name string) bool {
	return name == token.TextUnitEnum || !decl.Backing().IsNil()
}

func (a *Analyzer) ambiguousConstants(k codex.Class, head ast.Span) {
	if !a.enabled.has(AmbiguousConstantInheritance) {
		return
	}
	for look := range a.unchecked(k, ambiguousInheritance) {
		if look.Declaring() == k.Decl() {
			continue
		}
		if other, ok := a.otherConstant(k, look); ok {
			a.breach(AmbiguousConstantInheritance, head, msgAmbiguousConstant, k.Name(), look.Name(), look.Declaring().Name(), other.Name())
		}
	}
}

func (a *Analyzer) otherConstant(k codex.Class, look codex.Lookup) (codex.ClassLike, bool) {
	if look.Member().Kind() != symbols.Constant || look.Visibility() == symbols.Private {
		return codex.ClassLike{}, false
	}
	from := look.Declaring()
	for anc := range k.Ancestors() {
		if anc == from || anc.Kind() == symbols.Trait || a.cb.Extends(from.Name(), anc.Name()) || a.cb.Extends(anc.Name(), from.Name()) {
			continue
		}
		if other, ok := a.cb.Declared(anc).Constant(look.Name()); ok && other.Declaring() == anc && other.Visibility() != symbols.Private {
			return anc, true
		}
	}
	return codex.ClassLike{}, false
}
