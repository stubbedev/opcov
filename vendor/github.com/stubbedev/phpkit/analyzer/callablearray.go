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

func isCallableArray(atom types.Type) bool {
	_, callable := callableArrayPart(atom)
	return callable
}

// callableArrayPart gives what an array that can be called is besides.
func callableArrayPart(atom types.Type) (types.Type, bool) {
	if atom.Kind() != types.KindIntersection {
		return types.Type{}, false
	}
	var array types.Type
	callable := false
	for part := range atom.Elems() {
		if isArray(part) {
			array = part
		}
		callable = callable || part.Kind() == types.KindCallable
	}
	return array, callable && !array.IsNil()
}

// uncalled gives an array that can be called as the array that it is, which a write makes of it.
func (a *Analyzer) uncalled(t types.Type) types.Type {
	return a.uncalledAs(t, func(array types.Type) types.Type {
		spec := a.arena.CallableArray().Spec()
		spec.List, spec.UnorderedKeys = false, true
		return a.check.Intersect(a.arena, array, a.arena.Shape(spec))
	})
}

func (a *Analyzer) uncalledAs(t types.Type, plain func(array types.Type) types.Type) types.Type {
	if t.IsNil() || !a.anyOf(t, isCallableArray) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if array, callable := callableArrayPart(atom); callable {
			return plain(array), true
		}
		return atom, true
	})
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
	case !a.anyOf(target, namesObject), !a.anyOf(method, func(t types.Type) bool {
		return isUnknown(t) || isTemplate(t) || isString(t) || t.Kind() == types.KindArrayKey
	}):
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

type memberTest func(a *Analyzer, k codex.Class, object bool, name string) types.Truth

func (a *Analyzer) existsTruth(args ast.ArgList, mark int, test memberTest) types.Truth {
	if args.Args().Len() <= testedMemberArg {
		return types.MaybeTruthy
	}
	target, ok := a.evaluatedType(args.Args().At(0).Value(), mark)
	member, named := a.evaluatedType(args.Args().At(testedMemberArg).Value(), mark)
	if !ok || !named || member.Kind() != types.KindStringLit {
		return types.MaybeTruthy
	}
	return a.testMember(target, member.Literal(), test)
}

func (a *Analyzer) propertyTruth(args ast.ArgList, mark int) types.Truth {
	if args.Args().Len() == 0 {
		return types.MaybeTruthy
	}
	if owner, ok := a.evaluatedType(args.Args().At(0).Value(), mark); !ok || !a.allOf(owner, isObject) {
		return types.MaybeTruthy
	}
	return a.existsTruth(args, mark, (*Analyzer).hasProperty)
}

func (a *Analyzer) hasProperty(k codex.Class, _ bool, property string) types.Truth {
	look, ok := k.Property(property)
	if ok && look.Member().Origin() == codex.Declared && (look.Visibility() != symbols.Private || a.finalClass(k)) {
		return types.AlwaysTruthy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) pairTruth(pair ast.Expr, mark int, s *scope) types.Truth {
	shape, ok := a.evaluatedType(pair, mark)
	if !ok || shape.Kind() != types.KindShape {
		return types.MaybeTruthy
	}
	target, method, ok := callableParts(shape)
	if !ok || method.Kind() != types.KindStringLit || !a.allOf(target, isObject) {
		return types.MaybeTruthy
	}
	truth := a.testMember(target, method.Literal(), (*Analyzer).callsMethod)
	if truth == types.AlwaysTruthy && a.quietlyApart(ast.Narrow[ast.Array](pair).Items().At(0).Value(), s).missable {
		return types.MaybeTruthy
	}
	return truth
}

func (a *Analyzer) testMember(target types.Type, name string, test memberTest) types.Truth {
	if !settled(target) {
		return types.MaybeTruthy
	}
	truth, first := types.MaybeTruthy, true
	for atom := range target.Atoms() {
		has := a.testMemberOf(atom, name, test)
		if !first && has != truth {
			return types.MaybeTruthy
		}
		truth, first = has, false
	}
	return truth
}

func (a *Analyzer) testMemberOf(target types.Type, name string, test memberTest) types.Truth {
	switch target.Kind() {
	case types.KindTemplate:
		return a.testMember(target.Bound(), name, test)
	case types.KindClassString:
		return a.testMember(target.Of(), name, test)
	case types.KindIntersection:
		for part := range target.Elems() {
			if a.testMemberOf(part, name, test) == types.AlwaysTruthy {
				return types.AlwaysTruthy
			}
		}
		return types.MaybeTruthy
	}
	class, ok := calledClass(target)
	if !ok {
		return types.MaybeTruthy
	}
	k, ok := a.classNamed(class)
	if !ok {
		return types.MaybeTruthy
	}
	return test(a, k, isObject(target), name)
}

func declaredMethod(k codex.Class, method string) (codex.Lookup, bool) {
	look, ok := k.Method(method)
	return look, ok && look.Member().Origin() == codex.Declared
}

func (a *Analyzer) hasMethod(k codex.Class, object bool, method string) types.Truth {
	look, ok := declaredMethod(k, method)
	switch {
	case ok && (object || look.Visibility() != symbols.Private || strings.EqualFold(look.Declaring().Name(), k.Name())):
		return types.AlwaysTruthy
	case !ok && final(k.Decl()):
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) callsMethod(k codex.Class, _ bool, method string) types.Truth {
	look, ok := declaredMethod(k, method)
	if ok && look.Visibility() == symbols.Public {
		return types.AlwaysTruthy
	}
	if _, magic := declaredMethod(k, token.TextCall); magic {
		return types.AlwaysTruthy
	}
	switch {
	case ok && a.vantage() != vantageOutside, !final(k.Decl()):
		return types.MaybeTruthy
	}
	return types.AlwaysFalsy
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
	kind := StaticCall
	if isObject(receiver) {
		kind = MethodCall
	}
	tagged := a.trustsTags(kind, k)
	if look, ok := k.Method(method); ok && (tagged || look.Member().Origin() == codex.Declared) {
		return response{trinaryYes, look.Member().Flags()&symbols.Static != 0}
	}
	if _, ok := a.extensionMethod(accessOf(k, receiver, method)); ok || tagged && a.mixesInMethod(k, receiver, method) {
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
