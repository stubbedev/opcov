package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const (
	filterCallback   = "FILTER_CALLBACK"
	filterFilterKey  = "filter"
	filterOptionsKey = "options"
	itemsFiltered    = -1
)

type filterPlaces struct{ filter, options int }

var filterCalls = map[string]filterPlaces{
	functionFilterVar:        {secondArg, thirdArg},
	functionFilterInput:      {thirdArg, fourthArg},
	functionFilterVarArray:   {itemsFiltered, secondArg},
	functionFilterInputArray: {itemsFiltered, secondArg},
}

func (a *Analyzer) filtersPurely(m codex.Member, args []argument) bool {
	at, ok := filterCalls[m.Name()]
	if !ok || !a.cb.Builtin(m.File()) {
		return true
	}
	if spreads(args) {
		return false
	}
	var buf [boundBuffer]int
	bound, ok := boundArguments(buf[:0], m, args)
	c := boundCall{Call{args: args}, bound}
	options, given := c.boundAt(at.options)
	if !ok || !given {
		return ok
	}
	if at.filter == itemsFiltered {
		return a.allOf(args[options].typ, a.filtersItemsPurely)
	}
	filter, given := c.boundAt(at.filter)
	return !given || a.allOf(args[options].typ, func(options types.Type) bool { return a.filterCallsPurely(args[filter].typ, options) })
}

func (a *Analyzer) filtersItemsPurely(definition types.Type) bool {
	if !types.IsSealedShape(definition) {
		return isInt(definition)
	}
	for item := range definition.Elems() {
		if isUnknown(item.Value()) || !a.allOf(item.Value(), func(options types.Type) bool {
			filter, _ := a.shapeItem(options, a.arena.StringLit(filterFilterKey))
			return a.filterCallsPurely(filter, options)
		}) {
			return false
		}
	}
	return true
}

func (a *Analyzer) filterCallsPurely(filter, options types.Type) bool {
	if isInt(options) || a.allOf(filter, a.filtersWithoutCallback) {
		return true
	}
	callback, given := a.shapeItem(options, a.arena.StringLit(filterOptionsKey))
	return types.IsSealedShape(options) && (!given || !isUnknown(callback) && a.allOf(callback, a.pureCallback))
}

func (a *Analyzer) filtersWithoutCallback(filter types.Type) bool {
	calls, ok := a.intConstant(filterCallback)
	return ok && filter.Kind() == types.KindIntLit && filter.IntValue() != calls
}
