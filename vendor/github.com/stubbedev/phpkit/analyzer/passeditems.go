package analyzer

import (
	"math"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
)

type argumentRun struct {
	first, end int
	part       bool
}

var (
	itemsPassedOn = map[string]argumentRun{
		functionArrayReverse:      {end: 1},
		functionArrayValues:       {end: 1},
		functionArraySlice:        {end: 1, part: true},
		functionArrayFilter:       {end: 1, part: true},
		functionArrayUnique:       {end: 1, part: true},
		functionArrayPad:          {end: 1},
		functionArrayDiffKey:      {end: 1, part: true},
		functionArrayIntersectKey: {end: 1, part: true},
		functionArrayCombine:      {first: 1, end: 2},
		functionArrayMerge:        {end: math.MaxInt},
		functionArrayReplace:      {end: math.MaxInt},
	}
	itemRepeated = map[string]int{
		functionArrayFill:     2,
		functionArrayFillKeys: 1,
		functionArrayPad:      2,
	}
	itemTakenOut = map[string]bool{
		functionArrayPop:   true,
		functionArrayShift: true,
		functionReset:      true,
		functionEnd:        true,
		functionCurrent:    true,
	}
)

// itemsHandedOn gives the arguments of which a function gives items, from the first to the end.
func itemsHandedOn(name string, args int) (first, end int) {
	if itemTakenOut[name] {
		return 0, min(1, args)
	}
	run := itemsPassedOn[name]
	return run.first, min(run.end, args)
}

func (a *Analyzer) handsOnPart(value ast.Expr) bool {
	return value.Kind() == ast.KindTernary || value.Kind() == ast.KindBinary ||
		a.passesThrough(value, a.handsOnPart, func(name string, args ast.Nodes[ast.Arg]) bool { return itemsPassedOn[name].part && args.Len() > 1 })
}

func (a *Analyzer) selects(value ast.Expr, s *scope) bool {
	within := func(value ast.Expr) bool { return a.selects(value, s) }
	return a.passesThrough(value, within, func(name string, args ast.Nodes[ast.Arg]) bool {
		if name != functionArrayFilter || args.Len() <= iterationCallArg {
			return false
		}
		callback, ok := a.lambdasGiven[a.lambdaKey(a.held(args.At(iterationCallArg).Value(), s).ID())]
		return !ok || callback.any()&spends == 0
	})
}

func (a *Analyzer) passesThrough(value ast.Expr, within func(ast.Expr) bool, matches func(name string, args ast.Nodes[ast.Arg]) bool) bool {
	name, args, ok := a.calledFunction(value)
	if !ok {
		return false
	}
	run := itemsPassedOn[name]
	if matches(name, args.Args()) {
		return true
	}
	for i := run.first; i < min(run.end, args.Args().Len()); i++ {
		if within(args.Args().At(i).Value()) {
			return true
		}
	}
	return false
}

func (a *Analyzer) appendPassedOn(keys []string, call ast.Call, depth int, s *scope) []string {
	name, args, ok := a.calledFunction(call.Expr())
	if !ok {
		return keys
	}
	if depth > 0 {
		run := itemsPassedOn[name]
		for i := run.first; i < min(run.end, args.Args().Len()); i++ {
			keys = a.appendHolders(keys, args.Args().At(i).Value(), depth, s)
		}
		if at, repeated := itemRepeated[name]; repeated && at < args.Args().Len() {
			item := args.Args().At(at).Value()
			keys = a.appendHolders(keys, item, a.depthOf(item, depth-1, s), s)
		}
		return keys
	}
	if itemTakenOut[name] && args.Args().Len() > 0 && args.Args().At(0).Value().Span() == a.taken.from {
		return append(keys, a.taken.holders...)
	}
	return keys
}

type takenItem struct {
	from    ast.Span
	holders []string
}

func (a *Analyzer) itemTakenFrom(array argument, s *scope) {
	a.taken.from, a.taken.holders = array.span, a.taken.holders[:0]
	of, ok := a.valueHolder(array.value)
	if !ok {
		return
	}
	var buf [aliasBuffer]string
	a.itemsReplaced(of, s)
	item := itemsAt(of, 1)
	for _, key := range s.appendSharing(buf[:0], item) {
		if !mayHoldOne(key, item) {
			a.taken.holders = append(a.taken.holders, key)
		}
	}
}

func (a *Analyzer) repeatsValue(value ast.Expr) bool {
	name, _, ok := a.calledFunction(value)
	_, repeated := itemRepeated[name]
	return ok && repeated
}

func (a *Analyzer) itemsMoved(d declared, args []argument, s *scope) {
	if d.kind != FunctionCall || !d.ok || len(args) == 0 {
		return
	}
	if itemTakenOut[d.member.Name()] {
		a.itemTakenFrom(args[0], s)
	}
	if array, ok := a.valueHolder(args[0].value); ok && d.member.Name() == functionArraySplice {
		a.itemsReplaced(array, s)
	}
	first := d.member.Name() == functionArrayUnshift
	if !first && d.member.Name() != functionArrayPush {
		return
	}
	to, ok := a.valueHolder(args[0].value)
	if !ok {
		return
	}
	known := !spreads(args)
	if first {
		s.shiftItems(to, len(args)-1, known)
	}
	for at, arg := range args[1:] {
		if arg.unpack || !a.anyOf(arg.typ, a.followedValue) {
			continue
		}
		item := everyItem
		if first && known {
			item = strconv.Itoa(at)
		}
		_, depth := a.handleable(arg.typ)
		a.valueKept(s.arena.Text(to, dimOpen, item, dimClose), arg.value, depth, s)
	}
}

func (a *Analyzer) keepsItems(function string) bool {
	return function == functionArrayPush || function == functionArrayUnshift && a.followsValues()
}

func (a *Analyzer) loopAround() (exit, bool) {
	for _, e := range slices.Backward(a.exits[a.fn.exits:]) {
		if e.loop {
			return e, true
		}
	}
	return exit{}, false
}

func (a *Analyzer) loopLeft(loop ast.Stmt, s *scope) {
	if !a.followsValues() || !s.vars.any(markedVariable, func(v *variable) bool { return isValueStateKey(v.name) }) {
		return
	}
	var written []string
	around, inner := a.loopAround()
	if around.once {
		return
	}
	if inner {
		ast.Walk(loop.Node(), func(n ast.Node) bool {
			codex.WriteTargets(n, func(target ast.Expr) {
				if v, ok := ast.As[ast.Variable](target); ok {
					written = append(written, ast.VariableName(a.src.Text, v))
				}
			})
			return true
		})
	}
	before := a.clone(s)
	defer a.release(before)
	for _, v := range before.vars.of(markedVariable) {
		if state, key, ok := valueState(v.name); ok {
			if every := s.throughout(key, func(item string) (string, bool) {
				return everyItem, isSomeItem(item) && (!inner || readsVariable(item, written))
			}); every != key {
				s.enterState(state.key, every)
			}
		}
	}
}
