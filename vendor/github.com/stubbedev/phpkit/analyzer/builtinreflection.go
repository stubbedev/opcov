package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodGetName       = "getName"
	methodGetStartLine  = "getStartLine"
	methodGetEndLine    = "getEndLine"
	methodGetInterfaces = "getInterfaces"
	methodGetTraits     = "getTraits"
)

// reflectionReturning tells what PHP's own methods return more precisely than their
// signature, which is all that a method overriding them has to keep.
type reflectionReturning struct{}

func (reflectionReturning) Callees() []Callee {
	return []Callee{
		{Class: token.TextReflectionConst, Name: methodGetName},
		{Class: token.TextReflectionFuncAbstract, Name: methodGetStartLine},
		{Class: token.TextReflectionFuncAbstract, Name: methodGetEndLine},
		{Class: token.TextReflectionClass, Name: methodGetStartLine},
		{Class: token.TextReflectionClass, Name: methodGetEndLine},
		{Class: token.TextReflectionClass, Name: methodGetInterfaces},
		{Class: token.TextReflectionClass, Name: methodGetTraits},
	}
}

func (reflectionReturning) ReturnType(c Call) (types.Type, bool) {
	k, known := c.from.classNamed(c.Callee.Class)
	if !known {
		return types.Type{}, false
	}
	look, found := k.Method(c.Callee.Name)
	if !found || !c.from.cb.Builtin(look.Member().File()) {
		return types.Type{}, false
	}
	ar := c.Arena
	switch look.Name() {
	case methodGetName:
		return ar.String(types.NonEmpty), true
	case methodGetInterfaces:
		return c.keyedBy(types.InterfaceOnly), true
	case methodGetTraits:
		return c.keyedBy(types.TraitOnly), true
	}
	return c.withFalse(ar.IntRange(types.Range{Min: 1, HasMin: true})), true
}

func (c Call) keyedBy(names types.ClassFilter) types.Type {
	_, reflected := c.from.keyValue(c.Returns)
	return c.Arena.Array(c.Arena.ClassString(names, types.Type{}), reflected, types.MaybeEmpty)
}
