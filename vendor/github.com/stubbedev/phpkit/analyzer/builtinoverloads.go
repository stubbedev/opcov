package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	extremeValues = 0

	localeNames     = 1
	localeFallbacks = 2

	methodSetValue  = "setValue"
	storedInto      = 0
	storedArguments = 2

	functionCtypeAlnum  = "ctype_alnum"
	functionCtypeAlpha  = "ctype_alpha"
	functionCtypeCntrl  = "ctype_cntrl"
	functionCtypeDigit  = "ctype_digit"
	functionCtypeGraph  = "ctype_graph"
	functionCtypeLower  = "ctype_lower"
	functionCtypePrint  = "ctype_print"
	functionCtypePunct  = "ctype_punct"
	functionCtypeSpace  = "ctype_space"
	functionCtypeUpper  = "ctype_upper"
	functionCtypeXdigit = "ctype_xdigit"
)

var overloadedParameters = map[string]func(c Call, param int) (types.Type, bool){
	functionCtypeAlnum:         textParameter,
	functionCtypeAlpha:         textParameter,
	functionCtypeCntrl:         textParameter,
	functionCtypeDigit:         textParameter,
	functionCtypeGraph:         textParameter,
	functionCtypeLower:         textParameter,
	functionCtypePrint:         textParameter,
	functionCtypePunct:         textParameter,
	functionCtypeSpace:         textParameter,
	functionCtypeUpper:         textParameter,
	functionCtypeXdigit:        textParameter,
	functionFilePutContents:    contentsParameter,
	functionMin:                extremesParameter,
	functionMax:                extremesParameter,
	functionSetlocale:          localeParameter,
	functionArrayMap:           itemsParameter,
	functionArrayFilter:        itemsParameter,
	functionArrayFind:          itemsParameter,
	functionArrayFindKey:       itemsParameter,
	functionArrayAny:           itemsParameter,
	functionArrayAll:           itemsParameter,
	functionArrayWalk:          itemsParameter,
	functionArrayWalkRecursive: itemsParameter,
}

type overloading struct{}

func (overloading) Callees() []Callee { return calleesOf(overloadedParameters) }

func (overloading) ParameterType(c Call, param int) (types.Type, bool) {
	return overloadedParameters[c.Callee.Name](c, param)
}

func extremesParameter(c Call, param int) (types.Type, bool) {
	if param != extremeValues || len(c.args) != 1 {
		return types.Type{}, false
	}
	if only := c.args[extremeValues]; only.unpack || only.name != token.TextNone {
		return types.Type{}, false
	}
	return c.Arena.MixedArray(types.NonEmptySize), true
}

func itemsParameter(c Call, param int) (types.Type, bool) {
	typing := builtinClosureParams[c.Callee.Name]
	if param != typing.arg {
		return types.Type{}, false
	}
	ordered, ok := c.inParameterOrder()
	if !ok {
		return types.Type{}, false
	}
	if walked, ok := ordered.arg(iteratedArg); ok && c.from.hidesAsPsalm() && c.from.anyOf(walked, isObject) {
		return types.Type{}, false
	}
	passed, ok := typing.types(ordered)
	if !ok {
		return types.Type{}, false
	}
	for i, t := range passed {
		passed[i] = c.Arena.Param(types.ParamSpec{Type: t})
	}
	return c.Arena.Map(c.param, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindCallable {
			return types.Type{}, false
		}
		return c.Arena.Callable(types.CallableSpec{Form: atom.Form(), Signature: true, Params: passed, Return: c.from.orMixed(atom.Return())}), true
	}), true
}

func textParameter(c Call, param int) (types.Type, bool) {
	return c.Arena.String(0), param == firstArg && c.from.infersAsPsalm()
}

func contentsParameter(c Call, param int) (types.Type, bool) {
	if param != secondArg || !c.from.infersAsPsalm() {
		return types.Type{}, false
	}
	text := c.Arena.String(0)
	return c.Arena.Union(c.Arena.Array(c.Arena.ArrayKey(), text, types.MaybeEmpty), c.Arena.Resource(types.AnyResource), text), true
}

func localeParameter(c Call, param int) (types.Type, bool) {
	name := c.Arena.String(0)
	switch {
	case param == localeFallbacks:
		return name, true
	case param != localeNames:
		return types.Type{}, false
	case len(c.args) > localeFallbacks:
		return c.Arena.Union(name, c.Arena.Null()), true
	}
	names := c.Arena.MixedArray(types.MaybeEmpty)
	return c.Arena.Union(names, name, c.Arena.Null()), true
}

type propertyStoring struct{}

func (propertyStoring) Callees() []Callee {
	return []Callee{{Class: token.TextReflectionProp, Name: methodSetValue}}
}

func (propertyStoring) ParameterType(c Call, param int) (types.Type, bool) {
	if param != storedInto || len(c.args) < storedArguments {
		return types.Type{}, false
	}
	return c.Arena.Union(c.Arena.Object(), c.Arena.Null()), true
}
