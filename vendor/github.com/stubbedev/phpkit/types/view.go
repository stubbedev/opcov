package types

import (
	"iter"
	"math"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

type Type struct {
	a  *Arena
	id ID
}

var noNode node

func (t Type) n() *node {
	if t.IsNil() {
		return &noNode
	}
	return &t.a.nodes[t.id]
}

func (t Type) IsNil() bool { return t.a == nil || t.id == 0 }

func (t Type) Arena() *Arena { return t.a }

func (t Type) ID() ID { return t.id }

func (t Type) Kind() Kind { return t.n().kind }

func (t Type) is(s kindSet) bool { return s.has(t.Kind()) }

func (t Type) has(f flag) bool { return t.n().flags&f != 0 }

func (t Type) child(id uint32) Type {
	if id == 0 {
		return Type{}
	}
	return Type{t.a, ID(id)}
}

func (t Type) Mixed() MixedKind { return MixedKind(t.n().aux) }

func (t Type) IntValue() int64 { n := t.n(); return int64(join(n.a, n.b)) }

func (t Type) Range() Range {
	switch t.Kind() {
	case KindIntLit:
		v := t.IntValue()
		return Range{Min: v, Max: v, HasMin: true, HasMax: true}
	case KindInt:
		return t.bounds()
	}
	return Range{}
}

func (t Type) bounds() Range {
	n := t.n()
	return Range{
		Min: int64(join(n.a, n.b)), Max: int64(join(n.c, n.d)),
		HasMin: n.flags&flagHasMin != 0, HasMax: n.flags&flagHasMax != 0,
	}
}

func (t Type) FloatValue() float64 { n := t.n(); return math.Float64frombits(join(n.a, n.b)) }

func (t Type) NumberValue() (float64, bool) {
	switch t.Kind() {
	case KindIntLit:
		return float64(t.IntValue()), true
	case KindFloatLit:
		return t.FloatValue(), true
	}
	return 0, false
}

func (t Type) FloatRange() (FloatRange, bool) {
	r, ok := t.floatOrdinals()
	if !ok {
		return FloatRange{}, false
	}
	return FloatRange{Min: ordinalFloat(r.Min), Max: ordinalFloat(r.Max)}, true
}

func (t Type) floatOrdinals() (Range, bool) {
	switch t.Kind() {
	case KindFloatLit:
		v := t.FloatValue()
		if math.IsNaN(v) {
			return Range{}, false
		}
		o := floatOrdinal(v)
		return Range{Min: o, Max: o, HasMin: true, HasMax: true}, true
	case KindFloat:
		return t.bounds(), t.has(flagHasMin)
	}
	return Range{}, false
}

func (t Type) StringFlags() StringFlags {
	if t.Kind() != KindString {
		return 0
	}
	return StringFlags(t.n().a)
}

func (t Type) Truthy() bool { return t.has(flagTruthy) }

func (t Type) Filter() ClassFilter { return ClassFilter(t.n().aux) }

func (t Type) Late() Late { return Late(t.n().aux) }

func (t Type) Instance() bool { return t.Kind() == KindNamed && t.has(flagInstance) }

func (t Type) OwnTemplates() bool { return t.Kind() == KindNamed && t.has(flagOwnTemplates) }

func (t Type) Resource() ResourceState { return ResourceState(t.n().aux) }

func (t Type) callable(bit callableBits) bool {
	return t.Kind() == KindCallable && callableBits(t.n().aux)&bit != 0
}

func (t Type) Form() CallableForm {
	if t.callable(callableClosure) {
		return Closure
	}
	return AnyCallable
}

func (t Type) Pure() bool         { return t.callable(callablePure) }
func (t Type) HasSignature() bool { return t.callable(callableSignature) }
func (t Type) Static() bool       { return t.callable(callableStatic) }
func (t Type) NoDiscard() bool    { return t.callable(callableNoDiscard) }

func (t Type) Origin() (CallableOrigin, bool) {
	if t.Kind() != KindCallable || t.n().e == 0 {
		return CallableOrigin{}, false
	}
	id := t.child(t.n().e).text()
	if class, function, ok := strings.Cut(id, token.TextDoubleColon); ok {
		return CallableOrigin{Class: class, Function: function}, true
	}
	return CallableOrigin{Function: id}, true
}

func (t Type) Operator() Operator { return Operator(t.n().aux) }

func (t Type) text() string {
	if !t.is(textKinds) {
		return token.TextNone
	}
	n := t.n()
	return t.a.str(n.a, n.b)
}

func (t Type) second() string {
	n := t.n()
	if !secondKinds.has(n.kind) && n.kind != KindParam {
		return token.TextNone
	}
	return t.a.str(n.c, n.d)
}

func (t Type) Literal() string { return t.text() }

func (t Type) Class() string {
	if t.Kind() == KindTemplate {
		return token.TextNone
	}
	return t.text()
}

func (t Type) Name() string {
	switch t.Kind() {
	case KindTemplate, KindParamRef:
		return t.text()
	}
	return t.second()
}

func (t Type) Owner() string {
	if t.Kind() != KindTemplate {
		return token.TextNone
	}
	return t.second()
}

func (t Type) Bound() Type {
	if t.Kind() != KindTemplate {
		return Type{}
	}
	return t.child(t.n().e)
}

func (t Type) Alias() Type {
	if t.Kind() != KindAppliedAlias {
		return Type{}
	}
	return t.child(t.n().e)
}

func (t Type) Body() Type {
	if t.Kind() != KindRecursive {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) Level() uint32 {
	if t.Kind() != KindRecursion {
		return 0
	}
	return t.n().a
}

func (t Type) Subtracted() Type {
	if !subtractingKinds.has(t.Kind()) {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) Of() Type {
	if t.Kind() != KindClassString {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) Key() Type {
	if !t.is(keyedKinds) {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) KeyBound() Type {
	if t.Kind() != KindList {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) Value() Type {
	if !t.is(valuedKinds) {
		return Type{}
	}
	return t.child(t.n().b)
}

func (t Type) Return() Type {
	if t.Kind() != KindCallable {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) ParamType() Type {
	if t.Kind() != KindParam {
		return Type{}
	}
	return t.child(t.n().a)
}

func (t Type) ParamDefault() Type {
	if t.Kind() != KindParam {
		return Type{}
	}
	return t.child(t.n().b)
}

func (t Type) NonEmpty() bool {
	switch t.Kind() {
	case KindShape:
		for item := range t.Elems() {
			if !item.Optional() {
				return true
			}
		}
		return t.has(flagNonEmpty)
	case KindString:
		return t.StringFlags()&NonEmpty != 0
	}
	return t.has(flagNonEmpty)
}

func (t Type) Oversized() bool { return t.has(flagOversized) }

func (t Type) Optional() bool { return t.has(flagOptional) }
func (t Type) ByRef() bool    { return t.has(flagByRef) }
func (t Type) Variadic() bool { return t.has(flagVariadic) }
func (t Type) Unsealed() bool { return t.has(flagUnsealed) }

func (t Type) KeyOrderKnown() bool { return !t.has(flagUnorderedKeys) }

func (t Type) Fallback() bool { return t.has(flagFallback) }

func (t Type) Explicit() bool { return t.Kind() == KindMixed && t.has(flagExplicit) }

func (t Type) Unresolved() bool { return t.Kind() == KindMixed && t.has(flagUnresolved) }

func (t Type) Narrowed() bool { return t.Kind() == KindTemplate && t.has(flagNarrowed) }

func (t Type) Benevolent() bool { return t.IsUnion() && t.has(flagBenevolent) }

func (t Type) narrowsBenevolently() bool { return t.Benevolent() || t.Kind() == KindArrayKey }

func (t Type) IsList() bool {
	switch t.Kind() {
	case KindList:
		return true
	case KindShape:
		return t.has(flagListShape) || t.Len() == 0 && !t.Unsealed()
	}
	return false
}
func (t Type) Negated() bool        { return t.has(flagNegated) }
func (t Type) IsUnion() bool        { return t.Kind() == KindUnion }
func (t Type) IsIntersection() bool { return t.Kind() == KindIntersection }

func (t Type) all() []ID {
	n := t.n()
	if !listKinds.has(n.kind) {
		return nil
	}
	return t.a.list(*n)
}

func (t Type) ids() []ID {
	all := t.all()
	if t.Kind() == KindCallable {
		return all[t.n().b:]
	}
	return all
}

func (t Type) templateIDs() []ID {
	if t.Kind() != KindCallable {
		return nil
	}
	return t.all()[:t.n().b]
}

func (t Type) Templates() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		for _, id := range t.templateIDs() {
			if !yield(Type{t.a, id}) {
				return
			}
		}
	}
}

func (t Type) Len() int { return len(t.ids()) }

func (t Type) At(i int) Type { return Type{t.a, t.ids()[i]} }

func (t Type) Elems() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		for _, id := range t.ids() {
			if !yield(Type{t.a, id}) {
				return
			}
		}
	}
}

func (t Type) NumAtoms() int {
	switch {
	case t.IsNil():
		return 0
	case t.IsUnion():
		return t.Len()
	}
	return 1
}

func (t Type) Atom(i int) Type {
	if t.IsUnion() {
		return t.At(i)
	}
	return t
}

func (t Type) Atoms() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		if !t.IsUnion() {
			if !t.IsNil() {
				yield(t)
			}
			return
		}
		for _, id := range t.ids() {
			if !yield(Type{t.a, id}) {
				return
			}
		}
	}
}

type reach uint8

const (
	everyPart reach = iota
	heldValues
)

func (t Type) Walk(visit func(Type) bool) { t.walked(visit, everyPart, &shared{}) }

func (t Type) WalkValues(visit func(Type) bool) { t.walked(visit, heldValues, &shared{}) }

func (t Type) walked(visit func(Type) bool, r reach, s *shared) {
	if t.IsNil() {
		return
	}
	if _, ok := s.seen(t); ok {
		return
	}
	s.keep(t, t)
	if !visit(t) {
		return
	}
	for child := range t.children(r) {
		child.walked(visit, r, s)
	}
}

func heldFields(k Kind) fields {
	switch k {
	case KindUnion, KindShape:
		return listCD
	case KindShapeItem, KindArray, KindList:
		return typeB
	case KindCallable:
		return typeA
	}
	return 0
}

func (t Type) children(r reach) iter.Seq[Type] {
	return func(yield func(Type) bool) {
		n := t.n()
		f := layouts[n.kind]
		if r == heldValues {
			f = heldFields(n.kind)
		}
		if f.has(typeA) && !yield(t.child(n.a)) || f.has(typeB) && !yield(t.child(n.b)) || f.has(typeE) && !yield(t.child(n.e)) || !f.has(listCD) {
			return
		}
		for _, id := range t.ids() {
			if !yield(Type{t.a, id}) {
				return
			}
		}
	}
}

func (t Type) StringValue() (string, bool) {
	switch t.Kind() {
	case KindStringLit:
		return t.Literal(), true
	case KindClassStringLit:
		return t.Class(), true
	}
	return token.TextNone, false
}

func (t Type) part(i int) Type {
	if t.Kind() != KindConditional {
		return Type{}
	}
	return t.At(i)
}

func (t Type) Subject() Type { return t.part(conditionSubject) }
func (t Type) Target() Type  { return t.part(conditionTarget) }
func (t Type) Then() Type    { return t.part(conditionThen) }
func (t Type) Else() Type    { return t.part(conditionElse) }

func (t Type) Projection() (Variance, Type, bool) {
	if t.Kind() != KindOperator {
		return Invariant, Type{}, false
	}
	switch t.Operator() {
	case CovariantArg:
		return Covariant, t.At(0), true
	case ContravariantArg:
		return Contravariant, t.At(0), true
	case AnyArg:
		return Invariant, Type{}, true
	}
	return Invariant, Type{}, false
}
