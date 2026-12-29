package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const provenEntriesLimit = 16

type sizeChange func(args ast.Nodes[ast.Arg]) (int64, bool)

var sizeChanges = map[string]sizeChange{
	functionArrayPop:     itemTaken,
	functionArrayShift:   itemTaken,
	functionArrayPush:    itemsAdded,
	functionArrayUnshift: itemsAdded,
}

func itemTaken(ast.Nodes[ast.Arg]) (int64, bool) { return -1, true }

func itemsAdded(args ast.Nodes[ast.Arg]) (int64, bool) {
	for i := range args.Len() {
		if args.At(i).Unpack() {
			return 0, false
		}
	}
	return int64(args.Len() - 1), true
}

type arraySizeHeld struct {
	array ast.Expr
	key   string
	size  valued
}

// sizeLeft is the size an array has after a call that takes entries from it or
// adds entries to it, when the size before the call is known.
func (a *Analyzer) sizeLeft(call ast.Expr, s *scope) (arraySizeHeld, bool) {
	name, args, ok := a.calledFunction(call)
	if !ok || args.Args().Len() == 0 {
		return arraySizeHeld{}, false
	}
	change, ok := sizeChanges[name]
	if !ok {
		return arraySizeHeld{}, false
	}
	by, ok := change(args.Args())
	array := args.Args().At(0).Value()
	if !ok || !a.refinable(array) {
		return arraySizeHeld{}, false
	}
	size, ok := a.sizeOf(array, s)
	if !ok {
		return arraySizeHeld{}, false
	}
	return arraySizeHeld{array, size.name, size.each(func(held types.Type) types.Type { return a.resized(held, by) })}, true
}

func (a *Analyzer) sizeOf(array ast.Expr, s *scope) (variable, bool) {
	of := array.Span().Text(a.src.Text)
	for _, v := range s.vars.of(pathVariable) {
		if !v.typ.IsNil() && isSizeKey(v.name, of) {
			return *v, true
		}
	}
	return variable{}, false
}

// leastEntries is how many entries the known size of a list proves beyond the
// first one, which its type tells already.
func (a *Analyzer) leastEntries(array ast.Expr, held types.Type, s *scope) int {
	if held.IsNil() || !a.anyOf(held, plainList) || !a.refinable(array) {
		return 0
	}
	size, ok := a.sizeOf(array, s)
	if !ok {
		return 0
	}
	least, ok := intMin(size.typ)
	if !ok || least < 2 {
		return 0
	}
	return int(min(least, provenEntriesLimit))
}

func plainList(t types.Type) bool { return t.Kind() == types.KindList }

// holding gives the lists of a type their first entries.
func (a *Analyzer) holding(t types.Type, entries int) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !plainList(atom) {
			return atom, true
		}
		key, value := a.keyValue(atom)
		items := make([]types.Type, entries)
		for i := range items {
			items[i] = a.arena.ShapeItem(a.arena.IntLit(int64(i)), value, false)
		}
		return a.arena.Shape(types.ShapeSpec{Items: items, List: true, Unsealed: true, RestKey: key, RestValue: value}), true
	})
}

func isSizeKey(key, array string) bool {
	called, ok := strings.CutSuffix(key, string(rune(token.CharRightParen)))
	if !ok {
		return false
	}
	called, ok = strings.CutSuffix(called, array)
	if !ok {
		return false
	}
	called, ok = strings.CutSuffix(called, token.TextLeftParen)
	called = lexer.TrimLeadingSeparator(called)
	return ok && (names.SameName(names.Function, called, functionCount) || names.SameName(names.Function, called, functionSizeof))
}

func (a *Analyzer) resized(size types.Type, by int64) types.Type {
	if size.IsNil() {
		return size
	}
	counts := a.arena.IntRange(types.Range{HasMin: true})
	left := a.check.Intersect(a.arena, a.arithmetic(token.Plus, size, a.arena.IntLit(by)), counts)
	if least, ok := intMin(size); ok && least+by >= 0 {
		return left
	}
	return a.arena.Union(left, a.arena.IntLit(0))
}

func (a *Analyzer) holdSize(held arraySizeHeld, s *scope) {
	if least, ok := intMin(held.size.typ); ok && least > 0 {
		a.refineFilled(held.array, s)
	}
	s.narrowPath(held.key, held.size)
}
