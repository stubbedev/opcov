package analyzer

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionIntdiv           = "intdiv"
	functionRange            = "range"
	functionRound            = "round"
	functionTriggerError     = "trigger_error"
	functionUnserialize      = "unserialize"
	functionPrintf           = "printf"
	functionFprintf          = "fprintf"
	functionVprintf          = "vprintf"
	functionVfprintf         = "vfprintf"
	functionFilterInput      = "filter_input"
	functionFilterVarArray   = "filter_var_array"
	functionFilterInputArray = "filter_input_array"
	operatorLowerThan        = "<"
	operatorLt               = "lt"
	operatorLe               = "le"
	operatorGreaterThan      = ">"
	operatorGt               = "gt"
	operatorGe               = "ge"
	operatorAssign           = "="
	operatorEq               = "eq"
	operatorDiamond          = "<>"
	operatorNe               = "ne"
	roundingModeMin          = 1
	roundingModeMax          = 8
	jsonEncodeFlagsAt        = 1
	jsonDecodeFlagsAt        = 3
	versionOperatorAt        = 2
	roundModeAt              = 2
	splitLengthAt            = 1
	assertDescriptionAt      = 1
	unserializeOptionsAt     = 1
	optionAllowedClasses     = "allowed_classes"
	optionMaxDepth           = "max_depth"
	classNameHighByte        = 0x80
)

var versionOperators = []string{
	operatorLowerThan, operatorLt, token.TextIsSmallerOrEqual, operatorLe, operatorGreaterThan, operatorGt,
	token.TextIsGreaterOrEqual, operatorGe, token.TextIsEqual, operatorAssign, operatorEq, token.TextIsNotEqual, operatorDiamond, operatorNe,
}

type thrownCall struct {
	from     *Analyzer
	args     []argument
	declared types.Type
}

type builtinThrow func(c thrownCall) types.Type

var builtinThrows = map[string]builtinThrow{
	functionArrayChunk:       arrayChunkThrows,
	functionArrayCombine:     arrayCombineThrows,
	token.TextAssert:         assertThrows,
	functionGetClass:         getClassThrows,
	functionIntdiv:           intdivThrows,
	functionJSONEncode:       jsonThrows(jsonEncodeFlagsAt),
	functionJSONDecode:       jsonThrows(jsonDecodeFlagsAt),
	functionMin:              minMaxThrows,
	functionMax:              minMaxThrows,
	token.TextSprintf:        printfThrows(printfFormatAt),
	functionPrintf:           printfThrows(printfFormatAt),
	functionFprintf:          printfThrows(printfStreamFormatAt),
	functionVsprintf:         vprintfThrows(printfFormatAt),
	functionVprintf:          vprintfThrows(printfFormatAt),
	functionVfprintf:         vprintfThrows(printfStreamFormatAt),
	functionRange:            rangeThrows,
	functionRound:            roundThrows,
	functionStrSplit:         strSplitThrows,
	functionTriggerError:     triggerErrorThrows,
	functionUnserialize:      unserializeThrows,
	functionVersionCompare:   versionCompareThrows,
	functionFilterVar:        filterThrows(thirdArg, thrownCall.filtersQuietly),
	functionFilterInput:      filterThrows(fourthArg, thrownCall.filtersQuietly),
	functionFilterVarArray:   filterThrows(secondArg, thrownCall.filtersItemsQuietly),
	functionFilterInputArray: filterThrows(secondArg, thrownCall.filtersItemsQuietly),
}

func (a *Analyzer) builtinFunctionThrows(fn codex.Member, args []argument, at ast.Span) {
	c := a.thrownCall(fn, args)
	a.raised(subject{name: fn.Name()}, c, at)
	switch thrown, origin, known := a.thrownByBuiltin(fn, c); {
	case !thrown.IsNil():
		a.throwsType(thrown, origin, at)
	case !known && (len(args) > 0 || requiredParams(fn) > 0):
		a.builtinThrowsUntold(fn, c)
	}
}

// builtinThrowsUntold takes a builtin without a tag. Its stub may miss one, so for reports it
// throws anything, but for Throws nothing more than is noted where PHP was seen to.
func (a *Analyzer) builtinThrowsUntold(fn codex.Member, c thrownCall) {
	if !a.traces() || !a.throwsAsNoted(fn, c.args) {
		a.throwsAnything()
		return
	}
	a.flow.anything, a.flow.threw = true, true
	if a.rec.usesValue(a.useSite.node, UseImplicitCall) {
		a.noteHanded()
	}
}

// runsNoItems are the functions that run code of an object they are given, but not of one in an
// array.
var runsNoItems = map[string]bool{functionCount: true, functionSizeof: true}

// throwsAsNoted tells whether what a builtin throws is all noted: by itself, by the code of
// its arguments, or because a rule tells when it does.
func (a *Analyzer) throwsAsNoted(fn codex.Member, args []argument) bool {
	thrown, ok := builtins.ThrownBy(fn.Name())
	if !ok || len(thrown.Classes) > 0 && !hasThrowRule(fn.Name()) {
		return false
	}
	for i, arg := range args {
		p, ok := memberParam(fn, i, arg.name)
		written := ok && p.Flags()&symbols.ByRef != 0 && arg.typ.IsNil()
		switch {
		case arg.unpack, !ok, arg.typ.IsNil() && !written:
			return false
		case a.handsCallback(fn, i, arg):
			recorded := a.callsAtOnce(declared{member: fn, kind: FunctionCall}, p) && a.rec.usesValue(a.useSite.node, UseImplicitCall)
			if !recorded && !a.allOf(arg.typ, a.throwsNamed) {
				return false
			}
		case thrown.RunsNone, written, runsNoItems[fn.Name()] && a.allOf(arg.typ, cannotHoldObject):
		case !a.holdsNoObject(arg.typ):
			return false
		}
	}
	return true
}

// throwsNamed tells whether a callback is null or a function that Throws goes into.
func (a *Analyzer) throwsNamed(callback types.Type) bool {
	if isNull(callback) {
		return true
	}
	d, ok := a.calleeOf(callback)
	return ok && (!a.cb.Builtin(d.member.File()) || d.kind == FunctionCall && throwsNothing(d.name))
}

func throwsNothing(function string) bool {
	thrown, ok := builtins.ThrownBy(function)
	return ok && thrown.RunsNone && len(thrown.Classes) == 0
}

// hasThrowRule tells whether it is known which arguments make a builtin throw.
func hasThrowRule(function string) bool {
	_, computed := builtinThrows[function]
	_, raised := raisedErrors[function]
	_, accepting := codex.Accepting(token.TextNone, function)
	_, refusesNul := codex.NullBytes(token.TextNone, function)
	return computed || raised || accepting || refusesNul
}

func (a *Analyzer) thrownByBuiltin(fn codex.Member, c thrownCall) (thrown types.Type, origin throwOrigin, known bool) {
	if c.passes(safeCalls[fn.Name()]) {
		return types.Type{}, thrownDirectly, true
	}
	c.declared = c.withoutRefusals(subject{name: fn.Name()}, a.thrownType(fn))
	if throws, ok := builtinThrows[fn.Name()]; ok {
		return throws(c), thrownDirectly, true
	}
	return c.declared, thrownTagged, tagged(fn.Code())
}

func (a *Analyzer) thrownType(m codex.Member) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range m.Throws() {
		if t = a.expand(a.arena.Import(t)); t.Kind() != types.KindVoid {
			a.typeBuf = append(a.typeBuf, t)
		}
	}
	if len(a.typeBuf) == mark {
		return types.Type{}
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}

func requiredParams(fn codex.Member) int {
	n := 0
	for p := range fn.Params() {
		if p.Flags()&(symbols.Optional|symbols.Variadic) == 0 {
			n++
		}
	}
	return n
}

func (c thrownCall) since(v token.Version) bool { return c.from.cb.Version() >= v }

func (a *Analyzer) thrownCall(m codex.Member, args []argument) thrownCall {
	if slices.ContainsFunc(args, argument.named) {
		if ordered, _, ok := a.inParameterOrder(m, args); ok {
			args = ordered
		}
	}
	return thrownCall{from: a, args: args}
}

func (c thrownCall) spread() bool {
	for _, arg := range c.args {
		if arg.unpack || arg.named() {
			return true
		}
	}
	return false
}

func (c thrownCall) class(name string) types.Type { return c.from.arena.Named(name, types.Exact) }

func (c thrownCall) nativeLiteral(i int) (types.Type, bool) {
	arg := c.args[i]
	switch {
	case ofLiterals(arg.value):
		return arg.typ, settled(arg.typ)
	case arg.value.Kind() == ast.KindClassConstFetch:
		return arg.typ, arg.typ.Kind() == types.KindEnumCase
	}
	return types.Type{}, false
}

func ofLiterals(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindConstFetch:
		return true
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() == token.Dot && ofLiterals(b.Left()) && ofLiterals(b.Right())
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return !t.Then().IsNil() && ofLiterals(t.Then()) && ofLiterals(t.Else())
	}
	return false
}

func (c thrownCall) positiveLiteral(i int) bool {
	t, ok := c.nativeLiteral(i)
	return ok && positiveInt(t)
}

func arrayChunkThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread() || len(c.args) <= splitLengthAt || !c.positiveLiteral(splitLengthAt):
		return c.declared
	}
	return types.Type{}
}

func strSplitThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread():
		return c.declared
	case len(c.args) <= splitLengthAt || c.positiveLiteral(splitLengthAt):
		return types.Type{}
	}
	return c.declared
}

func arrayCombineThrows(c thrownCall) types.Type {
	if c.spread() || len(c.args) < 2 {
		return c.declared
	}
	if keys, values := c.args[0].typ, c.args[1].typ; keys.Kind() == types.KindShape && values.Kind() == types.KindShape {
		if count := itemCount(keys); !count.HasMax || count.Min < count.Max || count != itemCount(values) {
			return c.declared
		}
		if scalarKeys(keys) {
			return types.Type{}
		}
	}
	if c.from.unkeyable(c.args[0].typ) {
		return types.Type{}
	}
	keys, okKeys := ast.As[ast.Variable](c.args[0].value)
	values, okValues := ast.As[ast.Variable](c.args[1].value)
	if okKeys && okValues && ast.VariableName(c.from.src.Text, keys) == ast.VariableName(c.from.src.Text, values) {
		return types.Type{}
	}
	return c.declared
}

func (a *Analyzer) unkeyable(keys types.Type) bool {
	if !a.allOf(keys, isArray) {
		return false
	}
	_, items := a.keyValue(keys)
	return a.allOf(items, notInteger) && a.anyOf(items, func(atom types.Type) bool { return !a.stringable(atom) })
}

func notInteger(t types.Type) bool {
	switch t.Kind() {
	case types.KindBool, types.KindTrue, types.KindFalse, types.KindFloat, types.KindFloatLit, types.KindString, types.KindStringLit,
		types.KindClassString, types.KindClassStringLit, types.KindNull, types.KindObject, types.KindNamed, types.KindEnumCase,
		types.KindArray, types.KindList, types.KindShape, types.KindCallable:
		return true
	}
	return false
}

func scalarKeys(keys types.Type) bool {
	for i := range keys.Len() {
		switch keys.At(i).Value().Kind() {
		case types.KindIntLit, types.KindStringLit, types.KindFloatLit, types.KindTrue, types.KindFalse, types.KindNull:
		default:
			return false
		}
	}
	return true
}

func assertThrows(c thrownCall) types.Type {
	if c.spread() {
		return c.class(token.TextThrowable)
	}
	if len(c.args) <= assertDescriptionAt {
		return c.declared
	}
	if custom := c.args[assertDescriptionAt].typ; c.from.allOf(custom, c.from.throwable) {
		return custom
	}
	return c.declared
}

func getClassThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread():
		return c.declared
	case len(c.args) == 0 && c.from.fn.inClass:
		return types.Type{}
	case len(c.args) == 0:
		return c.class(token.TextError)
	}
	if object := c.args[0].value; object.Kind() == ast.KindNew || codex.IsThis(object, c.from.src.Text) {
		return types.Type{}
	}
	return c.class(token.TextTypeError)
}

func intdivThrows(c thrownCall) types.Type {
	if c.spread() || len(c.args) < 2 {
		return c.declared
	}
	divisor := c.args[1].typ
	if mayBeInt(c.args[0].typ, math.MinInt64) && mayBeInt(divisor, -1) {
		return c.class(token.TextArithmeticError)
	}
	if mayBeInt(divisor, 0) {
		return c.class(token.TextDivisionByZero)
	}
	return types.Type{}
}

func mayBeInt(t types.Type, v int64) bool {
	if isUnknown(t) {
		return true
	}
	for atom := range t.Atoms() {
		r := atom.Range()
		if !isInt(atom) || (!r.HasMin || r.Min <= v) && (!r.HasMax || r.Max >= v) {
			return true
		}
	}
	return false
}

func jsonThrows(flagsAt int) builtinThrow {
	return func(c thrownCall) types.Type {
		if c.spread() {
			return c.class(token.TextJSONException)
		}
		if flagsAt >= len(c.args) || !c.from.mayContainConstant(c.args[flagsAt].value, c.args[flagsAt].typ, constantJSONThrow) {
			return types.Type{}
		}
		return c.class(token.TextJSONException)
	}
}

func minMaxThrows(c thrownCall) types.Type {
	if len(c.args) == 0 {
		return c.declared
	}
	if fewest, _ := passedLengths(c.args); fewest > 1 || !c.since(token.PHP80) {
		return types.Type{}
	}
	if first, ok := c.nativeLiteral(0); ok && !c.args[0].unpack && !c.from.anyOf(first, isArray) {
		return types.Type{}
	}
	if first := c.args[0]; first.value.Kind() == ast.KindArray && !first.unpack && c.from.allOf(first.typ, func(t types.Type) bool { return isArray(t) && t.NonEmpty() }) {
		return types.Type{}
	}
	return c.declared
}

func rangeThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread() || len(c.args) < 2:
		return c.declared
	}
	starts, okStarts := c.literalsOf(0, rangeBoundAtom)
	ends, okEnds := c.literalsOf(1, rangeBoundAtom)
	steps, okSteps := c.from.arena.IntLit(rangeDefaultStep), true
	if len(c.args) > rangeStepAt {
		steps, okSteps = c.literalsOf(rangeStepAt, rangeStepAtom)
	}
	if !okStarts || !okEnds || !okSteps {
		return c.declared
	}
	for start := range starts.Atoms() {
		for end := range ends.Atoms() {
			for step := range steps.Atoms() {
				if c.from.rangeMightThrow(rangeArgs{start: start, end: end, step: step}) {
					return c.declared
				}
			}
		}
	}
	return types.Type{}
}

func (c thrownCall) literalsOf(i int, accepted func(types.Type) bool) (types.Type, bool) {
	t, ok := c.nativeLiteral(i)
	return t, ok && c.from.allOf(t, accepted)
}

func roundThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP84):
		return types.Type{}
	case c.spread():
		return c.declared
	case len(c.args) <= roundModeAt:
		return types.Type{}
	}
	mode, ok := c.nativeLiteral(roundModeAt)
	if ok && c.from.allOf(mode, validRoundingMode) {
		return types.Type{}
	}
	return c.declared
}

func validRoundingMode(atom types.Type) bool {
	if atom.Kind() == types.KindEnumCase {
		return atom.Class() == token.TextRoundingMode
	}
	r := atom.Range()
	return isInt(atom) && r.HasMin && r.HasMax && r.Min >= roundingModeMin && r.Max <= roundingModeMax
}

func triggerErrorThrows(c thrownCall) types.Type {
	if len(c.args) == 0 {
		return c.declared
	}
	return c.class(token.TextThrowable)
}

func unserializeThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread():
		return c.declared
	case len(c.args) <= unserializeOptionsAt:
		return c.class(token.TextTypeError)
	}
	options := c.args[unserializeOptionsAt]
	if !literalArray(options.value) || options.typ.Kind() != types.KindShape || !c.from.validUnserializeOptions(options.typ) {
		return c.declared
	}
	if allowed, ok := c.from.arena.ItemOf(options.typ, c.from.arena.StringLit(optionAllowedClasses)); ok && !allowed.Optional() && c.from.noClasses(allowed.Value()) {
		return types.Type{}
	}
	return c.class(token.TextTypeError)
}

func literalArray(e ast.Expr) bool {
	array, ok := ast.As[ast.Array](e)
	if !ok {
		return false
	}
	for _, item := range array.Items().All() {
		if item.Unpack() || item.ByRef() || !item.Key().IsNil() && item.Key().Kind() != ast.KindLiteral || !literalValue(item.Value()) {
			return false
		}
	}
	return true
}

func literalValue(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindConstFetch:
		return true
	}
	return literalArray(e)
}

func (a *Analyzer) validUnserializeOptions(options types.Type) bool {
	if allowed, ok := a.arena.ItemOf(options, a.arena.StringLit(optionAllowedClasses)); ok {
		classes := allowed.Value()
		if !a.allOf(classes, isBoolean) && !a.classNameList(classes) {
			return false
		}
	}
	depth, ok := a.arena.ItemOf(options, a.arena.StringLit(optionMaxDepth))
	return !ok || a.allOf(depth.Value(), func(atom types.Type) bool {
		r := atom.Range()
		return isInt(atom) && r.HasMin && r.Min >= 0
	})
}

func (a *Analyzer) classNameList(t types.Type) bool {
	return a.allOf(t, func(atom types.Type) bool {
		if atom.Kind() != types.KindShape {
			return false
		}
		for i := range atom.Len() {
			name := atom.At(i).Value()
			if name.Kind() != types.KindStringLit || !serializableClassName(name.Literal()) {
				return false
			}
		}
		return true
	})
}

func serializableClassName(name string) bool {
	for i := range len(name) {
		c := name[i]
		if !token.IsDigit(c) && !token.IsLetterASCII(c) && c != token.CharUnderscore && c != token.CharBackslash && c < classNameHighByte {
			return false
		}
	}
	return true
}

func (a *Analyzer) noClasses(t types.Type) bool {
	return a.allOf(t, func(atom types.Type) bool {
		return atom.Kind() == types.KindFalse || atom.Kind() == types.KindShape && atom.Len() == 0
	})
}

func versionCompareThrows(c thrownCall) types.Type {
	switch {
	case !c.since(token.PHP80):
		return types.Type{}
	case c.spread():
		return c.declared
	case len(c.args) <= versionOperatorAt:
		return types.Type{}
	}
	operator := c.args[versionOperatorAt].typ
	if !isUnknown(operator) && c.from.allOf(operator, func(atom types.Type) bool {
		return atom.Kind() == types.KindStringLit && slices.Contains(versionOperators, atom.Literal())
	}) {
		return types.Type{}
	}
	return c.declared
}

func filterThrows(optionsAt int, quietly func(c thrownCall, options types.Type) bool) func(thrownCall) types.Type {
	return func(c thrownCall) types.Type {
		if !c.since(token.PHP85) || !c.spread() && c.absentOr(optionsAt, func(atom types.Type) bool { return quietly(c, atom) }) {
			return types.Type{}
		}
		return c.class(token.TextFilterFailed)
	}
}

func (c thrownCall) filtersQuietly(options types.Type) bool {
	if !types.IsSealedShape(options) {
		return isInt(options) && !c.from.mayHoldFlag(options, filterThrowOnFailure)
	}
	flags, given := c.from.shapeItem(options, c.from.arena.StringLit(filterFlagsKey))
	return !given || !isUnknown(flags) && !c.from.mayHoldFlag(flags, filterThrowOnFailure)
}

func (c thrownCall) filtersItemsQuietly(options types.Type) bool {
	if !types.IsSealedShape(options) {
		return isInt(options)
	}
	for i := range options.Len() {
		if item := options.At(i).Value(); isUnknown(item) || !c.from.allOf(item, func(atom types.Type) bool { return isInt(atom) || c.filtersQuietly(atom) }) {
			return false
		}
	}
	return true
}

func (a *Analyzer) mayContainConstant(e ast.Expr, t types.Type, name string) bool {
	switch e.Kind() {
	case ast.KindConstFetch:
		fetch := ast.Narrow[ast.ConstFetch](e)
		text := fetch.Name().Span().Text(a.src.Text)
		if r, ok := a.src.Names.Lookup(fetch.Name().ID()); ok && (r.Global() == name || r.Name == name) || text == name {
			return true
		}
		if _, ok := codex.KeywordConstant(a.arena, text); ok {
			return false
		}
		if r, ok := a.src.Names.Lookup(fetch.Name().ID()); ok {
			if _, found := a.constantSeen(r.Name); found {
				return false
			}
			if _, found := a.constantSeen(r.Global()); found {
				return false
			}
		}
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](e); b.Op() == token.BitwiseOr {
			return a.mayContainConstant(b.Left(), types.Type{}, name) || a.mayContainConstant(b.Right(), types.Type{}, name)
		}
	}
	return a.mayHoldFlag(t, name)
}

func (a *Analyzer) mayHoldFlag(t types.Type, name string) bool {
	k, ok := a.constantSeen(name)
	if !ok {
		return false
	}
	flag := k.Value()
	if flag.Kind() != types.KindIntLit || isUnknown(t) {
		return ok
	}
	return a.anyOf(t, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindIntLit:
			return atom.IntValue()&flag.IntValue() == flag.IntValue()
		case types.KindNull, types.KindTrue, types.KindFalse, types.KindBool, types.KindFloat, types.KindFloatLit, types.KindString,
			types.KindStringLit, types.KindArray, types.KindList, types.KindShape:
			return false
		}
		return true
	})
}

const (
	methodModify               = "modify"
	methodSub                  = "sub"
	methodCreateFromDateString = "createFromDateString"
	methodGet                  = "get"
	methodRemove               = "remove"
	methodInvoke               = "invoke"
	methodInvokeArgs           = "invokeArgs"
	methodGetReturn            = "getReturn"
	dsMapDefaultAt             = 1
)

var builtinMemberThrows = map[signatureKey]builtinThrow{
	{token.TextDateInterval, token.TextConstructor}:      dateIntervalThrows,
	{token.TextDateInterval, methodCreateFromDateString}: parsedDateThrows(token.TextDateMalformedSpan, relativeDate),
	{token.TextDateTime, token.TextConstructor}:          dateTimeThrows,
	{token.TextDateTimeImmutable, token.TextConstructor}: dateTimeThrows,
	{token.TextDateTime, methodModify}:                   parsedDateThrows(token.TextDateMalformed, dateText),
	{token.TextDateTimeImmutable, methodModify}:          parsedDateThrows(token.TextDateMalformed, dateText),
	{token.TextDateTime, methodSub}:                      dateThrows(token.TextDateBadOperation),
	{token.TextDateTimeImmutable, methodSub}:             dateThrows(token.TextDateBadOperation),
	{token.TextDateTimeZone, token.TextConstructor}:      dateTimeZoneThrows,
	{token.TextReflectionClass, token.TextConstructor}:   reflectionClassThrows,
	{token.TextReflectionConst, token.TextConstructor}:   reflectionMemberThrows(token.TextException, classConstantNamed),
	{token.TextReflectionMethod, token.TextConstructor}:  reflectionMemberThrows(token.TextReflectionFailure, methodNamed),
	{token.TextReflectionProp, token.TextConstructor}:    reflectionMemberThrows(token.TextReflectionFailure, instancePropertyNamed),
	{token.TextReflectionFunc, token.TextConstructor}:    reflectionFunctionThrows,
	{token.TextSimpleXMLElement, token.TextConstructor}:  simpleXMLThrows,
	{token.TextDOMDocument, methodCreateElement}:         createElementThrows,
	{token.TextGenerator, methodGetReturn}:               func(c thrownCall) types.Type { return c.class(token.TextException) },
	{token.TextDsMap, methodGet}:                         dsMapThrows,
	{token.TextDsMap, methodRemove}:                      dsMapThrows,
}

func builtinMemberThrow(look codex.Lookup) (builtinThrow, bool) {
	throws, ok := builtinMemberThrows[signatureKey{look.Declaring().Name(), look.Name()}]
	return throws, ok
}

var reflectionInvokers = [...]signatureKey{
	{token.TextReflectionMethod, methodInvoke},
	{token.TextReflectionMethod, methodInvokeArgs},
	{token.TextReflectionFunc, methodInvoke},
	{token.TextReflectionFunc, methodInvokeArgs},
}

func (a *Analyzer) builtinMethodThrows(look codex.Lookup, args []argument, at ast.Span) {
	a.raisedByMethod(look, args, at)
	c := a.thrownCall(look.Member(), args)
	switch thrown, origin, known := a.thrownByMethod(look, c); {
	case !thrown.IsNil():
		a.throwsType(thrown, origin, at)
	case !known:
		a.throwsAnything()
	}
}

func (a *Analyzer) thrownByMethod(look codex.Lookup, c thrownCall) (thrown types.Type, origin throwOrigin, known bool) {
	if c.passes(safeMemberCall(look)) {
		return types.Type{}, thrownDirectly, true
	}
	if throws, ok := builtinMemberThrow(look); ok {
		return throws(c), thrownDirectly, true
	}
	if slices.Contains(reflectionInvokers[:], signatureKey{look.Declaring().Name(), look.Name()}) {
		return types.Type{}, thrownDirectly, false
	}
	return c.withoutRefusals(calledMethod(look), a.thrownType(look.Member())), thrownTagged, tagged(look.Member().Code())
}

func (a *Analyzer) extensionThrows(throws builtinThrow, c thrownCall, at ast.Span) {
	if t := throws(c); !t.IsNil() {
		a.throwsType(t, thrownDirectly, at)
	}
}

func createElementThrows(c thrownCall) types.Type {
	if c.firstText(namesElement) {
		return types.Type{}
	}
	return c.class(token.TextDOMException)
}

func asciiXMLName(name string) bool {
	if name == token.TextNone || token.IsDigit(name[0]) || name[0] == token.CharMinus || name[0] == token.CharDot {
		return false
	}
	for i := range len(name) {
		if c := name[i]; !token.IsLetterASCII(c) && !token.IsDigit(c) && c != token.CharUnderscore && c != token.CharMinus && c != token.CharDot {
			return false
		}
	}
	return true
}

func (c thrownCall) dateException(since string) types.Type {
	if c.since(token.PHP83) {
		return c.class(since)
	}
	return c.class(token.TextException)
}

func (c thrownCall) firstText(parses func(string) bool) bool {
	return len(c.args) > 0 && c.from.literalText(c.args[0].typ, parses)
}

func (a *Analyzer) literalText(t types.Type, parses func(string) bool) bool {
	return a.allOf(t, func(atom types.Type) bool { return atom.Kind() == types.KindStringLit && parses(atom.Literal()) })
}

func dateIntervalThrows(c thrownCall) types.Type {
	if c.firstText(isoDuration) {
		return types.Type{}
	}
	return c.dateException(token.TextDateMalformedSpan)
}

func dateTimeThrows(c thrownCall) types.Type {
	if len(c.args) == 0 || c.firstText(dateText) {
		return types.Type{}
	}
	return c.dateException(token.TextDateMalformed)
}

func dateTimeZoneThrows(c thrownCall) types.Type {
	if len(c.args) == 0 || c.firstText(timeZoneText) {
		return types.Type{}
	}
	return c.dateException(token.TextDateBadTimeZone)
}

func parsedDateThrows(thrown string, parses func(string) bool) builtinThrow {
	return func(c thrownCall) types.Type {
		if len(c.args) == 0 || !c.since(token.PHP83) || c.firstText(parses) {
			return types.Type{}
		}
		return c.class(thrown)
	}
}

func simpleXMLThrows(c thrownCall) types.Type {
	if c.firstText(xmlDocument) {
		return types.Type{}
	}
	return c.class(token.TextException)
}

func dateThrows(thrown string) builtinThrow {
	return func(c thrownCall) types.Type {
		if len(c.args) == 0 || !c.since(token.PHP83) {
			return types.Type{}
		}
		return c.class(thrown)
	}
}

func reflectionClassThrows(c thrownCall) types.Type {
	if len(c.args) > 0 && !isUnknown(c.args[0].typ) && c.from.allOf(c.args[0].typ, c.from.classOrObject) {
		return types.Type{}
	}
	return c.class(token.TextReflectionFailure)
}

func (a *Analyzer) classOrObject(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindClassString, types.KindClassStringLit, types.KindNamed, types.KindObject, types.KindEnumCase:
		return true
	case types.KindStringLit:
		_, ok := a.classNamed(atom.Literal())
		return ok
	}
	return false
}

func classConstantNamed(k codex.Class, name string) bool {
	_, constant := k.Constant(name)
	_, enumCase := k.Case(name)
	return constant || enumCase
}

func methodNamed(k codex.Class, name string) bool {
	_, ok := k.Method(name)
	return ok
}

func instancePropertyNamed(k codex.Class, name string) bool {
	look, ok := k.Property(name)
	return ok && look.Member().Flags()&symbols.Static == 0
}

func reflectionMemberThrows(thrown string, has func(k codex.Class, name string) bool) builtinThrow {
	return func(c thrownCall) types.Type {
		if c.spread() || len(c.args) < 2 {
			return c.class(thrown)
		}
		classes, members := c.args[0].typ, c.args[1].typ
		if !c.from.allOf(members, isTextLiteral) || !c.from.allOf(classes, func(atom types.Type) bool {
			name, ok := atom.StringValue()
			if !ok {
				return false
			}
			k, found := c.from.classNamed(name)
			return found && c.from.allOf(members, func(member types.Type) bool { return has(k, member.Literal()) })
		}) {
			return c.class(thrown)
		}
		return types.Type{}
	}
}

func isTextLiteral(atom types.Type) bool { return atom.Kind() == types.KindStringLit }

func reflectionFunctionThrows(c thrownCall) types.Type {
	if len(c.args) == 0 || c.spread() || !c.from.allOf(c.args[0].typ, func(atom types.Type) bool {
		if atom.Kind() != types.KindStringLit {
			return false
		}
		_, ok := c.from.cb.Function(atom.Literal())
		return ok || atom.Literal() == token.TextNone
	}) {
		return c.class(token.TextReflectionFailure)
	}
	return types.Type{}
}

func dsMapThrows(c thrownCall) types.Type {
	if len(c.args) > dsMapDefaultAt {
		return types.Type{}
	}
	return c.class(token.TextOutOfBounds)
}
