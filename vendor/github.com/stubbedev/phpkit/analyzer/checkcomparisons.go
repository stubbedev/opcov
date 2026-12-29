package analyzer

import (
	"fmt"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgUnprovenComparison = "nothing shows that %s can compare %s with %s"

// comparedValues gives the values a builtin compares loosely with each other.
type comparedValues func(c boundCall) (l, r types.Type, ok bool)

var comparedValuesOf = map[string]comparedValues{
	functionSort:        valuesSortedBy(sortRegular),
	functionRsort:       valuesSortedBy(sortRegular),
	functionAsort:       valuesSortedBy(sortRegular),
	functionArsort:      valuesSortedBy(sortRegular),
	functionArrayUnique: valuesSortedBy(sortString),
	functionMin:         rankedValues,
	functionMax:         rankedValues,
	functionInArray:     searchedValues(0, 1),
	functionArraySearch: searchedValues(0, 1),
	functionArrayKeys:   searchedValues(arrayKeysNeedle, 0),
}

type comparisonChecking struct{}

func (comparisonChecking) Callees() []Callee { return calleesOf(comparedValuesOf) }

func (comparisonChecking) CheckCall(c Call) {
	a := c.from
	if !a.reports(codes(UnprovenOperand)) {
		return
	}
	call, ok := c.bind()
	if !ok {
		return
	}
	defer call.release()
	l, r, ok := comparedValuesOf[c.Callee.Name](call)
	if !ok {
		return
	}
	a.comparedRuns(l, r, c.at)
	if a.comparisonConverts(l, r) {
		c.report(UnprovenOperand, WholeCall, false, fmt.Sprintf(msgUnprovenComparison, c.Callee.Name, l.Describe(), r.Describe()))
	}
}

// provenComparison reports operands of an operator that are not known to
// compare without a warning.
func (a *Analyzer) provenComparison(op token.Kind, l, r types.Type, at ast.Span) {
	if a.reports(codes(UnprovenOperand)) && a.comparisonConverts(l, r) {
		a.breach(UnprovenOperand, at, msgUnprovenComparison, op.Text(), l, r)
	}
}

// comparisonConverts reports whether comparing the values can turn an object
// into a number, which PHP warns about. Arrays are compared item by item.
func (a *Analyzer) comparisonConverts(l, r types.Type) bool {
	l, r = a.unbound(l), a.unbound(r)
	if a.convertsObject(l, r) || a.convertsObject(r, l) {
		return true
	}
	left, right := a.filter(l, isArray), a.filter(r, isArray)
	if left.Kind() == types.KindNever || right.Kind() == types.KindNever || a.itemsAtMost(left, 0) || a.itemsAtMost(right, 0) {
		return false
	}
	_, left = a.keyValue(left)
	_, right = a.keyValue(right)
	return a.comparisonConverts(left, right)
}

func (a *Analyzer) convertsObject(objects, numbers types.Type) bool {
	return a.canBe(numbers, overlapsNumber) && a.canBe(objects, func(atom types.Type) bool {
		if atom.Kind() == types.KindNamed && a.convertsToNumber(atom.Class()) || a.isEnum(atom) || a.numberObjectCompares(atom, numbers) {
			return false
		}
		return isObject(atom) || atom.Kind() == types.KindCallable
	})
}

func (a *Analyzer) canBe(t types.Type, kind func(types.Type) bool) bool {
	return t.IsNil() || a.anyOf(t, func(atom types.Type) bool { return isUnknown(atom) || kind(atom) })
}

func (c boundCall) comparedItems() (l, r types.Type, ok bool) {
	array, ok := c.typeAt(0)
	if !ok || c.from.itemsAtMost(array.typ, 1) {
		return types.Type{}, types.Type{}, false
	}
	_, value := c.from.keyValue(array.typ)
	return value, value, true
}

func valuesSortedBy(defaultFlags int64) comparedValues {
	return func(c boundCall) (l, r types.Type, ok bool) {
		flags := c.Arena.IntLit(defaultFlags)
		if given, ok := c.typeAt(sortFlagsArgument); ok {
			flags = given.typ
		}
		if c.from.allOf(flags, sortsConverted) {
			return types.Type{}, types.Type{}, false
		}
		return c.comparedItems()
	}
}

// sortsConverted reports whether a flag makes PHP convert values before it
// compares them. It takes flags it does not know for SORT_REGULAR.
func sortsConverted(flag types.Type) bool {
	if flag.Kind() != types.KindIntLit {
		return false
	}
	kind := flag.IntValue() &^ sortFlagCase
	return kind == sortNumeric || slices.Contains(stringSorts[:], kind)
}

func rankedValues(c boundCall) (l, r types.Type, ok bool) {
	if len(c.Args) == 1 {
		return c.comparedItems()
	}
	all := c.Arena.Union(c.Args...)
	return all, all, true
}

func searchedValues(needle, haystack int) comparedValues {
	return func(c boundCall) (l, r types.Type, ok bool) {
		sought, given := c.typeAt(needle)
		array, searched := c.typeAt(haystack)
		strict, stated := c.typeAt(strictArgument)
		if !given || !searched || stated && strict.typ.Kind() == types.KindTrue {
			return types.Type{}, types.Type{}, false
		}
		_, value := c.from.keyValue(array.typ)
		return sought.typ, value, true
	}
}
