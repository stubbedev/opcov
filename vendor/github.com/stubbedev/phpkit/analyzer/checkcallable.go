package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) nameAccepted(declared, atom, given types.Type) (acceptance, bool) {
	name := atom
	if given.Kind() == types.KindShape {
		name = given
	}
	certainty, ok := a.nameCertainty(name)
	if !ok {
		return acceptsNone, false
	}
	best := acceptsNone
	for d := range declared.Atoms() {
		switch {
		case callableKind(d):
			best = min(best, a.nameAcceptedBy(d, name, certainty))
		case callableIntersection(d):
			best = min(best, a.nameAcceptedByEach(d, atom, given))
		}
	}
	if others := a.filter(declared, func(d types.Type) bool { return !holdsCallable(d) }); others.Kind() != types.KindNever {
		best = min(best, a.atomAccepted(others, atom, given))
	}
	return best, true
}

func (a *Analyzer) nameAcceptedByEach(parts, atom, given types.Type) acceptance {
	least := acceptsAll
	for part := range parts.Elems() {
		least = max(least, a.atomAccepted(part, atom, given))
	}
	return least
}

func (a *Analyzer) nameCertainty(name types.Type) (trinary, bool) {
	switch name.Kind() {
	case types.KindString:
		if callableString(name) {
			return trinaryYes, true
		}
		return trinaryMaybe, true
	case types.KindStringLit:
		return trinaryOf(a.cb.NamesCallable(name.Literal())), true
	case types.KindClassString:
		return trinaryMaybe, true
	case types.KindShape:
		return a.callableArray(name), true
	}
	return trinaryNo, false
}

func (a *Analyzer) nameAcceptedBy(callable, name types.Type, certainty trinary) acceptance {
	switch {
	case certainty == trinaryNo, callable.Form() == types.Closure:
		return acceptsNone
	case certainty == trinaryMaybe:
		return acceptsSome
	case !callable.HasSignature() && !callable.Pure():
		return acceptsAll
	}
	c, ok := a.reachableCallee(name)
	if !ok {
		return acceptsAll
	}
	fit := a.acceptsNamed(callable, a.arena.MapSignature(a.calleeCallable(c, types.CallableSpec{}), sameType, a.neverIfUnknown))
	if fit == acceptsSome && a.cb.Builtin(c.member.File()) {
		return acceptsAll
	}
	return fit
}

func (a *Analyzer) reachableCallee(name types.Type) (namedCallee, bool) {
	c, ok := a.namedCallee(name)
	return c, ok && (c.class == (codex.Class{}) || a.visible(c.class, c.look, c.look.Visibility()))
}

func (a *Analyzer) covers(declared, value types.Type) bool {
	return a.allOf(value, func(atom types.Type) bool {
		return a.check.Contains(declared, atom) ||
			a.anyOf(declared, func(d types.Type) bool { return a.coversNamed(d, atom) }) ||
			a.callableItemsFit(declared, atom, a.covers, a.check.Contains)
	})
}

func (a *Analyzer) coversNamed(declared, name types.Type) bool {
	switch {
	case callableKind(declared):
		return a.coversName(declared, name)
	case callableIntersection(declared):
		for part := range declared.Elems() {
			if !a.covers(part, name) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *Analyzer) coversName(callable, name types.Type) bool {
	certainty, ok := a.nameCertainty(name)
	switch {
	case !ok, certainty != trinaryYes, callable.Form() == types.Closure:
		return false
	case !callable.HasSignature() && !callable.Pure():
		return true
	}
	c, ok := a.reachableCallee(name)
	if !ok {
		return true
	}
	signature := a.calleeCallable(c, types.CallableSpec{})
	return a.check.Contains(callable, signature) && (!a.cb.Builtin(c.member.File()) || !passesTooMany(callable, signature))
}

func passesTooMany(caller, called types.Type) bool {
	n := called.Len()
	return n < caller.Len() && (n == 0 || !called.At(n-1).Variadic())
}

func (a *Analyzer) maybeInvokable(object types.Type) bool {
	k, ok := a.classNamed(object.Class())
	if !ok {
		return true
	}
	_, invokable := k.Method(token.TextInvoke)
	return !invokable && !final(k.Decl())
}
