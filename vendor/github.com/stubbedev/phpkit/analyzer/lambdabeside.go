package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// keyParam is the parameter of a callback that a function gives the key of an item, or tells
// that none or that any may be.
type keyParam int

const (
	keyNowhere  keyParam = -1
	keyAnywhere keyParam = -2
	afterValue  keyParam = 1
)

// keyParams tells of the functions that go over one array and take what they call for each item.
// What compares keys is given two.
var keyParams = map[string]keyParam{
	functionArrayFind: afterValue, functionArrayFindKey: afterValue, functionArrayAny: afterValue, functionArrayAll: afterValue,
	functionArrayWalk: afterValue, functionArrayWalkRecursive: afterValue,
	functionArrayMap: keyNowhere, functionArrayReduce: keyNowhere, functionUsort: keyNowhere, functionUasort: keyNowhere,
	functionUksort: keyAnywhere,
}

// lambdaBeside is what the arguments for the parameters of a lambda may be beside their types: the
// keys that are handed on to it, and the items that hold what was a key.
type lambdaBeside struct {
	keys, items overflow
	key         keyParam
}

func (b lambdaBeside) of(param int) overflow {
	if b.key == keyAnywhere || b.key == keyParam(param) {
		return b.keys | b.items
	}
	return b.items
}

// besideHanded gives what the arguments beside a lambda may hand on to it that their types do not say.
func (a *Analyzer) besideHanded(d declared, lambda int, args []argument) lambdaBeside {
	beside, walksWithin := lambdaBeside{key: keyNowhere}, a.builtinNamed(d) == functionArrayWalkRecursive
	for i := range args {
		if given := &args[i]; i != lambda && !given.typ.IsNil() && a.anyOf(given.typ, isArray) {
			key, value := a.iterateValue(given.valued)
			beside.keys |= key.overflows & readAsKey
			if walksWithin && a.keyedByTextWithin(value.typ, 0) {
				beside.keys |= readAsKey
			}
			beside.items |= given.overflows & readAsKey
		}
	}
	if beside.keys != inRange {
		beside.key = a.keyParamOf(d, lambda, args)
	}
	return beside
}

// keyedByTextWithin tells whether an array that a value holds, however deep, has only strings for
// keys that may be an int for PHP.
func (a *Analyzer) keyedByTextWithin(t types.Type, depth int) bool {
	return depth < deepestLeaves && !t.IsNil() && a.anyOf(t, func(atom types.Type) bool {
		if !isArray(atom) {
			return false
		}
		key, value := a.iterate(atom)
		return onlyKeyText(key) || a.keyedByTextWithin(value, depth+1)
	})
}

// builtinNamed gives the name of a function that is one of PHP's own.
func (a *Analyzer) builtinNamed(d declared) string {
	if d.kind != FunctionCall || !d.ok || !a.cb.Builtin(d.member.File()) {
		return token.TextNone
	}
	return d.member.Name()
}

func (a *Analyzer) keyParamOf(d declared, lambda int, args []argument) keyParam {
	name := a.builtinNamed(d)
	if name == functionArrayFilter {
		c := a.hookCall(Call{Kind: d.kind, Callee: d.callee()}, args, d.at)
		defer a.dropCall(c)
		by, known := c.filteredBy()
		if !known {
			return keyAnywhere
		}
		_, key := by.positions()
		return keyParam(key)
	}
	if by, ok := comparators[name]; ok {
		if at := lambda - (len(args) - len(by)); at >= 0 && by[at] == comparesValues {
			return keyNowhere
		}
		return keyAnywhere
	}
	if key, ok := keyParams[name]; ok {
		return key
	}
	return keyAnywhere
}
