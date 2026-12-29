package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const manyValues = math.MaxInt32

// postponed counts the constants of the arms so far that were not taken out of
// the subject yet, which costs as much for all of them as for one. The arm of a
// constant that no arm had before is the same whether or not they are, as long
// as other truthy values are left. The constants are the last ones the analyzer
// holds: a match within an arm drops its own before the next arm.
type postponed struct {
	possible bool
	from     int
	left     int
}

type postponedValue struct {
	match int
	value types.Type
}

func (a *Analyzer) postponing(m *matching) postponed {
	return postponed{possible: a.takesPlainly(m.subject), from: len(a.postponed)}
}

// takesPlainly tells whether all that is learned from a value that a subject
// does not have is that the subject does not have it.
func (a *Analyzer) takesPlainly(subject ast.Expr) bool {
	switch subject.Kind() {
	case ast.KindVariable:
		return true
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return a.narrowable(subject) && !shortCircuits(subject)
	}
	_, probes := a.probedClass(subject)
	return probes
}

// probedClass gives the object whose class a subject names.
func (a *Analyzer) probedClass(subject ast.Expr) (ast.Expr, bool) {
	object, of, probes := a.probed(subject)
	return object, probes && of == probeClass
}

func constantCase(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindClassConstFetch:
		return true
	}
	return false
}

func (a *Analyzer) valuesLeft(v valued) int {
	left := a.truthyValues(v.typ)
	if !v.certain() && !v.native.IsNil() {
		left = min(left, a.truthyValues(v.native))
	}
	return left
}

// truthyValues gives a number of truthy values that the type surely has.
func (a *Analyzer) truthyValues(t types.Type) int {
	if t.IsNil() {
		return 0
	}
	values := 0
	for atom := range t.Atoms() {
		values += a.truthyValuesOf(atom)
	}
	return min(values, manyValues)
}

func (a *Analyzer) truthyValuesOf(atom types.Type) int {
	if truthyConstant(atom) {
		return 1
	}
	switch atom.Kind() {
	case types.KindInt:
		r := atom.Range()
		if size := uint64(r.Max) - uint64(r.Min); r.HasMin && r.HasMax && size < manyValues {
			return int(size)
		}
		return manyValues
	case types.KindString:
		if atom.StringFlags()&types.CallableString == 0 {
			return manyValues
		}
	case types.KindClassString:
		return manyValues
	case types.KindMixed:
		if atom.Mixed() != types.MixedFalsy {
			return manyValues
		}
	case types.KindNamed:
		if cases, ok := a.cases.Cases(a.arena, atom.Class()); ok {
			return cases.NumAtoms()
		}
	}
	return 0
}

// postpone tells whether the value need not be taken out of the subject before
// the next arm.
func (a *Analyzer) postpone(m *matching, v valued) bool {
	return v.certain() && truthyConstant(v.typ) && !a.learnsNoClass(m.subject, v.typ) && a.postponeValue(&m.postponed, m.remaining, v.typ)
}

// postponeValue postpones a truthy value unless it is repeated or too few others may
// be left of what remained when none was postponed.
func (a *Analyzer) postponeValue(p *postponed, remaining valued, value types.Type) bool {
	if len(a.postponed) == p.from {
		p.left = a.valuesLeft(remaining)
	}
	if p.left-(len(a.postponed)-p.from) < 2 {
		return false
	}
	key := a.postponedKey(p, value)
	if _, repeated := a.postponedIn[key]; repeated {
		return false
	}
	a.postponedIn[key] = struct{}{}
	a.postponed = append(a.postponed, value)
	return true
}

// postponeCase tells whether the case of an enum need not be taken out of the subject
// of a switch before the next case. It is one of the cases that are left of the subject,
// so that it can match and is all that the subject holds then.
func (a *Analyzer) postponeCase(m *switched, v valued) bool {
	return v.certain() && v.typ.Kind() == types.KindEnumCase && a.leavesCase(m, m.remaining.typ, v.typ) &&
		(m.remaining.certain() || a.leavesCase(m, m.remaining.native, v.typ)) && a.postponeValue(&m.postponed, m.remaining, v.typ)
}

func (a *Analyzer) leavesCase(m *switched, remaining, value types.Type) bool {
	known := len(a.postponed) > m.postponed.from
	return remaining.HasAtom(value) && (known || a.allOf(remaining, caseOrNull))
}

func caseOrNull(t types.Type) bool { return t.Kind() == types.KindEnumCase || isNull(t) }

// learnsNoClass tells whether the arm of a class learns nothing of the object
// but what the arms before it left.
func (a *Analyzer) learnsNoClass(subject ast.Expr, name types.Type) bool {
	if _, probes := a.probedClass(subject); !probes {
		return false
	}
	if !constantText(name) {
		return true
	}
	_, known := a.classNamed(nameIn(name))
	return !known
}

// postponedKey is the same for the name of a class and a text that spells it.
func (a *Analyzer) postponedKey(p *postponed, constant types.Type) postponedValue {
	if constant.Kind() == types.KindClassStringLit {
		constant = a.arena.StringLit(constant.Class())
	}
	return postponedValue{match: p.from, value: constant}
}

func truthyConstant(t types.Type) bool {
	switch t.Kind() {
	case types.KindIntLit, types.KindStringLit, types.KindClassStringLit, types.KindEnumCase:
		return types.Truthiness(t) == types.AlwaysTruthy
	}
	return false
}

func (a *Analyzer) dropPostponed(p *postponed) {
	for _, t := range a.postponed[p.from:] {
		delete(a.postponedIn, a.postponedKey(p, t))
	}
	a.postponed = a.postponed[:p.from]
}

// takePostponed takes the postponed values out of the subject.
func (a *Analyzer) takePostponed(m *matching, rest *scope) {
	values := a.postponed[m.postponed.from:]
	if len(values) == 0 {
		return
	}
	a.refinePostponed(m.subject, values, rest)
	removed := a.arena.UnionExactly(values...)
	a.dropPostponed(&m.postponed)
	m.remaining = m.remaining.with(certain(removed), a.leftOf)
}

// takePostponedCases takes the postponed cases out of the subject of a switch.
func (a *Analyzer) takePostponedCases(m *switched, rest *scope) {
	values := a.postponed[m.postponed.from:]
	if len(values) == 0 {
		return
	}
	removed := a.arena.UnionExactly(values...)
	a.dropPostponed(&m.postponed)
	m.remaining = m.remaining.each(func(t types.Type) types.Type { return a.check.Subtract(a.arena, t, removed, &a.cases) })
	if a.narrowable(assigned(m.subject)) {
		a.refineCase(m.subject, m.remaining, rest)
	}
}

// refinePostponed takes out of the subject, or out of the object whose class it
// names, what an arm of each value alone would.
func (a *Analyzer) refinePostponed(subject ast.Expr, values []types.Type, rest *scope) {
	taken := literalOnly
	object, probes := a.probedClass(subject)
	if probes {
		subject, taken = object, a.classAlone
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, value := range values {
		if t, ok := taken(value); ok {
			a.typeBuf = append(a.typeBuf, t)
		}
	}
	if len(a.typeBuf) > mark {
		a.refine(subject, rest, refinement{removed: a.arena.UnionExactly(a.typeBuf[mark:]...)})
	}
}

func literalOnly(value types.Type) (types.Type, bool) { return value, literal(value) }

// classCalled gives the class of the objects that call it by the name, which are
// none if the declaration spells the name otherwise.
func (a *Analyzer) classCalled(name types.Type) (types.Type, bool) {
	k, ok := a.classNamed(nameIn(name))
	switch {
	case !ok:
		return types.Type{}, false
	case k.Name() != nameIn(name):
		return a.arena.Never(), true
	}
	return a.arena.Named(k.Name(), types.Exact), true
}

// classAlone gives the class with the name if none is below it: an object of any
// other class may still be of one below.
func (a *Analyzer) classAlone(name types.Type) (types.Type, bool) {
	if !constantText(name) {
		return name, false
	}
	class, ok := a.classCalled(name)
	return class, ok && a.isFinal(class)
}
