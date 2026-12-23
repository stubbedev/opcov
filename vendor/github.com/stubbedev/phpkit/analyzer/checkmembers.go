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
	conflictFinal         = "which is final"
	conflictFinalGetHook  = "whose get hook is final"
	conflictFinalSetHook  = "whose set hook is final"
	conflictConcrete      = "whose get hook is not abstract"
	conflictNotFinal      = "which is not final"
	conflictStatic        = "which is static"
	conflictNotStatic     = "which is not static"
	conflictReadonly      = "which is readonly"
	conflictNotReadonly   = "which is not readonly"
	conflictReadable      = "which can be read"
	conflictWritable      = "which can be written"
	conflictVisibility    = "which is %s"
	conflictSetVisibility = "which is %s for writes"
	conflictType          = "which has the type %s"
	conflictUntyped       = "which has no type"
	conflictValue         = "which has the value %s"
	subjectMethod         = "method %s::%s()"
	subjectProperty       = "property %s::$%s"
	subjectConstant       = "constant %s::%s"
	subjectCase           = "case %s::%s"
)

var memberSubjects = [...]string{
	symbols.Method:   subjectMethod,
	symbols.Property: subjectProperty,
	symbols.Constant: subjectConstant,
	symbols.Case:     subjectCase,
}

func memberSubject(class string, m codex.Member) string {
	return fmt.Sprintf(memberSubjects[m.Kind()], class, m.Name())
}

type memberLookup func(codex.Class, string) (codex.Lookup, bool)

var memberLookups = [...]memberLookup{
	symbols.Method:   codex.Class.Method,
	symbols.Property: codex.Class.Property,
	symbols.Constant: codex.Class.Constant,
	symbols.Case:     codex.Class.Case,
}

func (a *Analyzer) prototypes(k codex.Class, m codex.Member) iter.Seq[codex.Lookup] {
	return func(yield func(codex.Lookup) bool) {
		find := memberLookups[m.Kind()]
		if m.Kind() == symbols.Case {
			find = codex.Class.Constant
		}
		parent, inherits := a.classNamed(k.Decl().Parent())
		if inherits {
			if look, ok := find(parent, m.Name()); ok && look.Visibility() != symbols.Private && look.Member().Origin() == codex.Declared && !yield(look) {
				return
			}
		}
		for anc := range k.Ancestors() {
			if anc.Kind() != symbols.Interface || inherits && parent.Extends(anc.Name()) {
				continue
			}
			ak, ok := a.classNamed(anc.Name())
			if !ok {
				continue
			}
			if look, ok := find(ak, m.Name()); ok && look.Member().Origin() == codex.Declared && look.Declaring().Name() == anc.Name() && !yield(look) {
				return
			}
		}
	}
}

func (a *Analyzer) duplicateMember(k codex.Class, m codex.Member) {
	if !a.enabled.has(DuplicateMember) {
		return
	}
	first, ok := memberLookups[m.Kind()](k, m.Name())
	repeated := ok && first.Member() != m && first.Declaring().Name() == k.Name() && first.Member().Flags()&symbols.Promoted == 0
	if m.Flags()&symbols.Promoted != 0 {
		repeated = redeclaresProperty(k, m)
	}
	if !repeated && k.Decl().Kind() == symbols.Enum {
		repeated = declaredBefore(k, m, symbols.Constant, symbols.Case) || declaredBefore(k, m, symbols.Case, symbols.Constant)
	}
	if repeated {
		a.reportFormatted(DuplicateMember, m.NameSpan(), []any{memberSubject(k.Name(), m)})
	}
}

func redeclaresProperty(k codex.Class, promoted codex.Member) bool {
	for m := range k.Decl().Members() {
		if m.Kind() == symbols.Property && m != promoted && m.Name() == promoted.Name() && (m.Flags()&symbols.Promoted == 0 || m.Span().Start < promoted.Span().Start) {
			return true
		}
	}
	return false
}

func declaredBefore(k codex.Class, m codex.Member, kind, other symbols.MemberKind) bool {
	if m.Kind() != kind {
		return false
	}
	look, ok := memberLookups[other](k, m.Name())
	return ok && look.Declaring().Name() == k.Name() && look.Member().Span().Start < m.Span().Start
}

type override struct {
	code   Code
	class  codex.Class
	member codex.Member
	parent codex.Lookup
}

func (a *Analyzer) conflicts(o override, reason string) {
	a.reportFormatted(o.code, memberHead(o.member), []any{
		memberSubject(o.class.Name(), o.member), memberSubject(o.parent.Declaring().Name(), o.parent.Member()), reason,
	})
}

func (a *Analyzer) visibilityConflict(o override) {
	if o.member.Visibility() > o.parent.Visibility() {
		a.conflicts(o, fmt.Sprintf(conflictVisibility, o.parent.Visibility()))
	}
}

func (a *Analyzer) typeConflict(o override, fits func(inherited, own types.Type) bool) {
	own, inherited := o.member.Native(), o.parent.Member().Native()
	switch {
	case inherited.IsNil():
		return
	case own.IsNil():
	default:
		own, inherited = a.expand(a.arena.Import(own)), a.expand(a.arena.Import(inherited))
		if a.anyOf(own, a.unknownClass) || a.anyOf(inherited, a.unknownClass) || fits(inherited, own) {
			return
		}
	}
	a.conflicts(o, fmt.Sprintf(conflictType, inherited.Describe()))
}

func (a *Analyzer) narrows(inherited, own types.Type) bool { return a.check.Contains(inherited, own) }

func (a *Analyzer) widens(inherited, own types.Type) bool {
	return a.check.Contains(own, inherited)
}

func (a *Analyzer) keeps(inherited, own types.Type) bool {
	return a.narrows(inherited, own) && a.widens(inherited, own)
}

func implicitlyFinal(m codex.Member) bool {
	return m.Flags()&symbols.Final != 0 || m.Flags()&symbols.ExplicitSet != 0 && m.SetVisibility() == symbols.Private
}

func (a *Analyzer) resolvable(declared ast.Type, place string) {
	a.parentType(declared)
	if t := a.native(declared); !a.resolves(t) {
		a.reportFormatted(UnresolvableNativeType, declared.Span(), []any{place, t.Describe()})
	}
}

func (a *Analyzer) resolves(t types.Type) bool {
	return t.IsNil() || !a.enabled.has(UnresolvableNativeType) || !a.anyOf(t, a.empty)
}

func (a *Analyzer) empty(atom types.Type) bool {
	if atom.Kind() != types.KindIntersection {
		return false
	}
	var common types.Type
	for part := range atom.Elems() {
		if a.unknownClass(part) {
			return false
		}
		common = a.check.Intersect(a.arena, common, part)
	}
	return common.Kind() == types.KindNever
}

func (a *Analyzer) propertyOverrides(k codex.Class, m codex.Member) {
	if !a.enabled.has(IncompatiblePropertyOverride) {
		return
	}
	for parent := range a.prototypes(k, m) {
		o := override{code: IncompatiblePropertyOverride, class: k, member: m, parent: parent}
		a.modifierConflicts(o)
		if a.cb.Version() >= token.PHP84 {
			a.accessConflicts(o)
		}
		a.visibilityConflict(o)
		inherited, own := parent.Member().Body(), m.Body()
		if inherited&codex.FinalGetHook != 0 && own&codex.GetHook != 0 {
			a.conflicts(o, conflictFinalGetHook)
		}
		if inherited&codex.FinalSetHook != 0 && own&codex.SetHook != 0 {
			a.conflicts(o, conflictFinalSetHook)
		}
		if implicitlyFinal(parent.Member()) || parent.Member().Doc()&codex.Final != 0 {
			a.conflicts(o, conflictFinal)
		} else if m.Flags()&symbols.Abstract != 0 && !abstract(parent) && m.Body()&parent.Member().Body()&codex.GetHook != 0 {
			a.conflicts(o, conflictConcrete)
		}
		if parent.Member().Native().IsNil() && !m.Native().IsNil() {
			a.conflicts(o, conflictUntyped)
		}
		fits := a.keeps
		switch flags := parent.Member().Flags(); {
		case flags&symbols.Unreadable != 0:
			fits = a.widens
		case flags&symbols.Unwritable != 0:
			fits = a.narrows
		}
		a.typeConflict(o, fits)
	}
}

func (a *Analyzer) modifierConflicts(o override) {
	own, inherited := o.member.Flags(), o.parent.Member().Flags()
	switch {
	case own&symbols.Static == 0 && inherited&symbols.Static != 0:
		a.conflicts(o, conflictStatic)
	case own&symbols.Static != 0 && inherited&symbols.Static == 0:
		a.conflicts(o, conflictNotStatic)
	}
	switch {
	case own&symbols.Readonly == 0 && inherited&symbols.Readonly != 0:
		a.conflicts(o, conflictReadonly)
	case own&symbols.Readonly != 0 && inherited&symbols.Readonly == 0 && (!abstract(o.parent) || inherited&symbols.Unwritable == 0):
		a.conflicts(o, conflictNotReadonly)
	}
}

func (a *Analyzer) accessConflicts(o override) {
	own, inherited := o.member.Flags(), o.parent.Member().Flags()
	if own&^inherited&symbols.Unreadable != 0 {
		a.conflicts(o, conflictReadable)
	}
	if own&^inherited&symbols.Unwritable != 0 {
		a.conflicts(o, conflictWritable)
	}
	if set := o.parent.Member().SetVisibility(); own&symbols.ExplicitSet != 0 && inherited&symbols.Unwritable == 0 && o.member.SetVisibility() > set {
		a.conflicts(o, fmt.Sprintf(conflictSetVisibility, set))
	}
}

func (a *Analyzer) constantOverrides(k codex.Class, m codex.Member) {
	if !a.enabled.has(IncompatibleConstantOverride) {
		return
	}
	for parent := range a.prototypes(k, m) {
		o := override{code: IncompatibleConstantOverride, class: k, member: m, parent: parent}
		if parent.Member().Flags()&symbols.Final != 0 || a.cb.Version() < token.PHP81 && parent.Declaring().Kind() == symbols.Interface {
			a.conflicts(o, conflictFinal)
		}
		a.visibilityConflict(o)
		a.typeConflict(o, a.narrows)
	}
	if m.Kind() == symbols.Case {
		return
	}
	for anc := range k.Ancestors() {
		if anc.Kind() != symbols.Trait {
			continue
		}
		if trait, ok := a.classNamed(anc.Name()); ok {
			if look, ok := trait.Constant(m.Name()); ok && strings.EqualFold(look.Declaring().Name(), anc.Name()) {
				a.traitConstant(override{code: IncompatibleConstantOverride, class: k, member: m, parent: look})
			}
		}
	}
}

func (a *Analyzer) traitConstant(o override) {
	own, used := o.member, o.parent.Member()
	if own.Visibility() != used.Visibility() {
		a.conflicts(o, fmt.Sprintf(conflictVisibility, used.Visibility()))
	}
	switch final := used.Flags() & symbols.Final; {
	case final == own.Flags()&symbols.Final:
	case final != 0:
		a.conflicts(o, conflictFinal)
	default:
		a.conflicts(o, conflictNotFinal)
	}
	if used.Native().IsNil() && !own.Native().IsNil() {
		a.conflicts(o, conflictUntyped)
	}
	a.typeConflict(o, a.keeps)
	if value := used.Value(); usesTrait(o.class.Decl(), o.parent.Declaring().Name()) && !isUnknown(value) && !isUnknown(own.Value()) && !types.Equal(value, own.Value()) {
		a.conflicts(o, fmt.Sprintf(conflictValue, value.Describe()))
	}
}

func usesTrait(decl codex.ClassLike, trait string) bool {
	for name := range decl.Traits() {
		if strings.EqualFold(name, trait) {
			return true
		}
	}
	return false
}

func (a *Analyzer) classConstantValue(k codex.Class, m codex.Member) {
	if m.Native().IsNil() || !a.enabled.has(InvalidConstantValue) {
		return
	}
	declared := a.arena.Import(m.Native())
	if look, ok := k.Constant(m.Name()); ok && look.Member() == m {
		if documented := look.Type(a.arena); a.check.Contains(a.expand(declared), a.expand(documented)) {
			declared = documented
		}
	}
	value := a.expand(a.arena.Import(m.Value()))
	if isUnknown(value) || unresolved(value) || a.accepts(declared, value) == acceptsAll {
		return
	}
	a.report(Issue{Code: InvalidConstantValue, Span: m.NameSpan(), name: memberSubject(k.Name(), m), types: [2]types.Type{declared, value}})
}

func (a *Analyzer) setHookParam(k codex.Class, look codex.Lookup) {
	m := look.Member()
	if m.NumParams() == 0 || !a.enabled.has(InvalidSetHookParameter) {
		return
	}
	p := m.Param(0)
	accepted, declared := p.Native(), m.Native()
	switch {
	case accepted.IsNil() && declared.IsNil():
		return
	case accepted.IsNil() || declared.IsNil():
	case a.anyOf(accepted, a.unknownClass) || a.anyOf(declared, a.unknownClass):
		return
	case a.widens(a.expand(a.arena.Import(declared)), a.expand(a.arena.Import(accepted))):
		if p.DocType().IsNil() {
			return
		}
		accepted, declared = look.ParamType(a.arena, 0), look.Type(a.arena)
		if a.widens(a.expand(declared), a.expand(accepted)) || a.anyOf(accepted, a.unknownClass) || a.anyOf(declared, a.unknownClass) {
			return
		}
	}
	a.report(Issue{Code: InvalidSetHookParameter, Span: p.Span(), name: memberSubject(k.Name(), m), types: [2]types.Type{a.orMixed(accepted), a.orMixed(declared)}})
}
