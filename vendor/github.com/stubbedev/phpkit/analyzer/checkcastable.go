package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionArrayDiffUassoc          = "array_diff_uassoc"
	functionArrayIntersectUassoc     = "array_intersect_uassoc"
	functionPregGrep                 = "preg_grep"
	functionPregReplaceCallbackArray = "preg_replace_callback_array"
	functionSetlocale                = "setlocale"
	functionProcOpen                 = "proc_open"
	functionPcntlExec                = "pcntl_exec"

	castNameStringAndFloat = "string and float"

	sortRegular       = 0
	sortNumeric       = 1
	sortString        = 2
	sortLocaleString  = 5
	sortNatural       = 6
	sortFlagCase      = 8
	sortFlagsArgument = 1
	unboundArgument   = -1
	strtrPairsArgs    = 2
)

type castTarget uint8

const (
	castToString castTarget = iota
	castToFloat
	castToStringAndFloat
)

var castTargetNames = [...]string{
	castToString:         token.TextString,
	castToFloat:          token.TextFloat,
	castToStringAndFloat: castNameStringAndFloat,
}

type castedArgument struct {
	arg, position int
	to            castTarget
}

type boundCall struct {
	Call
	bound []int
}

type castedArguments func(c boundCall) []castedArgument

var castedArgumentsOf = map[string]castedArguments{
	functionImplode:             imploded,
	functionJoin:                imploded,
	functionArrayIntersect:      everyArgument,
	functionArrayIntersectAssoc: everyArgument,
	functionArrayDiff:           everyArgument,
	functionArrayDiffAssoc:      everyArgument,
	functionArrayCombine:        argumentsAt(0),
	functionNatcasesort:         argumentsAt(0),
	functionNatsort:             argumentsAt(0),
	functionArrayCountValues:    argumentsAt(0),
	functionArrayFillKeys:       argumentsAt(0),
	functionArrayUnique:         sortedBy(sortString),
	functionSort:                sortedBy(sortRegular),
	functionRsort:               sortedBy(sortRegular),
	functionAsort:               sortedBy(sortRegular),
	functionArsort:              sortedBy(sortRegular),
}

var moreCastedArgumentsOf = map[string]castedArguments{
	functionArrayDiffUassoc:          allButLastArgument,
	functionArrayIntersectUassoc:     allButLastArgument,
	functionStrtr:                    strtrPairs,
	functionSubstrReplace:            argumentsAt(0, 1),
	functionPregGrep:                 argumentsAt(1),
	functionPregReplaceCallbackArray: argumentsAt(1),
	functionSetlocale:                argumentsAt(1),
	functionProcOpen:                 argumentsAt(0, 4),
	functionPcntlExec:                argumentsAt(1, 2),
}

var keyIntersectedCasts = []string{functionArrayIntersectAssoc, functionArrayDiffAssoc}

func imploded(c boundCall) []castedArgument {
	return argumentsAt(len(c.bound) - 1)(c)
}

func everyArgument(c boundCall) []castedArgument {
	out := make([]castedArgument, len(c.Args))
	for i := range out {
		out[i] = castedArgument{i, i, castToString}
	}
	return out
}

func allButLastArgument(c boundCall) []castedArgument {
	return everyArgument(c)[:len(c.Args)-1]
}

func strtrPairs(c boundCall) []castedArgument {
	if len(c.bound) != strtrPairsArgs {
		return nil
	}
	return argumentsAt(1)(c)
}

func argumentsAt(at ...int) castedArguments {
	return func(c boundCall) []castedArgument {
		out := make([]castedArgument, 0, len(at))
		for _, i := range at {
			if arg, ok := c.boundAt(i); ok {
				out = append(out, castedArgument{arg, i, castToString})
			}
		}
		return out
	}
}

func sortedBy(defaultFlags int64) castedArguments {
	return func(c boundCall) []castedArgument {
		array, ok := c.boundAt(0)
		if !ok {
			return nil
		}
		flags := c.Arena.IntLit(defaultFlags)
		if arg, ok := c.boundAt(sortFlagsArgument); ok {
			flags = c.Args[arg]
		}
		to, ok := sortCast(flags)
		if !ok {
			return nil
		}
		return []castedArgument{{array, 0, to}}
	}
}

func (c boundCall) boundAt(position int) (int, bool) {
	if position >= len(c.bound) || c.bound[position] == unboundArgument {
		return 0, false
	}
	return c.bound[position], true
}

func (c Call) bind() (boundCall, bool) {
	fn, ok := c.from.cb.Function(c.Callee.Name)
	if !ok || spreads(c.args) {
		return boundCall{}, false
	}
	mark := len(c.from.boundBuf)
	bound, ok := boundArguments(c.from.boundBuf[mark:], fn, c.args)
	if !ok {
		return boundCall{}, false
	}
	c.from.boundBuf = append(c.from.boundBuf, bound...)
	return boundCall{c, c.from.boundBuf[mark:]}, true
}

const boundBuffer = 8

func (c boundCall) release() { c.from.boundBuf = c.from.boundBuf[:len(c.from.boundBuf)-len(c.bound)] }

func boundArguments(bound []int, fn codex.Member, args []argument) ([]int, bool) {
	for i, arg := range args {
		at := i
		if arg.named() {
			j, ok := paramPosition(fn, arg.name)
			if !ok {
				return nil, false
			}
			at = j
		}
		for len(bound) <= at {
			bound = append(bound, unboundArgument)
		}
		if bound[at] == unboundArgument {
			bound[at] = i
		}
	}
	for j, i := range bound {
		if i == unboundArgument && fn.Param(j).Flags()&symbols.Optional == 0 {
			return nil, false
		}
	}
	return bound, true
}

func paramPosition(fn codex.Member, name string) (int, bool) {
	for j := range fn.NumParams() {
		if fn.Param(j).Name() == name {
			return j, true
		}
	}
	return 0, false
}

func sortCast(flags types.Type) (castTarget, bool) {
	if flags.Kind() == types.KindIntLit && flags.IntValue() == sortRegular {
		return 0, false
	}
	toString, toFloat := true, true
	if allIntLits(flags) {
		toString, toFloat = false, false
		for flag := range flags.Atoms() {
			switch v := flag.IntValue(); {
			case v == sortNumeric:
				toFloat = true
			case slices.Contains(stringSorts[:], v&^sortFlagCase):
				toString = true
			}
		}
	}
	switch {
	case toString && toFloat:
		return castToStringAndFloat, true
	case toString:
		return castToString, true
	case toFloat:
		return castToFloat, true
	}
	return 0, false
}

var stringSorts = [...]int64{sortString, sortLocaleString, sortNatural}

func allIntLits(t types.Type) bool {
	for atom := range t.Atoms() {
		if atom.Kind() != types.KindIntLit {
			return false
		}
	}
	return true
}

type castableChecking struct{}

func (castableChecking) Callees() []Callee {
	return append(calleesOf(castedArgumentsOf), calleesOf(moreCastedArgumentsOf)...)
}

func (castableChecking) CheckCall(c Call) {
	a := c.from
	if !a.enabled.has(UncastableArrayValues) {
		return
	}
	of, ok := castedArgumentsOf[c.Callee.Name]
	if !ok && a.features&FeatureCheckMoreCastableFunctions != 0 {
		of, ok = moreCastedArgumentsOf[c.Callee.Name]
	}
	if !ok || len(c.Args) == 0 {
		return
	}
	call, ok := c.bind()
	if !ok {
		return
	}
	defer call.release()
	keyed := slices.Contains(keyIntersectedCasts, c.Callee.Name) && len(c.Args) > 1
	for _, cast := range of(call) {
		arrays, ok := a.arraysToCheck(c.Args[cast.arg])
		if !ok || keyed && !a.comparesValues(c.Args, cast.arg) {
			continue
		}
		if cast.to != castToFloat {
			_, values := a.keyValue(arrays)
			a.provenText(values, c.args[cast.arg].span)
			if a.reports(codes(UncaughtError)) {
				a.conversionRuns(values, c.args[cast.arg].span)
			}
		}
		if a.uncastableValues(arrays, cast.to) {
			c.Report(UncastableArrayValues, WholeCall, cast.position+1, c.Callee.Name, castTargetNames[cast.to], arrays.Describe())
		}
	}
}

func (a *Analyzer) arraysToCheck(t types.Type) (types.Type, bool) {
	if isUnknown(t) {
		return t, false
	}
	if a.strict&StrictNulls == 0 && t.Kind() != types.KindNull {
		t = a.filter(t, func(atom types.Type) bool { return atom.Kind() != types.KindNull })
	}
	t = a.toCheck(t, isArray)
	if a.strict&StrictMaybes == 0 {
		if arrays := a.filter(t, isArray); arrays.Kind() != types.KindNever {
			t = arrays
		}
	}
	return t, a.allOf(t, isArray)
}

// comparesValues tells whether PHP gets to the values of an argument, which it
// compares only where the keys are the same.
func (a *Analyzer) comparesValues(args []types.Type, at int) bool {
	if a.reports(codes(UnprovenCall)) {
		return a.keysMeet(args, at)
	}
	return a.keysIntersectWhole(args, at)
}

func (a *Analyzer) keysMeet(args []types.Type, at int) bool {
	keys, _ := a.keyValue(args[at])
	for i, t := range args {
		if i == at || at > 0 && i > 0 {
			continue
		}
		if other, _ := a.keyValue(t); !a.check.Disjoint(keys, other) {
			return true
		}
	}
	return false
}

func (a *Analyzer) keysIntersectWhole(args []types.Type, at int) bool {
	if slices.ContainsFunc(args, func(t types.Type) bool { return !a.allOf(t, isArray) || a.anyOf(t, isShape) }) {
		return false
	}
	keys, _ := a.keyValue(args[at])
	if at > 0 {
		first, _ := a.keyValue(args[0])
		return a.check.Contains(first, keys)
	}
	others := make([]types.Type, 0, len(args)-1)
	for _, t := range args[1:] {
		k, _ := a.keyValue(t)
		others = append(others, k)
	}
	return a.check.Contains(a.arena.Union(others...), keys)
}

func isShape(t types.Type) bool { return t.Kind() == types.KindShape }

func (a *Analyzer) uncastableValues(arrays types.Type, to castTarget) bool {
	_, values := a.keyValue(arrays)
	if isUnknown(values) {
		return a.checkedMixed(values)
	}
	castable := func(atom types.Type) bool { return a.castable(atom, to) }
	values = a.toCheck(values, castable)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(values, a.typeBuf)
	atoms := a.typeBuf[mark:]
	if slices.ContainsFunc(atoms, a.uncheckedValue) {
		return false
	}
	if a.strict&StrictMaybes == 0 {
		return !slices.ContainsFunc(atoms, castable)
	}
	return slices.ContainsFunc(atoms, func(atom types.Type) bool { return !castable(atom) })
}

func (a *Analyzer) uncheckedValue(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindMixed:
		return a.uncheckedMixed(atom)
	case types.KindTemplate:
		return a.strict&StrictMixed == 0
	}
	return false
}

func (a *Analyzer) castable(atom types.Type, to castTarget) bool {
	switch atom.Kind() {
	case types.KindMixed, types.KindTemplate:
		return false
	case types.KindObject:
		return a.strict&StrictMaybes == 0
	}
	switch to {
	case castToString:
		return a.stringable(atom)
	case castToFloat:
		return a.floatable(atom)
	}
	return a.stringable(atom) && a.floatable(atom)
}

func (a *Analyzer) floatable(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindList, types.KindShape, types.KindObject, types.KindEnumCase, types.KindCallable:
		return false
	case types.KindNamed:
		return a.convertsToNumber(atom.Class())
	}
	return true
}

func (a *Analyzer) convertsToNumber(class string) bool {
	k, ok := a.classNamed(class)
	return !ok || k.Extends(token.TextGMP) || k.Extends(token.TextSimpleXMLElement)
}
