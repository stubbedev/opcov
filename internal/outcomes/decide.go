package outcomes

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const valueSeparator = "::"

var nonNullKinds = map[types.Kind]bool{
	types.KindBool: true, types.KindTrue: true, types.KindFalse: true, types.KindInt: true, types.KindIntLit: true,
	types.KindFloat: true, types.KindFloatLit: true, types.KindString: true, types.KindStringLit: true,
	types.KindClassString: true, types.KindClassStringLit: true, types.KindScalar: true, types.KindNumeric: true,
	types.KindArrayKey: true, types.KindResource: true, types.KindObject: true, types.KindObjectShape: true,
	types.KindNamed: true, types.KindEnumCase: true, types.KindIntersection: true, types.KindArray: true,
	types.KindList: true, types.KindShape: true, types.KindIterable: true, types.KindCallable: true,
}

func atoms(t types.Type) []types.Type {
	var found []types.Type
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindNever {
			found = append(found, atom)
		}
	}
	return found
}

func nullness(t types.Type) (Always, bool) {
	found := atoms(t)
	if len(found) == 0 {
		return 0, false
	}
	nulls := 0
	for _, atom := range found {
		switch {
		case atom.Kind() == types.KindNull:
			nulls++
		case atom.Kind() == types.KindMixed && atom.Mixed() == types.MixedNonNull, atom.Kind() == types.KindMixed && atom.Mixed() == types.MixedTruthy:
		case !nonNullKinds[atom.Kind()]:
			return 0, false
		}
	}
	switch nulls {
	case 0:
		return NonNull, true
	case len(found):
		return Null, true
	}
	return 0, false
}

func truthiness(t types.Type) (Always, bool) {
	if len(atoms(t)) == 0 {
		return 0, false
	}
	switch types.Truthiness(t) {
	case types.AlwaysTruthy:
		return Truthy, true
	case types.AlwaysFalsy:
		return Falsy, true
	}
	return 0, false
}

func (f *file) decide(test Test, operand ast.Expr) (Always, string, bool) {
	if !f.trusted(operand, everyDoubt&^converted) {
		return 0, "", false
	}
	typed := f.result.TypeOf(operand.ID())
	if typed.IsNil() {
		return 0, "", false
	}
	if !test.asksNull() {
		always, decided := truthiness(typed)
		return always, display(typed), decided
	}
	always, decided := nullness(typed)
	if !decided || always == NonNull && f.mayBeUnset(operand) {
		return 0, "", false
	}
	return always, display(typed), true
}

func (f *file) enumCases(class string) ([]string, bool) {
	found, exists := f.x.Codebase().Class(class)
	if !exists || found.Decl().Kind() != symbols.Enum {
		return nil, false
	}
	var cases []string
	for member := range found.Members() {
		if member.Member().Kind() == symbols.Case {
			cases = append(cases, enumValue(found.Name(), member.Name()))
		}
	}
	return cases, true
}

func enumValue(class, name string) string {
	return strings.ToLower(class) + valueSeparator + name
}

func singleton(atom types.Type) (string, bool) {
	switch atom.Kind() {
	case types.KindNull, types.KindTrue, types.KindFalse, types.KindIntLit, types.KindStringLit:
		return atom.String(), true
	case types.KindEnumCase:
		return enumValue(atom.Class(), atom.Name()), true
	}
	return "", false
}

func (f *file) values(t types.Type) (map[string]bool, bool) {
	found := atoms(t)
	if len(found) == 0 {
		return nil, false
	}
	values := map[string]bool{}
	for _, atom := range found {
		if value, single := singleton(atom); single {
			values[value] = true
			continue
		}
		switch atom.Kind() {
		case types.KindBool:
			values[f.arena.True().String()] = true
			values[f.arena.False().String()] = true
		case types.KindNamed:
			cases, enum := f.enumCases(atom.Class())
			if !enum {
				return nil, false
			}
			for _, value := range cases {
				values[value] = true
			}
		default:
			return nil, false
		}
	}
	return values, true
}

func (f *file) exhaustive(match ast.Match) (string, bool) {
	subject := match.Subject()
	if !f.trusted(subject, everyDoubt) {
		return "", false
	}
	typed := f.result.TypeOf(subject.ID())
	values, finite := f.values(typed)
	if !finite {
		return "", false
	}
	for _, arm := range match.Arms().All() {
		for _, condition := range arm.Conds().All() {
			if !f.trusted(condition, everyDoubt) {
				continue
			}
			armTyped := f.result.TypeOf(condition.ID())
			if armTyped.IsNil() || armTyped.NumAtoms() != 1 {
				continue
			}
			if value, single := singleton(armTyped.Atom(0)); single {
				delete(values, value)
			}
		}
	}
	return display(typed), len(values) == 0
}

func (f *file) neverEnding(block ast.Block) (string, bool) {
	statements := block.Stmts()
	if statements.Len() == 0 {
		return "", false
	}
	last, isExpression := ast.As[ast.ExprStmt](statements.At(statements.Len() - 1))
	if !isExpression || !f.trusted(last.Expr(), everyDoubt) {
		return "", false
	}
	typed := f.result.TypeOf(last.Expr().ID())
	if typed.IsNil() || typed.Kind() != types.KindNever {
		return "", false
	}
	return display(typed), true
}
