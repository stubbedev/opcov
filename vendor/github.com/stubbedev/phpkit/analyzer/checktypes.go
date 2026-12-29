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
	whereParameter      = "has parameter $"
	whereReturn         = "return type"
	whereType           = "type"
	whereMagicMethod    = "has PHPDoc tag @method for method "
	whereMagicParameter = "() parameter $"
	whereMagicReturn    = "() return type"
	whereMagicProperty  = "has PHPDoc tag @property for property $"
	whereVarTag         = "PHPDoc tag @var"
	whereVarTagVariable = "for variable $"
	whereParamOut       = "has PHPDoc tag @param-out for parameter $"
	whereClosureThis    = "has PHPDoc tag @param-closure-this for parameter $"
	whereAssert         = "has PHPDoc tag @phpstan-assert for $"
	whereSelfOut        = "has PHPDoc tag @phpstan-self-out"
	whereMixin          = "has PHPDoc tag @mixin"
	whereTypeAlias      = "has type alias "
)

var missingTypeCodes = codes(MissingIterableValueType, MissingParameterType, MissingReturnType, MissingPropertyType, InvalidParamDefault, InvalidPropertyDefault)

type missingType struct {
	where subject
	what  place
	at    ast.Span
}

type place struct{ tag, owner, member, name string }

func (p place) in(ar *types.Arena) string { return ar.Text(p.tag, p.owner, p.member, p.name) }

func (a *Analyzer) classMissingTypes(k codex.Class, contexts []codex.Class) {
	if !a.reports(missingTypeCodes) {
		return
	}
	for _, in := range contexts {
		a.memberMissingTypes(k.Decl(), in)
	}
	head := headOf(k.Decl())
	class := subject{name: k.Name()}
	for m := range k.Decl().Members(a) {
		if m.Origin() != codex.Declared {
			pseudoTypes(class, m, head, a.iterableValues)
		}
	}
}

func pseudoTypes(class subject, m codex.Member, at ast.Span, check func(types.Type, missingType)) {
	if m.Origin() != codex.PseudoMethod {
		check(m.Type(), missingType{class, place{tag: whereMagicProperty, name: m.Name()}, at})
		return
	}
	for p := range m.Params() {
		check(p.Type(), missingType{class, place{whereMagicMethod, m.Name(), whereMagicParameter, p.Name()}, at})
	}
	check(m.Type(), missingType{class, place{tag: whereMagicMethod, owner: m.Name(), member: whereMagicReturn}, at})
}

func (a *Analyzer) memberMissingTypes(decl codex.ClassLike, in codex.Class) {
	trait := decl.Kind() == symbols.Trait
	for m := range decl.Members(a) {
		switch {
		case m.Origin() != codex.Declared:
		case m.Kind() == symbols.Method:
			if trait && m.Flags()&symbols.Abstract != 0 {
				continue
			}
			if look, ok := in.MethodFrom(m); ok {
				where := subject{class: in.Name(), name: look.Name()}
				a.methodMissingTypes(look, where, memberHead(m))
				for i := range m.NumParams() {
					a.defaults(where, a.memberParamType(look, i), m.Param(i))
				}
			}
		case m.Kind() == symbols.Property && m.Flags()&symbols.Promoted == 0:
			a.propertyDefault(in, m)
			typ := m.Type()
			if look, ok := in.Property(m.Name()); ok && look.Member() == m {
				typ = look.Type(a.arena)
			}
			where := subject{class: in.Name(), name: a.arena.Text(token.TextVariablePrefix, m.Name())}
			if a.statesNothing(typ) {
				a.report(named(MissingPropertyType, memberHead(m), where.String()))
				continue
			}
			a.iterableValues(typ, missingType{where, place{tag: whereType}, memberHead(m)})
		case m.Kind() == symbols.Constant:
			a.iterableValues(m.DocType(), missingType{subject{class: in.Name(), name: m.Name()}, place{tag: whereType}, memberHead(m)})
		}
	}
}

func (a *Analyzer) methodMissingTypes(look codex.Lookup, where subject, at ast.Span) {
	m := look.Member()
	for i := range m.NumParams() {
		a.parameterMissingTypes(m.Param(i), a.memberParamType(look, i), where, at)
	}
	a.returnMissingTypes(m.Native(), a.magicReturn(look, look.Type(a.arena)), where, at)
}

func (a *Analyzer) magicReturn(look codex.Lookup, returned types.Type) types.Type {
	m := look.Member()
	switch {
	case strings.EqualFold(look.Name(), token.TextSleep):
		if !a.check.Contains(m.Native(), returned) {
			return m.Native()
		}
	case strings.EqualFold(look.Name(), token.TextSetState):
		if isImplicit(returned) {
			return a.arena.Object()
		}
	case strings.EqualFold(look.Name(), token.TextDebugInfo):
		if !look.Documented() && (returned.IsNil() || !returned.IsUnion()) {
			return a.arena.Array(a.arena.ExplicitMixed(), a.arena.ExplicitMixed(), types.MaybeEmpty)
		}
	}
	return returned
}

func (a *Analyzer) functionMissingTypes(fn codex.Member) {
	if !a.reports(missingTypeCodes) {
		return
	}
	where, at := subject{name: fn.Name()}, memberHead(fn)
	for p := range fn.Params() {
		a.parameterMissingTypes(p, p.Type(), where, at)
		a.defaults(where, p.Type(), p)
	}
	a.returnMissingTypes(fn.Native(), fn.Type(), where, at)
}

func (a *Analyzer) parameterMissingTypes(p codex.Param, t types.Type, where subject, at ast.Span) {
	if p.Native().IsNil() && a.statesNothing(t) {
		if a.infersAsPsalm() {
			at = p.Span()
		}
		a.report(Issue{Code: MissingParameterType, Span: at, subject: where, name: p.Name()})
		return
	}
	a.iterableValues(t, missingType{where, place{tag: whereParameter, name: p.Name()}, at})
}

func (a *Analyzer) returnMissingTypes(native, t types.Type, where subject, at ast.Span) {
	if native.IsNil() && a.statesNothing(t) {
		a.report(named(MissingReturnType, at, where.String()))
		return
	}
	a.iterableValues(t, missingType{where, place{tag: whereReturn}, at})
}

func varTagMissingType(variable string, at ast.Span) missingType {
	if variable == token.TextNone {
		return missingType{subject{name: whereVarTag}, place{tag: whereType}, at}
	}
	return missingType{subject{name: whereVarTag}, place{tag: whereVarTagVariable, name: variable}, at}
}

func isImplicit(t types.Type) bool {
	return t.IsNil() || t.Kind() == types.KindMixed && t.Mixed() == types.MixedAny && !t.Explicit()
}

func (a *Analyzer) statesNothing(t types.Type) bool {
	return isImplicit(t) || a.anyOf(t, a.meaningless)
}

func (a *Analyzer) meaningless(t types.Type) bool {
	return t.Kind() == types.KindOperator && a.misappliedOperator(t) || a.namesMissingConstant(t)
}

func (a *Analyzer) iterableValues(t types.Type, m missingType) {
	if t.IsNil() || !a.enabled.has(MissingIterableValueType) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.valueless(a.withoutAliases(t), a.typeBuf)
	for i, it := range a.typeBuf[mark:] {
		if !seenType(a.typeBuf[mark:mark+i], it) {
			a.report(Issue{Code: MissingIterableValueType, Span: m.at, subject: m.where, name: m.what.in(a.arena), types: [2]types.Type{it}})
		}
	}
}

func (a *Analyzer) withoutAliases(t types.Type) types.Type {
	aliased := false
	t.Walk(func(part types.Type) bool {
		aliased = aliased || part.Kind() == types.KindAlias || part.Kind() == types.KindAppliedAlias
		return !aliased
	})
	if aliased {
		return a.expand(t)
	}
	return t
}

func seenType(ts []types.Type, t types.Type) bool {
	for _, s := range ts {
		if s.String() == t.String() {
			return true
		}
	}
	return false
}

func (a *Analyzer) valueless(t types.Type, out []types.Type) []types.Type {
	switch t.Kind() {
	case types.KindUnion:
		stated := a.anyOf(t, statesElements)
		for atom := range t.Atoms() {
			if !stated || atom.Kind() != types.KindNamed || atom.Len() > 0 {
				out = a.valueless(atom, out)
			}
		}
	case types.KindConditional:
		out = a.valueless(t.Then(), out)
		out = a.valueless(t.Else(), out)
	case types.KindArray, types.KindIterable:
		if isImplicit(t.Value()) {
			out = append(out, t)
		}
		if !t.NonEmpty() {
			out = a.valueless(t.Key(), out)
			out = a.valueless(t.Value(), out)
		}
	case types.KindList:
		switch value := t.Value(); {
		case isImplicit(value):
			out = append(out, t)
		case isTemplate(value) && !value.Bound().IsNil():
			out = a.valueless(value.Bound(), out)
		case value.Kind() == types.KindList && !isImplicit(value.Value()):
			out = a.valueless(value.Value(), out)
		case !plainlyValueless(value):
			out = a.valueless(value, out)
		}
	case types.KindClassString:
		if of := t.Of(); !of.IsNil() {
			out = a.valueless(of, out)
		}
	case types.KindShape, types.KindObjectShape:
		for item := range t.Elems() {
			out = a.valueless(item.Value(), out)
		}
	case types.KindNamed:
		if a.iteratesUnstated(t, nil) {
			out = append(out, t)
		}
		for arg := range t.Elems() {
			out = a.valueless(arg, out)
		}
	case types.KindCallable:
		for p := range t.Elems() {
			out = a.valueless(p.ParamType(), out)
		}
		out = a.valueless(t.Return(), out)
	case types.KindIntersection:
		if a.iteratesUnstated(t, nil) {
			out = append(out, t)
		}
	}
	return out
}

// plainlyValueless tells whether a type is a bare array, iterable or Traversable, which PHPStan
// does not mind as the value of a list, though it does as the value of an array.
func plainlyValueless(t types.Type) bool {
	switch t.Kind() {
	case types.KindArray, types.KindIterable:
		return !t.NonEmpty() && isImplicit(t.Value())
	}
	return bareTraversable(t)
}

// statesElements tells whether a type is an array of something, as in Collection|Item[], where
// PHPStan takes it for what the collection beside it holds.
func statesElements(t types.Type) bool {
	return t.Kind() == types.KindArray && !isImplicit(t.Value())
}

// iteratesUnstated tells whether something is iterated without a word on what it yields. within
// are the classes whose getIterator() led to it.
func (a *Analyzer) iteratesUnstated(t types.Type, within []string) bool {
	switch t.Kind() {
	case types.KindUnion:
		return a.anyOf(t, func(atom types.Type) bool { return !a.iterable(atom) || a.iteratesUnstated(atom, within) })
	case types.KindArray, types.KindIterable, types.KindList:
		return isImplicit(t.Value())
	case types.KindIntersection:
		for part := range t.Elems() {
			if bareTraversable(part) {
				return true
			}
		}
	case types.KindNamed:
		return bareTraversable(t) || a.aggregatesUnstated(t, within)
	}
	return false
}

// aggregatesUnstated is iteratesUnstated for a class. Only what getIterator() returns can leave
// it open, as current() always has a type, be it that of Iterator.
func (a *Analyzer) aggregatesUnstated(t types.Type, within []string) bool {
	k, ok := a.classNamed(t.Class())
	if !ok || a.cb.Builtin(k.Decl().File()) || !k.Extends(token.TextTraversable) || k.Extends(token.TextIterator) || slices.Contains(within, k.Name()) || a.statesIterated(k) {
		return false
	}
	if !k.Extends(token.TextIteratorAggregate) {
		return true
	}
	getter, ok := k.Method(methodGetIterator)
	return ok && !a.cb.Builtin(getter.Member().File()) && !bareTraversable(getter.Type(a.arena)) && a.iteratesUnstated(getter.Type(a.arena), append(within, k.Name()))
}

func bareTraversable(t types.Type) bool {
	return t.Kind() == types.KindNamed && t.Len() == 0 && strings.EqualFold(t.Class(), token.TextTraversable)
}
