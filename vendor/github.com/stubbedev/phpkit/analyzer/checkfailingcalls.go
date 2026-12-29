package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type failingChecking struct{}

var failingCallees = []Callee{{Name: functionArrayCombine}, {Name: functionArrayFill}, {Name: functionStrRepeat}}

func (failingChecking) Callees() []Callee { return failingCallees }

func (failingChecking) CheckCall(c Call) {
	c, ok := c.inParameterOrder()
	if !ok || spreads(c.args) || c.from.cb.Version() < token.PHP80 {
		return
	}
	switch c.Callee.Name {
	case functionArrayCombine:
		if len(c.Args) <= combinedValuesArg {
			return
		}
		if neverAsMany(c.Args[combinedKeysArg], c.Args[combinedValuesArg]) {
			c.reportFailing(combinedValuesArg, c.asManyItems(c.Args[combinedKeysArg]))
		}
	case functionArrayFill:
		c.reportNegative(fillCountArg)
	case functionStrRepeat:
		c.reportNegative(repeatedTimesArg)
	}
}

func (c Call) reportNegative(at int) {
	count, ok := c.arg(at)
	if ok && negativeCount(count) {
		c.reportFailing(at, listKey(c.Arena))
	}
}

func (c Call) reportFailing(at int, needs types.Type) {
	fn, ok := c.from.cb.Function(c.Callee.Name)
	if !ok {
		return
	}
	c.from.report(Issue{Code: InvalidArgument, Span: c.args[at].span, name: fn.Param(at).Name(), subject: subject{name: c.Callee.Name}, types: [2]types.Type{needs, c.Args[at]}})
}

func neverAsMany(keys, values types.Type) bool {
	for k := range keys.Atoms() {
		for v := range values.Atoms() {
			if !unequalCounts(k, v) {
				return false
			}
		}
	}
	return true
}

func (c Call) asManyItems(arrays types.Type) types.Type {
	value := c.Arena.Mixed(types.MixedAny)
	return c.Arena.Map(arrays, func(array types.Type) (types.Type, bool) {
		if !types.IsSealedShape(array) {
			return c.Arena.Array(c.Arena.ArrayKey(), value, sizeOf(itemCount(array).Min > 0)), true
		}
		items := make([]types.Type, array.Len())
		for i := range items {
			items[i] = c.Arena.ShapeItem(c.Arena.IntLit(int64(i)), value, array.At(i).Optional())
		}
		return c.Arena.Shape(types.ShapeSpec{Items: items, List: len(items) > 0}), true
	})
}

func negativeCount(count types.Type) bool {
	bounds, ok := intBounds(count)
	return ok && bounds.HasMax && bounds.Max < 0
}
