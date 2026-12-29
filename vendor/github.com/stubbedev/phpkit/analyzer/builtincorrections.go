package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionStrcmp        = "strcmp"
	functionStrcasecmp    = "strcasecmp"
	functionStrncmp       = "strncmp"
	functionStrncasecmp   = "strncasecmp"
	functionStrcoll       = "strcoll"
	functionSubstrCompare = "substr_compare"

	functionSessionCookieParams = "session_get_cookie_params"
	cookieSameSite              = "samesite"

	digestBinaryArg = 1
	callableNameArg = 2
	intvalBaseArg   = 1
	surrogatesFirst = 0xD800
	surrogatesLast  = 0xDFFF
	codepointLast   = 0x10FFFF
)

func byteDifference(c Call) (types.Type, bool) { return c.Arena.Int(), true }

func digest(c Call) (types.Type, bool) {
	if binary, known := c.flagAt(digestBinaryArg); known && !binary {
		return types.Type{}, false
	}
	return c.withFalse(c.Arena.String(types.NonFalsy)), true
}

func sessionCookieParams(c Call) (types.Type, bool) {
	ar := c.Arena
	items := make([]types.Type, 0, c.Returns.Len())
	for item := range c.Returns.Elems() {
		if key := item.Key(); key.Kind() == types.KindStringLit && key.Literal() == cookieSameSite {
			item = ar.ShapeItem(key, ar.Union(item.Value(), ar.StringLit(token.TextNone)), false)
		}
		items = append(items, item)
	}
	return ar.Shape(types.ShapeSpec{Items: items, UnorderedKeys: true}), true
}

func intConverted(c Call) (types.Type, bool) {
	v, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	if base, known := c.intArg(intvalBaseArg); len(c.Args) <= intvalBaseArg || known && base == decimalBase {
		return c.Arena.ToInt(v), true
	}
	return c.Arena.Map(v, func(atom types.Type) (types.Type, bool) {
		if isString(atom) || !isScalarValue(atom) {
			return c.Arena.Int(), true
		}
		return c.Arena.ToInt(atom), true
	}), true
}

func isScalarValue(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit, types.KindBool, types.KindTrue, types.KindFalse, types.KindNull:
		return true
	}
	return false
}

func characterOf(c Call) (types.Type, bool) {
	code, ok := c.arg(0)
	if !ok || len(c.Args) > mbEncodingArg {
		return types.Type{}, false
	}
	within, ok := intBounds(code)
	encodes := ok && within.HasMin && within.HasMax && within.Min >= 0 && (within.Max < surrogatesFirst || within.Min > surrogatesLast && within.Max <= codepointLast)
	if !encodes {
		return types.Type{}, false
	}
	return c.from.without(c.Returns, types.KindFalse), true
}

// substituteCharacter leaves out the bool that only setting the character gives.
func substituteCharacter(c Call) (types.Type, bool) {
	if set, ok := c.arg(0); len(c.args) > 0 && (!ok || !c.from.allOf(set, isNull)) {
		return types.Type{}, false
	}
	return c.from.without(c.Returns, types.KindBool), true
}

func unshiftedCount(c Call) (types.Type, bool) {
	if len(c.args) > 1 && !c.args[1].unpack {
		return types.Type{}, false
	}
	return c.Arena.IntRange(types.Range{HasMin: true}), true
}

func callableName(c Call, arg int) (types.Type, bool) {
	if arg != callableNameArg {
		return types.Type{}, false
	}
	return c.Arena.String(0), true
}

func multisorted(c Call, arg int) (types.Type, bool) {
	arrays := c.Args[arg]
	if arrays.IsNil() || !c.from.allOf(arrays, isArray) {
		return types.Type{}, false
	}
	return c.Arena.Map(arrays, func(atom types.Type) (types.Type, bool) {
		return c.from.renumberedKeys(atom, sizeOf(atom.NonEmpty())), true
	}), true
}

func (a *Analyzer) renumberedKeys(array types.Type, size types.Size) types.Type {
	key, value := a.keyValue(array)
	if array.IsList() || a.allOf(key, isInt) {
		return a.arena.List(value, size)
	}
	key = a.arena.Map(key, func(atom types.Type) (types.Type, bool) {
		switch {
		case isTemplate(atom):
			return atom, true
		case isInt(atom):
			return a.arena.IntRange(types.Range{HasMin: true}), true
		case atom.Kind() == types.KindArrayKey || isUnknown(atom):
			return a.argumentKey(), true
		}
		return types.Type{}, false
	})
	return a.arena.Array(key, value, size)
}

// recountedKey gives the keys of an array once the items that have no string as key are
// counted anew behind others, so that nothing tells how many come first.
func (a *Analyzer) recountedKey(key types.Type) types.Type {
	return a.arena.Map(key, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindIntLit || atom.Kind() == types.KindInt && !types.Equal(atom, a.arena.Int()) {
			return a.arena.IntRange(types.Range{HasMin: true}), true
		}
		return atom, true
	})
}

func (a *Analyzer) reorderedShape(shape types.Type) types.Type {
	if shape.Len() < 2 {
		return shape
	}
	items := make([]types.Type, 0, shape.Len())
	for item := range shape.Elems() {
		items = append(items, item)
	}
	spec := types.ShapeSpec{Items: items, Unsealed: shape.Unsealed(), NonEmpty: shape.NonEmpty(), UnorderedKeys: true}
	if shape.Unsealed() {
		spec.RestKey, spec.RestValue = shape.Key(), shape.Value()
	}
	return a.arena.Shape(spec)
}

const (
	functionArrayWalkRecursive   = "array_walk_recursive"
	methodBindParam              = "bindparam"
	functionMysqliStmtBindParams = "mysqli_stmt_bind_param"
	methodBindParams             = "bind_param"
)

func (a *Analyzer) builtinWrites(by subject, given, declared types.Type) types.Type {
	lowered := a.hooks.lowered(by.name)
	if _, hooked := builtinOuts[string(lowered)]; hooked && by.class == token.TextNone || onlyReads[string(lowered)] || declared.IsNil() {
		return given
	}
	return a.arena.Union(given, a.expand(declared))
}

var onlyReads = map[string]bool{
	functionEnd: true, functionPrev: true, functionNext: true, functionReset: true,
	functionArrayWalk: true, functionArrayWalkRecursive: true, functionStreamSelect: true,
	functionMysqliStmtBindParams: true, methodBindParams: true, methodBindParam: true, token.TextExtract: true,
}

var positionMethods = [...]string{methodCurrent, methodKey, methodSend, methodThrow}

func readsPosition(c callee) bool {
	return c.subject.class != token.TextNone && givesPositionBy(c.subject.name)
}

// givesPositionBy tells of the methods that give what an iterator is at, or a generator once it
// has run on.
func givesPositionBy(method string) bool {
	return slices.ContainsFunc(positionMethods[:], func(name string) bool { return strings.EqualFold(name, method) })
}

func (a *Analyzer) pastEnd(c callee, result types.Type) types.Type {
	switch {
	case !readsPosition(c):
		return result
	case result.Kind() == types.KindNever:
		return a.arena.Null()
	case a.infersAsPsalm() && !c.class.Extends(token.TextFilterIterator):
		return a.arena.Union(result, a.arena.Null())
	}
	return result
}
