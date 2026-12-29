package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/internal/zendsort"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	changedRange  = "gives another array for these arguments"
	warnedRange   = "warns of these arguments"
	changedSort   = "puts these keys in another order"
	mayChangeSort = "may put integer and text keys in another order"
)

// changedBehaviour notes a call that does something else than it did in earlier versions of PHP.
func (c boundCall) changedBehaviour(how string, since token.Version) {
	c.Report(ChangedBehaviour, WholeCall, c.Callee.Name, how, since)
}

func (c boundCall) changed(since token.Version) bool {
	return c.from.enabled.has(ChangedBehaviour) && c.from.deprecates(since)
}

// rangeChanged looks at each combination of known arguments.
func rangeChanged(c boundCall) {
	start, started := c.typeAt(firstArg)
	end, ended := c.typeAt(secondArg)
	if !started || !ended || !c.changed(token.PHP83) {
		return
	}
	step := c.from.arena.IntLit(rangeDefaultStep)
	if given, ok := c.typeAt(rangeStepAt); ok {
		step = given.typ
	}
	warns := false
	for s := range constantScalars(start.typ) {
		for e := range constantScalars(end.typ) {
			for st := range constantScalars(step) {
				if !rangeBoundAtom(s) || !rangeBoundAtom(e) || !rangeStepAtom(st) {
					continue
				}
				r := rangeArgs{start: s, end: e, step: st}
				if r.changed(c.from.arena) {
					c.changedBehaviour(changedRange, token.PHP83)
					return
				}
				warns = warns || r.warns()
			}
		}
	}
	if warns {
		c.changedBehaviour(warnedRange, token.PHP83)
	}
}

// changed tells whether PHP 8.3 changed what range() gives. A long array is not built for it.
func (r rangeArgs) changed(ar *types.Arena) bool {
	if length, ok := r.length(); ok && length > arrayCountLimit {
		return false
	}
	before, accepted := r.callBefore83(ar, nil)
	since, accepts := r.call(ar, nil)
	return accepted != accepts || !slices.Equal(before, since)
}

// warns tells whether range() ignores a part of its arguments, of which it warns since PHP 8.3.
func (r rangeArgs) warns() bool {
	start, started := rangeBoundOf(r.start)
	end, ended := rangeBoundOf(r.end)
	if !started || !ended {
		return false
	}
	if ignoresText(r.start) || ignoresText(r.end) {
		return true
	}
	character := start.input == rangeCharacter || end.input == rangeCharacter
	number := start.input < rangeCharacter || end.input < rangeCharacter
	step, ok := rangeStepOf(r.step)
	return character && (number || ok && step.fraction)
}

func ignoresText(bound types.Type) bool {
	text, ok := bound.StringValue()
	return ok && len(text) != 1 && nonNumericText(bound)
}

// keySortChanged tells of keys that PHP compares as text since 8.2, where it took the number that a
// text starts with before.
func keySortChanged(c boundCall, backwards bool) {
	array, ok := c.typeAt(firstArg)
	if !ok || !c.changed(token.PHP82) {
		return
	}
	if flags, given := c.typeAt(sortFlagsArgument); given && flags.typ.Kind() == types.KindIntLit && flags.typ.IntValue() != sortRegular {
		return
	}
	if keys, ok := literalKeys(array.typ); ok {
		if keyOrder := sortedKeys(keys, backwards, compareKeysBefore82); !slices.Equal(keyOrder, sortedKeys(keys, backwards, compareKeys)) {
			c.changedBehaviour(changedSort, token.PHP82)
		}
		return
	}
	keys, _ := c.from.keyValue(array.typ)
	if c.from.anyOf(keys, mayBeIntKey) && c.from.anyOf(keys, mayBeTextKey) {
		c.changedBehaviour(mayChangeSort, token.PHP82)
	}
}

// literalKeys gives the keys of an array in their order where all of them are known.
func literalKeys(array types.Type) ([]types.Type, bool) {
	if array.Kind() != types.KindShape || array.Unsealed() || !array.KeyOrderKnown() {
		return nil, false
	}
	var keys []types.Type
	for item := range array.Elems() {
		if item.Optional() || !isIntLit(item.Key()) && !isTextLiteral(item.Key()) {
			return nil, false
		}
		keys = append(keys, item.Key())
	}
	return keys, true
}

func sortedKeys(keys []types.Type, backwards bool, compare func(l, r types.Type) int) []int {
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	zendsort.Sort(order, func(l, r int) int {
		by := compare(keys[l], keys[r])
		if backwards {
			by = -by
		}
		return cmp.Or(by, l-r)
	})
	return order
}

func compareKeysBefore82(l, r types.Type) int {
	if isIntLit(l) == isIntLit(r) {
		return compareKeys(l, r)
	}
	first, _ := l.ScalarValue()
	second, _ := r.ScalarValue()
	return cmp.Compare(first.FloatCast(), second.FloatCast())
}

func compareKeys(l, r types.Type) int {
	if isIntLit(l) && isIntLit(r) {
		return cmp.Compare(l.IntValue(), r.IntValue())
	}
	first, numeric := scalarNumber(l)
	second, alsoNumeric := scalarNumber(r)
	if numeric && alsoNumeric {
		return cmp.Compare(first, second)
	}
	return strings.Compare(keyText(l), keyText(r))
}

func keyText(key types.Type) string {
	value, _ := key.ScalarValue()
	text, _ := value.StringCast()
	return text
}

func mayBeIntKey(key types.Type) bool {
	return isInt(key) || key.Kind() == types.KindArrayKey || isUnknown(key)
}

func mayBeTextKey(key types.Type) bool {
	flags, text := types.StringFlagsOf(key)
	return text && flags&types.Numeric == 0 || key.Kind() == types.KindArrayKey || isUnknown(key)
}
