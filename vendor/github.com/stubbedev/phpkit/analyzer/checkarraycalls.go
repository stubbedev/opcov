package analyzer

import (
	"fmt"
	"slices"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgSortsEmpty       = "%s sorts %s, which is empty"
	msgSortsList        = "%s sorts %s, whose keys are already in order"
	msgSortsSingle      = "%s sorts %s, which has at most one item"
	msgFewReplacements  = "%s replaces %s with only %s"
	msgHaystackMismatch = "%s in the haystack of %s never equals the needle, which is %s"

	arrayKeysNeedle = 1
)

var arrayCallCodes = codes(SortWithoutEffect, TooFewReplacements, ImpossibleHaystackValue, ChangedBehaviour)

var arrayCallChecks = map[string]func(c boundCall){
	functionArsort:      sortKeepsKeys,
	functionAsort:       sortKeepsKeys,
	functionKrsort:      sortsKeysBackwards,
	functionNatcasesort: sortKeepsKeys,
	functionNatsort:     sortKeepsKeys,
	functionUasort:      sortKeepsKeys,
	functionUksort:      sortKeepsKeys,
	functionKsort:       sortsKeys,
	functionRsort:       sortReindexes,
	functionShuffle:     sortReindexes,
	functionSort:        sortReindexes,
	functionUsort:       sortReindexes,

	functionStrReplace:  replacesFewer,
	functionStrIReplace: replacesFewer,
	functionPregReplace: replacesFewer,
	functionPregFilter:  replacesFewer,

	functionInArray:     searches(0, 1),
	functionArraySearch: searches(0, 1),
	functionArrayKeys:   searches(arrayKeysNeedle, 0),

	functionRange: rangeChanged,
}

type arrayCallChecking struct{}

func (arrayCallChecking) Callees() []Callee { return calleesOf(arrayCallChecks) }

func (arrayCallChecking) CheckCall(c Call) {
	if !c.from.reports(arrayCallCodes) {
		return
	}
	if call, ok := c.bind(); ok {
		defer call.release()
		arrayCallChecks[c.Callee.Name](call)
	}
}

func (c boundCall) typeAt(position int) (valued, bool) {
	i, ok := c.boundAt(position)
	if !ok {
		return valued{}, false
	}
	return c.args[i].valued, true
}

func (a *Analyzer) itemsAtMost(array types.Type, most int64) bool {
	return a.allOf(array, func(atom types.Type) bool {
		count := itemCount(atom)
		return isArray(atom) && count.HasMax && count.Max <= most
	})
}

func (c boundCall) sortsNothing(idle func(array types.Type) (string, bool)) {
	array, ok := c.typeAt(0)
	if !ok {
		return
	}
	if format, ok := idle(array.typ); ok {
		_, natively := idle(array.native)
		c.report(SortWithoutEffect, WholeCall, !natively, fmt.Sprintf(format, c.Callee.Name, array.typ.Describe()))
	}
}

func sortKeepsKeys(c boundCall) { c.sortsNothing(c.alreadySorted) }

func (c boundCall) alreadySorted(array types.Type) (string, bool) {
	if c.from.itemsAtMost(array, 0) {
		return msgSortsEmpty, true
	}
	return msgSortsSingle, c.from.itemsAtMost(array, 1)
}

func sortsKeysBackwards(c boundCall) {
	sortKeepsKeys(c)
	keySortChanged(c, true)
}

func sortsKeys(c boundCall) {
	keySortChanged(c, false)
	flags, given := c.typeAt(sortFlagsArgument)
	keepsLists := !given || c.from.allOf(flags.typ, keepsListOrder)
	c.sortsNothing(func(array types.Type) (string, bool) {
		if keepsLists && c.from.allOf(array, types.Type.IsList) && !c.from.itemsAtMost(array, 0) {
			return msgSortsList, true
		}
		return c.alreadySorted(array)
	})
}

func keepsListOrder(flag types.Type) bool {
	return flag.Kind() == types.KindIntLit && (flag.IntValue() == sortRegular || flag.IntValue() == sortNumeric)
}

func sortReindexes(c boundCall) {
	c.sortsNothing(func(array types.Type) (string, bool) {
		if !c.from.allOf(array, types.Type.IsList) && !c.from.itemsAtMost(array, 0) {
			return token.TextNone, false
		}
		return c.alreadySorted(array)
	})
}

func replacesFewer(c boundCall) {
	search, searched := c.typeAt(0)
	replace, replaced := c.typeAt(1)
	if !searched || !replaced || !c.from.fewerItems(replace.typ, search.typ) {
		return
	}
	c.report(TooFewReplacements, WholeCall, !c.from.fewerItems(replace.native, search.native),
		fmt.Sprintf(msgFewReplacements, c.Callee.Name, search.typ.Describe(), replace.typ.Describe()))
}

func (a *Analyzer) fewerItems(replace, search types.Type) bool {
	least := types.Range{}
	for atom := range search.Atoms() {
		if count := itemCount(atom); isArray(atom) && (!least.HasMin || count.Min < least.Min) {
			least = count
		}
	}
	return a.allOf(search, isArray) && !a.itemsAtMost(replace, 0) && a.itemsAtMost(replace, least.Min-1)
}

func searches(needle, haystack int) func(c boundCall) {
	return func(c boundCall) {
		needle, given := c.typeAt(needle)
		haystack, searched := c.typeAt(haystack)
		if !given || !searched {
			return
		}
		strict, compares := c.typeAt(strictArgument)
		c.unmatchedItems(haystackSearch{needle: needle, haystack: haystack.typ, strict: compares && strict.typ.Kind() == types.KindTrue, loose: !compares || strict.typ.Kind() == types.KindFalse})
	}
}

type haystackSearch struct {
	needle        valued
	haystack      types.Type
	strict, loose bool
}

func (c boundCall) unmatchedItems(search haystackSearch) {
	a := c.from
	if !a.known(search.needle.typ) || !a.allOf(search.haystack, isShape) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	matches := false
	for shape := range search.haystack.Atoms() {
		for item := range shape.Elems() {
			value := a.expand(item.Value())
			if !a.neverFound(search, value) {
				matches = true
				continue
			}
			if a.allOf(value, caseLiteral) && !slices.ContainsFunc(a.typeBuf[mark:], func(t types.Type) bool { return types.Equal(t, value) }) {
				a.typeBuf = append(a.typeBuf, value)
			}
		}
	}
	if !matches && c.Callee.Name == functionInArray {
		return
	}
	for _, value := range a.typeBuf[mark:] {
		if matches && a.check.Contains(a.arena.GeneralizeLessSpecific(value), search.needle.typ) {
			continue
		}
		c.report(ImpossibleHaystackValue, WholeCall, false, fmt.Sprintf(msgHaystackMismatch, value.Describe(), c.Callee.Name, search.needle.typ.Describe()))
	}
}

func (a *Analyzer) neverFound(search haystackSearch, value types.Type) bool {
	return (search.loose || a.identical(search.needle.typ, value) == types.AlwaysFalsy) &&
		(search.strict || a.looseRelation(search.needle.typ, value) == types.AlwaysFalsy)
}
