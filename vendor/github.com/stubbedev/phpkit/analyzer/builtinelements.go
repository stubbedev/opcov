package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const methodCreateElement = "createElement"

type elementReturning struct{}

func (elementReturning) Callees() []Callee {
	return []Callee{{Class: token.TextDOMDocument, Name: methodCreateElement}}
}

// ReturnType leaves out false, which DOMDocument gives only for a name that XML does not allow.
func (elementReturning) ReturnType(c Call) (types.Type, bool) {
	name, ok := c.arg(0)
	if !ok || !c.from.literalText(name, namesElement) {
		return types.Type{}, false
	}
	return c.from.without(c.Returns, types.KindFalse), true
}

// namesElement tells whether a document creates an element of a name, in which a colon counts
// as a letter.
func namesElement(name string) bool {
	return asciiXMLName(strings.Map(func(c rune) rune {
		if c == token.CharColon {
			return token.CharUnderscore
		}
		return c
	}, name))
}
