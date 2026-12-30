package phpdoc

import "github.com/stubbedev/phpkit/token"

type TypeKind uint8

const (
	KindNone TypeKind = iota
	KindName
	KindKeyword
	KindVariable
	KindInt
	KindFloat
	KindString
	KindNullable
	KindUnion
	KindIntersection
	KindGeneric
	KindArray
	KindOffset
	KindShape
	KindShapeItem
	KindShapeRest
	KindKey
	KindCallable
	KindParam
	KindConditional
	KindConstFetch
	KindConstName
	KindWildcard
	KindVariance
	KindTemplate
	KindThis
	numTypeKinds
)

const (
	kindLabelNone         = "None"
	kindLabelName         = "Name"
	kindLabelKeyword      = "Keyword"
	kindLabelVariable     = "Variable"
	kindLabelInt          = "Int"
	kindLabelFloat        = "Float"
	kindLabelString       = "String"
	kindLabelNullable     = "Nullable"
	kindLabelUnion        = "Union"
	kindLabelIntersection = "Intersection"
	kindLabelGeneric      = "Generic"
	kindLabelArray        = "Array"
	kindLabelOffset       = "Offset"
	kindLabelShape        = "Shape"
	kindLabelShapeItem    = "ShapeItem"
	kindLabelShapeRest    = "ShapeRest"
	kindLabelKey          = "Key"
	kindLabelCallable     = "Callable"
	kindLabelParam        = "Param"
	kindLabelConditional  = "Conditional"
	kindLabelConstFetch   = "ConstFetch"
	kindLabelConstName    = "ConstName"
	kindLabelWildcard     = "Wildcard"
	kindLabelVariance     = "Variance"
	kindLabelTemplate     = "Template"
	kindLabelThis         = "This"
)

var typeKindNames = [numTypeKinds]string{
	KindNone:         kindLabelNone,
	KindName:         kindLabelName,
	KindKeyword:      kindLabelKeyword,
	KindVariable:     kindLabelVariable,
	KindInt:          kindLabelInt,
	KindFloat:        kindLabelFloat,
	KindString:       kindLabelString,
	KindNullable:     kindLabelNullable,
	KindUnion:        kindLabelUnion,
	KindIntersection: kindLabelIntersection,
	KindGeneric:      kindLabelGeneric,
	KindArray:        kindLabelArray,
	KindOffset:       kindLabelOffset,
	KindShape:        kindLabelShape,
	KindShapeItem:    kindLabelShapeItem,
	KindShapeRest:    kindLabelShapeRest,
	KindKey:          kindLabelKey,
	KindCallable:     kindLabelCallable,
	KindParam:        kindLabelParam,
	KindConditional:  kindLabelConditional,
	KindConstFetch:   kindLabelConstFetch,
	KindConstName:    kindLabelConstName,
	KindWildcard:     kindLabelWildcard,
	KindVariance:     kindLabelVariance,
	KindTemplate:     kindLabelTemplate,
	KindThis:         kindLabelThis,
}

func (k TypeKind) String() string { return typeKindNames[k] }

type kindSet uint32

func kinds(ks ...TypeKind) kindSet {
	var s kindSet
	for _, k := range ks {
		s |= 1 << k
	}
	return s
}

func (s kindSet) has(k TypeKind) bool { return s&(1<<k) != 0 }

type Variance uint8

const (
	Invariant Variance = iota
	Covariant
	Contravariant
)

type Prefix uint8

const (
	NoPrefix Prefix = iota
	Psalm
	PHPStan
	Phan
	numPrefixes
)

var prefixTexts = [numPrefixes]string{Psalm: prefixPsalm, PHPStan: prefixPHPStan, Phan: prefixPhan}

type prefixSet uint8

func prefixes(ps ...Prefix) prefixSet {
	var s prefixSet
	for _, p := range ps {
		s |= 1 << p
	}
	return s
}

func (s prefixSet) has(p Prefix) bool { return s&(1<<p) != 0 }

var (
	plainOrPHPStan = prefixes(NoPrefix, PHPStan)
	onlyPHPStan    = prefixes(PHPStan)
	onlyPlain      = prefixes(NoPrefix)
	notPrefixed    = prefixes()
)

type TagKind uint8

const (
	TagOther TagKind = iota
	TagParam
	TagReturn
	TagVar
	TagThrows
	TagProperty
	TagPropertyRead
	TagPropertyWrite
	TagMethod
	TagTemplate
	TagExtends
	TagImplements
	TagUse
	TagMixin
	TagTypeAlias
	TagImportType
	TagAssert
	TagAssertIfTrue
	TagAssertIfFalse
	TagParamOut
	TagParamClosureThis
	TagSelfOut
	TagDeprecated
	TagInternal
	TagFinal
	TagImmutable
	TagNoNamedArguments
	TagReadonly
	TagPure
	TagConsistentConstructor
	TagImpure
	TagRequireExtends
	TagRequireImplements
	TagSealed
	TagSince
	TagRemoved
	TagParamImmediatelyInvokedCallable
	TagParamLaterInvokedCallable
	TagPureUnlessCallableIsImpure
	TagPureUnlessParameterPassed
	TagAllowPrivateMutation
	TagReadonlyAllowPrivateMutation
	TagAllMethodsPure
	TagAllMethodsImpure
	TagMutationFree
	TagWeaklyPure
	TagWritesThis
	TagExternalMutationFree
	TagMutable
	TagCapabilities
	TagConsistentTemplates
	TagIfThisIs
	numTagKinds
)

type tagName struct {
	kind     TagKind
	variance Variance
}

type tagSpec struct {
	label    string
	names    []string
	grammar  func(*parser, *Tag)
	reported prefixSet
}

var tagSpecs = [numTagKinds]tagSpec{
	TagOther:                           {tagLabelOther, nil, (*parser).noGrammar, notPrefixed},
	TagWeaklyPure:                      {nameWeaklyPure, []string{nameWeaklyPure}, (*parser).noGrammar, notPrefixed},
	TagWritesThis:                      {nameWritesThis, []string{nameWritesThis}, (*parser).noGrammar, notPrefixed},
	TagParam:                           {nameParam, []string{nameParam}, (*parser).paramTag, plainOrPHPStan},
	TagReturn:                          {nameReturn, []string{nameReturn}, (*parser).describedType, plainOrPHPStan},
	TagVar:                             {nameVar, []string{nameVar}, (*parser).varTag, plainOrPHPStan},
	TagThrows:                          {nameThrows, []string{nameThrows}, (*parser).describedType, plainOrPHPStan},
	TagProperty:                        {nameProperty, []string{nameProperty}, (*parser).typedVariableTag, plainOrPHPStan},
	TagPropertyRead:                    {namePropertyRead, []string{namePropertyRead}, (*parser).typedVariableTag, plainOrPHPStan},
	TagPropertyWrite:                   {namePropertyWrite, []string{namePropertyWrite}, (*parser).typedVariableTag, plainOrPHPStan},
	TagMethod:                          {nameMethod, []string{nameMethod}, (*parser).methodTag, plainOrPHPStan},
	TagTemplate:                        {nameTemplate, []string{nameTemplate}, (*parser).templateTag, plainOrPHPStan},
	TagExtends:                         {nameExtends, []string{nameExtends, nameTemplateExtends, nameInherits}, (*parser).extendsTag, plainOrPHPStan},
	TagImplements:                      {nameImplements, []string{nameImplements, nameTemplateImplements}, (*parser).extendsTag, plainOrPHPStan},
	TagUse:                             {nameUse, []string{nameUse, nameTemplateUse}, (*parser).extendsTag, plainOrPHPStan},
	TagMixin:                           {nameMixin, []string{nameMixin}, (*parser).describedType, onlyPlain},
	TagTypeAlias:                       {nameType, []string{nameType}, (*parser).typeAliasTag, onlyPHPStan},
	TagImportType:                      {nameImportType, []string{nameImportType}, (*parser).importTypeTag, onlyPHPStan},
	TagAssert:                          {nameAssert, []string{nameAssert}, (*parser).assertTag, onlyPHPStan},
	TagAssertIfTrue:                    {nameAssertIfTrue, []string{nameAssertIfTrue}, (*parser).assertTag, onlyPHPStan},
	TagAssertIfFalse:                   {nameAssertIfFalse, []string{nameAssertIfFalse}, (*parser).assertTag, onlyPHPStan},
	TagParamOut:                        {nameParamOut, []string{nameParamOut}, (*parser).typedVariableTag, plainOrPHPStan},
	TagParamClosureThis:                {nameParamClosureThis, []string{nameParamClosureThis}, (*parser).typedVariableTag, plainOrPHPStan},
	TagSelfOut:                         {nameSelfOut, []string{nameSelfOut, nameThisOut}, (*parser).describedType, onlyPHPStan},
	TagDeprecated:                      {nameDeprecated, []string{nameDeprecated}, (*parser).noGrammar, notPrefixed},
	TagInternal:                        {nameInternal, []string{nameInternal}, (*parser).noGrammar, notPrefixed},
	TagFinal:                           {token.TextFinal, []string{token.TextFinal}, (*parser).noGrammar, notPrefixed},
	TagImmutable:                       {nameImmutable, []string{nameImmutable}, (*parser).noGrammar, notPrefixed},
	TagNoNamedArguments:                {nameNoNamedArguments, []string{nameNoNamedArguments}, (*parser).noGrammar, notPrefixed},
	TagReadonly:                        {token.TextReadonly, []string{token.TextReadonly}, (*parser).noGrammar, notPrefixed},
	TagPure:                            {namePure, []string{namePure}, (*parser).noGrammar, notPrefixed},
	TagConsistentConstructor:           {nameConsistentConstructor, []string{nameConsistentConstructor}, (*parser).noGrammar, notPrefixed},
	TagImpure:                          {nameImpure, []string{nameImpure}, (*parser).noGrammar, notPrefixed},
	TagRequireExtends:                  {nameRequireExtends, []string{nameRequireExtends}, (*parser).describedType, onlyPHPStan},
	TagRequireImplements:               {nameRequireImplements, []string{nameRequireImplements}, (*parser).describedType, onlyPHPStan},
	TagSealed:                          {nameSealed, []string{nameSealed, nameInheritors}, (*parser).describedType, onlyPHPStan},
	TagSince:                           {nameSince, []string{nameSince}, (*parser).noGrammar, notPrefixed},
	TagRemoved:                         {nameRemoved, []string{nameRemoved}, (*parser).noGrammar, notPrefixed},
	TagParamImmediatelyInvokedCallable: {nameParamImmediatelyInvokedCallable, []string{nameParamImmediatelyInvokedCallable}, (*parser).variableTag, plainOrPHPStan},
	TagParamLaterInvokedCallable:       {nameParamLaterInvokedCallable, []string{nameParamLaterInvokedCallable}, (*parser).variableTag, plainOrPHPStan},
	TagPureUnlessCallableIsImpure:      {namePureUnlessCallableIsImpure, []string{namePureUnlessCallableIsImpure}, (*parser).variableTag, plainOrPHPStan},
	TagPureUnlessParameterPassed:       {namePureUnlessParameterPassed, []string{namePureUnlessParameterPassed}, (*parser).variableTag, plainOrPHPStan},
	TagAllowPrivateMutation:            {nameAllowPrivateMutation, []string{nameAllowPrivateMutation}, (*parser).noGrammar, notPrefixed},
	TagReadonlyAllowPrivateMutation:    {nameReadonlyAllowPrivateMutation, []string{nameReadonlyAllowPrivateMutation}, (*parser).noGrammar, notPrefixed},
	TagAllMethodsPure:                  {nameAllMethodsPure, []string{nameAllMethodsPure}, (*parser).noGrammar, notPrefixed},
	TagAllMethodsImpure:                {nameAllMethodsImpure, []string{nameAllMethodsImpure}, (*parser).noGrammar, notPrefixed},
	TagMutationFree:                    {nameMutationFree, []string{nameMutationFree}, (*parser).noGrammar, notPrefixed},
	TagExternalMutationFree:            {nameExternalMutationFree, []string{nameExternalMutationFree}, (*parser).noGrammar, notPrefixed},
	TagMutable:                         {nameMutable, []string{nameMutable}, (*parser).noGrammar, notPrefixed},
	TagCapabilities:                    {nameCapabilities, []string{nameCapabilities}, (*parser).noGrammar, notPrefixed},
	TagIfThisIs:                        {nameIfThisIs, []string{nameIfThisIs}, (*parser).describedType, notPrefixed},
	TagConsistentTemplates:             {nameConsistentTemplates, []string{nameConsistentTemplates}, (*parser).noGrammar, notPrefixed},
}

var tagNames = func() map[string]tagName {
	m := map[string]tagName{}
	for k, spec := range tagSpecs {
		for _, name := range spec.names {
			m[name] = tagName{kind: TagKind(k)}
		}
	}
	m[nameTemplateCovariant] = tagName{kind: TagTemplate, variance: Covariant}
	m[nameTemplateContravariant] = tagName{kind: TagTemplate, variance: Contravariant}
	return m
}()

func (k TagKind) String() string { return tagSpecs[k].label }

// Written gives the tag as a comment has it, with the prefix that PHPStan asks for.
func (k TagKind) Written() string {
	if tagSpecs[k].reported == onlyPHPStan {
		return TextTagMark + prefixPHPStan + tagSpecs[k].label
	}
	return TextTagMark + tagSpecs[k].label
}

// TemplateWritten gives the tag of a template with a variance.
func TemplateWritten(v Variance) string {
	return TextTagMark + [...]string{Invariant: nameTemplate, Covariant: nameTemplateCovariant, Contravariant: nameTemplateContravariant}[v]
}

// Modelled tells whether phpkit makes use of the tag: it does not of an unknown one, @since
// and @removed.
func (k TagKind) Modelled() bool { return k != TagOther && k != TagSince && k != TagRemoved }
