package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/types"
)

// goesOn tells whether what is read again until it settles may be read once more
// as it is. It takes general forms when not.
func (a *Analyzer) goesOn(reading rereadAt, round int) bool {
	if round >= maxPasses {
		a.unsettled++
		return false
	}
	return a.rereads.again(reading)
}

// generalizeUnsettled makes what a loop still changes after its last round change only
// a limited number of times more, and tells whether nothing is left that changes. The
// scope takes all that the one before it held, so that it never goes back to what it
// was, and what differs takes the general form of its types, of which there are few.
// A path is dropped instead, as the type declared for it holds then, and so is a
// fact, as nothing is claimed without it.
func (a *Analyzer) generalizeUnsettled(next, head *scope) (settled bool) {
	a.absorb(next, head)
	next.keepFacts(head)
	next.keepSetters(head)
	for i, v := range next.vars.apart(&head.vars) {
		switch held, ok := head.get(v.name); {
		case !ok || held.valued == v.valued:
		case v.path:
			next.vars.remove(i)
		default:
			next.vars.edit(i).valued = a.together(held.valued, v.valued, a.joinedForm)
		}
	}
	a.settleReferences(next)
	return a.same(head, next)
}

// keepFacts keeps only the facts that the other scope knows as well.
func (s *scope) keepFacts(other *scope) {
	s.facts = slices.DeleteFunc(s.facts, func(f fact) bool { return !slices.Contains(other.facts, f) })
}

// limitFacts keeps only the facts that the round before knew as well, once a loop has had its
// rounds to learn them.
func (s *scope) limitFacts(before *scope, round int) {
	if round > narrowsUntil {
		s.keepFacts(before)
	}
}

func (a *Analyzer) joinedForm(before, after types.Type) types.Type {
	switch {
	case before.IsNil() || after.IsNil():
		return types.Type{}
	case types.Equal(before, after):
		return a.arena.WithoutPrefix(before)
	}
	return a.generalForm(a.arena.Union(before, after))
}

// generalForm gives a type of which there are only as many as there are kinds of
// values to combine.
func (a *Analyzer) generalForm(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindNull, types.KindNever:
			return types.Type{}, false
		case types.KindBool, types.KindTrue, types.KindFalse:
			return a.arena.Bool(), true
		case types.KindInt, types.KindIntLit:
			return a.arena.Int(), true
		case types.KindFloat, types.KindFloatLit:
			return a.arena.Float(), true
		case types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit:
			return a.arena.String(0), true
		case types.KindArray, types.KindList, types.KindShape:
			return a.arena.Array(a.arena.ArrayKey(), a.arena.Mixed(types.MixedAny), types.MaybeEmpty), true
		case types.KindObject, types.KindNamed, types.KindEnumCase:
			return a.arena.Object(), true
		}
		return a.arena.Mixed(types.MixedAny), true
	})
}
