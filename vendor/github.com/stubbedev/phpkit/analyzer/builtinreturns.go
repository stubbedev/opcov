package analyzer

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionStrReplace          = "str_replace"
	functionStrIReplace         = "str_ireplace"
	functionPregReplace         = "preg_replace"
	functionPregReplaceCallback = "preg_replace_callback"
	functionAbs                 = "abs"
	functionHexDec              = "hexdec"
	functionStrval              = "strval"
	functionStrlen              = "strlen"
	functionIntval              = "intval"
	functionFloatval            = "floatval"
	functionDoubleval           = "doubleval"
	functionBoolval             = "boolval"
	functionArraySearch         = "array_search"
	functionBase64Decode        = "base64_decode"
	functionCountChars          = "count_chars"
	functionPregSplit           = "preg_split"
	functionMbOrd               = "mb_ord"
	functionMbChr               = "mb_chr"
	functionMbSubstitute        = "mb_substitute_character"
	functionIteratorToArray     = "iterator_to_array"
	functionArrayKeyFirst       = "array_key_first"
	functionArrayKeyLast        = "array_key_last"
	functionStrToLower          = "strtolower"
	functionStrToUpper          = "strtoupper"
	functionMbStrToLower        = "mb_strtolower"
	functionMbStrToUpper        = "mb_strtoupper"
	functionLcfirst             = "lcfirst"
	functionUcfirst             = "ucfirst"
	functionMbLcfirst           = "mb_lcfirst"
	functionMbUcfirst           = "mb_ucfirst"
	functionUcwords             = "ucwords"
	functionExplode             = "explode"
	functionImplode             = "implode"
	functionJoin                = "join"
	functionSubstrReplace       = "substr_replace"
	functionStrtr               = "strtr"
	functionNumberFormat        = "number_format"
	functionClassImplements     = "class_implements"
	functionClassUses           = "class_uses"
	functionClassParents        = "class_parents"
	classAutoloadArg            = 1
	decimalPointArg             = 2
	thousandsArg                = 3
	writtenInfinity             = "inf"
	writtenNegativeInfinity     = "-inf"
	writtenNaN                  = "nan"
	functionMbConvertEncoding   = "mb_convert_encoding"
	encodingFromArg             = 2
	encodingDetect              = "auto"
	encodingSeparator           = ","
	wordDelimiters              = " \t\r\n\f\v"
)

const (
	pregSplitNoEmpty       = 1
	pregSplitOffsetCapture = 4
	countCharsString       = 3
	pregSplitLimitArg      = 2
	pregSplitFlagsArg      = 3
	mbEncodingArg          = 1
)

type builtinReturn func(c Call) (types.Type, bool)

var builtinReturns = map[string]builtinReturn{
	functionStrReplace:          replacedAt(2, 1),
	functionStrIReplace:         replacedAt(2, 1),
	functionPregReplace:         replacedAt(2, 1),
	functionPregReplaceCallback: replacedAt(2, noReplacement),
	functionPregFilter:          replacedAt(2, 1),
	functionSubstrReplace:       replacedAt(0, 1),
	functionStrtr:               translated,
	token.TextConstantFunction:  constantNamed,
	functionHrtime:              hrtime,
	functionTimeOfDay:           timeOfDay,
	functionAbs:                 absolute,
	functionPow:                 raised,
	functionHexDec:              hexParsed,
	functionStrRepeat:           strRepeat,
	functionStrlen:              stringLength,
	functionMbStrlen:            characterLength,
	functionStrval:              textValue,
	functionIntval:              intConverted,
	functionStrcmp:              byteDifference,
	functionStrcasecmp:          byteDifference,
	functionStrncmp:             byteDifference,
	functionStrncasecmp:         byteDifference,
	functionStrcoll:             byteDifference,
	functionSubstrCompare:       byteDifference,
	functionMD5:                 digest,
	functionSHA1:                digest,
	functionMD5File:             digest,
	functionSHA1File:            digest,
	functionSessionCookieParams: sessionCookieParams,
	functionArrayUnshift:        unshiftedCount,
	functionFloatval:            convertedValue((*types.Arena).ToFloat),
	functionDoubleval:           convertedValue((*types.Arena).ToFloat),
	functionBoolval:             convertedValue((*types.Arena).ToBool),
	functionArraySearch:         arraySearch,
	functionBase64Decode:        base64Decode,
	functionCountChars:          countChars,
	functionPregSplit:           pregSplit,
	functionMbOrd:               mbEncoded,
	functionMbChr:               characterOf,
	functionMbSubstitute:        substituteCharacter,
	functionIteratorToArray:     iteratorToArray,
	functionArrayKeyFirst:       edgeRead{at: firstEdge, key: true, missing: (*types.Arena).Null}.returns,
	functionArrayKeyLast:        edgeRead{at: lastEdge, key: true, missing: (*types.Arena).Null}.returns,
	functionStrToLower:          caseChange{fold: token.ToLowerASCII, lower: forced}.returns,
	functionStrToUpper:          caseChange{fold: token.ToUpperASCII, upper: forced}.returns,
	functionMbStrToLower:        caseChange{fold: strings.ToLower, lower: forced}.returns,
	functionMbStrToUpper:        caseChange{fold: strings.ToUpper, upper: forced}.returns,
	functionLcfirst:             caseChange{fold: firstByte(token.LowerASCII), lower: kept}.returns,
	functionUcfirst:             caseChange{fold: firstByte(token.UpperASCII), upper: kept}.returns,
	functionMbLcfirst:           caseChange{fold: firstRune(unicode.ToLower), lower: kept}.returns,
	functionMbUcfirst:           caseChange{fold: firstRune(unicode.ToUpper), upper: kept}.returns,
	functionUcwords:             caseChange{fold: ucwords, upper: kept}.returns,
	functionExplode:             explode,
	functionImplode:             implode,
	functionJoin:                implode,
	functionArraySlice:          arraySlice,
	functionArrayReverse:        arrayReverse,
	functionArraySplice:         arraySplice,
	functionArrayUnique:         arrayUnique,
	functionArrayCombine:        arrayCombine,
	functionArrayFill:           arrayFill,
	functionArrayFillKeys:       arrayFillKeys,
	functionArrayChunk:          arrayChunk,
	functionArrayColumn:         arrayColumn,
	token.TextCompact:           compactVariables,
	token.TextGetDefinedVars:    definedVariables,
	functionArrayReplace:        arrayReplace,
	functionArrayMerge:          arrayMerge,
	functionArrayPop:            lastEdge.taken,
	functionArrayShift:          firstEdge.taken,
	functionArrayRand:           arrayRand,
	functionArrayChangeKeyCase:  arrayChangeKeyCase,
	functionArrayCountValues:    arrayCountValues,
	functionArraySum:            accumulated{op: token.Plus}.returns,
	functionArrayProduct:        accumulated{op: token.Asterisk, initial: 1}.returns,
	functionArrayDiff:           comparedArrays{values: true}.returns,
	functionArrayDiffKey:        comparedArrays{keys: true}.returns,
	functionArrayDiffAssoc:      comparedArrays{keys: true, values: true}.returns,
	functionArrayIntersect:      comparedArrays{values: true, intersects: true}.returns,
	functionArrayIntersectKey:   comparedArrays{keys: true, intersects: true}.returns,
	functionArrayIntersectAssoc: comparedArrays{keys: true, values: true, intersects: true}.returns,
	functionArrayFind:           arrayFind,
	functionArrayFindKey:        arrayFindKey,
	functionArrayFirst:          edgeRead{at: firstEdge, missing: (*types.Arena).Null}.returns,
	functionArrayLast:           edgeRead{at: lastEdge, missing: (*types.Arena).Null}.returns,
	functionArrayPad:            arrayPad,
	functionArrayValues:         arrayValues,
	functionArrayKeys:           arrayKeys,
	functionArrayFlip:           arrayFlip,
	functionArrayFilter:         arrayFilter,
	functionArrayMap:            arrayMap,
	functionCurrent:             edgeRead{at: anyEdge, missing: (*types.Arena).False}.returns,
	functionPos:                 edgeRead{at: anyEdge, missing: (*types.Arena).False}.returns,
	functionReset:               edgeRead{at: firstEdge, missing: (*types.Arena).False}.returns,
	functionEnd:                 edgeRead{at: lastEdge, missing: (*types.Arena).False}.returns,
	functionNext:                edgeRead{at: anyEdge, missing: (*types.Arena).False, always: true}.returns,
	functionPrev:                edgeRead{at: anyEdge, missing: (*types.Arena).False, always: true}.returns,
	functionKey:                 edgeRead{at: anyEdge, key: true, missing: (*types.Arena).Null}.returns,
	functionCount:               arraySize,
	functionSizeof:              arraySize,
	functionMin:                 minMax,
	functionMax:                 minMax,
	functionGetenv:              getenv,
	functionGetClass:            getClass,
	functionGettype:             typeNameOf,
	functionGetCalledClass:      getCalledClass,
	functionCallUserFunc:        callUserFunc,
	functionCallUserFuncArray:   callUserFuncArray,
	functionFilterVar:           filterVar,
	functionApcuAdd:             apcuAdd,
	functionApcuDelete:          apcuDelete,
	functionApcuExists:          apcuList,
	functionApcuStore:           apcuList,
	functionSscanf:              scanned{variant: (*types.Arena).Int}.returns,
	functionFscanf:              scanned{}.returns,
	functionPathinfo:            pathinfo,
	functionStrSplit:            strSplit,
	functionMbStrSplit:          strSplit,
	functionParseURL:            parseURL,
	functionMicrotime:           microtime,
	functionVersionCompare:      versionCompare,
	functionPHPVersion:          phpVersion,
	functionStrWordCount:        strWordCount,
	functionRandomInt:           randomInt,
	functionSubstr:              substring(byteSubstring),
	functionMbSubstr:            substring(runeSubstring),
	functionMtRand:              mtRand,
	functionRand:                swappingRand,
	functionRange:               rangeReturn,
	functionSqrt:                squareRoot,
	functionFmod:                remainder,
	functionRound:               roundReturn,
	functionCeil:                rounding{low: math.Ceil, high: math.Ceil}.returns,
	functionFloor:               rounding{low: math.Floor, high: math.Floor}.returns,
	functionObGetClean:          buffered,
	functionJSONEncode:          jsonThrowing(jsonEncodeFlagsArg),
	functionJSONDecode:          jsonDecoded,
	functionObGetFlush:          buffered,
	functionNumberFormat:        groupedNumber,
	functionClassImplements:     classRelations,
	functionClassUses:           classRelations,
	functionClassParents:        classRelations,
	functionMbConvertEncoding:   mbConvertEncoding,
	token.TextSprintf:           printed,
	functionVsprintf:            printed,
	functionObGetContents:       buffered,
	functionObGetLength:         buffered,
	functionDate:                formattedTimestamp,
	functionDateIntervalFormat:  formattedIntervalArgument,
	functionIniGet:              iniGet,
	functionMbInternalEncoding:  currentEncoding,
	functionMbHTTPOutput:        currentEncoding,
	functionMbRegexEncoding:     currentEncoding,

	functionCurlGetinfo:           curlGetinfo,
	functionArrayDiffUassoc:       arrayKeptFirst,
	functionArrayIntersectUassoc:  arrayKeptFirst,
	functionArrayDiffUkey:         arrayKeptFirst,
	functionArrayUdiff:            arrayKeptFirst,
	functionArrayUdiffAssoc:       arrayKeptFirst,
	functionArrayUdiffUassoc:      arrayKeptFirst,
	functionArrayIntersectUkey:    arrayKeptFirst,
	functionArrayUintersect:       arrayKeptFirst,
	functionArrayUintersectAssoc:  arrayKeptFirst,
	functionArrayUintersectUassoc: arrayKeptFirst,

	functionPregReplaceCallbackArray: replacedByEach,
}

type builtinReturning struct{}

func (builtinReturning) Callees() []Callee { return calleesOf(builtinReturns) }

func (builtinReturning) ReturnType(c Call) (types.Type, bool) {
	ret, ok := builtinReturns[c.Callee.Name]
	if !ok {
		return types.Type{}, false
	}
	if c, ok = c.inParameterOrder(); !ok {
		return types.Type{}, false
	}
	return ret(c)
}

func (c Call) inParameterOrder() (Call, bool) {
	if !slices.ContainsFunc(c.args, argument.named) {
		return c, true
	}
	fn, ok := c.from.cb.Function(c.Callee.Name)
	if !ok {
		return c, false
	}
	args, bound, ok := c.from.inParameterOrder(fn, c.args)
	if !ok {
		return c, false
	}
	typed := make([]types.Type, len(args))
	for i, at := range bound {
		if typed[i] = args[i].typ; at != unboundArgument {
			typed[i] = c.Args[at]
		}
	}
	c.args, c.Args, c.Names = args, typed, nil
	return c, true
}

func (arg argument) named() bool { return arg.name != token.TextNone }

func (a *Analyzer) inParameterOrder(m codex.Member, args []argument) (ordered []argument, bound []int, ok bool) {
	if spreads(args) {
		return nil, nil, false
	}
	if bound, ok = boundArguments(nil, m, args); !ok {
		return nil, nil, false
	}
	ordered = make([]argument, len(bound))
	for i, at := range bound {
		if at != unboundArgument {
			if args[at].named() && m.Param(i).Flags()&symbols.Variadic != 0 {
				return nil, nil, false
			}
			ordered[i] = args[at]
			ordered[i].name = token.TextNone
			continue
		}
		def := m.Param(i).Default()
		if def.IsNil() {
			return nil, nil, false
		}
		ordered[i] = argument{valued: certain(a.expand(a.arena.Import(def)))}
	}
	return ordered, bound, true
}

func (c Call) position(arg argument) int {
	return slices.IndexFunc(c.args, func(other argument) bool { return other.span == arg.span })
}

type builtinOut func(c Call, arg int) (types.Type, bool)

const (
	functionSort    = "sort"
	functionRsort   = "rsort"
	functionUsort   = "usort"
	functionShuffle = "shuffle"

	functionAsort       = "asort"
	functionArsort      = "arsort"
	functionKsort       = "ksort"
	functionKrsort      = "krsort"
	functionUasort      = "uasort"
	functionUksort      = "uksort"
	functionNatsort     = "natsort"
	functionNatcasesort = "natcasesort"

	functionOpensslEncrypt = "openssl_encrypt"
)

const (
	encryptCipher = 1
	encryptTag    = 5
	cipherModeGCM = "gcm"
	cipherModeCCM = "ccm"
)

var builtinOuts = map[string]builtinOut{
	functionArrayPop:       lastRemoved,
	functionArrayShift:     firstRemoved,
	functionArrayMultisort: multisorted,
	functionIsCallable:     callableName,

	functionArrayPush:    itemsPushed,
	functionArrayUnshift: itemsUnshifted,
	functionArraySplice:  itemsSpliced,

	functionSort:    reindexed,
	functionRsort:   reindexed,
	functionUsort:   reindexed,
	functionShuffle: reindexed,

	functionAsort:       keysKept,
	functionArsort:      keysKept,
	functionKsort:       keysKept,
	functionKrsort:      keysKept,
	functionUasort:      keysKept,
	functionUksort:      keysKept,
	functionNatsort:     keysKept,
	functionNatcasesort: keysKept,
	functionSettype:     settyped,

	functionArrayWalk:          walkedByReference,
	functionArrayWalkRecursive: walkedByReference,

	functionOpensslEncrypt: authenticationTag,
}

func authenticationTag(c Call, arg int) (types.Type, bool) {
	if arg != encryptTag {
		return types.Type{}, false
	}
	written := c.Arena.String(types.NonEmpty)
	var buf [literalBuffer]string
	ciphers, known := literalStrings(buf[:0], c.Args[encryptCipher])
	if !known {
		return c.Arena.Union(written, c.Arena.Null()), true
	}
	tags := c.Arena.Never()
	for _, cipher := range ciphers {
		tag := c.Arena.Null()
		if mode := strings.ToLower(cipher); strings.HasSuffix(mode, cipherModeGCM) || strings.HasSuffix(mode, cipherModeCCM) {
			tag = written
		}
		tags = c.Arena.Union(tags, tag)
	}
	return tags, true
}

type builtinWriting struct{}

func (builtinWriting) Callees() []Callee { return calleesOf(builtinOuts) }

func (builtinWriting) ParameterOut(c Call, arg int) (types.Type, bool) {
	ordered, ok := c.inParameterOrder()
	if !ok {
		return types.Type{}, false
	}
	return builtinOuts[c.Callee.Name](ordered, ordered.position(c.args[arg]))
}

func (w builtinWriting) rewritten(c Call, arg int, from valued, out types.Type) valued {
	switch {
	case from.certain():
		return certain(out)
	case from.native.IsNil():
		return documented(out)
	}
	defer func() { c.Args[arg] = from.typ }()
	c.Args[arg] = from.native
	native, _ := w.ParameterOut(c, arg)
	return normalized(out, native)
}

func calleesOf[V any](table map[string]V) []Callee {
	names := slices.Sorted(maps.Keys(table))
	out := make([]Callee, len(names))
	for i, name := range names {
		out[i] = Callee{Name: name}
	}
	return out
}

func withBuiltins(e Extensions) Extensions {
	e.ReturnTypes = append(slices.Clone(e.ReturnTypes), builtinReturning{}, enumReturning{}, statReturning{}, throwableReturning{}, reflectionReturning{}, dateReturning{}, intervalReturning{}, closureReturning{}, elementReturning{})
	e.ParameterOuts = append(slices.Clone(e.ParameterOuts), builtinWriting{}, regexMatching{})
	e.ParameterTypes = append(slices.Clone(e.ParameterTypes), matchReplacing{}, overloading{}, propertyStoring{})
	e.Specifiers = append(slices.Clone(e.Specifiers), regexMatching{})
	e.ClosureParams = append(slices.Clone(e.ClosureParams), builtinClosureTyping{}, comparatorTyping{})
	e.Checks = append(slices.Clone(e.Checks), castableChecking{}, closureScopeChecking{}, arrayValuesChecking{}, failingChecking{}, defineChecking{}, classAliasChecking{}, forbiddenChecking{}, formattedChecking{}, rejectedChecking{}, regexChecking{}, arrayCallChecking{}, comparisonChecking{}, outputHandlerChecking{})
	return e
}

func lastRemoved(c Call, arg int) (types.Type, bool) {
	if arg != 0 || !c.from.allOf(c.Args[0], slicesInOrder) {
		return entryRemoved(c, arg)
	}
	kept := sliceSpan{offset: c.Arena.IntLit(0), length: c.Arena.IntLit(-1), preserve: true}
	return c.Arena.Map(c.Args[0], func(shape types.Type) (types.Type, bool) {
		spec := c.slicedShape(shape, kept).Spec()
		spec.NextKey = c.nextKeyPopped(shape)
		return c.Arena.Shape(spec), true
	}), true
}

// nextKeyPopped gives the key that appending to a shape goes on from once its last item
// is taken: that one again if it was the last key that was added, or the same as before.
func (c Call) nextKeyPopped(shape types.Type) types.Type {
	var buf [spareIndexes]int64
	counted, ok := c.from.nextIndexes(buf[:0], shape)
	if !ok {
		return c.Arena.Int()
	}
	if shape.Len() > 0 {
		last, isIndex := intKey(shape.At(shape.Len() - 1))
		for i, index := range counted {
			if isIndex && last == index-1 {
				counted[i] = last
			}
		}
	}
	return c.from.oneOfIndexes(counted)
}

func (c Call) shapesLeft(arg int, kept sliceSpan) (types.Type, bool) {
	if arg != 0 || !c.from.allOf(c.Args[0], slicesInOrder) {
		return types.Type{}, false
	}
	return c.Arena.Map(c.Args[0], func(shape types.Type) (types.Type, bool) { return c.slicedShape(shape, kept), true }), true
}

func entryRemoved(c Call, arg int) (types.Type, bool) {
	if arg != 0 {
		return types.Type{}, false
	}
	arrays := c.from.filter(c.Args[0], isArray)
	if arrays.Kind() == types.KindNever {
		return types.Type{}, false
	}
	return c.Arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		key, value := c.from.keyValue(atom)
		if atom.IsList() {
			return c.Arena.CountingLike(c.Arena.BoundedList(c.Arena.ListKey(atom), value, types.MaybeEmpty), atom), true
		}
		return c.Arena.Array(c.Arena.EveryKey(atom, key), value, types.MaybeEmpty), true
	}), true
}

func firstRemoved(c Call, arg int) (types.Type, bool) {
	if left, ok := c.shapesLeft(arg, sliceSpan{offset: c.Arena.IntLit(1)}); ok {
		return left, true
	}
	left, ok := entryRemoved(c, arg)
	if !ok {
		return left, false
	}
	return c.Arena.Map(left, func(atom types.Type) (types.Type, bool) {
		if atom.IsList() {
			return atom, true
		}
		return c.from.renumberedKeys(atom, types.MaybeEmpty), true
	}), true
}

// addedItem is what an argument adds to an array. Before PHP 8.0, null and scalars that are
// unpacked into arguments add nothing, where later versions throw.
type addedItem struct {
	value              types.Type
	optional, repeated bool
}

func (c Call) added() ([]addedItem, bool) {
	var items []addedItem
	for i, arg := range c.args[1:] {
		t := c.Args[i+1]
		if !arg.unpack {
			items = append(items, addedItem{value: t})
			continue
		}
		spread := c.from.withoutScalars(t)
		skipped := spread != t && c.from.cb.Version() < token.PHP80
		if types.IsSealedShape(spread) {
			for item := range spread.Elems() {
				items = append(items, addedItem{value: item.Value(), optional: skipped || item.Optional()})
			}
			continue
		}
		_, value := c.from.keyValue(spread)
		items = append(items, addedItem{value, skipped || !c.from.allOf(spread, types.Type.NonEmpty), true})
	}
	return items, len(items) > 0
}

func (a *Analyzer) appendedItems(array types.Type, items []addedItem) types.Type {
	if slices.ContainsFunc(items, func(i addedItem) bool { return i.repeated }) {
		array = a.unshaped(array)
	}
	for _, item := range items {
		added := a.appended(array, item.value)
		if item.repeated {
			added = a.countedOn(a.unshaped(a.arena.Unbounded(added)))
		}
		array = a.unlessOptional(array, added, item.optional)
	}
	return array
}

// countedOn gives arrays that any number of further items may have been appended to.
func (a *Analyzer) countedOn(arrays types.Type) types.Type {
	return a.arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindArray || atom.IsList() {
			return atom, true
		}
		key, value := a.keyValue(atom)
		return a.arena.Array(a.arena.Union(key, a.appendedKeys(atom, key)), value, types.NonEmptySize), true
	})
}

func (a *Analyzer) unlessOptional(without, with types.Type, optional bool) types.Type {
	if optional {
		return a.arena.Union(without, with)
	}
	return with
}

func (a *Analyzer) unshaped(arrays types.Type) types.Type {
	return a.arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindShape || types.IsEmptyShape(atom) {
			return atom, true
		}
		key, value := a.keyValue(atom)
		if atom.IsList() {
			return a.arena.CountingLike(a.arena.List(value, sizeOf(atom.NonEmpty())), atom), true
		}
		return a.arena.Array(a.arena.EveryKey(atom, key), value, sizeOf(atom.NonEmpty())), true
	})
}

func itemsPushed(c Call, arg int) (types.Type, bool) {
	items, some := c.added()
	if arg != 0 || !some || !c.from.allOf(c.Args[0], isArray) {
		return types.Type{}, false
	}
	return c.from.appendedItems(c.Args[0], items), true
}

func itemsUnshifted(c Call, arg int) (types.Type, bool) {
	items, _ := c.added()
	if arg != 0 || !c.from.allOf(c.Args[0], isArray) {
		return types.Type{}, false
	}
	return c.Arena.Map(c.Args[0], func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindShape || slices.ContainsFunc(items, func(i addedItem) bool { return i.repeated }) {
			if !atom.IsList() {
				atom = c.from.renumberedKeys(atom, sizeOf(atom.NonEmpty()))
			}
			return c.from.appendedItems(atom, items), true
		}
		front := c.from.appendedItems(c.Arena.Shape(types.ShapeSpec{}), items)
		return c.from.concatenated(front, atom), true
	}), true
}

func (a *Analyzer) concatenated(front, shape types.Type) types.Type {
	if shape.Unsealed() {
		key, value := a.keyValue(shape)
		_, first := a.keyValue(front)
		return a.arena.Array(a.arena.Union(a.arena.Int(), key), a.arena.Union(first, value), types.NonEmptySize)
	}
	for item := range shape.Elems() {
		front = a.unlessOptional(front, a.followedBy(front, item), item.Optional())
	}
	return front
}

func (a *Analyzer) followedBy(front, item types.Type) types.Type {
	if isInt(item.Key()) {
		return a.appended(front, item.Value())
	}
	return a.withElement(front, item.Key(), item.Value())
}

const (
	spliceOffset = iota + 1
	spliceLength
	spliceReplacement
)

func itemsSpliced(c Call, arg int) (types.Type, bool) {
	arrays := c.Args[0]
	if arg != 0 || len(c.Args) <= spliceOffset || !c.from.allOf(arrays, isArray) {
		return types.Type{}, false
	}
	span := sliceSpan{offset: c.Args[spliceOffset]}
	if len(c.Args) > spliceLength {
		span.length = c.Args[spliceLength]
	}
	replacement := c.Arena.Shape(types.ShapeSpec{})
	if len(c.Args) > spliceReplacement {
		replacement = c.from.arrayCast(c.Args[spliceReplacement])
	}
	return c.Arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		switch {
		case span.literal() && slicesInOrder(atom) && slicesInOrder(replacement):
			return c.spliced(atom, replacement, span), true
		case types.IsEmptyShape(replacement) && span.fromStart() && span.toEnd():
			return replacement, true
		}
		replacedKey, replaced := c.from.keyValue(c.Arena.Map(replacement, func(items types.Type) (types.Type, bool) { return c.itemsInOrder(items), true }))
		key, value := c.from.keyValue(atom)
		size := sizeOf(c.from.allOf(replacement, types.Type.NonEmpty))
		if value = c.Arena.Union(value, replaced); c.from.allOf(key, isInt) {
			return c.Arena.List(value, size), true
		}
		if isUnknown(key) {
			key = c.Arena.ArrayKey()
		}
		key = c.Arena.Map(key, func(k types.Type) (types.Type, bool) {
			switch {
			case k.Kind() == types.KindArrayKey:
				return c.from.argumentKey(), true
			case isInt(k):
				return c.Arena.IntRange(types.Range{HasMin: true}), true
			}
			return k, true
		})
		return c.Arena.Array(c.Arena.Union(key, replacedKey), value, size), true
	}), true
}

func (c Call) spliced(shape, replacement types.Type, span sliceSpan) types.Type {
	from, to := span.window(shape.Len())
	joined := c.Arena.Shape(types.ShapeSpec{})
	for i := range from {
		joined = c.from.followedBy(joined, shape.At(i))
	}
	for item := range replacement.Elems() {
		joined = c.from.appended(joined, item.Value())
	}
	for i := to; i < shape.Len(); i++ {
		joined = c.from.followedBy(joined, shape.At(i))
	}
	return joined
}

func reindexed(c Call, arg int) (types.Type, bool) {
	if arg != 0 {
		return types.Type{}, false
	}
	arrays := c.from.filter(c.Args[0], isArray)
	if arrays.Kind() == types.KindNever {
		return types.Type{}, false
	}
	return c.Arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		if types.IsEmptyShape(atom) {
			return atom, true
		}
		_, value := c.from.keyValue(atom)
		size := types.MaybeEmpty
		if atom.NonEmpty() {
			size = types.NonEmptySize
		}
		return c.Arena.List(value, size), true
	}), true
}

func keysKept(c Call, arg int) (types.Type, bool) {
	if arg != 0 {
		return types.Type{}, false
	}
	arrays := c.from.filter(c.Args[0], isArray)
	if arrays.Kind() == types.KindNever {
		return types.Type{}, false
	}
	return c.Arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindShape:
			return c.from.reorderedShape(atom), true
		case types.KindList:
		default:
			return atom, true
		}
		size := types.MaybeEmpty
		if atom.NonEmpty() {
			size = types.NonEmptySize
		}
		return c.Arena.Array(c.Arena.IntRange(types.Range{HasMin: true}), atom.Value(), size), true
	}), true
}

func (c Call) unknownArg(i int) bool { return i < len(c.Args) && isUnknown(c.Args[i]) }

func (c Call) arg(i int) (types.Type, bool) {
	if i >= len(c.Args) || isUnknown(c.Args[i]) {
		return types.Type{}, false
	}
	at := slices.IndexFunc(c.args, func(arg argument) bool { return arg.unpack })
	switch {
	case at < 0 || i < at:
		return c.Args[i], true
	case i > at || !c.from.allOf(c.Args[i], isArray):
		return types.Type{}, false
	}
	_, spread := c.from.keyValue(c.Args[i])
	return spread, !isUnknown(spread)
}

func (c Call) intArg(i int) (int64, bool) {
	t, ok := c.arg(i)
	if !ok || t.Kind() != types.KindIntLit {
		return 0, false
	}
	return t.IntValue(), true
}

const noReplacement = -1

const keptByReplacing = types.Lowercase | types.Uppercase

func replacedAt(subjectArg, replaceArg int) builtinReturn {
	return func(c Call) (types.Type, bool) { return replaced(c, subjectArg, c.replacement(replaceArg)) }
}

func translated(c Call) (types.Type, bool) {
	if len(c.Args) == 2 {
		_, pairs := c.from.keyValue(c.Args[1])
		return replaced(c, 0, pairs)
	}
	return replaced(c, 0, c.replacement(2))
}

func replaced(c Call, subjectArg int, replacement types.Type) (types.Type, bool) {
	if subjectArg >= len(c.Args) {
		return types.Type{}, false
	}
	ar, subject := c.Arena, c.Args[subjectArg]
	if isUnknown(subject) {
		return c.from.oneOf(c.Returns), true
	}
	var partBuf, textBuf [foldedParts]types.Type
	parts, texts := partBuf[:0], textBuf[:0]
	for atom := range subject.Atoms() {
		switch {
		case isArray(atom):
			_, value := c.from.keyValue(atom)
			parts = append(parts, ar.Array(replacedKey(ar, atom), ar.String(replacedFlags(value, replacement)), types.MaybeEmpty))
		case atom.Kind() != types.KindNull:
			texts = append(texts, atom)
		}
	}
	if len(texts) > 0 {
		parts = append(parts, ar.String(replacedFlags(ar.Union(texts...), replacement)))
	}
	if !c.from.allOf(subject, isArray) && c.from.anyOf(c.Returns, isNull) {
		parts = append(parts, ar.Null())
	}
	if len(parts) == 0 {
		return types.Type{}, false
	}
	return ar.Union(parts...), true
}

// replacedByEach gives null for an array only before PHP 8.0, where no patterns at all
// were an error.
func replacedByEach(c Call) (types.Type, bool) {
	t, ok := replaced(c, 1, types.Type{})
	if ok && c.from.cb.Version() < token.PHP80 {
		t = c.Arena.Union(t, c.Arena.Null())
	}
	return t, ok
}

func (c Call) replacement(replaceArg int) types.Type {
	if replaceArg == noReplacement || replaceArg >= len(c.Args) {
		return types.Type{}
	}
	t := c.Args[replaceArg]
	if c.from.allOf(t, isArray) {
		_, t = c.from.keyValue(t)
	}
	return t
}

func replacedFlags(subject, replacement types.Type) types.StringFlags {
	from, ok := types.StringFlagsOf(subject)
	with, okWith := types.StringFlagsOf(replacement)
	if !ok || !okWith {
		return 0
	}
	both := from & with
	switch {
	case both&types.NonFalsy != 0:
		return both&keptByReplacing | types.NonFalsy
	case both&types.NonEmpty != 0:
		return both&keptByReplacing | types.NonEmpty
	}
	return both & keptByReplacing
}

func replacedKey(ar *types.Arena, array types.Type) types.Type {
	switch array.Kind() {
	case types.KindArray:
		return array.Key()
	case types.KindList:
		return ar.ListKey(array)
	}
	return ar.ArrayKey()
}

func listKey(ar *types.Arena) types.Type { return ar.IntRange(types.Range{HasMin: true}) }

func convertedValue(convert func(*types.Arena, types.Type) types.Type) builtinReturn {
	return func(c Call) (types.Type, bool) {
		v, ok := c.arg(0)
		if !ok {
			return types.Type{}, false
		}
		return convert(c.Arena, v), true
	}
}

func textValue(c Call) (types.Type, bool) {
	v, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	return c.Arena.ToString(c.from.objectsAsText(v)), true
}

func absolute(c Call) (types.Type, bool) {
	n, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	parts := make([]types.Type, 0, n.NumAtoms())
	for atom := range n.Atoms() {
		abs, ok := absoluteAtom(c.Arena, atom)
		if !ok {
			return types.Type{}, false
		}
		parts = append(parts, abs)
	}
	return c.Arena.Union(parts...), true
}

func absoluteAtom(ar *types.Arena, atom types.Type) (types.Type, bool) {
	switch atom.Kind() {
	case types.KindIntLit:
		if v := atom.IntValue(); v != math.MinInt64 {
			return ar.IntLit(max(v, -v)), true
		}
		return ar.FloatLit(-float64(atom.IntValue())), true
	case types.KindInt:
		return absoluteInts(ar, atom)
	case types.KindFloatLit:
		return ar.FloatLit(math.Abs(atom.FloatValue())), true
	case types.KindFloat:
		return absoluteFloats(ar, atom), true
	}
	return types.Type{}, false
}

func absoluteInts(ar *types.Arena, atom types.Type) (types.Type, bool) {
	r := atom.Range()
	switch {
	case r.HasMin && r.Min >= 0:
		return atom, true
	case r.HasMax && r.Max == math.MinInt64:
		return types.Type{}, false
	}
	inverted := types.Range{Max: -r.Min, HasMax: r.HasMin && r.Min != math.MinInt64}
	if !r.HasMax || r.Max >= 0 {
		return ar.IntRange(types.Range{HasMin: true, Max: max(inverted.Max, r.Max), HasMax: inverted.HasMax && r.HasMax}), true
	}
	return ar.IntRange(types.Range{Min: -r.Max, HasMin: true, Max: inverted.Max, HasMax: inverted.HasMax}), true
}

func absoluteFloats(ar *types.Arena, atom types.Type) types.Type {
	r, ok := atom.FloatRange()
	switch {
	case !ok, r.Min >= 0:
		return atom
	case r.Max <= 0:
		return ar.FloatRange(types.FloatRange{Min: -r.Max, Max: -r.Min})
	}
	return ar.FloatRange(types.FloatRange{Max: max(-r.Min, r.Max)})
}

func base64Decode(c Call) (types.Type, bool) {
	if len(c.Args) > 1 && c.Args[1].Kind() != types.KindFalse {
		return types.Type{}, false
	}
	return c.Arena.String(0), true
}

func countChars(c Call) (types.Type, bool) {
	ar := c.Arena
	mode, ok := c.intArg(1)
	switch {
	case len(c.Args) < 2:
	case !ok:
		return types.Type{}, false
	case mode >= countCharsString:
		return ar.String(0), true
	}
	return ar.Array(ar.Int(), ar.Int(), types.MaybeEmpty), true
}

func pregSplit(c Call) (types.Type, bool) {
	ar := c.Arena
	for _, at := range [...]int{pregSplitLimitArg, pregSplitFlagsArg} {
		if at < len(c.Args) && !c.from.infersAsPsalm() && !c.from.allOf(c.Args[at], func(t types.Type) bool { return isInt(t) || isString(t) }) {
			return ar.Mixed(types.MixedAny), true
		}
	}
	var flags int64
	if len(c.Args) > pregSplitFlagsArg {
		f, ok := c.intArg(pregSplitFlagsArg)
		if !ok {
			return types.Type{}, false
		}
		flags = f
	}
	piece := ar.String(0)
	if flags&pregSplitNoEmpty != 0 {
		piece = ar.String(types.NonEmpty)
	}
	if flags&pregSplitOffsetCapture != 0 {
		items := []types.Type{ar.ShapeItem(ar.IntLit(0), piece, false), ar.ShapeItem(ar.IntLit(1), listKey(ar), false)}
		piece = ar.Shape(types.ShapeSpec{Items: items, List: true})
	}
	size := types.NonEmptySize
	if flags&pregSplitNoEmpty != 0 {
		size = types.MaybeEmpty
	}
	return ar.Union(ar.List(piece, size), ar.False()), true
}

func nonEmptyString(t types.Type) bool {
	switch t.Kind() {
	case types.KindString:
		return t.StringFlags()&types.NonEmpty != 0
	case types.KindStringLit:
		return t.Literal() != token.TextNone
	}
	return false
}

func mbEncoded(c Call) (types.Type, bool) {
	if c.from.infersAsPsalm() {
		return types.Type{}, false
	}
	if len(c.Args) <= mbEncodingArg {
		return c.from.without(c.Returns, types.KindFalse), true
	}
	encoding, ok := c.arg(mbEncodingArg)
	if !ok || !c.from.allOf(encoding, func(t types.Type) bool { return t.Kind() == types.KindStringLit }) {
		return types.Type{}, false
	}
	return c.from.without(c.Returns, types.KindFalse), true
}

func iteratorToArray(c Call) (types.Type, bool) {
	iterated, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	key, value := c.from.keyValue(iterated)
	if len(c.Args) > 1 && c.Args[1].Kind() == types.KindFalse {
		return c.Arena.List(value, types.MaybeEmpty), true
	}
	if len(c.Args) > 1 && c.Args[1].Kind() != types.KindTrue {
		return types.Type{}, false
	}
	return c.Arena.Array(key, value, types.MaybeEmpty), true
}

type caseMode uint8

const (
	unchanged caseMode = iota
	kept
	forced
)

type caseChange struct {
	fold         func(string) string
	lower, upper caseMode
}

func (cc caseChange) returns(c Call) (types.Type, bool) {
	if len(c.Args) == 0 {
		return types.Type{}, false
	}
	in := c.Args[0]
	if folded, ok := foldLiterals(c.Arena, in, cc.fold); ok && len(c.Args) == 1 {
		return folded, true
	}
	flags, ok := types.StringFlagsOf(in)
	if !ok {
		return types.Type{}, false
	}
	out := emptiness(flags)
	if cc.lower == forced || cc.lower == kept && flags&types.Lowercase != 0 {
		out |= types.Lowercase
	}
	if cc.upper == forced || cc.upper == kept && flags&types.Uppercase != 0 {
		out |= types.Uppercase
	}
	return c.Arena.String(out), true
}

func stringLength(c Call) (types.Type, bool) {
	return c.measured(func(text string) (int, bool) { return len(text), true })
}

// characterLength counts characters in UTF-8, the encoding PHP uses unless it is
// configured otherwise.
func characterLength(c Call) (types.Type, bool) {
	if len(c.Args) != 1 {
		return types.Type{}, false
	}
	return c.measured(func(text string) (int, bool) { return utf8.RuneCountInString(text), utf8.ValidString(text) })
}

func (c Call) measured(length func(string) (int, bool)) (types.Type, bool) {
	if len(c.Args) == 0 || isUnknown(c.Args[0]) {
		return types.Type{}, false
	}
	in := c.Arena.ToString(c.Args[0])
	if lengths, ok := literalLengths(c.Arena, in, length); ok {
		return lengths, true
	}
	if flags, ok := types.StringFlagsOf(in); !ok || emptiness(flags) == 0 {
		return types.Type{}, false
	}
	return c.Arena.IntRange(types.Range{Min: 1, HasMin: true}), true
}

func literalLengths(ar *types.Arena, t types.Type, length func(string) (int, bool)) (types.Type, bool) {
	least, most := math.MaxInt, 0
	for i := range t.NumAtoms() {
		if !constantText(t.Atom(i)) {
			return types.Type{}, false
		}
		n, ok := length(t.Atom(i).Literal())
		if !ok {
			return types.Type{}, false
		}
		least, most = min(least, n), max(most, n)
	}
	lengths := ar.Map(t, func(atom types.Type) (types.Type, bool) {
		n, _ := length(atom.Literal())
		return ar.IntLit(int64(n)), true
	})
	if lengths.NumAtoms() == most-least+1 {
		return ar.IntRange(types.Range{Min: int64(least), Max: int64(most), HasMin: true, HasMax: true}), true
	}
	return lengths, true
}

func emptiness(flags types.StringFlags) types.StringFlags {
	switch {
	case flags&types.Numeric != 0:
		return types.Numeric
	case flags&types.NonFalsy != 0:
		return types.NonFalsy
	}
	return flags & types.NonEmpty
}

const foldedParts = 4

func foldLiterals(ar *types.Arena, t types.Type, fold func(string) string) (types.Type, bool) {
	if t.IsNil() {
		return types.Type{}, false
	}
	var buf [foldedParts]types.Type
	parts := buf[:0]
	for atom := range t.Atoms() {
		if !constantText(atom) || !utf8.ValidString(atom.Literal()) {
			return types.Type{}, false
		}
		parts = append(parts, ar.StringLit(fold(atom.Literal())))
	}
	return ar.Union(parts...), true
}

func firstByte(fold func(byte) byte) func(string) string {
	return func(s string) string {
		if s == token.TextNone || fold(s[0]) == s[0] {
			return s
		}
		return string(rune(fold(s[0]))) + s[1:]
	}
}

func firstRune(fold func(rune) rune) func(string) string {
	return func(s string) string {
		r, size := utf8.DecodeRuneInString(s)
		if size == 0 {
			return s
		}
		return string(fold(r)) + s[size:]
	}
}

func ucwords(s string) string {
	b := []byte(s)
	start := true
	for i, c := range b {
		if start {
			b[i] = token.UpperASCII(c)
		}
		start = strings.IndexByte(wordDelimiters, c) >= 0
	}
	return string(b)
}

const (
	explodeSeparatorArg = 0
	explodeStringArg    = 1
	explodeLimitArg     = 2
	piecesWhenContained = 2
	limitedPiecesLimit  = 3
)

func explode(c Call) (types.Type, bool) {
	ar := c.Arena
	separator, ok := c.arg(explodeSeparatorArg)
	if !ok {
		return types.Type{}, false
	}
	flags, ok := types.StringFlagsOf(separator)
	if !ok {
		return types.Type{}, false
	}
	failure := flags&types.NonEmpty == 0
	size := types.NonEmptySize
	limit := int64(math.MaxInt64)
	if len(c.Args) > explodeLimitArg {
		if limit, ok = c.intArg(explodeLimitArg); !ok {
			return types.Type{}, false
		}
		if limit < 0 {
			size = types.MaybeEmpty
		}
	}
	var kept types.StringFlags
	if text, ok := c.arg(explodeStringArg); ok {
		if pieces, ok := c.from.explodedTexts(separator, text, limit); ok {
			return pieces, true
		}
		held, _ := types.StringFlagsOf(text)
		kept = held & (types.Lowercase | types.Uppercase)
	}
	piece := ar.String(kept)
	pieces := ar.List(piece, size)
	contained := limit >= piecesWhenContained && c.provenToContain(explodeStringArg, explodeSeparatorArg)
	switch {
	case contained && limit == piecesWhenContained, limit >= 0 && limit <= limitedPiecesLimit && c.from.infersAsPsalm():
		pieces = limitedPieces(ar, piece, max(int(limit), 1), contained)
	case contained:
		pieces = c.from.holding(pieces, piecesWhenContained)
	}
	if failure {
		return c.withFalse(pieces), true
	}
	return pieces, true
}

func limitedPieces(ar *types.Arena, piece types.Type, limit int, contained bool) types.Type {
	present := 1
	if contained {
		present = piecesWhenContained
	}
	var buf [limitedPiecesLimit]types.Type
	items := buf[:limit]
	for i := range items {
		items[i] = ar.ShapeItem(ar.IntLit(int64(i)), piece, i >= present)
	}
	return ar.Shape(types.ShapeSpec{Items: items, List: true})
}

func (a *Analyzer) explodedTexts(separator, text types.Type, limit int64) (types.Type, bool) {
	if separator.NumAtoms()*text.NumAtoms() > pairedAtomsLimit || !allAtoms(separator, constantText) || !allAtoms(text, constantText) {
		return types.Type{}, false
	}
	var listBuf [pairedAtomsLimit]types.Type
	lists := listBuf[:0]
	for by := range separator.Atoms() {
		for atom := range text.Atoms() {
			if by.Literal() == token.TextNone || strings.Count(atom.Literal(), by.Literal()) >= arrayCountLimit {
				return types.Type{}, false
			}
			lists = append(lists, a.explodedText(atom.Literal(), by.Literal(), limit))
		}
	}
	return a.arena.Union(lists...), true
}

func (a *Analyzer) explodedText(text, by string, limit int64) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for more := true; more; {
		piece, rest := text, token.TextNone
		more = false
		if limit < 0 || int64(len(a.typeBuf)-mark)+1 < limit {
			piece, rest, more = strings.Cut(text, by)
		}
		a.typeBuf = append(a.typeBuf, a.arena.StringLit(piece))
		text = rest
	}
	pieces := a.typeBuf[mark:]
	if limit < 0 {
		pieces = pieces[:max(int64(len(pieces))+limit, 0)]
	}
	return constantList(a.arena, pieces)
}

func raised(c Call) (types.Type, bool) {
	if len(c.Args) != 2 || !c.from.allOf(c.Args[0], isNumber) || !c.from.allOf(c.Args[1], isNumber) {
		return types.Type{}, false
	}
	return c.from.operation(token.Pow, c.Args[0], c.Args[1]), true
}

func implode(c Call) (types.Type, bool) {
	ar := c.Arena
	var separator, array types.Type
	switch len(c.Args) {
	case 1:
		separator, array = ar.StringLit(token.TextNone), c.Args[0]
	case 2:
		separator, array = c.Args[0], c.Args[1]
	default:
		return types.Type{}, false
	}
	if isUnknown(array) || !c.from.allOf(array, isArray) {
		return types.Type{}, false
	}
	if text, ok := joinedLiterals(separator, array); ok {
		return ar.StringLit(text), true
	}
	sep, ok := types.StringFlagsOf(separator)
	if !ok {
		sep = 0
	}
	_, value := c.from.keyValue(array)
	values, ok := types.StringFlagsOf(value)
	if !ok {
		values = 0
	}
	var out types.StringFlags
	if c.from.allOf(array, func(t types.Type) bool { return t.NonEmpty() }) {
		switch {
		case values&types.NonFalsy != 0:
			out |= types.NonFalsy
		case values&types.NonEmpty != 0:
			out |= types.NonEmpty
		}
	}
	out |= separated(sep, array)
	out |= values & sep & (types.Lowercase | types.Uppercase | types.Literal)
	return ar.String(out), true
}

// separated tells what the separators alone make of the joined text: they stand between the
// items even where every item is empty.
func separated(separator types.StringFlags, array types.Type) types.StringFlags {
	fewest := math.MaxInt
	for atom := range array.Atoms() {
		if atom.Kind() != types.KindShape {
			return 0
		}
		fewest = min(fewest, requiredItems(atom))
	}
	switch separators := fewest - 1; {
	case separators > 0 && separator&types.NonFalsy != 0, separators > 1 && emptiness(separator) != 0:
		return types.NonFalsy
	case separators > 0 && emptiness(separator) != 0:
		return types.NonEmpty
	}
	return 0
}

func joinedLiterals(separator, array types.Type) (string, bool) {
	glue, ok := literalText(separator)
	if !ok || array.Kind() != types.KindShape || array.Unsealed() {
		return token.TextNone, false
	}
	var joined strings.Builder
	first := true
	for item := range array.Elems() {
		text, ok := literalText(item.Value())
		if !ok || item.Optional() || joined.Len()+len(glue)+len(text) > types.TextLimit {
			return token.TextNone, false
		}
		if !first {
			joined.WriteString(glue)
		}
		joined.WriteString(text)
		first = false
	}
	return joined.String(), true
}

const (
	functionObStart           = "ob_start"
	functionObGetClean        = "ob_get_clean"
	functionObGetFlush        = "ob_get_flush"
	functionObEndClean        = "ob_end_clean"
	functionObEndFlush        = "ob_end_flush"
	functionObGetContents     = "ob_get_contents"
	functionObGetLength       = "ob_get_length"
	functionJSONEncode        = "json_encode"
	functionJSONDecode        = "json_decode"
	constantJSONThrow         = "JSON_THROW_ON_ERROR"
	jsonEncodeFlagsArg        = 1
	functionGetenv            = "getenv"
	functionCallUserFunc      = "call_user_func"
	functionCallUserFuncArray = "call_user_func_array"
	functionSscanf            = "sscanf"
	functionApcuAdd           = "apcu_add"
	functionApcuDelete        = "apcu_delete"
	functionApcuExists        = "apcu_exists"
	functionApcuStore         = "apcu_store"
	functionFscanf            = "fscanf"
	scanfPattern              = `%(\d*)(\[[^\]]+\]|[cdeEfosux]{1})`
	scanfIntegers             = "doux"
	scanfFloats               = "eEf"
	scanfFormatArg            = 1
	scanfReturningArgs        = 2
	functionPathinfo          = "pathinfo"
	functionStrSplit          = "str_split"
	functionMbStrSplit        = "mb_str_split"
	functionParseURL          = "parse_url"
	functionVersionCompare    = "version_compare"
	functionPHPVersion        = "phpversion"
	functionStrWordCount      = "str_word_count"
	functionRandomInt         = "random_int"
	functionMtRand            = "mt_rand"
	functionRand              = "rand"
	pathinfoAll               = 15
	urlComponentAll           = -1
	urlComponentPort          = 2
	urlPortMax                = 65535
	versionCompareResult      = 1
	pathinfoDirname           = "dirname"
	pathinfoBasename          = "basename"
	pathinfoExtension         = "extension"
	pathinfoFilename          = "filename"
	urlScheme                 = "scheme"
	urlHost                   = "host"
	urlPort                   = "port"
	urlUser                   = "user"
	urlPass                   = "pass"
	urlPath                   = "path"
	urlQuery                  = "query"
	urlFragment               = "fragment"
)

func getenv(c Call) (types.Type, bool) {
	ar := c.Arena
	if len(c.Args) == 0 || c.Args[0].Kind() == types.KindNull {
		return ar.Array(ar.String(0), ar.String(0), types.MaybeEmpty), true
	}
	if _, ok := c.arg(0); !ok || c.from.anyOf(c.Args[0], func(t types.Type) bool { return t.Kind() == types.KindNull }) {
		return types.Type{}, false
	}
	return ar.Union(ar.String(0), ar.False()), true
}

func getCalledClass(c Call) (types.Type, bool) {
	return c.Arena.False(), !c.from.fn.inClass
}

// typeNameOf gives the names of the types that the value may have.
func typeNameOf(c Call) (types.Type, bool) {
	a := c.from
	if len(c.args) == 0 || c.args[0].typ.IsNil() || c.args[0].doubted || a.infersAsPsalm() {
		return types.Type{}, false
	}
	value := a.withOverflow(c.args[0].valued)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, name := range sortedTypeNames {
		if !a.check.Disjoint(value, typeNames[name](c.Arena)) {
			a.typeBuf = append(a.typeBuf, c.Arena.StringLit(name))
		}
	}
	if !a.check.Disjoint(value, c.Arena.Resource(types.AnyResource)) || !a.check.Disjoint(value, c.Arena.Resource(types.ClosedResource)) {
		a.typeBuf = append(a.typeBuf, c.Arena.StringLit(typeNameClosedResource))
	}
	if a.anyOf(value, func(atom types.Type) bool { return atom.Kind() == types.KindMixed }) {
		a.typeBuf = append(a.typeBuf, c.Arena.StringLit(typeNameUnknown))
	}
	return c.Arena.Union(a.typeBuf[mark:]...), len(a.typeBuf) > mark
}

func getClass(c Call) (types.Type, bool) {
	a, ar := c.from, c.Arena
	inTrait := a.traitScope()
	if len(c.Args) == 0 {
		switch {
		case inTrait:
			return ar.ClassString(types.AnyClass, types.Type{}), true
		case a.fn.inClass:
			return ar.ClassStringLit(a.fn.class.Name()), true
		}
		return types.Type{}, false
	}
	object := c.Args[0]
	if object.IsNil() {
		return types.Type{}, false
	}
	if object.Kind() == types.KindNever {
		return object, true
	}
	if inTrait && a.anyOf(object, isThisType) {
		return ar.ClassString(types.AnyClass, types.Type{}), true
	}
	return ar.Map(object, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindObject:
			return ar.ClassString(types.AnyClass, types.Type{}), true
		case a.objectTyped(atom):
			return ar.ClassString(types.AnyClass, atom), true
		case atom.Kind() == types.KindMixed:
			return ar.Union(ar.ClassString(types.AnyClass, types.Type{}), ar.False()), true
		case isTemplate(atom):
			return ar.Union(ar.ClassString(types.AnyClass, atom), ar.False()), true
		case atom.Kind() == types.KindCallable && atom.Form() == types.Closure:
			return ar.ClassStringLit(token.TextClosure), true
		case atom.Kind() == types.KindCallable, atom.Kind() == types.KindIterable:
			return ar.Union(ar.ClassString(types.AnyClass, types.Type{}), ar.False()), true
		}
		return ar.False(), true
	}), true
}

var scanfConversions = regexp.MustCompile(scanfPattern)

func apcuAdd(c Call) (types.Type, bool) {
	return c.perCacheKey(c.Arena.Array(c.Arena.ArrayKey(), c.Arena.Int(), types.MaybeEmpty))
}

func apcuDelete(c Call) (types.Type, bool) {
	return c.perCacheKey(c.Arena.List(c.Arena.String(0), types.MaybeEmpty))
}

func apcuList(c Call) (types.Type, bool) {
	return c.perCacheKey(c.Arena.MixedArray(types.MaybeEmpty))
}

func (c Call) perCacheKey(forKeys types.Type) (types.Type, bool) {
	keys, ok := c.arg(0)
	switch {
	case !ok:
	case c.from.allOf(keys, isArray):
		return forKeys, true
	case !c.from.anyOf(keys, mayBeArray):
		return c.Arena.Bool(), true
	}
	return types.Type{}, false
}

type scanned struct {
	variant func(*types.Arena) types.Type
}

func (s scanned) returns(c Call) (types.Type, bool) {
	ar := c.Arena
	if len(c.args) != scanfReturningArgs {
		if s.variant == nil {
			return types.Type{}, false
		}
		return ar.Union(s.variant(ar), ar.Null()), true
	}
	if format, ok := c.arg(scanfFormatArg); ok && format.Kind() == types.KindStringLit {
		if matches := scanfConversions.FindAllStringSubmatch(format.Literal(), -1); len(matches) > 0 {
			items := make([]types.Type, len(matches))
			for i, m := range matches {
				items[i] = ar.ShapeItem(ar.IntLit(int64(i)), ar.Union(scanfValue(ar, m[1], m[2]), ar.Null()), false)
			}
			return ar.Union(ar.Shape(types.ShapeSpec{Items: items, List: true}), ar.Null()), true
		}
	}
	if s.variant == nil {
		return types.Type{}, false
	}
	return ar.Union(ar.MixedArray(types.MaybeEmpty), ar.Null()), true
}

func scanfValue(ar *types.Arena, length, specifier string) types.Type {
	switch {
	case strings.Contains(scanfIntegers, specifier):
		return ar.Int()
	case strings.Contains(scanfFloats, specifier):
		return ar.Float()
	case length == token.TextNone:
		return ar.String(0)
	}
	if n, _ := strconv.Atoi(length); n > 1 {
		return ar.String(types.NonFalsy)
	}
	return ar.String(types.NonEmpty)
}

func callUserFunc(c Call) (types.Type, bool) {
	if len(c.args) == 0 || c.args[0].unpack {
		return types.Type{}, false
	}
	if !c.from.allOf(c.Args[0], c.from.invokes) {
		c.from.releaseClosures(c.Args[0])
		return c.Arena.ExplicitMixed(), true
	}
	return c.passed(c.args[1:]), true
}

func (c Call) passed(args []argument) types.Type {
	return c.from.callPassed(c.Args[0], args, c.at)
}

func (a *Analyzer) callPassed(callable types.Type, args []argument, at ast.Span) types.Type {
	if a.anyOf(callable, signatureless) {
		a.unprovenCall(subject{value: callable}, at)
	}
	if closure, ok := a.closureOfCallable(callable); ok {
		callable = closure
	}
	if a.infersUndeclared() {
		a.invoked(callable, args)
	}
	return a.callValue(callable, args, at, subject{value: callable})
}

func callUserFuncArray(c Call) (types.Type, bool) {
	if len(c.args) == 0 || c.args[0].unpack {
		return types.Type{}, false
	}
	if !c.from.allOf(c.Args[0], c.from.invokes) {
		c.from.releaseClosures(c.Args[0])
		return types.Type{}, false
	}
	if args, listed := c.listedArguments(); listed {
		return c.passed(args), true
	}
	c.from.releaseClosures(c.Args[0])
	return c.Arena.Mixed(types.MixedAny), true
}

func (c Call) listedArguments() ([]argument, bool) {
	if len(c.args) < 2 {
		return nil, false
	}
	literal, ok := ast.As[ast.Array](c.args[1].value)
	if !ok {
		return c.spreadArguments(c.args[1])
	}
	c.from.quiet++
	defer func() { c.from.quiet-- }()
	args := make([]argument, 0, literal.Items().Len())
	for _, item := range literal.Items().All() {
		if item.IsNil() {
			return nil, false
		}
		at := argument{unpack: item.Unpack(), span: item.Span(), value: item.Value(), typ: c.from.expr(item.Value(), c.scope)}
		if !item.Key().IsNil() {
			key := c.from.arena.CastKey(c.from.expr(item.Key(), c.scope))
			switch name, named := key.StringValue(); {
			case item.Key().Kind() != ast.KindLiteral || name == token.TextNone && named:
				return nil, false
			case named:
				at.name = name
			}
		}
		args = append(args, at)
	}
	return args, true
}

func (c Call) spreadArguments(list argument) ([]argument, bool) {
	if list.unpack || !c.from.allOf(list.typ, types.IsSealedShape) {
		return nil, false
	}
	return []argument{{valued: list.valued, unpack: true, span: list.span}}, true
}

func pathinfo(c Call) (types.Type, bool) {
	ar := c.Arena
	if len(c.Args) > 1 {
		flags, ok := c.intArg(1)
		if !ok {
			return types.Type{}, false
		}
		if flags != pathinfoAll {
			return ar.String(0), true
		}
	}
	item := func(key string, optional bool) types.Type {
		return ar.ShapeItem(ar.StringLit(key), ar.String(0), optional)
	}
	return ar.Shape(types.ShapeSpec{Items: []types.Type{
		item(pathinfoDirname, true), item(pathinfoBasename, false), item(pathinfoExtension, true), item(pathinfoFilename, false),
	}}), true
}

func strSplit(c Call) (types.Type, bool) {
	subject, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	full := c.from.allOf(subject, nonEmptyString)
	if !full && c.from.cb.Version() < token.PHP82 && token.EqualFoldASCII(c.Callee.Name, functionStrSplit) {
		return c.Arena.List(c.Arena.String(0), types.NonEmptySize), true
	}
	return c.Arena.List(c.Arena.String(types.NonEmpty), sizeOf(full)), true
}

func parseURL(c Call) (types.Type, bool) {
	ar := c.Arena
	component := int64(urlComponentAll)
	if len(c.Args) > 1 {
		n, ok := c.intArg(1)
		if !ok {
			return types.Type{}, false
		}
		component = n
	}
	port := ar.IntRange(types.Range{HasMin: true, HasMax: true, Max: urlPortMax})
	if component == urlComponentPort {
		return ar.Union(port, ar.Null(), ar.False()), true
	}
	if component >= 0 {
		return ar.Union(ar.String(0), ar.Null(), ar.False()), true
	}
	item := func(key string, value types.Type) types.Type { return ar.ShapeItem(ar.StringLit(key), value, true) }
	text := ar.String(0)
	shape := ar.Shape(types.ShapeSpec{Items: []types.Type{
		item(urlScheme, text), item(urlHost, text), item(urlPort, port), item(urlUser, text),
		item(urlPass, text), item(urlPath, text), item(urlQuery, text), item(urlFragment, text),
	}})
	return ar.Union(shape, ar.False()), true
}

func strWordCount(c Call) (types.Type, bool) {
	if len(c.Args) < 2 {
		return c.Arena.Int(), true
	}
	format, ok := c.intArg(1)
	if !ok {
		return types.Type{}, false
	}
	if format == 0 {
		return c.Arena.Int(), true
	}
	return types.Type{}, false
}

func randomInt(c Call) (types.Type, bool) {
	low, okLow := c.arg(0)
	high, okHigh := c.arg(1)
	if !okLow || !okHigh {
		return types.Type{}, false
	}
	return c.randomWithin(low, high)
}

func mtRand(c Call) (types.Type, bool) {
	if len(c.Args) == 0 {
		return c.Arena.IntRange(types.Range{HasMin: true}), true
	}
	return randomInt(c)
}

func swappingRand(c Call) (types.Type, bool) {
	low, okLow := c.arg(0)
	high, okHigh := c.arg(1)
	if !okLow || !okHigh {
		return mtRand(c)
	}
	either := c.Arena.Union(low, high)
	return c.randomWithin(either, either)
}

func (c Call) randomWithin(low, high types.Type) (types.Type, bool) {
	lowest, _ := intBounds(low)
	highest, _ := intBounds(high)
	within := types.Range{Min: lowest.Min, HasMin: lowest.HasMin, Max: highest.Max, HasMax: highest.HasMax}
	if within.HasMin && within.HasMax && within.Min > within.Max {
		return types.Type{}, false
	}
	return c.Arena.IntRange(within), true
}

func hexParsed(c Call) (types.Type, bool) {
	if !c.from.infersAsPsalm() {
		return types.Type{}, false
	}
	return c.Arena.Benevolent(c.Returns), true
}

func buffered(c Call) (types.Type, bool) {
	level, ok := c.scope.buffering()
	if !ok || !c.from.check.Contains(c.Arena.IntRange(types.Range{Min: 1, HasMin: true}), level) {
		return types.Type{}, false
	}
	return c.Arena.Benevolent(c.Returns), true
}

// classRelations is class_parents(), class_implements() and class_uses(), which give the names of
// classes by those names.
func classRelations(c Call) (types.Type, bool) {
	classes := c.from.without(c.Returns, types.KindFalse).Value()
	returns := c.Arena.Union(c.Arena.Array(classes, classes, types.MaybeEmpty), c.Arena.False())
	if c.Returns.Benevolent() {
		returns = c.Arena.Benevolent(returns)
	}
	of, ok := c.arg(0)
	switch {
	case !ok:
		return returns, true
	case c.from.allOf(of, isObject):
		return c.from.without(returns, types.KindFalse), true
	case !c.from.allOf(of, func(t types.Type) bool { return isObject(t) || isClassString(t) }):
		return returns, true
	case len(c.Args) > classAutoloadArg && c.Args[classAutoloadArg].Kind() != types.KindTrue:
		return returns, true
	case c.from.infersAsPsalm():
		return c.from.without(returns, types.KindFalse), true
	}
	return c.Arena.Benevolent(returns), true
}

// groupedNumber is number_format(). What it writes is a number again where nothing stands
// between the thousands, and nothing or a dot before the decimals, but for a float that is
// not finite.
func groupedNumber(c Call) (types.Type, bool) {
	point, pointed := c.arg(decimalPointArg)
	between, grouped := c.arg(thousandsArg)
	if !pointed || !grouped || !c.from.allOf(point, separatesDecimals) || !c.from.allOf(between, isEmptyText) {
		return types.Type{}, false
	}
	ar := c.Arena
	numeric := ar.String(types.Numeric)
	if number, ok := c.arg(0); ok && c.from.allOf(number, isInt) {
		return numeric, true
	}
	return c.from.oneOf(numeric, ar.StringLit(writtenInfinity), ar.StringLit(writtenNegativeInfinity), ar.StringLit(writtenNaN)), true
}

func separatesDecimals(atom types.Type) bool {
	return isNull(atom) || isEmptyText(atom) || isTextLiteral(atom) && atom.Literal() == token.Dot.Text()
}

func mbConvertEncoding(c Call) (types.Type, bool) {
	value, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	ar := c.Arena
	converted := c.from.check.Intersect(ar, c.Returns, c.from.anyString(value))
	if converted.Kind() == types.KindNever {
		converted = c.Returns
	}
	if len(c.Args) > encodingFromArg && detectsEncoding(c.Args[encodingFromArg]) {
		return ar.Union(converted, ar.False()), true
	}
	return c.from.without(converted, types.KindFalse), true
}

func detectsEncoding(from types.Type) bool {
	for atom := range from.Atoms() {
		switch {
		case atom.Kind() == types.KindStringLit:
			if text := atom.Literal(); strings.Contains(text, encodingSeparator) || strings.EqualFold(strings.TrimSpace(text), encodingDetect) {
				return true
			}
		case atom.Kind() == types.KindShape:
			if atom.Len() > 1 || atom.Unsealed() {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func (a *Analyzer) anyString(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case isString(atom), isClassString(atom):
			return a.arena.String(0), true
		case atom.Kind() == types.KindArray, atom.Kind() == types.KindList:
			key, value := a.keyValue(atom)
			size := types.MaybeEmpty
			if atom.NonEmpty() {
				size = types.NonEmptySize
			}
			if atom.IsList() {
				return a.arena.List(a.anyString(value), size), true
			}
			return a.arena.Array(key, a.anyString(value), size), true
		}
		return types.Type{}, false
	})
}

func jsonThrowing(flagsArg int) builtinReturn {
	return func(c Call) (types.Type, bool) {
		if flagsArg >= len(c.args) || !c.from.containsConstant(c.args[flagsArg].value, constantJSONThrow) {
			return types.Type{}, false
		}
		return c.from.without(c.Returns, types.KindFalse), true
	}
}
