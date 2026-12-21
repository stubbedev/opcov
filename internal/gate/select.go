package gate

import (
	"cmp"
	"slices"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/syntax"
)

func comparePositions(a, b syntax.Position) int {
	return cmp.Or(cfg.CompareLines(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
}

func innermost(functions []syntax.FunctionSource, admits func(int, *syntax.FunctionSource) bool) (int, bool) {
	best := -1
	for index := range functions {
		function := &functions[index]
		if !admits(index, function) {
			continue
		}
		if best < 0 {
			best = index
			continue
		}
		span, current := function.Span(), functions[best].Span()
		if order := comparePositions(span.Start, current.Start); order > 0 || (order == 0 && comparePositions(span.End, current.End) < 0) {
			best = index
		}
	}
	return best, best >= 0
}

func lineWithin(first, line, last uint32) bool {
	return first <= line && line <= last
}

func ownerOfLine(functions []syntax.FunctionSource, line uint32) (int, bool) {
	return innermost(functions, func(_ int, function *syntax.FunctionSource) bool {
		span := function.Span()
		return lineWithin(span.Start.Line.Get(), line, span.End.Line.Get())
	})
}

func ownerOfGap(functions []syntax.FunctionSource, before uint32) (int, bool) {
	return innermost(functions, func(_ int, function *syntax.FunctionSource) bool {
		span := function.Span()
		return span.Start.Line.Get() < before && before <= span.End.Line.Get()
	})
}

func attributeOnly(function *syntax.FunctionSource, line uint32) bool {
	return line < function.Declaration().Get()
}

func selectedLine(functions []syntax.FunctionSource, line uint32) (int, bool) {
	index, owned := ownerOfLine(functions, line)
	return index, owned && !attributeOnly(&functions[index], line)
}

func selectedGap(functions []syntax.FunctionSource, deletion changes.Deletion) (int, bool) {
	index, owned := ownerOfGap(functions, deletion.Before)
	if !owned {
		return 0, false
	}
	function := &functions[index]
	insideAttributes := deletion.AttributeOnly && deletion.Before <= function.Declaration().Get()
	return index, !insideAttributes && !attributeOnly(function, deletion.Before)
}

func encloses(outer, inner syntax.Span) bool {
	return comparePositions(outer.Start, inner.Start) <= 0 && comparePositions(inner.End, outer.End) <= 0
}

func parentOf(functions []syntax.FunctionSource, child int) (int, bool) {
	span := functions[child].Span()
	return innermost(functions, func(index int, outer *syntax.FunctionSource) bool {
		return index != child && encloses(outer.Span(), span)
	})
}

func nested(key cfg.FunctionKey) bool {
	_, closure := key.(cfg.ClosureKey)
	return closure
}

func directlyChanged(functions []syntax.FunctionSource, change changes.File) map[int]bool {
	selected := map[int]bool{}
	if change.Whole {
		for index := range functions {
			selected[index] = true
		}
		return selected
	}
	for _, changed := range change.Ranges {
		for line := uint64(changed.First); line <= uint64(changed.Last); line++ {
			if index, found := selectedLine(functions, uint32(line)); found {
				selected[index] = true
			}
		}
	}
	for _, deletion := range change.Deletions {
		if index, found := selectedGap(functions, deletion); found {
			selected[index] = true
		}
	}
	return selected
}

func changedFunctions(functions []syntax.FunctionSource, changed []changes.File) []int {
	selected := map[int]bool{}
	for _, change := range changed {
		for index := range directlyChanged(functions, change) {
			selected[index] = true
		}
	}
	for index := range functions {
		current := index
		for nested(functions[current].Key()) {
			parent, found := parentOf(functions, current)
			if !found {
				break
			}
			if selected[parent] {
				selected[index] = true
				break
			}
			current = parent
		}
	}
	indexes := make([]int, 0, len(selected))
	for index := range selected {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	return indexes
}
