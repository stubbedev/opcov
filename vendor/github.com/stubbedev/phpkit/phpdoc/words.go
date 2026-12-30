package phpdoc

import "github.com/stubbedev/phpkit/token"

const (
	utf8Start   = 0x80
	TextTagMark = "@"

	nameTemplateCovariant     = "template-covariant"
	nameTemplateContravariant = "template-contravariant"
	tagLabelOther             = "other"
	nameParam                 = "param"
	nameReturn                = "return"
	nameVar                   = "var"
	nameThrows                = "throws"
	nameProperty              = "property"
	namePropertyRead          = "property-read"
	namePropertyWrite         = "property-write"
	nameMethod                = "method"
	nameTemplate              = "template"
	nameExtends               = "extends"
	nameTemplateExtends       = "template-extends"
	nameInherits              = "inherits"
	nameImplements            = "implements"
	nameTemplateImplements    = "template-implements"
	nameUse                   = "use"
	nameTemplateUse           = "template-use"
	nameMixin                 = "mixin"
	nameType                  = "type"
	nameImportType            = "import-type"
	nameAssert                = "assert"
	nameAssertIfTrue          = "assert-if-true"
	nameAssertIfFalse         = "assert-if-false"
	nameParamOut              = "param-out"
	nameParamClosureThis      = "param-closure-this"
	nameSelfOut               = "self-out"
	nameThisOut               = "this-out"
	nameDeprecated            = "deprecated"
	nameInternal              = "internal"
	nameImmutable             = "immutable"
	nameNoNamedArguments      = "no-named-arguments"
	namePure                  = "pure"
	nameConsistentConstructor = "consistent-constructor"
	nameImpure                = "impure"
	nameRequireExtends        = "require-extends"
	nameRequireImplements     = "require-implements"
	nameSealed                = "sealed"
	nameSince                 = token.TextSince
	nameRemoved               = "removed"
	nameInheritors            = "inheritors"

	nameParamImmediatelyInvokedCallable = "param-immediately-invoked-callable"
	nameParamLaterInvokedCallable       = "param-later-invoked-callable"
	namePureUnlessCallableIsImpure      = "pure-unless-callable-is-impure"
	namePureUnlessParameterPassed       = "pure-unless-parameter-passed"
	nameAllowPrivateMutation            = "allow-private-mutation"
	nameReadonlyAllowPrivateMutation    = "readonly-allow-private-mutation"
	nameAllMethodsPure                  = "all-methods-pure"
	nameAllMethodsImpure                = "all-methods-impure"
	nameWeaklyPure                      = "weakly-pure"
	nameWritesThis                      = "writes-this"
	nameMutationFree                    = "mutation-free"
	nameExternalMutationFree            = "external-mutation-free"
	nameIfThisIs                        = "if-this-is"
	nameMutable                         = "mutable"
	nameCapabilities                    = "capabilities"
	nameConsistentTemplates             = "consistent-templates"

	prefixPsalm   = "psalm-"
	prefixPHPStan = "phpstan-"
	prefixPhan    = "phan-"

	prefixPureType   = "pure-"
	prefixStaticType = "static-"

	TextParamTag      = string(rune(token.CharAt)) + nameParam
	TextThrowsTag     = string(rune(token.CharAt)) + nameThrows
	TextPHPStanTag    = string(rune(token.CharAt)) + prefixPHPStan
	TextAssertTag     = TextPHPStanTag + nameAssert
	TextTypeAliasEnd  = string(rune(token.CharMinus)) + nameType
	TextUnion         = string(rune(token.CharVerticalBar))
	TextIntersection  = string(rune(token.CharAmpersand))
	TextListSeparator = string(rune(token.CharComma)) + string(rune(token.CharSpace))
	TextTypeSeparator = string(rune(token.CharColon)) + string(rune(token.CharSpace))
	textArraySuffix   = string(rune(token.CharLeftBracket)) + string(rune(token.CharRightBracket))
	TextIs            = string(rune(token.CharSpace)) + wordIs + string(rune(token.CharSpace))
	TextNot           = wordNot + string(rune(token.CharSpace))
	TextThen          = string(rune(token.CharSpace)) + string(rune(token.CharQuestion)) + string(rune(token.CharSpace))
	TextElse          = string(rune(token.CharSpace)) + string(rune(token.CharColon)) + string(rune(token.CharSpace))
	TextOf            = string(rune(token.CharSpace)) + wordOf + string(rune(token.CharSpace))
	textSuper         = string(rune(token.CharSpace)) + wordSuper + string(rune(token.CharSpace))
	textDefault       = string(rune(token.CharSpace)) + string(rune(token.CharEquals)) + string(rune(token.CharSpace))
	TextThis          = token.TextVariablePrefix + token.TextThis
	textEndTagStart   = string(rune(token.CharLessThan)) + string(rune(token.CharSlash))
	textEndTagEnd     = string(rune(token.CharGreaterThan))

	wordIs            = "is"
	wordNot           = "not"
	wordOf            = "of"
	wordSuper         = "super"
	wordCovariant     = KeywordCovariant
	wordContravariant = KeywordContravariant
)

const (
	KeywordInteger                 = token.TextInteger
	KeywordDouble                  = token.TextDouble
	KeywordBoolean                 = token.TextBoolean
	KeywordNeverReturn             = "never-return"
	KeywordNeverReturns            = "never-returns"
	KeywordNoReturn                = "no-return"
	KeywordNoreturn                = "noreturn"
	KeywordNonEmptyMixed           = "non-empty-mixed"
	KeywordPureCallable            = prefixPureType + token.TextCallable
	KeywordResource                = "resource"
	KeywordClosedResource          = "closed-resource"
	KeywordOpenResource            = "open-resource"
	KeywordScalar                  = "scalar"
	KeywordNumeric                 = "numeric"
	KeywordNumber                  = "number"
	KeywordArrayKey                = "array-key"
	KeywordList                    = token.TextList
	KeywordNonEmptyList            = "non-empty-list"
	KeywordNonEmptyArray           = "non-empty-array"
	KeywordAssociativeArray        = "associative-array"
	KeywordClassString             = "class-string"
	KeywordInterfaceString         = "interface-string"
	KeywordTraitString             = "trait-string"
	KeywordEnumString              = "enum-string"
	KeywordCallableString          = "callable-string"
	KeywordNumericString           = "numeric-string"
	KeywordNonEmptyString          = "non-empty-string"
	KeywordNonFalsyString          = "non-falsy-string"
	KeywordTruthyString            = "truthy-string"
	KeywordLiteralString           = "literal-string"
	KeywordNonEmptyLiteralString   = "non-empty-literal-string"
	KeywordLowercaseString         = "lowercase-string"
	KeywordNonEmptyLowercaseString = "non-empty-lowercase-string"
	KeywordUppercaseString         = "uppercase-string"
	KeywordNonEmptyUppercaseString = "non-empty-uppercase-string"
	KeywordPositiveInt             = "positive-int"
	KeywordNegativeInt             = "negative-int"
	KeywordNonPositiveInt          = "non-positive-int"
	KeywordNonNegativeInt          = "non-negative-int"
	KeywordNonZeroInt              = "non-zero-int"
	KeywordPositiveFloat           = "positive-float"
	KeywordNegativeFloat           = "negative-float"
	KeywordNonPositiveFloat        = "non-positive-float"
	KeywordNonNegativeFloat        = "non-negative-float"
	KeywordFiniteFloat             = "finite-float"
	KeywordDecimalIntString        = "decimal-int-string"
	KeywordNonDecimalIntString     = "non-decimal-int-string"
	KeywordRecursive               = "__recursive"
	KeywordRecursion               = "__recursion"
	KeywordLiteralInt              = "literal-int"
	KeywordIntMask                 = "int-mask"
	KeywordIntMaskOf               = "int-mask-of"
	KeywordKeyOf                   = "key-of"
	KeywordValueOf                 = "value-of"
	KeywordPropertiesOf            = "properties-of"
	KeywordTemplateType            = "template-type"
	KeywordNew                     = token.TextNew
	KeywordEmpty                   = token.TextEmpty
	KeywordMax                     = "max"
	KeywordMin                     = "min"
	KeywordCallableObject          = "callable-object"
	KeywordCallableArray           = "callable-array"
	KeywordEmptyScalar             = "empty-scalar"
	KeywordNonEmptyScalar          = "non-empty-scalar"
	KeywordStringAndStringable     = "__stringandstringable"
	KeywordStringNotStringable     = "__stringnotstringable"
	KeywordBenevolent              = "__benevolent"
	KeywordImplicitMixed           = "__implicitmixed"
	KeywordCovariant               = "covariant"
	KeywordContravariant           = "contravariant"
	TextWildcard                   = string(rune(token.CharAsterisk))
	KeywordClosure                 = "closure"
	KeywordQualifiedClosure        = token.TextNamespaceSeparator + KeywordClosure
	KeywordPureClosure             = prefixPureType + KeywordClosure
	KeywordStaticClosure           = prefixStaticType + KeywordClosure
	KeywordStaticPureClosure       = prefixStaticType + KeywordPureClosure
	TextPureClosure                = prefixPureType + token.TextClosure
	TextStaticClosure              = prefixStaticType + token.TextClosure
	TextStaticPureClosure          = prefixStaticType + TextPureClosure
	KeywordClassStringMap          = "class-string-map"
)

var keywords = set(
	token.TextInt, token.TextFloat, token.TextString, token.TextBool, token.TextTrue, token.TextFalse, token.TextNull, token.TextVoid, token.TextNever, token.TextMixed, token.TextObject, token.TextArray, token.TextIterable, token.TextCallable, token.TextStatic, token.TextSelf, token.TextParent,
	KeywordInteger, KeywordDouble, KeywordBoolean, KeywordNeverReturn, KeywordNeverReturns, KeywordNoReturn, KeywordNoreturn, KeywordNonEmptyMixed, KeywordPureCallable, KeywordResource, KeywordClosedResource, KeywordOpenResource, KeywordScalar, KeywordNumeric, KeywordNumber, KeywordArrayKey, KeywordList, KeywordNonEmptyList, KeywordNonEmptyArray, KeywordAssociativeArray, KeywordClassString, KeywordInterfaceString, KeywordTraitString, KeywordEnumString, KeywordCallableString, KeywordNumericString, KeywordNonEmptyString, KeywordNonFalsyString, KeywordTruthyString, KeywordLiteralString, KeywordNonEmptyLiteralString, KeywordLowercaseString, KeywordNonEmptyLowercaseString, KeywordUppercaseString, KeywordNonEmptyUppercaseString, KeywordPositiveInt, KeywordNegativeInt, KeywordNonPositiveInt, KeywordNonNegativeInt, KeywordNonZeroInt, KeywordPositiveFloat, KeywordNegativeFloat, KeywordNonPositiveFloat, KeywordNonNegativeFloat, KeywordFiniteFloat, KeywordDecimalIntString, KeywordNonDecimalIntString, KeywordRecursive, KeywordRecursion, KeywordLiteralInt, KeywordIntMask, KeywordIntMaskOf, KeywordKeyOf, KeywordValueOf, KeywordPropertiesOf, KeywordTemplateType, KeywordNew, KeywordEmpty, KeywordMax, KeywordMin, KeywordCallableObject, KeywordCallableArray, KeywordEmptyScalar, KeywordNonEmptyScalar, KeywordStringAndStringable, KeywordStringNotStringable, KeywordBenevolent, KeywordImplicitMixed, KeywordClassStringMap, KeywordPureClosure, KeywordStaticClosure, KeywordStaticPureClosure,
)

var shapeKeywords = set(token.TextArray, KeywordList, KeywordNonEmptyArray, KeywordNonEmptyList)

func set(words ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(words))
	for _, w := range words {
		m[w] = struct{}{}
	}
	return m
}

func isWordIn(words map[string]struct{}, text string, buf *[]byte) bool {
	*buf = token.AppendLowerASCII((*buf)[:0], text)
	_, ok := words[string(*buf)]
	return ok
}

var objectWords = set(token.TextStatic, token.TextObject, KeywordCallableObject, KeywordPureClosure, KeywordStaticClosure, KeywordStaticPureClosure)

// NamesNonObject tells whether a word is a type of its own that holds more or other than
// objects, so that it names no class.
func NamesNonObject(word string) bool {
	var buf []byte
	return isWordIn(keywords, word, &buf) && !isWordIn(objectWords, word, &buf)
}
