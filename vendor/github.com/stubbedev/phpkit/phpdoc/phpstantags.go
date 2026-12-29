package phpdoc

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	nameIgnore         = "ignore"
	nameIgnoreNextLine = "ignore-next-line"
	nameIgnoreLine     = "ignore-line"
)

var phpstanTags = func() map[string]struct{} {
	known := map[string]struct{}{}
	for _, name := range [...]string{
		nameParam, nameParamOut, nameVar, nameExtends, nameImplements, nameUse,
		nameTemplate, nameTemplateContravariant, nameTemplateCovariant, nameReturn, nameThrows,
		nameIgnore, nameIgnoreNextLine, nameIgnoreLine, nameMethod, namePure, nameImpure, nameImmutable,
		nameType, nameImportType, nameProperty, namePropertyRead, namePropertyWrite, nameConsistentConstructor,
		nameAssert, nameAssertIfTrue, nameAssertIfFalse, nameSelfOut, nameThisOut,
		nameAllowPrivateMutation, token.TextReadonly, nameReadonlyAllowPrivateMutation,
		nameRequireExtends, nameRequireImplements, nameSealed,
		nameParamImmediatelyInvokedCallable, nameParamLaterInvokedCallable, nameParamClosureThis,
		namePureUnlessCallableIsImpure, namePureUnlessParameterPassed, nameAllMethodsPure, nameAllMethodsImpure,
	} {
		known[name] = struct{}{}
	}
	return known
}()

// UnknownPHPStanTag tells whether a name without its @ starts with phpstan- and is not one
// that PHPStan has.
func UnknownPHPStanTag(name string) bool {
	rest, prefixed := strings.CutPrefix(name, prefixPHPStan)
	_, known := phpstanTags[rest]
	return prefixed && !known
}

// NamesUnknownPHPStanTag tells whether any tag in a text is an UnknownPHPStanTag.
func NamesUnknownPHPStanTag(text string) bool {
	for {
		at := strings.Index(text, TextPHPStanTag)
		if at < 0 {
			return false
		}
		text = text[at:]
		end := len(TextPHPStanTag)
		for end < len(text) && (isIdentPart(text[end]) || text[end] == token.CharMinus) {
			end++
		}
		if UnknownPHPStanTag(text[1:end]) {
			return true
		}
		text = text[end:]
	}
}
