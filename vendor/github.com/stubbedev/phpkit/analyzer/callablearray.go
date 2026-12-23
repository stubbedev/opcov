package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	callableTarget = iota
	callableMethod
	callableArrayLen
)

func callableParts(shape types.Type) (types.Type, types.Type, bool) {
	if shape.Len() != callableArrayLen || shape.Unsealed() {
		return types.Type{}, types.Type{}, false
	}
	var parts [callableArrayLen]types.Type
	for item := range shape.Elems() {
		key := item.Key()
		if item.Optional() || !callablePart(key) {
			return types.Type{}, types.Type{}, false
		}
		parts[key.IntValue()] = item.Value()
	}
	return parts[callableTarget], parts[callableMethod], true
}

func callablePart(key types.Type) bool {
	return key.Kind() == types.KindIntLit && key.IntValue() >= callableTarget && key.IntValue() <= callableMethod
}

func (a *Analyzer) callableArray(shape types.Type) trinary {
	target, method, ok := callableParts(shape)
	if !ok {
		return maybeCallableParts(shape)
	}
	if a.strict&StrictNulls == 0 {
		target, method = a.without(target, types.KindNull), a.without(method, types.KindNull)
	}
	target = a.expand(target)
	switch {
	case !a.anyOf(target, namesObject), !a.anyOf(method, func(t types.Type) bool { return isUnknown(t) || isTemplate(t) || isString(t) }):
		return trinaryNo
	case !a.allOf(method, func(t types.Type) bool { return t.Kind() == types.KindStringLit }):
		return trinaryMaybe
	}
	found, missing := trinaryNo, false
	for atom := range method.Atoms() {
		called, exists := a.calledOn(target, atom.Literal())
		switch {
		case exists == trinaryNo:
			missing = true
		case called == trinaryNo:
		case found == trinaryNo:
			found = called
		default:
			found = min(found, called)
		}
	}
	if missing {
		found = min(found, trinaryMaybe)
	}
	return found
}

func maybeCallableParts(shape types.Type) trinary {
	if shape.Len() > callableArrayLen || shape.Len() < callableArrayLen && !shape.Unsealed() {
		return trinaryNo
	}
	for item := range shape.Elems() {
		if !callablePart(item.Key()) {
			return trinaryNo
		}
	}
	return trinaryMaybe
}

func namesObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindObjectShape, types.KindEnumCase, types.KindCallable:
		return true
	}
	return isUnknown(t) || isTemplate(t) || isObject(t) || isString(t) || isClassString(t)
}

func (a *Analyzer) calledOn(target types.Type, method string) (called, exists trinary) {
	every, some := true, false
	texts, static := 0, true
	for atom := range target.Atoms() {
		if isString(atom) || isClassString(atom) {
			texts++
		}
		has := a.respondsTo(atom, method)
		every, some = every && has.method == trinaryYes, some || has.method != trinaryNo
		static = static && has.static
	}
	switch {
	case !some:
		return trinaryNo, trinaryNo
	case !every:
		return trinaryMaybe, trinaryMaybe
	case texts == 0:
		return trinaryYes, trinaryYes
	case texts < target.NumAtoms():
		return trinaryMaybe, trinaryYes
	case !static:
		return trinaryNo, trinaryYes
	}
	return trinaryYes, trinaryYes
}

type response struct {
	method trinary
	static bool
}

func (a *Analyzer) respondsTo(target types.Type, method string) response {
	if class, ok := calledClass(target); ok {
		return a.classResponds(class, target, method)
	}
	switch target.Kind() {
	case types.KindTemplate:
		return a.boundResponds(target.Bound(), method)
	case types.KindClassString:
		return a.boundResponds(target.Of(), method)
	case types.KindIntersection:
		least := response{method: trinaryYes}
		for part := range target.Elems() {
			has := a.respondsTo(part, method)
			if has.method == trinaryYes {
				return has
			}
			least.method = min(least.method, has.method)
		}
		return least
	}
	return response{method: trinaryMaybe}
}

func (a *Analyzer) boundResponds(bound types.Type, method string) response {
	if isUnknown(bound) {
		return response{method: trinaryMaybe}
	}
	all, any := response{trinaryYes, true}, false
	for atom := range a.expand(bound).Atoms() {
		has := a.respondsTo(atom, method)
		all.method, all.static, any = min(all.method, has.method), all.static && has.static, any || has.method != trinaryNo
	}
	if any && all.method == trinaryNo {
		all.method = trinaryMaybe
	}
	return all
}

func (a *Analyzer) classResponds(class string, receiver types.Type, method string) response {
	k, ok := a.classNamed(class)
	if !ok {
		return response{method: trinaryMaybe}
	}
	if look, ok := k.Method(method); ok {
		return response{trinaryYes, look.Member().Flags()&symbols.Static != 0}
	}
	if _, ok := a.extensionMethod(accessOf(k, receiver, method)); ok || a.mixesInMethod(k, receiver, method) {
		return response{trinaryYes, true}
	}
	if k.Decl().Flags()&symbols.Final != 0 {
		return response{}
	}
	return response{method: trinaryMaybe}
}

func (a *Analyzer) mixesInMethod(k codex.Class, receiver types.Type, method string) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.mixins(k, receiver, a.typeBuf)
	return slices.ContainsFunc(a.typeBuf[mark:], func(mixin types.Type) bool { return a.boundResponds(mixin, method).method != trinaryNo })
}

func calledClass(target types.Type) (string, bool) {
	switch target.Kind() {
	case types.KindNamed, types.KindEnumCase, types.KindClassStringLit:
		return target.Class(), true
	case types.KindStringLit:
		return target.Literal(), true
	case types.KindCallable:
		return token.TextClosure, true
	}
	return token.TextNone, false
}
