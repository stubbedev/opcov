package analyzer

import (
	"math"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const maxCountedItems = 255

func (a *Analyzer) sizeMatched(count ast.Expr, size types.Type, s *scope) {
	if target, ok := a.counted(count); ok {
		a.refineSize(count, target, size, s)
	}
}

func (a *Analyzer) refineSize(count, target ast.Expr, size types.Type, s *scope) {
	if least, ok := intMin(size); !ok || least < 1 || a.fixedCount(target, s) {
		return
	}
	if !a.countsItems(count, target, s) || size.Kind() != types.KindIntLit || size.IntValue() > maxCountedItems {
		a.refineCounted(target, s)
		return
	}
	a.define(target, s)
	a.refine(target, s, refinement{size: int(size.IntValue())})
}

func (a *Analyzer) sizedTo(t types.Type, size int) types.Type {
	filled := a.arena.MixedArray(types.NonEmptySize)
	sized := a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindList:
			return a.arena.Shape(types.ShapeSpec{Items: a.sizedItems(atom, size), List: true, NextKey: atom.NextKey()}), true
		case atom.Kind() != types.KindShape:
			return a.check.Intersect(a.arena, atom, filled), true
		}
		required, listed := requiredItems(atom), atom.Len()
		switch {
		case required > size || !atom.Unsealed() && listed < size:
			return a.arena.Never(), true
		case atom.IsList():
			return a.arena.Shape(types.ShapeSpec{Items: a.sizedItems(atom, size), List: true, NextKey: atom.NextKey()}), true
		case !atom.Unsealed() && listed == size:
			return a.arena.Shape(atom.SpecWith(a.presentItems(atom, true))), true
		case required == size:
			return a.arena.Shape(types.ShapeSpec{Items: a.presentItems(atom, false), NextKey: atom.NextKey()}), true
		}
		return a.check.Intersect(a.arena, atom, filled), true
	})
	if sized.Kind() == types.KindNever {
		return t
	}
	return sized
}

func (a *Analyzer) sizedOtherThan(t types.Type, size int) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindShape || atom.Unsealed() || requiredItems(atom) != atom.Len()-1 {
			return atom, true
		}
		switch size {
		case atom.Len() - 1:
			return a.arena.Shape(atom.SpecWith(a.presentItems(atom, true))), true
		case atom.Len():
			return a.arena.Shape(atom.SpecWith(a.presentItems(atom, false))), true
		}
		return atom, true
	})
}

func leastCounted(op token.Kind, limit int64) int64 {
	if op == token.GreaterThan && limit < math.MaxInt64 {
		return limit + 1
	}
	return limit
}

// countsItems tells whether a call counts the items of an array, and not those within them
// or of a fallback.
func (a *Analyzer) countsItems(count, target ast.Expr, s *scope) bool {
	_, args, _ := a.calledFunction(count)
	return args.Args().Len() == 1 && target.Kind() != ast.KindBinary && a.allOf(a.quietly(target, s).typ, isArray)
}

func (a *Analyzer) refineLeast(count, target ast.Expr, least int64, s *scope) {
	if least > 1 && a.countsItems(count, target, s) {
		a.refine(target, s, refinement{leastSize: least})
	}
}

// sizedAtLeast makes the items present that a shape of so many items must have: all of them
// where it has no more, and the first ones of a list.
func (a *Analyzer) sizedAtLeast(t types.Type, least int64) types.Type {
	sized := a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindShape {
			return atom, true
		}
		listed := int64(atom.Len())
		switch {
		case !atom.Unsealed() && listed < least:
			return a.arena.Never(), true
		case !atom.IsList() && (atom.Unsealed() || listed > least):
			return atom, true
		}
		return a.arena.Shape(atom.SpecWith(a.firstPresent(atom, least))), true
	})
	if sized.Kind() == types.KindNever {
		return t
	}
	return sized
}

func (a *Analyzer) firstPresent(shape types.Type, least int64) []types.Type {
	items := make([]types.Type, 0, shape.Len())
	for item := range shape.Elems() {
		items = append(items, a.arena.ShapeItem(item.Key(), item.Value(), item.Optional() && int64(len(items)) >= least))
	}
	return items
}

func (a *Analyzer) sizedItems(list types.Type, size int) []types.Type {
	items := make([]types.Type, size)
	for i := range items {
		value := list.Value()
		if list.Kind() == types.KindShape && i < list.Len() {
			value = list.At(i).Value()
		}
		items[i] = a.arena.ShapeItem(a.arena.IntLit(int64(i)), value, false)
	}
	return items
}

func (a *Analyzer) presentItems(shape types.Type, optional bool) []types.Type {
	items := make([]types.Type, 0, shape.Len())
	for item := range shape.Elems() {
		if optional || !item.Optional() {
			items = append(items, a.arena.ShapeItem(item.Key(), item.Value(), false))
		}
	}
	return items
}
