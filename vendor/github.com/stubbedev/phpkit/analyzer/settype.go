package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionSettype = "settype"
	settypeCastArg  = 1
)

var settypeCasts = map[string]token.Kind{
	token.TextBool:    token.BoolCast,
	token.TextBoolean: token.BoolCast,
	token.TextInt:     token.IntCast,
	token.TextInteger: token.IntCast,
	token.TextFloat:   token.FloatCast,
	token.TextDouble:  token.FloatCast,
	token.TextString:  token.StringCast,
	token.TextArray:   token.ArrayCast,
	token.TextObject:  token.ObjectCast,
	token.TextNull:    token.UnsetCast,
}

func settyped(c Call, arg int) (types.Type, bool) {
	if arg != 0 {
		return types.Type{}, false
	}
	name, _ := c.arg(settypeCastArg)
	to, ok := settypeCasts[name.Literal()]
	if name.Kind() != types.KindStringLit || !ok || c.from.failsCast(to, c.Args[arg]) {
		return c.Arena.Mixed(types.MixedAny), true
	}
	return c.from.castTo(to, c.from.orMixed(c.Args[arg])), true
}

func (a *Analyzer) failsCast(to token.Kind, operand types.Type) bool {
	switch to {
	case token.IntCast, token.FloatCast:
		return a.anyOf(operand, isObject)
	case token.StringCast:
		return a.anyOf(operand, isObject) || a.anyOf(operand, isArray)
	}
	return false
}
