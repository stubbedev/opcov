package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const documentedDead = 1

type exclusion struct {
	dead       uint8
	nativeDead uint8
	// byTag tells of a scope that was left that only a tag says so.
	byTag bool
}

// doubtsTags tells whether code is analysed that only a tag keeps from running. What a body
// gives is inferred with its tags taken at their word.
func (a *Analyzer) doubtsTags() bool {
	return a.strict&StrictNativeBranches != 0 && a.inferred.reading == nil
}

func (a *Analyzer) onlyDocumented(d decision) bool {
	return a.strict&StrictNativeBranches != 0 && d.truth != types.MaybeTruthy && d.natively != d.truth
}

func (a *Analyzer) entersScope(s *scope) (outer bool) {
	outer, a.flow.unreached = a.flow.unreached, a.strict&StrictNativeBranches != 0 && s.nativeDead > 0
	return outer
}

func (a *Analyzer) excludeEvaluated(documented, natively bool, s *scope) exclusion {
	outer := s.exclusion
	if a.strict&StrictNativeBranches != 0 {
		if documented {
			s.dead++
		}
		if natively {
			s.nativeDead++
		}
	}
	return outer
}

func (a *Analyzer) onlyDocumentedSet(e ast.Expr, v valued, held setness, s *scope) bool {
	return a.strict&StrictNativeBranches != 0 && held == alwaysSet && ((isUnknown(v.native) || a.anyOf(v.native, isNull)) && !a.neverNull(v.native) || !a.staysInitialized(e, s))
}

func (a *Analyzer) staysInitialized(e ast.Expr, s *scope) bool {
	if e.Kind() != ast.KindPropertyFetch && e.Kind() != ast.KindStaticPropertyFetch {
		return true
	}
	defer a.unrecorded()()
	p, ok := a.fetchedProperty(e, s)
	if !ok {
		return false
	}
	_, tracked := a.pathType(e, s)
	return tracked || !p.look.Member().Value().IsNil() || a.finalClass(p.class)
}

func (a *Analyzer) reachedWith(s, live *scope) bool {
	return a.strict&StrictNativeBranches != 0 && s.nativeDead <= live.nativeDead
}

func (a *Analyzer) nativelyReached(truth decision, then, otherwise *scope) {
	switch {
	case !a.onlyDocumented(truth):
	case truth.truth == types.AlwaysFalsy:
		a.nativeVariables(then)
	default:
		a.nativeVariables(otherwise)
	}
}

func (a *Analyzer) nativeVariables(s *scope) {
	for i, v := range s.vars.all() {
		if !v.path && v.typ.Kind() == types.KindNever && v.native.Kind() != types.KindNever {
			v = s.vars.edit(i)
			v.typ, v.excluded = a.orMixed(v.native), true
		}
	}
}

func (a *Analyzer) excludeDocumented(truth decision, then, otherwise *scope) bool {
	if !a.onlyDocumented(truth) {
		return false
	}
	excludeArm(truth, then, otherwise)
	a.nativelyReached(truth, then, otherwise)
	return true
}

func (a *Analyzer) reaching(d decision) types.Truth {
	if a.onlyDocumented(d) {
		return d.natively
	}
	return d.truth
}

func (a *Analyzer) excludeOperand(left decision, continueWhen bool, s *scope) {
	if a.onlyDocumented(left) && (left.truth == types.AlwaysTruthy) != continueWhen {
		s.dead++
		a.nativeVariables(s)
	}
}

func (a *Analyzer) leaveDocumented(s *scope, natively bool) {
	reachable := !natively && a.strict&StrictNativeBranches != 0
	if !reachable && !a.infersAsPsalm() {
		s.leaves(natively)
		return
	}
	if natively {
		s.nativeDead = max(s.nativeDead, documentedDead)
	}
	if reachable {
		a.nativeVariables(s)
	}
	s.dead = max(s.dead, documentedDead)
}

func (a *Analyzer) leaveExcluded(s *scope, outer exclusion) {
	if s.exited || s.dead <= outer.dead {
		return
	}
	natively := s.nativeDead > outer.nativeDead
	s.exclusion = outer
	a.leaveDocumented(s, natively)
}

func (a *Analyzer) mayEnter(native types.Type) bool {
	return a.strict&StrictNativeBranches != 0 && !a.allOf(native, types.IsEmptyShape)
}

func (a *Analyzer) maySkip(native types.Type) bool {
	return a.strict&StrictNativeBranches != 0 && !a.allOf(native, nonEmptyArray)
}

func (a *Analyzer) absorbSkipped(after, before *scope) {
	skipped := a.clone(before)
	skipped.dead++
	a.absorb(after, skipped)
	a.release(skipped)
}

func (a *Analyzer) joinDocumented(x, y *scope) {
	excluded, live := x, y
	if x.dead < y.dead {
		excluded, live = y, x
	}
	if excluded.dead == live.dead || !a.reachedWith(excluded, live) {
		return
	}
	for i, v := range excluded.vars.apart(&live.vars) {
		if v.excluded || v.typ.Kind() == types.KindNever {
			if held, ok := live.get(v.name); ok {
				v = excluded.vars.edit(i)
				v.valued, v.excluded = held.valued, held.excluded
			}
		}
	}
	excluded.exclusion = live.exclusion
}
