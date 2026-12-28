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
	functionClassImplements     = "class_implements"
	functionClassUses           = "class_uses"
	functionClassParents        = "class_parents"
	classAutoloadArg            = 1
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
	functionSubstrReplace:       replacedAt(0, 1),
	functionStrtr:               translated,
	functionConstant:            constantNamed,
	functionHrtime:              hrtime,
	functionAbs:                 absolute,
	functionHexDec:              hexParsed,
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
	functionCompact:             compactVariables,
	functionArrayReplace:        arrayReplace,
	functionArrayMerge:          arrayMerge,
	functionArrayPop:            lastEdge.taken,
	functionArrayShift:          firstEdge.taken,
	functionArrayRand:           arrayRand,
	functionArrayChangeKeyCase:  arrayChangeKeyCase,
	functionArrayCountValues:    arrayCountValues,
	functionArraySum:            arrayArithmetic,
	functionArrayProduct:        arrayArithmetic,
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
	functionJSONDecode:          jsonThrowing(jsonDecodeFlagsArg),
	functionObGetFlush:          buffered,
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
	first := slices.IndexFunc(c.args, func(arg argument) bool { return arg.name != token.TextNone })
	if first < 0 {
		return c, true
	}
	fn, ok := c.from.cb.Function(c.Callee.Name)
	if !ok || slices.ContainsFunc(c.args, func(arg argument) bool { return arg.unpack }) {
		return c, false
	}
	for first < min(len(c.args), fn.NumParams()) && c.args[first].name == fn.Param(first).Name() {
		first++
	}
	left := len(c.args) - first
	if left == 0 {
		return c, true
	}
	given, givenTypes := c.args[first:], c.Args[first:]
	args, typed := slices.Clone(c.args[:first]), slices.Clone(c.Args[:first])
	for i := first; left > 0; i++ {
		if i == fn.NumParams() {
			return c, false
		}
		p := fn.Param(i)
		if at := slices.IndexFunc(given, func(arg argument) bool { return arg.name == p.Name() }); at >= 0 {
			args, typed = append(args, given[at]), append(typed, givenTypes[at])
			left--
			continue
		}
		if p.Default().IsNil() {
			return c, false
		}
		def := c.from.expand(c.Arena.Import(p.Default()))
		args, typed = append(args, argument{valued: certain(def)}), append(typed, def)
	}
	c.args, c.Args, c.Names = args, typed, nil
	return c, true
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
	e.ReturnTypes = append(slices.Clone(e.ReturnTypes), builtinReturning{}, enumReturning{}, statReturning{}, throwableReturning{}, dateReturning{}, intervalReturning{}, closureReturning{})
	e.ParameterOuts = append(slices.Clone(e.ParameterOuts), builtinWriting{}, regexMatching{})
	e.ParameterTypes = append(slices.Clone(e.ParameterTypes), matchReplacing{}, overloading{}, propertyStoring{})
	e.Specifiers = append(slices.Clone(e.Specifiers), regexMatching{})
	e.ClosureParams = append(slices.Clone(e.ClosureParams), builtinClosureTyping{}, comparatorTyping{})
	e.Checks = append(slices.Clone(e.Checks), castableChecking{}, closureScopeChecking{}, arrayValuesChecking{}, defineChecking{}, classAliasChecking{}, forbiddenChecking{}, formattedChecking{}, rejectedChecking{}, regexChecking{}, arrayCallChecking{}, comparisonChecking{})
	return e
}

func lastRemoved(c Call, arg int) (types.Type, bool) {
	kept := sliceSpan{offset: c.Arena.IntLit(0), length: c.Arena.IntLit(-1), preserve: true}
	if c.from.allOf(c.Args[0], popsNextKey) {
		if left, ok := c.shapesLeft(arg, kept); ok {
			return left, true
		}
	}
	return entryRemoved(c, arg)
}

func popsNextKey(shape types.Type) bool {
	return shape.Len() == 0 || shape.IsList() || !isInt(shape.At(shape.Len()-1).Key())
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
			return c.Arena.BoundedList(c.Arena.ListKey(atom), value, types.MaybeEmpty), true
		}
		return c.Arena.Array(key, value, types.MaybeEmpty), true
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

type addedItem struct {
	value              types.Type
	optional, repeated bool
}

func (c Call) added() ([]addedItem, bool) {
	var items []addedItem
	for i, arg := range c.args[1:] {
		t := c.Args[i+1]
		switch {
		case !arg.unpack:
			items = append(items, addedItem{value: t})
		case types.IsSealedShape(t):
			for item := range t.Elems() {
				items = append(items, addedItem{value: item.Value(), optional: item.Optional()})
			}
		default:
			_, value := c.from.keyValue(t)
			items = append(items, addedItem{value, !c.from.allOf(t, types.Type.NonEmpty), true})
		}
	}
	return items, len(items) > 0
}

func (a *Analyzer) appendedItems(array types.Type, items []addedItem) types.Type {
	if slices.ContainsFunc(items, func(i addedItem) bool { return i.repeated }) {
		array = a.unshaped(array)
	}
	for _, item := range items {
		array = a.unlessOptional(array, a.appended(array, item.value), item.optional)
	}
	return array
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
			return a.arena.List(value, sizeOf(atom.NonEmpty())), true
		}
		return a.arena.Array(key, value, sizeOf(atom.NonEmpty())), true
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
		replacedKey, replaced := c.from.keyValue(replacement)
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
	for i := range c.Returns.NumAtoms() {
		if atom := c.Returns.Atom(i); atom.Kind() == types.KindNull {
			parts = append(parts, atom)
			break
		}
	}
	if len(parts) == 0 {
		return types.Type{}, false
	}
	return ar.Union(parts...), true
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

func arraySearch(c Call) (types.Type, bool) {
	haystack, ok := c.arg(1)
	if !ok || !c.from.allOf(haystack, isArray) {
		return types.Type{}, false
	}
	key, _ := c.from.keyValue(haystack)
	return c.Arena.Union(key, c.Arena.False()), true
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
		if at < len(c.Args) && !c.from.infersFromValidParts() && !c.from.allOf(c.Args[at], func(t types.Type) bool { return isInt(t) || isString(t) }) {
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
	explodedTextsLimit  = 16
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
	case contained && limit == piecesWhenContained, limit >= 0 && limit <= limitedPiecesLimit && c.from.infersFromValidParts():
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
	if separator.NumAtoms()*text.NumAtoms() > explodedTextsLimit || !allAtoms(separator, constantText) || !allAtoms(text, constantText) {
		return types.Type{}, false
	}
	var listBuf [explodedTextsLimit]types.Type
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
	out |= values & sep & (types.Lowercase | types.Uppercase | types.Literal)
	return ar.String(out), true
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
		if !ok || item.Optional() {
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
	jsonDecodeFlagsArg        = 3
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
		return c.Arena.ExplicitMixed(), true
	}
	return c.passed(c.args[1:]), true
}

func (c Call) passed(args []argument) types.Type {
	callable := c.Args[0]
	if closure, ok := c.from.closureOfCallable(callable); ok {
		callable = closure
	}
	return c.from.callValue(callable, args, c.at, subject{value: callable})
}

func callUserFuncArray(c Call) (types.Type, bool) {
	if len(c.args) == 0 || c.args[0].unpack || !c.from.allOf(c.Args[0], c.from.invokes) {
		return types.Type{}, false
	}
	if args, listed := c.listedArguments(); listed {
		return c.passed(args), true
	}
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

// spreadArguments passes the items of an array whose type names each of them
// the way unpacking it into the call would.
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
	return c.Arena.List(c.Arena.String(types.NonEmpty), sizeOf(c.from.allOf(subject, nonEmptyString))), true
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

func versionCompare(c Call) (types.Type, bool) {
	ar := c.Arena
	if len(c.Args) < 3 {
		return ar.IntRange(types.Range{Min: -versionCompareResult, Max: versionCompareResult, HasMin: true, HasMax: true}), true
	}
	if _, ok := c.arg(2); !ok || c.from.anyOf(c.Args[2], func(t types.Type) bool { return t.Kind() == types.KindNull }) {
		return types.Type{}, false
	}
	return ar.Bool(), true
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
	if !c.from.infersFromValidParts() {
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

func classRelations(c Call) (types.Type, bool) {
	of, ok := c.arg(0)
	switch {
	case !ok:
		return types.Type{}, false
	case c.from.allOf(of, isObject):
		return c.from.without(c.Returns, types.KindFalse), true
	case !c.from.allOf(of, func(t types.Type) bool { return isObject(t) || isClassString(t) }):
		return types.Type{}, false
	case len(c.Args) > classAutoloadArg && c.Args[classAutoloadArg].Kind() != types.KindTrue:
		return c.Returns, true
	}
	return c.from.oneOf(c.Returns), true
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
