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
)

func (a *Analyzer) classShape(k codex.Class, head ast.Span) {
	a.ancestorKinds(k, head)
	a.readonlyMismatch(k, head)
	a.magicSerialization(k, head)
	a.traversableDirectly(k, head)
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
	for m := range k.Decl().Members() {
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
	token.TextToString, token.TextSetState, token.TextCloneMethod, token.TextSerializeMethod, token.TextUnserializeMethod, token.TextCases,
}

func (a *Analyzer) forbiddenInEnum(decl codex.ClassLike, method string) bool {
	switch {
	case strings.EqualFold(method, token.TextFrom), strings.EqualFold(method, token.TextTryFrom):
		return !decl.Backing().IsNil()
	case strings.EqualFold(method, token.TextDebugInfo):
		return a.cb.Version() < token.PHP86
	}
	return slices.ContainsFunc(forbiddenEnumMethods[:], func(name string) bool { return strings.EqualFold(name, method) })
}

var traversableInterfaces = [...]string{token.TextIterator, token.TextIteratorAggregate}

func (a *Analyzer) traversableDirectly(k codex.Class, head ast.Span) {
	if !a.enabled.has(InvalidTraversableImplementation) || k.Decl().Kind() != symbols.Class || k.Decl().Flags()&symbols.Abstract != 0 || !k.Extends(token.TextTraversable) {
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

func (a *Analyzer) ambiguousConstants(k codex.Class, head ast.Span) {
	if !a.enabled.has(AmbiguousConstantInheritance) {
		return
	}
	for look := range k.Members() {
		if look.Member().Kind() != symbols.Constant || look.Declaring() == k.Decl() {
			continue
		}
		if other, ok := a.otherConstant(k, look); ok {
			a.breach(AmbiguousConstantInheritance, head, msgAmbiguousConstant, k.Name(), look.Name(), look.Declaring().Name(), other.Name())
		}
	}
}

func (a *Analyzer) otherConstant(k codex.Class, look codex.Lookup) (codex.ClassLike, bool) {
	from := look.Declaring()
	for anc := range k.Ancestors() {
		if anc == from || anc.Kind() == symbols.Trait || a.cb.Extends(from.Name(), anc.Name()) || a.cb.Extends(anc.Name(), from.Name()) {
			continue
		}
		for m := range anc.Members() {
			if m.Kind() == symbols.Constant && m.Name() == look.Name() && m.Visibility() != symbols.Private {
				return anc, true
			}
		}
	}
	return codex.ClassLike{}, false
}
