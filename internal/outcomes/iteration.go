package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

var comparisons = map[token.Kind]Comparison{
	token.LessThan:         Less,
	token.IsSmallerOrEqual: AtMost,
	token.GreaterThan:      Greater,
	token.IsGreaterOrEqual: AtLeast,
	token.IsEqual:          Equal,
	token.IsNotEqual:       NotEqual,
	token.IsIdentical:      Identical,
	token.IsNotIdentical:   NotIdentical,
}

const (
	typeUnion      = "|"
	nonEmptyPrefix = "non-empty "
)

var nonEmptyKinds = map[types.Kind]bool{types.KindArray: true, types.KindList: true, types.KindShape: true}

func nonEmpty(t types.Type) bool {
	found := atoms(t)
	if len(found) == 0 {
		return false
	}
	for _, atom := range found {
		if !nonEmptyKinds[atom.Kind()] || !atom.NonEmpty() {
			return false
		}
	}
	return true
}

func (f *file) iteration(loop ast.Stmt) Iteration {
	if foreach, isForeach := ast.As[ast.Foreach](loop); isForeach {
		return f.foreachIteration(foreach)
	}
	first, entered := f.firstCheck(ast.Narrow[ast.For](loop))
	if !entered {
		return MaybeSkipped{}
	}
	return Entered{First: first}
}

func (f *file) foreachIteration(foreach ast.Foreach) Iteration {
	subject := foreach.Subject()
	typed := f.result.TypeOf(subject.ID())
	if typed.IsNil() {
		return MaybeEmpty{}
	}
	if f.promises[subject.ID()].rows && f.iterates(subject) {
		return NonEmpty{Type: nonEmptyPrefix + display(typed)}
	}
	if filled, proven := f.filledArray(subject); proven {
		return NonEmpty{Type: filled}
	}
	if returned, resolved := f.returnTypes(subject); resolved && f.trusted(subject, missedLookup) {
		return MaybeEmpty{Type: returned.possiblyEmpty(), Typed: true}
	}
	return MaybeEmpty{Type: returnTypes{types: []types.Type{typed}}.possiblyEmpty(), Typed: true}
}

func (f *file) filledArray(e ast.Expr) (string, bool) {
	if fed := f.fed(e); nonEmpty(fed) {
		return display(fed), true
	}
	typed := f.result.TypeOf(e.ID())
	if !f.trusted(e, missedLookup) && !f.testedArray(e) && (!nonEmpty(typed) || !f.guardedEntry(e)) {
		return "", false
	}
	if nonEmpty(typed) {
		return display(typed), true
	}
	if returned, resolved := f.returnTypes(e); resolved && returned.nonEmpty {
		return returned.String(), true
	}
	return f.assignedReturn(e)
}

func (f *file) guardedEntry(e ast.Expr) bool {
	fetch, isLookup := ast.As[ast.ArrayDimFetch](e)
	if !isLookup || !possiblyEmptyArray(entryType(f.result.TypeOf(fetch.Array().ID()))) {
		return false
	}
	v, found := base(fetch.Array())
	return found && !f.hidden(f.scopes[v.ID()], f.name(v), v.Span().Start)
}

func entryType(array types.Type) types.Type {
	if array.NumAtoms() != 1 || array.Kind() != types.KindArray && array.Kind() != types.KindList {
		return types.Type{}
	}
	return array.Value()
}

func possiblyEmptyArray(t types.Type) bool {
	possibly := false
	for _, atom := range atoms(t) {
		switch {
		case atom.Kind() == types.KindMixed:
			possibly = true
		case !nonEmptyKinds[atom.Kind()]:
		case atom.NonEmpty():
			return false
		default:
			possibly = true
		}
	}
	return possibly
}

func display(t types.Type) string {
	if !t.Benevolent() {
		return t.String()
	}
	arena := types.NewArena()
	plain := make([]types.Type, 0, t.NumAtoms())
	for atom := range t.Atoms() {
		plain = append(plain, arena.Import(atom))
	}
	return arena.Union(plain...).String()
}

type returnTypes struct {
	types    []types.Type
	nonEmpty bool
	known    bool
}

func (r returnTypes) String() string {
	names := make([]string, len(r.types))
	for i, returned := range r.types {
		names[i] = display(returned)
	}
	return strings.Join(slices.Compact(slices.Sorted(slices.Values(names))), typeUnion)
}

func (r returnTypes) possiblyEmpty() string {
	if slices.ContainsFunc(r.types, func(t types.Type) bool {
		return slices.ContainsFunc(atoms(t), func(atom types.Type) bool { return !atom.NonEmpty() })
	}) {
		return r.String()
	}
	loosened := make([]types.Type, len(r.types))
	for i, returned := range r.types {
		loosened[i] = withoutSize(returned)
	}
	return returnTypes{types: loosened}.String()
}

func withoutSize(sized types.Type) types.Type {
	arena := types.NewArena()
	var sizeless []types.Type
	for _, atom := range atoms(sized) {
		if !nonEmptyKinds[atom.Kind()] {
			sizeless = append(sizeless, arena.String(0))
			continue
		}
		var keys, values []types.Type
		hold := func(key, value types.Type) {
			if !key.IsNil() {
				keys = append(keys, arena.Import(key))
			}
			if !value.IsNil() {
				values = append(values, arena.Import(value))
			}
		}
		hold(atom.Key(), atom.Value())
		if atom.Kind() == types.KindShape {
			for item := range atom.Elems() {
				hold(item.Key(), item.Value())
			}
		}
		if atom.IsList() {
			sizeless = append(sizeless, arena.List(arena.Union(values...), types.MaybeEmpty))
			continue
		}
		sizeless = append(sizeless, arena.Array(arena.Union(keys...), arena.Union(values...), types.MaybeEmpty))
	}
	return arena.Union(sizeless...)
}

func (f *file) implementations(call ast.Expr) []codex.Member {
	users := f.traitUsers(call)
	called := f.callees(call.Node())
	if !called.resolved || called.sealed && len(users) == 0 {
		return called.members
	}
	receiver, method := f.accessed(call.Node())
	if len(users) == 0 {
		if call.Kind() != ast.KindMethodCall {
			return nil
		}
		users, _ = f.objectClasses(receiver)
	}
	hierarchy := f.x.Hierarchy()
	var found []codex.Member
	for _, class := range users {
		for _, runtime := range hierarchy.Runtimes(class) {
			declared, exists := hierarchy.Lookup(target.Method, runtime, method.Span().Text(f.source.Src))
			if !exists {
				return nil
			}
			if !hierarchy.Interface(declared.Declaring().Name()) && declared.Member().Flags()&symbols.Abstract == 0 {
				found = append(found, declared.Member())
			}
		}
	}
	return found
}

func (f *file) returnTypes(call ast.Expr) (returnTypes, bool) {
	switch call.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
	default:
		return returnTypes{}, false
	}
	known, asked := f.returns[call.ID()]
	if !asked {
		f.returns[call.ID()] = returnTypes{}
		known = f.returnedBy(f.implementations(call))
		f.returns[call.ID()] = known
	}
	return known, len(known.types) > 0
}

func (f *file) returnedBy(members []codex.Member) returnTypes {
	returned := returnTypes{nonEmpty: true, known: true}
	for _, member := range members {
		if !f.project(member) || !kindsOnly(member.Native(), nonEmptyKinds) {
			return returnTypes{}
		}
		declaring, indexed := f.declaring(member)
		if !indexed {
			return returnTypes{}
		}
		found, typed := declaring.returnsIn(member)
		if !typed {
			return returnTypes{}
		}
		returned.types = append(returned.types, found.types...)
		returned.nonEmpty = returned.nonEmpty && found.nonEmpty
		returned.known = returned.known && found.known
	}
	return returned
}

func (f *file) returnsIn(member codex.Member) (returnTypes, bool) {
	s, found := f.bodyOf(member)
	if !found || len(s.returns) == 0 {
		return returnTypes{}, false
	}
	returned := returnTypes{types: make([]types.Type, 0, len(s.returns)), nonEmpty: true, known: true}
	for _, value := range s.returns {
		typed := f.result.TypeOf(value.ID())
		if typed.IsNil() {
			return returnTypes{}, false
		}
		_, filled := f.filledArray(value)
		returned.types = append(returned.types, typed)
		returned.nonEmpty = returned.nonEmpty && filled
		returned.known = returned.known && f.known(value)
	}
	return returned, true
}

func (f *file) variableName(e ast.Expr) (string, bool) {
	variable, isVariable := ast.As[ast.Variable](e)
	if !isVariable {
		return "", false
	}
	return ast.VariableName(f.source.Src, variable), true
}

func constant(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindClassConstFetch, ast.KindConstFetch:
		return true
	case ast.KindUnary:
		return constant(ast.Narrow[ast.Unary](e).Operand())
	}
	return false
}

func (f *file) initial(loop ast.For, name string) (ast.Expr, bool) {
	inits := loop.Init()
	for i := inits.Len() - 1; i >= 0; i-- {
		assign, isAssign := ast.As[ast.Assign](inits.At(i))
		if !isAssign || assign.Op() != token.Equals || assign.ByRef() {
			return ast.Expr{}, false
		}
		assigned, isVariable := f.variableName(assign.Target())
		if !isVariable {
			return ast.Expr{}, false
		}
		if assigned != name {
			continue
		}
		if !constant(assign.Value()) {
			return ast.Expr{}, false
		}
		return assign.Value(), true
	}
	return ast.Expr{}, false
}

func integerBounds(t types.Type) (types.Range, bool) {
	found := atoms(t)
	if len(found) == 0 {
		return types.Range{}, false
	}
	var joined types.Range
	for i, atom := range found {
		if atom.Kind() != types.KindInt && atom.Kind() != types.KindIntLit {
			return types.Range{}, false
		}
		r := atom.Range()
		if i == 0 {
			joined = r
			continue
		}
		joined.HasMin = joined.HasMin && r.HasMin
		joined.Min = min(joined.Min, r.Min)
		joined.HasMax = joined.HasMax && r.HasMax
		joined.Max = max(joined.Max, r.Max)
	}
	return joined, true
}

func holds(comparison Comparison, start int64, bound types.Range) (int64, bool) {
	switch comparison {
	case Less:
		return bound.Min, bound.HasMin && start < bound.Min
	case AtMost:
		return bound.Min, bound.HasMin && start <= bound.Min
	case Greater:
		return bound.Max, bound.HasMax && start > bound.Max
	case AtLeast:
		return bound.Max, bound.HasMax && start >= bound.Max
	case Equal, Identical:
		return bound.Min, bound.HasMin && bound.HasMax && bound.Min == bound.Max && start == bound.Min
	}
	return bound.Min, bound.HasMin && bound.HasMax && (start < bound.Min || start > bound.Max)
}

func (f *file) firstCheck(loop ast.For) (Check, bool) {
	conditions := loop.Cond()
	if conditions.Len() != 1 {
		return Check{}, false
	}
	binary, isBinary := ast.As[ast.Binary](conditions.At(0))
	if !isBinary {
		return Check{}, false
	}
	comparison, compares := comparisons[binary.Op()]
	if !compares {
		return Check{}, false
	}
	left, leftCounter := f.variableName(binary.Left())
	right, rightCounter := f.variableName(binary.Right())
	if leftCounter == rightCounter {
		return Check{}, false
	}
	name, bound, asked := left, binary.Right(), comparison
	if rightCounter {
		name, bound, asked = right, binary.Left(), comparison.flip()
	}
	if !f.trusted(bound, missedLookup) {
		return Check{}, false
	}
	start, initialised := f.initial(loop, name)
	if !initialised {
		return Check{}, false
	}
	startType := f.result.TypeOf(start.ID())
	if startType.IsNil() || startType.Kind() != types.KindIntLit {
		return Check{}, false
	}
	bounds, integer := integerBounds(f.result.TypeOf(bound.ID()))
	if !integer {
		return Check{}, false
	}
	reached, always := holds(asked, startType.IntValue(), bounds)
	if !always {
		return Check{}, false
	}
	if rightCounter {
		return Check{Left: reached, Comparison: comparison, Right: startType.IntValue()}, true
	}
	return Check{Left: startType.IntValue(), Comparison: comparison, Right: reached}, true
}
