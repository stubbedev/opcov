package analyzer

import (
	"fmt"
	"iter"
	"strconv"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// Code is a kind of issue.
type Code uint16

const (
	InvalidDocblock Code = iota
	UndefinedVariable
	PossiblyUndefinedVariable
	NonExistentClass
	NonExistentFunction
	NonExistentMethod
	NonExistentProperty
	NonExistentClassConstant
	NonExistentConstant
	TooFewArguments
	TooManyArguments
	InvalidArgument
	PossiblyInvalidArgument
	InvalidReturnStatement
	PossiblyInvalidReturnStatement
	NullMethodCall
	PossiblyNullMethodCall
	NullPropertyAccess
	PossiblyNullPropertyAccess
	InvalidMethodCall
	InvalidPropertyAccess
	UnusedPragma
	MissingReturnStatement
	UnreachableCode
	RedundantCondition
	ImpossibleCondition
	MatchNotExhaustive
	UnusedVariable
	UnusedParameter
	InaccessibleMethod
	InaccessibleProperty
	InaccessibleClassConstant
	StaticCallToInstanceMethod
	ReadonlyPropertyWrite
	InvalidPropertyAssignmentValue
	PossiblyInvalidPropertyAssignmentValue
	AbstractInstantiation
	InterfaceInstantiation
	EnumInstantiation
	UnimplementedAbstractMethod
	IncompatibleParameterType
	IncompatibleReturnType
	OverrideFinalMethod
	ExtendFinalClass
	InvalidOverrideAttribute
	InvalidNamedArgument
	UndefinedArrayIndex
	PossiblyUndefinedArrayIndex
	InvalidArrayAccess
	InvalidOperand
	ArrayToStringConversion
	ObjectToStringConversion
	DeprecatedUsage
	InternalUsage
	MissingThrowsDocblock
	ImpureFunctionCall
	InvalidYield
	MismatchingDocblockParamType
	MismatchingDocblockReturnType
	InvalidEnumCaseValue
	MissingTemplateParameter
	MissingTypeArguments
	MissingIterableValueType
	MissingParameterType
	MissingReturnType
	MissingPropertyType
	UnsafeNewStatic
	TemplateVarianceViolation
	VoidResultUsed
	VoidReturnValue
	EmptyReturn
	NeverReturnStatement
	UnknownParamTag
	InvalidIterator
	PossiblyInvalidIterator
	InvalidFunctionCall
	PossiblyInvalidFunctionCall
	InvalidThrow
	PossiblyInvalidThrow
	InvalidUnaryOperand
	InvalidComparison
	NonNullableCoalesce
	AbsentCoalescedOffset
	InvalidParamDefault
	InvalidPropertyDefault
	UnresolvableTemplate
	TemplateArgumentOutOfBound
	InvalidArrayOffset
	PossiblyInvalidArrayOffset
	MissingRequiredAncestor
	DisallowedSubtype
	UnusedPureResult
	DiscardedResult
	UselessVoidCast
	InvalidNoDiscard
	TraitUnused
	TooWideReturnType
	UnnecessaryNullsafe
	IncompleteTypeArguments
	DeadCatch
	TooWideThrowsType
	InvalidThrowsTag
	TemplateArgumentBelowLowerBound
	AlreadyCaught
	CircularTypeAlias
	MixedMethodCall
	MixedPropertyAccess
	MixedArrayAccess
	MixedIterator
	MixedConversion
	InvalidClassConstantFetch
	PossiblyNullClassConstantFetch
	MixedClassConstantFetch
	MismatchingDocblockVarType
	ThrowsVoidViolated
	GetHookNoRead
	PossiblyInvalidMethodCall
	PossiblyInvalidPropertyAccess
	UncastableArrayValues
	ImplicitlyNullableParameter
	NonExistentMagicMethod
	ArrayValuesOfEmpty
	ArrayValuesOfList
	ImpossibleCoalesce
	RedundantIsset
	ImpossibleIsset
	RedundantEmpty
	ImpossibleEmpty
	InvalidInstanceOf
	UnknownVarTagVariable
	RequiredTemplateAfterOptional
	MismatchingDocblockPropertyType
	IncompatiblePropertyType
	UnreadProperty
	InvalidDestructuring
	InvalidOffsetWrite
	InvalidOffsetValue
	InvalidAncestorType
	InvalidRegex
	UnwrittenProperty
	ExcessTypeArguments
	InvalidOffsetUnset
	EmptyIterator
	InvalidArrayUnpacking
	StringKeyUnpacking
	InvalidArgumentUnpacking
	ExcessAliasTypeArguments
	AliasTypeArgumentOutOfBound
	IncompleteAliasTypeArguments
	UnresolvableArgument
	UnusedAssignment
	OverwrittenAssignment
	InvalidStepOperand
	EmptyMagicConstant
	UnusedExpression
	InvalidEnumMember
	DuplicateEnumValue
	InvalidAncestorKind
	ReadonlyMismatch
	DuplicateMember
	IncompatiblePropertyOverride
	IncompatibleConstantOverride
	InvalidConstantValue
	UnwritableProperty
	UnreadableProperty
	InvalidSetHookParameter
	TraitConstantAccess
	InvalidConstantName
	InvalidAttributeTarget
	RepeatedAttribute
	NotAnAttribute
	MissingArgument
	SkippedArgument
	DuplicateArgument
	DisallowedNamedArgument
	RequiredAfterOptional
	DeprecatedSyntax
	MissingMagicSerialization
	IncompatibleTentativeReturn
	FinalPrivateMethod
	IgnoredArgument
	InvalidClone
	PipedReference
	UnresolvableNativeType
	UnusedAssignmentFlow
	UnreadVariable
	RedundantAssignment
	UnusedStep
	OverwrittenStep
	UnusedStepFlow
	UnusedForeachValue
	OverwrittenForeachValue
	UnusedForeachValueFlow
	UnusedForeachKey
	OverwrittenForeachKey
	UnusedForeachKeyFlow
	UnusedCaughtFlow
	UnusedArrayItem
	OverwrittenArrayItem
	UnusedArrayItemFlow
	ForeachValueOverwrite
	ForeachKeyOverwrite
	ForOverwrite
	IncompatibleOverride
	LessVisibleOverride
	DuplicateDeclaration
	InvalidPropertyDeclaration
	InvalidConstructorDeclaration
	IncorrectNameCase
	IncorrectClassCase
	IncompatibleConstantType
	MismatchingDocblockConstantType
	InvalidVariableName
	InvalidAssignmentTarget
	InvalidJump
	UnusedLabel
	OutsideClassScope
	NestedFunction
	InvalidDeclare
	InvalidUnset
	UnsafeStaticAccess
	StaticAccessMismatch
	InvalidTraitUse
	InvalidCatch
	LooseComparison
	NonBooleanCondition
	DynamicNameAccess
	DisallowedConstruct
	UselessCast
	NonNumericOperand
	DynamicStaticMethodCall
	ClosureUsesThis
	ExplicitConstructorCall
	MissingParentConstructorCall
	LooseFunctionCall
	ImplicitArrayCreation
	SwitchTypeMismatch
	DuplicateArrayKey
	OverwrittenExitPoint
	UnusedMethod
	UnusedClassConstant
	RedundantFunctionCall
	UselessReturnValue
	InvalidPassByReference
	MisplacedYield
	UninitializedReadonlyProperty
	InvalidInstantiation
	GenericEnum
	ReadonlyDocWrite
	InvalidDocblockTag
	InvalidTemplateDeclaration
	UndeterminedTemplate
	VoidExpressionUsed
	MismatchedPlaceholders
	AbstractMethodCall
	NonExistentMagicProperty
	MissingClosureParameterType
	MissingClosureReturnType
	MixedArrayOffset
	RiskyTruthyFalsyComparison
	ParameterNameMismatch
	ImpureOutput
	ImpureExecution
	ImpureStateAccess
	ImpurePropertyWrite
	ImpureGenerator
	InvalidPurityTag
	ImpureWithoutEffects
	VoidWithoutEffects
	ImpureOverride
	ContinueTargetingSwitch
	HiddenGeneratorReturn
	InvalidGlobal
	NonVariableReferenceReturn
	InvalidTraversableImplementation
	AmbiguousConstantInheritance
	NoEnumProperties
	RiskyCast
	ImplicitFloatToIntCast
	InvalidLiteralArgument
	MixedStringOffsetAssignment
	UnsafeGenericInstantiation
	UnsafeDynamicInstantiation
	UnusedConstructor
	ImmutableDependency
	MutableDependency
	MissingInterfaceContract
	MissingMethodContract
	CircularInheritance
	UninitializedProperty
	UnsetProperty
	InitializationCheck
	InvalidReturnDeclaration
	ImplicitStringCast
	UnresolvableConstant
	UndefinedTypeAlias
	LoopVariableReassigned
	ArrayKeyCoercion
	IntMaskComparison
	UninitializedRead
	IfThisIsMismatch
	RedundantFilterFlag
	UnnecessaryVarAnnotation
	MissingOverrideAttribute
	UntypedClassConstant
	WeakHash
	WeakCipher
	WeakRandom
	InsecureCookie
	ExternalEntities
	StringAsClass
	InvalidDynamicName
	UnnecessaryCoalesce
	DuplicateSwitchCase
	RedundantSwitchCase
	ImpossibleSwitchCase
	SortWithoutEffect
	TooFewReplacements
	InvalidPlaceholderValue
	AbstractNewStatic
	ImpossibleHaystackValue
	InvalidReferenceAssignment
	TooWideReferenceType
	TooWidePropertyType
	TooWideBool
	FileWhitespace
	UnsupportedTemplateBound
	MismatchedVarTag
	MixedAssignment
	MixedArgumentCoercion
	MixedReturnCoercion
	MixedPropertyCoercion
	CallbackTakesReference
	PossiblyNullConcatenation
	PossiblyFalseConcatenation
	ImplicitNumberConversion
	ForbiddenFunction
	UnprovenArgument
	CircularTemplate
	TemplateDefaultOutOfBound
	InvalidCallSiteVariance
	ConflictingTemplateArguments
	RedundantConditionalType
	ImpossibleConditionalType
	ForeignConditionalSubject
	ForeachReferenceOverwrite
	UnassignedSetHook
	InvalidDate
	InvalidDuration
	ConflictingFilterFlags
	ReturnChangedByFinally
	AppendRead
	ClassNameOfString
	InvalidDelegation
	DuplicateFunction
	UnusedLocalParameter
	UnusedLocalParameterFlow
	UnusedConstructorParameter
	UnusedConstructorParameterFlow
	InvalidTypeAlias
	RedundantAssertTag
	ImpossibleAssertTag
	WeakerAssertTag
	StaticClosureArgument
	UnescapedPatternDelimiter
	UnresolvableReturn
	UnusedClosureUse
	UnusedClosureUseFlow
	ForbiddenDynamicCall
	PrefixedClass
	UnusedClosureParameter
	PossibleIntegerOverflow
	UnprovenOffset
	PossiblyNumericKey
	UnprovenVarTag
	UnprovenReturn
	UncaughtError
	UnprovenCall
	UnprovenMember
	UnprovenCast
	UnprovenWrite
	UnprovenOperand
	UnprovenAssertion
	SpentValue
	KeptReference
	NonPublicMagicMethod
	InvalidNativeType
	UnimplementedProperty
	InvalidTraitComposition
	InvalidImplementation
	InvalidClassAlias
	NonVariableReferenceAssignment
	InvalidEval
	BufferingInOutputHandler
	LaterDeprecated
	RefusedByPHP
	SwappedArguments
	ExponentialPattern
	OpenTransaction
	FailingArgument
	ChangedBehaviour
	numCodes
)

const (
	codeInvalidDocblock                        = "invalid-docblock"
	codeUndefinedVariable                      = "undefined-variable"
	codePossiblyUndefinedVariable              = "possibly-undefined-variable"
	codeNonExistentClass                       = "non-existent-class"
	codeNonExistentFunction                    = "non-existent-function"
	codeNonExistentMethod                      = "non-existent-method"
	codeNonExistentProperty                    = "non-existent-property"
	codeNonExistentClassConstant               = "non-existent-class-constant"
	codeNonExistentConstant                    = "non-existent-constant"
	codeTooFewArguments                        = "too-few-arguments"
	codeTooManyArguments                       = "too-many-arguments"
	codeInvalidArgument                        = "invalid-argument"
	codePossiblyInvalidArgument                = "possibly-invalid-argument"
	codeInvalidReturnStatement                 = "invalid-return-statement"
	codePossiblyInvalidReturnStatement         = "possibly-invalid-return-statement"
	codeNullMethodCall                         = "null-method-call"
	codePossiblyNullMethodCall                 = "possibly-null-method-call"
	codeNullPropertyAccess                     = "null-property-access"
	codePossiblyNullPropertyAccess             = "possibly-null-property-access"
	codeInvalidMethodCall                      = "invalid-method-call"
	codeInvalidPropertyAccess                  = "invalid-property-access"
	codeUnusedPragma                           = "unused-pragma"
	codeMissingReturnStatement                 = "missing-return-statement"
	codeUnreachableCode                        = "unreachable-code"
	codeRedundantCondition                     = "redundant-condition"
	codeImpossibleCondition                    = "impossible-condition"
	codeMatchNotExhaustive                     = "match-not-exhaustive"
	codeUnusedVariable                         = "unused-variable"
	codeUnusedParameter                        = "unused-parameter"
	codeInaccessibleMethod                     = "inaccessible-method"
	codeInaccessibleProperty                   = "inaccessible-property"
	codeInaccessibleClassConstant              = "inaccessible-class-constant"
	codeStaticCallToInstanceMethod             = "static-call-to-instance-method"
	codeReadonlyPropertyWrite                  = "readonly-property-write"
	codeInvalidPropertyAssignmentValue         = "invalid-property-assignment-value"
	codePossiblyInvalidPropertyAssignmentValue = "possibly-invalid-property-assignment-value"
	codeAbstractInstantiation                  = "abstract-instantiation"
	codeInterfaceInstantiation                 = "interface-instantiation"
	codeEnumInstantiation                      = "enum-instantiation"
	codeUnimplementedAbstractMethod            = "unimplemented-abstract-method"
	codeIncompatibleParameterType              = "incompatible-parameter-type"
	codeIncompatibleReturnType                 = "incompatible-return-type"
	codeOverrideFinalMethod                    = "override-final-method"
	codeExtendFinalClass                       = "extend-final-class"
	codeInvalidOverrideAttribute               = "invalid-override-attribute"
	codeInvalidNamedArgument                   = "invalid-named-argument"
	codeUndefinedArrayIndex                    = "undefined-array-index"
	codePossiblyUndefinedArrayIndex            = "possibly-undefined-array-index"
	codeInvalidArrayAccess                     = "invalid-array-access"
	codeInvalidOperand                         = "invalid-operand"
	codeArrayToStringConversion                = "array-to-string-conversion"
	codeObjectToStringConversion               = "object-to-string-conversion"
	codeDeprecatedUsage                        = "deprecated-usage"
	codeInternalUsage                          = "internal-usage"
	codeMissingThrowsDocblock                  = "missing-throws-docblock"
	codeImpureFunctionCall                     = "impure-function-call"
	codeInvalidYield                           = "invalid-yield"
	codeMismatchingDocblockParamType           = "mismatching-docblock-param-type"
	codeMismatchingDocblockReturnType          = "mismatching-docblock-return-type"
	codeInvalidEnumCaseValue                   = "invalid-enum-case-value"
	codeMissingTemplateParameter               = "missing-template-parameter"
	codeMissingTypeArguments                   = "missing-type-arguments"
	codeMissingIterableValueType               = "missing-iterable-value-type"
	codeMissingParameterType                   = "missing-parameter-type"
	codeMissingReturnType                      = "missing-return-type"
	codeMissingPropertyType                    = "missing-property-type"
	codeUnsafeNewStatic                        = "unsafe-new-static"
	codeTemplateVarianceViolation              = "invalid-template-variance"
	codeVoidResultUsed                         = "void-result-used"
	codeVoidReturnValue                        = "void-return-value"
	codeEmptyReturn                            = "empty-return-statement"
	codeNeverReturnStatement                   = "never-return-statement"
	codeUnknownParamTag                        = "unknown-param-tag"
	codeInvalidIterator                        = "invalid-iterator"
	codePossiblyInvalidIterator                = "possibly-invalid-iterator"
	codeInvalidFunctionCall                    = "invalid-function-call"
	codePossiblyInvalidFunctionCall            = "possibly-invalid-function-call"
	codeInvalidThrow                           = "invalid-throw"
	codePossiblyInvalidThrow                   = "possibly-invalid-throw"
	codeInvalidUnaryOperand                    = "invalid-unary-operand"
	codeInvalidComparison                      = "invalid-comparison"
	codeNonNullableCoalesce                    = "non-nullable-coalesce"
	codeAbsentCoalescedOffset                  = "absent-coalesced-offset"
	codeInvalidParamDefault                    = "invalid-param-default"
	codeInvalidPropertyDefault                 = "invalid-property-default"
	codeUnresolvableTemplate                   = "unresolvable-template-type"
	codeTemplateArgumentOutOfBound             = "template-argument-out-of-bound"
	codeInvalidArrayOffset                     = "invalid-array-offset"
	codePossiblyInvalidArrayOffset             = "possibly-invalid-array-offset"
	codeMissingRequiredAncestor                = "missing-required-ancestor"
	codeDisallowedSubtype                      = "disallowed-subtype"
	codeUnusedPureResult                       = "unused-pure-result"
	codeDiscardedResult                        = "discarded-result"
	codeUselessVoidCast                        = "useless-void-cast"
	codeInvalidNoDiscard                       = "invalid-no-discard"
	codeTraitUnused                            = "trait-unused"
	codeTooWideReturnType                      = "too-wide-return-type"
	codeUnnecessaryNullsafe                    = "unnecessary-nullsafe"
	codeIncompleteTypeArguments                = "incomplete-type-arguments"
	codeDeadCatch                              = "dead-catch"
	codeTooWideThrowsType                      = "too-wide-throws-type"
	codeInvalidThrowsTag                       = "invalid-throws-tag"
	codeTemplateArgumentBelowLowerBound        = "template-argument-below-lower-bound"
	codeAlreadyCaught                          = "already-caught"
	codeCircularTypeAlias                      = "circular-type-alias"
	codeMixedMethodCall                        = "mixed-method-call"
	codeMixedPropertyAccess                    = "mixed-property-access"
	codeMixedArrayAccess                       = "mixed-array-access"
	codeMixedIterator                          = "mixed-iterator"
	codeMixedConversion                        = "mixed-conversion"
	codeInvalidClassConstantFetch              = "invalid-class-constant-fetch"
	codePossiblyNullClassConstantFetch         = "possibly-null-class-constant-fetch"
	codePossiblyInvalidMethodCall              = "possibly-invalid-method-call"
	codePossiblyInvalidPropertyAccess          = "possibly-invalid-property-access"
	codeMixedClassConstantFetch                = "mixed-class-constant-fetch"
	codeMismatchingDocblockVarType             = "mismatching-docblock-var-type"
	codeThrowsVoidViolated                     = "throws-void-violated"
	codeGetHookNoRead                          = "get-hook-no-read"
	codeUncastableArrayValues                  = "uncastable-array-values"
	codeImplicitlyNullableParameter            = "implicitly-nullable-parameter"
	codeNonExistentMagicMethod                 = "non-existent-magic-method"
	codeArrayValuesOfEmpty                     = "array-values-of-empty"
	codeArrayValuesOfList                      = "array-values-of-list"
	codeImpossibleCoalesce                     = "impossible-coalesce"
	codeRedundantIsset                         = "redundant-isset"
	codeImpossibleIsset                        = "impossible-isset"
	codeRedundantEmpty                         = "redundant-empty"
	codeImpossibleEmpty                        = "impossible-empty"
	codeInvalidInstanceOf                      = "invalid-instanceof"
	codeUnknownVarTagVariable                  = "unknown-var-tag-variable"
	codeRequiredTemplateAfterOptional          = "required-template-after-optional"
	codeMismatchingDocblockPropertyType        = "mismatching-docblock-property-type"
	codeIncompatiblePropertyType               = "incompatible-property-type"
	codeUnreadProperty                         = "unread-property"
	codeInvalidDestructuring                   = "invalid-destructuring"
	codeInvalidOffsetWrite                     = "invalid-offset-write"
	codeInvalidOffsetValue                     = "invalid-offset-value"
	codeInvalidAncestorType                    = "invalid-ancestor-type"
	codeInvalidRegex                           = "invalid-regex"
	codeUnwrittenProperty                      = "unwritten-property"
	codeExcessTypeArguments                    = "excess-type-arguments"
	codeInvalidOffsetUnset                     = "invalid-offset-unset"
	codeEmptyIterator                          = "empty-iterator"
	codeInvalidArrayUnpacking                  = "invalid-array-unpacking"
	codeStringKeyUnpacking                     = "string-key-unpacking"
	codeInvalidArgumentUnpacking               = "invalid-argument-unpacking"
	codeInvalidEnumMember                      = "invalid-enum-member"
	codeDuplicateEnumValue                     = "duplicate-enum-value"
	codeInvalidAncestorKind                    = "invalid-ancestor-kind"
	codeReadonlyMismatch                       = "readonly-mismatch"
	codeDuplicateMember                        = "duplicate-member"
	codeIncompatiblePropertyOverride           = "incompatible-property-override"
	codeIncompatibleConstantOverride           = "incompatible-constant-override"
	codeInvalidConstantValue                   = "invalid-constant-value"
	codeUnwritableProperty                     = "unwritable-property"
	codeUnreadableProperty                     = "unreadable-property"
	codeInvalidSetHookParameter                = "invalid-set-hook-parameter"
	codeTraitConstantAccess                    = "trait-constant-access"
	codeInvalidConstantName                    = "invalid-constant-name"
	codeInvalidAttributeTarget                 = "invalid-attribute-target"
	codeRepeatedAttribute                      = "repeated-attribute"
	codeNotAnAttribute                         = "not-an-attribute"
	codeMissingArgument                        = "missing-argument"
	codeSkippedArgument                        = "skipped-argument"
	codeDuplicateArgument                      = "duplicate-argument"
	codeDisallowedNamedArgument                = "disallowed-named-argument"
	codeRequiredAfterOptional                  = "required-after-optional"
	codeLaterDeprecated                        = "later-deprecated"
	codeDeprecatedSyntax                       = "deprecated-syntax"
	codeMissingMagicSerialization              = "missing-magic-serialization"
	codeIncompatibleTentativeReturn            = "incompatible-tentative-return"
	codeFinalPrivateMethod                     = "final-private-method"
	codeIgnoredArgument                        = "ignored-argument"
	codeInvalidClone                           = "invalid-clone"
	codePipedReference                         = "piped-reference"
	codeUnresolvableNativeType                 = "unresolvable-native-type"
	codeExcessAliasTypeArguments               = "excess-alias-type-arguments"
	codeAliasTypeArgumentOutOfBound            = "alias-type-argument-out-of-bound"
	codeIncompleteAliasTypeArguments           = "incomplete-alias-type-arguments"
	codeUnresolvableArgument                   = "unresolvable-argument-type"
	codeUnusedAssignment                       = "unused-assignment"
	codeOverwrittenAssignment                  = "overwritten-assignment"
	codeInvalidStepOperand                     = "invalid-step-operand"
	codeEmptyMagicConstant                     = "empty-magic-constant"
	codeUnusedExpression                       = "unused-expression"
	codeUnusedAssignmentFlow                   = "unused-assignment-flow"
	codeUnreadVariable                         = "unread-variable"
	codeRedundantAssignment                    = "redundant-assignment"
	codeUnusedStep                             = "unused-step"
	codeOverwrittenStep                        = "overwritten-step"
	codeUnusedStepFlow                         = "unused-step-flow"
	codeUnusedForeachValue                     = "unused-foreach-value"
	codeOverwrittenForeachValue                = "overwritten-foreach-value"
	codeUnusedForeachValueFlow                 = "unused-foreach-value-flow"
	codeUnusedForeachKey                       = "unused-foreach-key"
	codeOverwrittenForeachKey                  = "overwritten-foreach-key"
	codeUnusedForeachKeyFlow                   = "unused-foreach-key-flow"
	codeUnusedCaughtFlow                       = "unused-caught-flow"
	codeUnusedArrayItem                        = "unused-array-item"
	codeOverwrittenArrayItem                   = "overwritten-array-item"
	codeUnusedArrayItemFlow                    = "unused-array-item-flow"
	codeForeachValueOverwrite                  = "foreach-value-overwrite"
	codeForeachKeyOverwrite                    = "foreach-key-overwrite"
	codeForOverwrite                           = "for-overwrite"
	codeIncompatibleOverride                   = "incompatible-override"
	codeLessVisibleOverride                    = "less-visible-override"
	codeDuplicateDeclaration                   = "duplicate-declaration"
	codeInvalidPropertyDeclaration             = "invalid-property-declaration"
	codeInvalidConstructorDeclaration          = "invalid-constructor-declaration"
	codeIncorrectNameCase                      = "incorrect-name-case"
	codeIncorrectClassCase                     = "incorrect-class-case"
	codeIncompatibleConstantType               = "incompatible-constant-type"
	codeMismatchingDocblockConstantType        = "mismatching-docblock-constant-type"
	codeInvalidVariableName                    = "invalid-variable-name"
	codeInvalidAssignmentTarget                = "invalid-assignment-target"
	codeInvalidJump                            = "invalid-jump"
	codeUnusedLabel                            = "unused-label"
	codeOutsideClassScope                      = "outside-class-scope"
	codeNestedFunction                         = "nested-function"
	codeInvalidDeclare                         = "invalid-declare"
	codeInvalidUnset                           = "invalid-unset"
	codeUnsafeStaticAccess                     = "unsafe-static-access"
	codeStaticAccessMismatch                   = "static-access-mismatch"
	codeInvalidTraitUse                        = "invalid-trait-use"
	codeInvalidCatch                           = "invalid-catch"
	codeLooseComparison                        = "loose-comparison"
	codeNonBooleanCondition                    = "non-boolean-condition"
	codeDynamicNameAccess                      = "dynamic-name-access"
	codeDisallowedConstruct                    = "disallowed-construct"
	codeUselessCast                            = "useless-cast"
	codeNonNumericOperand                      = "non-numeric-operand"
	codeDynamicStaticMethodCall                = "dynamic-static-method-call"
	codeClosureUsesThis                        = "closure-uses-this"
	codeExplicitConstructorCall                = "explicit-constructor-call"
	codeMissingParentConstructorCall           = "missing-parent-constructor-call"
	codeLooseFunctionCall                      = "loose-function-call"
	codeImplicitArrayCreation                  = "implicit-array-creation"
	codeSwitchTypeMismatch                     = "switch-type-mismatch"
	codeDuplicateArrayKey                      = "duplicate-array-key"
	codeOverwrittenExitPoint                   = "overwritten-exit-point"
	codeUnusedMethod                           = "unused-method"
	codeUnusedClassConstant                    = "unused-class-constant"
	codeRedundantFunctionCall                  = "redundant-function-call"
	codeUselessReturnValue                     = "useless-return-value"
	codeInvalidPassByReference                 = "invalid-pass-by-reference"
	codeMisplacedYield                         = "misplaced-yield"
	codeUninitializedReadonlyProperty          = "uninitialized-readonly-property"
	codeInvalidInstantiation                   = "invalid-instantiation"
	codeGenericEnum                            = "generic-enum"
	codeReadonlyDocWrite                       = "readonly-doc-write"
	codeInvalidDocblockTag                     = "invalid-docblock-tag"
	codeInvalidTemplateDeclaration             = "invalid-template-declaration"
	codeUndeterminedTemplate                   = "undetermined-template"
	codeVoidExpressionUsed                     = "void-expression-used"
	codeMismatchedPlaceholders                 = "mismatched-placeholders"
	codeAbstractMethodCall                     = "abstract-method-call"
	codeNonExistentMagicProperty               = "non-existent-magic-property"
	codeMissingClosureParameterType            = "missing-closure-parameter-type"
	codeMissingClosureReturnType               = "missing-closure-return-type"
	codeMixedArrayOffset                       = "mixed-array-offset"
	codeRiskyTruthyFalsyComparison             = "risky-truthy-falsy-comparison"
	codeParameterNameMismatch                  = "parameter-name-mismatch"
	codeImpureOutput                           = "impure-output"
	codeImpureExecution                        = "impure-execution"
	codeImpureStateAccess                      = "impure-state-access"
	codeImpurePropertyWrite                    = "impure-property-write"
	codeImpureGenerator                        = "impure-generator"
	codeInvalidPurityTag                       = "invalid-purity-tag"
	codeImpureWithoutEffects                   = "impure-without-effects"
	codeVoidWithoutEffects                     = "void-without-effects"
	codeImpureOverride                         = "impure-override"
	codeContinueTargetingSwitch                = "continue-targeting-switch"
	codeHiddenGeneratorReturn                  = "hidden-generator-return"
	codeInvalidGlobal                          = "invalid-global"
	codeNonVariableReferenceReturn             = "non-variable-reference-return"
	codeInvalidTraversableImplementation       = "invalid-traversable-implementation"
	codeAmbiguousConstantInheritance           = "ambiguous-constant-inheritance"
	codeNoEnumProperties                       = "no-enum-properties"
	codeRiskyCast                              = "risky-cast"
	codeImplicitFloatToIntCast                 = "implicit-float-to-int-cast"
	codeInvalidLiteralArgument                 = "invalid-literal-argument"
	codeMixedStringOffsetAssignment            = "mixed-string-offset-assignment"
	codeUnsafeGenericInstantiation             = "unsafe-generic-instantiation"
	codeUnsafeDynamicInstantiation             = "unsafe-dynamic-instantiation"
	codeUnusedConstructor                      = "unused-constructor"
	codeImmutableDependency                    = "immutable-dependency"
	codeMutableDependency                      = "mutable-dependency"
	codeMissingInterfaceContract               = "missing-interface-contract"
	codeMissingMethodContract                  = "missing-method-contract"
	codeCircularInheritance                    = "circular-inheritance"
	codeUninitializedProperty                  = "uninitialized-property"
	codeUnsetProperty                          = "unset-property"
	codeInitializationCheck                    = "initialization-check"
	codeInvalidReturnDeclaration               = "invalid-return-declaration"
	codeImplicitStringCast                     = "implicit-string-cast"
	codeUnresolvableConstant                   = "unresolvable-constant"
	codeUndefinedTypeAlias                     = "undefined-type-alias"
	codeLoopVariableReassigned                 = "loop-variable-reassigned"
	codeArrayKeyCoercion                       = "array-key-coercion"
	codeIntMaskComparison                      = "int-mask-comparison"
	codeUninitializedRead                      = "uninitialized-read"
	codeIfThisIsMismatch                       = "if-this-is-mismatch"
	codeRedundantFilterFlag                    = "redundant-filter-flag"
	codeUnnecessaryVarAnnotation               = "unnecessary-var-annotation"
	codeMissingOverrideAttribute               = "missing-override-attribute"
	codeUntypedClassConstant                   = "untyped-class-constant"
	codeWeakHash                               = "weak-hash"
	codeWeakCipher                             = "weak-cipher"
	codeWeakRandom                             = "weak-random"
	codeInsecureCookie                         = "insecure-cookie"
	codeExternalEntities                       = "external-entities"
	codeStringAsClass                          = "string-as-class"
	codeInvalidDynamicName                     = "invalid-dynamic-name"
	codeUnnecessaryCoalesce                    = "unnecessary-coalesce"
	codeDuplicateSwitchCase                    = "duplicate-switch-case"
	codeRedundantSwitchCase                    = "redundant-switch-case"
	codeImpossibleSwitchCase                   = "impossible-switch-case"
	codeSortWithoutEffect                      = "sort-without-effect"
	codeTooFewReplacements                     = "too-few-replacements"
	codeInvalidPlaceholderValue                = "invalid-placeholder-value"
	codeAbstractNewStatic                      = "abstract-new-static"
	codeImpossibleHaystackValue                = "impossible-haystack-value"
	codeInvalidReferenceAssignment             = "invalid-reference-assignment"
	codeTooWideReferenceType                   = "too-wide-reference-type"
	codeTooWidePropertyType                    = "too-wide-property-type"
	codeTooWideBool                            = "too-wide-bool"
	codeFileWhitespace                         = "file-whitespace"
	codeUnsupportedTemplateBound               = "unsupported-template-bound"
	codeMismatchedVarTag                       = "mismatched-var-tag"
	codeMixedAssignment                        = "mixed-assignment"
	codeMixedArgumentCoercion                  = "mixed-argument-coercion"
	codeMixedReturnCoercion                    = "mixed-return-coercion"
	codeMixedPropertyCoercion                  = "mixed-property-coercion"
	codeCallbackTakesReference                 = "callback-takes-reference"
	codePossiblyNullConcatenation              = "possibly-null-concatenation"
	codeImplicitNumberConversion               = "implicit-number-conversion"
	codeForbiddenFunction                      = "forbidden-function"
	codeUnprovenArgument                       = "unproven-argument"
	codePossiblyFalseConcatenation             = "possibly-false-concatenation"
	codeCircularTemplate                       = "circular-template"
	codeTemplateDefaultOutOfBound              = "template-default-out-of-bound"
	codeInvalidCallSiteVariance                = "invalid-call-site-variance"
	codeConflictingTemplateArguments           = "conflicting-template-arguments"
	codeRedundantConditionalType               = "redundant-conditional-type"
	codeImpossibleConditionalType              = "impossible-conditional-type"
	codeForeignConditionalSubject              = "foreign-conditional-subject"
	codeForeachReferenceOverwrite              = "foreach-reference-overwrite"
	codeUnassignedSetHook                      = "unassigned-set-hook"
	codeInvalidDate                            = "invalid-date"
	codeInvalidDuration                        = "invalid-duration"
	codeConflictingFilterFlags                 = "conflicting-filter-flags"
	codeReturnChangedByFinally                 = "return-changed-by-finally"
	codeAppendRead                             = "append-read"
	codeClassNameOfString                      = "class-name-of-string"
	codeInvalidDelegation                      = "invalid-delegation"
	codeDuplicateFunction                      = "duplicate-function"
	codeUnusedLocalParameter                   = "unused-local-parameter"
	codeUnusedLocalParameterFlow               = "unused-local-parameter-flow"
	codeUnusedConstructorParameter             = "unused-constructor-parameter"
	codeUnusedConstructorParameterFlow         = "unused-constructor-parameter-flow"
	codeInvalidTypeAlias                       = "invalid-type-alias"
	codeRedundantAssertTag                     = "redundant-assert-tag"
	codeImpossibleAssertTag                    = "impossible-assert-tag"
	codeWeakerAssertTag                        = "weaker-assert-tag"
	codeStaticClosureArgument                  = "static-closure-argument"
	codeUnescapedPatternDelimiter              = "unescaped-pattern-delimiter"
	codeUnresolvableReturn                     = "unresolvable-return"
	codeUnusedClosureUse                       = "unused-closure-use"
	codeUnusedClosureUseFlow                   = "unused-closure-use-flow"
	codeForbiddenDynamicCall                   = "forbidden-dynamic-call"
	codePrefixedClass                          = "prefixed-class"
	codeUnusedClosureParameter                 = "unused-closure-parameter"
	codePossibleIntegerOverflow                = "possible-integer-overflow"
	codeUnprovenOffset                         = "unproven-offset"
	codePossiblyNumericKey                     = "possibly-numeric-key"
	codeUnprovenVarTag                         = "unproven-var-tag"
	codeUnprovenReturn                         = "unproven-return"
	codeUncaughtError                          = "uncaught-error"
	codeUnprovenCall                           = "unproven-call"
	codeUnprovenMember                         = "unproven-member"
	codeUnprovenCast                           = "unproven-cast"
	codeUnprovenWrite                          = "unproven-write"
	codeUnprovenOperand                        = "unproven-operand"
	codeUnprovenAssertion                      = "unproven-assertion"
	codeSpentValue                             = "spent-value"
	codeRefusedByPHP                           = "refused-by-php"
	codeKeptReference                          = "kept-reference"
	codeSwappedArguments                       = "swapped-arguments"
	codeExponentialPattern                     = "exponential-pattern"
	codeOpenTransaction                        = "open-transaction"
	codeFailingArgument                        = "failing-argument"
	codeChangedBehaviour                       = "changed-behaviour"
	codeNonPublicMagicMethod                   = "non-public-magic-method"
	codeInvalidNativeType                      = "invalid-native-type"
	codeUnimplementedProperty                  = "unimplemented-property"
	codeInvalidTraitComposition                = "invalid-trait-composition"
	codeInvalidImplementation                  = "invalid-implementation"
	codeNonVariableReferenceAssignment         = "non-variable-reference-assignment"
	codeInvalidEval                            = "invalid-eval"
	codeBufferingInOutputHandler               = "buffering-in-output-handler"
	codeInvalidClassAlias                      = "invalid-class-alias"

	psalmInvalidDocblock                        = "InvalidDocblock"
	psalmUndefinedVariable                      = "UndefinedVariable"
	psalmPossiblyUndefinedVariable              = "PossiblyUndefinedVariable"
	psalmUndefinedClass                         = "UndefinedClass"
	psalmUndefinedFunction                      = "UndefinedFunction"
	psalmUndefinedMethod                        = "UndefinedMethod"
	psalmUndefinedPropertyFetch                 = "UndefinedPropertyFetch"
	psalmUndefinedConstant                      = "UndefinedConstant"
	psalmTooFewArguments                        = "TooFewArguments"
	psalmTooManyArguments                       = "TooManyArguments"
	psalmInvalidArgument                        = "InvalidArgument"
	psalmPossiblyInvalidArgument                = "PossiblyInvalidArgument"
	psalmInvalidReturnStatement                 = "InvalidReturnStatement"
	psalmNullReference                          = "NullReference"
	psalmPossiblyNullReference                  = "PossiblyNullReference"
	psalmNullPropertyFetch                      = "NullPropertyFetch"
	psalmPossiblyNullPropertyFetch              = "PossiblyNullPropertyFetch"
	psalmInvalidMethodCall                      = "InvalidMethodCall"
	psalmInvalidPropertyFetch                   = "InvalidPropertyFetch"
	psalmUnusedPsalmSuppress                    = "UnusedPsalmSuppress"
	psalmMissingReturnStatement                 = "InvalidReturnType"
	psalmUnreachableCode                        = "UnevaluatedCode"
	psalmRedundantCondition                     = "RedundantCondition"
	psalmImpossibleCondition                    = "TypeDoesNotContainType"
	psalmMatchNotExhaustive                     = "UnhandledMatchCondition"
	psalmUnusedVariable                         = "UnusedVariable"
	psalmUnusedParameter                        = "UnusedParam"
	psalmInaccessibleMethod                     = "InaccessibleMethod"
	psalmInaccessibleProperty                   = "InaccessibleProperty"
	psalmInaccessibleClassConstant              = "InaccessibleClassConstant"
	psalmStaticCallToInstanceMethod             = "InvalidStaticInvocation"
	psalmReadonlyPropertyWrite                  = "InaccessibleProperty"
	psalmInvalidPropertyAssignmentValue         = "InvalidPropertyAssignmentValue"
	psalmPossiblyInvalidPropertyAssignmentValue = "PossiblyInvalidPropertyAssignmentValue"
	psalmAbstractInstantiation                  = "AbstractInstantiation"
	psalmInterfaceInstantiation                 = "InterfaceInstantiation"
	psalmEnumInstantiation                      = psalmUndefinedClass
	psalmUnimplementedAbstractMethod            = "UnimplementedAbstractMethod"
	psalmIncompatibleParameterType              = "MethodSignatureMismatch"
	psalmIncompatibleReturnType                 = "ImplementedReturnTypeMismatch"
	psalmOverrideFinalMethod                    = psalmIncompatibleParameterType
	psalmExtendFinalClass                       = "InvalidExtendClass"
	psalmInvalidOverrideAttribute               = "InvalidOverride"
	psalmInvalidNamedArgument                   = "InvalidNamedArgument"
	psalmUndefinedArrayIndex                    = psalmInvalidArrayOffset
	psalmPossiblyUndefinedArrayIndex            = "PossiblyUndefinedArrayOffset"
	psalmInvalidArrayAccess                     = "InvalidArrayAccess"
	psalmInvalidOperand                         = "InvalidOperand"
	psalmArrayToStringConversion                = "InvalidCast"
	psalmObjectToStringConversion               = psalmArrayToStringConversion
	psalmDeprecatedUsage                        = "DeprecatedMethod"
	psalmInternalUsage                          = "InternalMethod"
	psalmMissingThrowsDocblock                  = "MissingThrowsDocblock"
	psalmImpureFunctionCall                     = "ImpureFunctionCall"
	psalmInvalidYield                           = psalmMissingReturnStatement
	psalmMismatchingDocblockParamType           = "MismatchingDocblockParamType"
	psalmMismatchingDocblockReturnType          = "MismatchingDocblockReturnType"
	psalmInvalidEnumCaseValue                   = "InvalidEnumCaseValue"
	psalmMissingTemplateParameter               = "MissingTemplateParam"
	psalmMissingTypeArguments                   = ""
	psalmMissingIterableValueType               = ""
	psalmMissingParameterType                   = "MissingParamType"
	psalmMissingReturnType                      = "MissingReturnType"
	psalmMissingPropertyType                    = "MissingPropertyType"
	psalmUnsafeNewStatic                        = "UnsafeInstantiation"
	psalmTemplateVarianceViolation              = "InvalidTemplateParam"
	psalmVoidResultUsed                         = "AssignmentToVoid"
	psalmVoidReturnValue                        = "InvalidReturnStatement"
	psalmEmptyReturn                            = "InvalidReturnStatement"
	psalmNeverReturnStatement                   = "NoValue"
	psalmUnknownParamTag                        = "InvalidDocblock"
	psalmInvalidIterator                        = "InvalidIterator"
	psalmPossiblyInvalidIterator                = "PossiblyInvalidIterator"
	psalmInvalidFunctionCall                    = "InvalidFunctionCall"
	psalmPossiblyInvalidFunctionCall            = "PossiblyInvalidFunctionCall"
	psalmInvalidThrow                           = "InvalidThrow"
	psalmPossiblyInvalidThrow                   = "InvalidThrow"
	psalmInvalidUnaryOperand                    = "InvalidOperand"
	psalmInvalidComparison                      = "InvalidOperand"
	psalmNonNullableCoalesce                    = "TypeDoesNotContainNull"
	psalmAbsentCoalescedOffset                  = "TypeDoesNotContainType"
	psalmInvalidParamDefault                    = "InvalidParamDefault"
	psalmInvalidPropertyDefault                 = "InvalidPropertyAssignmentValue"
	psalmUnresolvableTemplate                   = "InvalidTemplateParam"
	psalmTemplateArgumentOutOfBound             = "InvalidTemplateParam"
	psalmInvalidArrayOffset                     = "InvalidArrayOffset"
	psalmPossiblyInvalidArrayOffset             = "PossiblyInvalidArrayOffset"
	psalmMissingRequiredAncestor                = "InvalidExtendClass"
	psalmDisallowedSubtype                      = "InvalidExtendClass"
	psalmUnusedPureResult                       = "UnusedFunctionCall"
	psalmDiscardedResult                        = "UnusedFunctionCall"
	psalmUselessVoidCast                        = "UnusedFunctionCall"
	psalmInvalidNoDiscard                       = "InvalidAttribute"
	psalmTraitUnused                            = "UnusedClass"
	psalmTooWideReturnType                      = "LessSpecificReturnType"
	psalmUnnecessaryNullsafe                    = psalmRedundantNullsafeOperator
	psalmIncompleteTypeArguments                = "MissingTemplateParam"
	psalmDeadCatch                              = ""
	psalmTooWideThrowsType                      = ""
	psalmInvalidThrowsTag                       = "InvalidThrow"
	psalmAlreadyCaught                          = ""
	psalmCircularTypeAlias                      = ""
	psalmMixedIterator                          = ""
	psalmMixedConversion                        = ""
	psalmClassConstantFetch                     = ""
	psalmMismatchingDocblockVarType             = ""
	psalmThrowsVoidViolated                     = ""
	psalmGetHookNoRead                          = ""
	psalmUncastableArrayValues                  = ""
	psalmImplicitlyNullableParameter            = ""
	psalmNonExistentMagicMethod                 = psalmUndefinedMagicMethod
	psalmArrayValuesOfEmpty                     = ""
	psalmArrayValuesOfList                      = ""
	psalmImpossibleCoalesce                     = "TypeDoesNotContainType"
	psalmRedundantIsset                         = psalmRedundantCondition
	psalmImpossibleIsset                        = psalmImpossibleCondition
	psalmRedundantEmpty                         = psalmRedundantCondition
	psalmImpossibleEmpty                        = psalmImpossibleCondition
	psalmInvalidInstanceOf                      = "InvalidArgument"
	psalmUnknownVarTagVariable                  = ""
	psalmRequiredTemplateAfterOptional          = ""
	psalmMismatchingDocblockPropertyType        = "MismatchingDocblockPropertyType"
	psalmIncompatiblePropertyType               = "NonInvariantDocblockPropertyType"
	psalmUnreadProperty                         = "UnusedProperty"
	psalmInvalidDestructuring                   = "InvalidArrayOffset"
	psalmInvalidOffsetWrite                     = "InvalidArrayAssignment"
	psalmInvalidOffsetValue                     = "InvalidArrayAssignment"
	psalmInvalidAncestorType                    = "InvalidDocblock"
	psalmInvalidRegex                           = "InvalidArgument"
	psalmUnwrittenProperty                      = ""
	psalmExcessTypeArguments                    = ""
	psalmInvalidEnumMethod                      = "InvalidEnumMethod"
	psalmDuplicateEnumCaseValue                 = "DuplicateEnumCaseValue"
	psalmDuplicateMethod                        = "DuplicateMethod"
	psalmNonInvariantPropertyType               = "NonInvariantPropertyType"
	psalmLessSpecificClassConstantType          = "LessSpecificClassConstantType"
	psalmInvalidConstantAssignmentValue         = "InvalidConstantAssignmentValue"
	psalmInvalidPropertyAssignment              = "InvalidPropertyAssignment"
	psalmConstantDeclarationInTrait             = "ConstantDeclarationInTrait"
	psalmInvalidClassConstantType               = "InvalidClassConstantType"
	psalmNamedArgumentNotAllowed                = "NamedArgumentNotAllowed"
	psalmDeprecatedSyntax                       = "DeprecatedSyntax"
	psalmDeprecatedInterface                    = "DeprecatedInterface"
	psalmMethodSignatureMustProvideReturnType   = "MethodSignatureMustProvideReturnType"
	psalmPrivateFinalMethod                     = "PrivateFinalMethod"
	psalmInvalidClone                           = "InvalidClone"
	psalmInvalidPassByReference                 = "InvalidPassByReference"
	psalmReservedWord                           = "ReservedWord"
	psalmInvalidOffsetUnset                     = psalmInvalidArrayAssignment
	psalmEmptyIterator                          = ""
	psalmInvalidArrayUnpacking                  = psalmInvalidOperand
	psalmInvalidArgumentUnpacking               = psalmInvalidArgument
	psalmExcessAliasTypeArguments               = ""
	psalmAliasTypeArgumentOutOfBound            = ""
	psalmIncompleteAliasTypeArguments           = ""
	psalmUnresolvableArgument                   = "NoValue"
	psalmUnusedAssignment                       = ""
	psalmOverwrittenAssignment                  = ""
	psalmInvalidStepOperand                     = psalmStringIncrement
	psalmUnusedExpression                       = ""
	psalmUnusedAssignmentFlow                   = ""
	psalmUnreadVariable                         = ""
	psalmRedundantAssignment                    = ""
	psalmUnusedStep                             = ""
	psalmOverwrittenStep                        = ""
	psalmUnusedStepFlow                         = ""
	psalmUnusedForeachValue                     = "UnusedForeachValue"
	psalmOverwrittenForeachValue                = ""
	psalmUnusedForeachValueFlow                 = ""
	psalmUnusedForeachKey                       = ""
	psalmOverwrittenForeachKey                  = ""
	psalmUnusedForeachKeyFlow                   = ""
	psalmUnusedCaughtFlow                       = ""
	psalmUnusedArrayItem                        = ""
	psalmOverwrittenArrayItem                   = ""
	psalmUnusedArrayItemFlow                    = ""
	psalmForeachValueOverwrite                  = ""
	psalmForeachKeyOverwrite                    = ""
	psalmForOverwrite                           = ""
	psalmIncompatibleOverride                   = psalmIncompatibleParameterType
	psalmLessVisibleOverride                    = "OverriddenMethodAccess"
	psalmDuplicateDeclaration                   = "DuplicateClass"
	psalmInvalidPropertyDeclaration             = ""
	psalmInvalidConstructorDeclaration          = ""
	psalmIncorrectNameCase                      = "WrongCaseFunction"
	psalmIncorrectClassCase                     = "InvalidClass"
	psalmIncompatibleConstantType               = psalmInvalidClassConstantType
	psalmMismatchingDocblockConstantType        = "InvalidConstantAssignmentValue"
	psalmInvalidVariableName                    = "InvalidScope"
	psalmInvalidAssignmentTarget                = ""
	psalmInvalidJump                            = "ContinueOutsideLoop"
	psalmUnusedLabel                            = ""
	psalmOutsideClassScope                      = psalmNonStaticSelfCall
	psalmEmptyMagicConstant                     = psalmUndefinedConstant
	psalmNestedFunction                         = ""
	psalmInvalidDeclare                         = "UnrecognizedStatement"
	psalmInvalidUnset                           = psalmInaccessibleProperty
	psalmUnsafeStaticAccess                     = ""
	psalmStaticAccessMismatch                   = psalmUndefinedPropertyFetch
	psalmInvalidTraitUse                        = psalmUndefinedClass
	psalmInvalidCatch                           = "InvalidCatch"
	psalmLooseComparison                        = "LooseEqualityComparison"
	psalmNonBooleanCondition                    = ""
	psalmDynamicNameAccess                      = ""
	psalmDisallowedConstruct                    = "ForbiddenCode"
	psalmUselessCast                            = "RedundantCast"
	psalmNonNumericOperand                      = psalmInvalidOperand
	psalmDynamicStaticMethodCall                = ""
	psalmClosureUsesThis                        = ""
	psalmExplicitConstructorCall                = "DirectConstructorCall"
	psalmMissingParentConstructorCall           = ""
	psalmLooseFunctionCall                      = "MissingStrictParameter"
	psalmImplicitArrayCreation                  = ""
	psalmSwitchTypeMismatch                     = psalmImpossibleCondition
	psalmDuplicateArrayKey                      = "DuplicateArrayKey"
	psalmOverwrittenExitPoint                   = ""
	psalmUnusedMethod                           = "UnusedMethod"
	psalmUnusedClassConstant                    = ""
	psalmRedundantFunctionCall                  = "RedundantFunctionCall"
	psalmUselessReturnValue                     = ""
	psalmMisplacedYield                         = psalmMissingReturnStatement
	psalmUninitializedReadonlyProperty          = "MissingConstructor"
	psalmInvalidInstantiation                   = ""
	psalmGenericEnum                            = ""
	psalmReadonlyDocWrite                       = psalmInaccessibleProperty
	psalmInvalidDocblockTag                     = "PossiblyInvalidDocblockTag"
	psalmInvalidTemplateDeclaration             = psalmInvalidDocblock
	psalmUndeterminedTemplate                   = ""
	psalmVoidExpressionUsed                     = psalmVoidResultUsed
	psalmMismatchedPlaceholders                 = psalmTooFewArguments
	psalmAbstractMethodCall                     = "AbstractMethodCall"
	psalmNonExistentMagicProperty               = psalmUndefinedMagicPropertyFetch
	psalmMissingClosureParameterType            = "MissingClosureParamType"
	psalmMissingClosureReturnType               = "MissingClosureReturnType"
	psalmMixedArrayOffset                       = "MixedArrayOffset"
	psalmRiskyTruthyFalsyComparison             = "RiskyTruthyFalsyComparison"
	psalmParameterNameMismatch                  = "ParamNameMismatch"
	psalmImpureOutput                           = psalmImpureFunctionCall
	psalmImpureExecution                        = psalmImpureFunctionCall
	psalmImpureStateAccess                      = "ImpureStaticProperty"
	psalmImpurePropertyWrite                    = "ImpurePropertyAssignment"
	psalmImpureGenerator                        = psalmImpureFunctionCall
	psalmInvalidPurityTag                       = psalmInvalidDocblock
	psalmImpureWithoutEffects                   = psalmInvalidDocblock
	psalmVoidWithoutEffects                     = "MissingPureAnnotation"
	psalmImpureOverride                         = psalmIncompatibleParameterType
	psalmContinueTargetingSwitch                = "ContinueTargetingSwitch"
	psalmHiddenGeneratorReturn                  = "HiddenGeneratorReturn"
	psalmInvalidGlobal                          = "InvalidGlobal"
	psalmNonVariableReferenceReturn             = "NonVariableReferenceReturn"
	psalmInvalidTraversableImplementation       = "InvalidTraversableImplementation"
	psalmAmbiguousConstantInheritance           = "AmbiguousConstantInheritance"
	psalmNoEnumProperties                       = "NoEnumProperties"
	psalmRiskyCast                              = "RiskyCast"
	psalmImplicitFloatToIntCast                 = "ImplicitFloatToIntCast"
	psalmInvalidLiteralArgument                 = "InvalidLiteralArgument"
	psalmMixedStringOffsetAssignment            = "MixedStringOffsetAssignment"
	psalmUnsafeGenericInstantiation             = "UnsafeGenericInstantiation"
	psalmUnusedConstructor                      = "UnusedConstructor"
	psalmImmutableDependency                    = "ImmutableDependency"
	psalmMutableDependency                      = "MutableDependency"
	psalmMissingInterfaceContract               = "MissingInterfaceImmutableAnnotation"
	psalmMissingMethodContract                  = "MissingAbstractPureAnnotation"
	psalmCircularInheritance                    = "CircularReference"
	psalmUninitializedProperty                  = "PropertyNotSetInConstructor"
	psalmUnsetProperty                          = psalmUninitializedProperty
	psalmInitializationCheck                    = "RedundantPropertyInitializationCheck"
	psalmInvalidReturnDeclaration               = psalmMissingReturnStatement
	psalmImplicitStringCast                     = "ImplicitToStringCast"
	psalmUnresolvableConstant                   = "UnresolvableConstant"
	psalmUndefinedTypeAlias                     = "InvalidTypeImport"
	psalmLoopVariableReassigned                 = psalmLoopInvalidation
	psalmArrayKeyCoercion                       = "MixedArrayTypeCoercion"
	psalmIntMaskComparison                      = "IntMaskComparison"
	psalmUninitializedRead                      = "UninitializedProperty"
	psalmIfThisIsMismatch                       = "IfThisIsMismatch"
	psalmRedundantFilterFlag                    = "RedundantFlag"
	psalmUnnecessaryVarAnnotation               = "UnnecessaryVarAnnotation"
	psalmMissingOverrideAttribute               = "MissingOverrideAttribute"
	psalmUntypedClassConstant                   = "MissingClassConstType"
	psalmWeakHash                               = "WeakHash"
	psalmWeakCipher                             = "WeakCipher"
	psalmWeakRandom                             = "WeakRandom"
	psalmInsecureCookie                         = "InsecureCookie"
	psalmExternalEntities                       = "XmlExternalEntity"
	psalmStringAsClass                          = "InvalidStringClass"
	psalmInvalidDynamicName                     = ""
	psalmUnnecessaryCoalesce                    = psalmRedundantCondition
	psalmDuplicateSwitchCase                    = psalmParadoxicalCondition
	psalmRedundantSwitchCase                    = psalmRedundantCondition
	psalmImpossibleSwitchCase                   = psalmImpossibleCondition
	psalmSortWithoutEffect                      = psalmRedundantFunctionCall
	psalmTooFewReplacements                     = psalmInvalidArgument
	psalmInvalidPlaceholderValue                = ""
	psalmAbstractNewStatic                      = ""
	psalmImpossibleHaystackValue                = psalmImpossibleCondition
	psalmInvalidReferenceAssignment             = ""
	psalmTooWideReferenceType                   = ""
	psalmTooWidePropertyType                    = ""
	psalmTooWideBool                            = ""
	psalmFileWhitespace                         = ""
	psalmUnsupportedTemplateBound               = ""
	psalmMismatchedVarTag                       = ""
	psalmImplicitNumberConversion               = psalmInvalidOperand
	psalmForbiddenFunction                      = psalmDisallowedConstruct
	psalmUnprovenArgument                       = psalmArgumentTypeCoercion
	psalmMixedAssignment                        = "MixedAssignment"
	psalmCircularTemplate                       = ""
	psalmTemplateDefaultOutOfBound              = ""
	psalmInvalidCallSiteVariance                = ""
	psalmConflictingTemplateArguments           = ""
	psalmRedundantConditionalType               = ""
	psalmImpossibleConditionalType              = ""
	psalmForeignConditionalSubject              = ""
	psalmForeachReferenceOverwrite              = "ReferenceReusedFromConfusingScope"
	psalmUnassignedSetHook                      = ""
	psalmInvalidDate                            = ""
	psalmInvalidDuration                        = ""
	psalmConflictingFilterFlags                 = ""
	psalmReturnChangedByFinally                 = ""
	psalmAppendRead                             = ""
	psalmClassNameOfString                      = ""
	psalmInvalidDelegation                      = ""
	psalmDuplicateFunction                      = "DuplicateFunction"
	psalmUnusedLocalParameter                   = ""
	psalmUnusedLocalParameterFlow               = psalmUnusedLocalParameter
	psalmUnusedConstructorParameter             = psalmUnusedLocalParameter
	psalmUnusedConstructorParameterFlow         = psalmUnusedLocalParameter
	psalmInvalidTypeAlias                       = psalmUnusedLocalParameter
	psalmRedundantAssertTag                     = psalmUnusedLocalParameter
	psalmImpossibleAssertTag                    = psalmUnusedLocalParameter
	psalmWeakerAssertTag                        = psalmUnusedLocalParameter
	psalmStaticClosureArgument                  = ""
	psalmUnescapedPatternDelimiter              = psalmStaticClosureArgument
	psalmUnresolvableReturn                     = psalmStaticClosureArgument
	psalmUnusedClosureUse                       = ""
	psalmUnusedClosureUseFlow                   = ""
	psalmForbiddenDynamicCall                   = ""
	psalmPrefixedClass                          = ""
	psalmUnusedClosureParameter                 = "UnusedClosureParam"
	psalmPossibleIntegerOverflow                = ""
	psalmUnprovenOffset                         = ""
	psalmPossiblyNumericKey                     = ""
	psalmUnprovenVarTag                         = ""
	psalmUnprovenReturn                         = ""
	psalmUncaughtError                          = ""
	psalmUnprovenCall                           = ""
	psalmUnprovenMember                         = ""
	psalmUnprovenCast                           = ""
	psalmUnprovenWrite                          = ""
	psalmUnprovenOperand                        = ""
	psalmUnprovenAssertion                      = ""
	psalmSpentValue                             = ""
	psalmRefusedByPHP                           = ""
	psalmKeptReference                          = ""
	psalmSwappedArguments                       = ""
	psalmOpenTransaction                        = ""
	psalmFailingArgument                        = ""
	psalmChangedBehaviour                       = ""
	psalmExponentialPattern                     = ""
	psalmNonPublicMagicMethod                   = ""
	psalmInvalidNativeType                      = ""
	psalmUnimplementedProperty                  = ""
	psalmInvalidTraitComposition                = ""
	psalmInvalidImplementation                  = ""
	psalmNonVariableReferenceAssignment         = ""
	psalmInvalidEval                            = "ParseError"
	psalmBufferingInOutputHandler               = ""
	psalmInvalidClassAlias                      = ""

	msgUndefinedVariable               = "variable $%s is not defined"
	msgPossiblyUndefinedVariable       = "variable $%s might not be defined"
	msgNonExistentClass                = "class %s does not exist"
	msgNonExistentFunction             = "function %s does not exist"
	msgNonExistentMethod               = "method %s::%s() does not exist"
	msgNonExistentProperty             = "property %s::$%s does not exist"
	msgGetHookNoRead                   = "the get hook of non-virtual property %s::$%s does not read its value"
	msgUncastableArrayValues           = "argument #%d of %s expects an array of values castable to %s, %s given"
	msgImplicitlyNullableParameter     = "parameter $%s is implicitly nullable through its default null, which PHP 8.4 deprecates"
	msgArrayValuesOfEmpty              = "array_values of the empty array %s has no effect"
	msgArrayValuesOfList               = "array_values of %s, which is already a list, has no effect"
	msgNonExistentClassConstant        = "constant %s::%s does not exist"
	msgNonExistentConstant             = "constant %s does not exist"
	msgTooFewArguments                 = "%s expects at least %d arguments, %d given"
	msgTooManyArguments                = "%s expects at most %d arguments, %d given"
	msgInvalidArgument                 = "argument %s of %s expects %s, %s given"
	msgInvalidReturn                   = "%s returns %s, declared %s"
	msgNullMethodCall                  = "method %s() called on null"
	msgPossiblyNullMethodCall          = "method %s() called on %s, which might be null"
	msgNullPropertyAccess              = "property $%s accessed on null"
	msgPossiblyNullPropertyRead        = "property $%s accessed on %s, which might be null"
	msgInvalidMethodCall               = "method %s() called on %s"
	msgInvalidPropertyAccess           = "property $%s accessed on %s"
	msgUnusedPragma                    = "%s suppresses no issue"
	msgMissingReturn                   = "%s can end without returning %s"
	msgUnreachableCode                 = "code after %s is unreachable"
	msgRedundantCondition              = "%s is always true"
	msgImpossibleCondition             = "%s is always false"
	msgMatchNotExhaustive              = "match on %s does not handle %s"
	msgUnusedVariable                  = "variable $%s is never read"
	msgUnusedParameter                 = "parameter $%s is never read"
	msgInaccessibleMethod              = "method %s::%s() is not visible here"
	msgInaccessibleProperty            = "property %s::$%s is not visible here"
	msgInaccessibleClassConstant       = "constant %s::%s is not visible here"
	msgStaticCallToInstanceMethod      = "method %s::%s() is not static"
	msgUnresolvableArgument            = "argument %s of %s expects %s, which no value can satisfy, %s given"
	msgReadonlyPropertyWrite           = "property %s::$%s is readonly here"
	msgInvalidPropertyAssignment       = "property $%s of %s expects %s, %s given"
	msgAbstractInstantiation           = "class %s is abstract and cannot be instantiated"
	msgInterfaceInstantiation          = "%s is an interface and cannot be instantiated"
	msgEnumInstantiation               = "enum %s cannot be instantiated"
	msgUnimplementedAbstractMethod     = "class %s does not implement method %s()"
	msgIncompatibleParameterType       = "parameter $%s of %s accepts %s, which does not cover the overridden %s"
	msgIncompatibleReturnType          = "%s returns %s, which the overridden %s does not cover"
	msgOverrideFinalMethod             = "method %s::%s() is final and cannot be overridden"
	msgNonVariableReferenceAssignment  = "%s does not return a reference, so nothing can refer to its result"
	msgInvalidEval                     = "eval cannot compile this code: %s"
	msgBufferingInOutputHandler        = "%s runs in what ob_start registers, where PHP refuses it with a fatal error"
	msgInvalidClassAlias               = "%s is reserved, so it cannot be the alias of a class"
	msgExtendFinalClass                = "class %s is final and cannot be extended"
	msgMissingOverrideAttribute        = "%s overrides an inherited member but is not marked #[Override]"
	msgInvalidOverrideAttribute        = "%s is marked #[Override] but overrides nothing"
	msgInvalidNamedArgument            = "%s has no parameter $%s"
	msgUndefinedArrayIndex             = "offset %s does not exist on %s"
	msgPossiblyUndefinedArrayIndex     = "offset %s might not exist on %s"
	msgInvalidArrayAccess              = "offset %s accessed on %s"
	msgInvalidOperand                  = "%s on %s and %s"
	msgArrayToStringConversion         = "%s converts %s to a string"
	msgObjectToStringConversion        = "%s cannot convert %s to a string"
	msgDeprecatedUsage                 = "%s is deprecated"
	msgForbiddenFunction               = "%s() is a debugging or shell function"
	msgInternalUsage                   = "%s is internal"
	msgMissingThrowsDocblock           = "%s can throw %s, which it does not declare"
	msgImpureFunctionCall              = "pure %s calls impure code"
	msgInvalidYield                    = "%s yields %s, declared %s"
	msgMismatchingDocblockParamType    = "@param of $%s in %s is %s, which the native %s does not allow"
	msgMismatchingDocblockReturnType   = "@return of %s is %s, which the native %s does not allow"
	msgInvalidEnumCaseValue            = "case %s has a value of type %s, which the backing type does not allow"
	msgMissingTemplateParameter        = "%s is generic but its type arguments are not given"
	msgMissingTypeArguments            = "%s %s with generic %s but no type arguments"
	msgMissingIterableValueType        = "%s %s with no value type in iterable type %s"
	msgMissingParameterType            = "%s has parameter $%s with no type"
	msgMissingReturnType               = "%s has no return type"
	msgMissingPropertyType             = "property %s has no type"
	msgTemplateVarianceViolation       = "template type %s is declared %s but occurs in %s position %s"
	msgAbstractNewStatic               = "new static() in a static method of abstract %s fails when the method is called on that class"
	msgUnsafeNewStatic                 = "new static() in %s is unsafe: a subclass can change the constructor"
	msgVoidResultUsed                  = "the result of %s is used, but it returns void"
	msgVoidReturnValue                 = "%s returns %s, but its return type is %s"
	msgEmptyReturn                     = "%s should return %s, but the return statement is empty"
	msgNeverReturnStatement            = "%s should never return, but has a return statement"
	msgInvalidIterator                 = "foreach over %s, which is not iterable"
	msgMixedConversion                 = "%s cannot convert %s"
	msgInvalidConstantFetch            = "constant %s fetched on %s"
	msgPossiblyNullConstantFetch       = "constant %s fetched on %s, which might be null"
	msgPossiblyInvalidMethodCall       = "method %s() called on %s, which might not be an object"
	msgPossiblyInvalidPropertyAccess   = "property $%s accessed on %s, which might not be an object"
	msgMismatchingDocblockVarType      = "@var of %s is %s, which the assigned %s does not allow"
	msgThrowsVoidViolated              = "%s throws %s, but its @throws tag is void"
	msgPossiblyInvalidIterator         = "foreach over %s, which might not be iterable"
	msgInvalidFunctionCall             = "invoking %s, which is not callable"
	msgPossiblyInvalidFunctionCall     = "invoking %s, which might not be callable"
	msgInvalidThrow                    = "throwing %s, which is not Throwable"
	msgPossiblyInvalidThrow            = "throwing %s, which might not be Throwable"
	msgInvalidUnaryOperand             = "unary %s on %s"
	msgInvalidComparison               = "%s compares %s with %s"
	msgNonNullableCoalesce             = "%s on the left side of ?? is always set and never null"
	msgAbsentCoalescedOffset           = "%s on the left side of ?? is never set"
	msgInvalidParamDefault             = "the default of $%s of %s is %s, which %s does not accept"
	msgInvalidPropertyDefault          = "the default of property $%s of %s is %s, which %s does not accept"
	msgUnresolvableTemplate            = "%s cannot infer its template type %s from the arguments"
	msgTemplateArgumentOutOfBound      = "type %s in %s is not within the bound %s of template type %s of %s"
	msgInvalidArrayOffset              = "array key %s has the invalid type %s"
	msgPossiblyInvalidArrayOffset      = "array key %s might have the invalid type %s"
	msgMissingRequiredAncestor         = "%s %s requires %s to %s %s, but it does not"
	msgDisallowedSubtype               = "%s is not allowed to be a subtype of sealed %s"
	msgUnusedPureResult                = "calling %s on its own has no effect: it is pure and its result is not used"
	msgDiscardedResult                 = "the result of %s is discarded, but it is marked #[\\NoDiscard]"
	msgUselessVoidCast                 = "%s allows discarding its result, so the (void) cast is not needed"
	msgInvalidNoDiscard                = "#[\\NoDiscard] cannot be used on %s, which returns nothing"
	msgTraitUnused                     = "trait %s is used by no analysed class, so its methods are not analysed"
	msgTooWideReturnType               = "%s never returns %s, so it can be removed from the return type"
	msgUnnecessaryNullsafe             = "?-> on %s is unnecessary: use -> instead"
	msgIncompleteTypeArguments         = "%s does not give all template types of %s: %s"
	msgDeadCatch                       = "%s is caught, but the try block never throws it"
	msgTooWideThrowsType               = "%s never throws %s, so it can be removed from the @throws tag"
	msgInvalidThrowsTag                = "@throws of %s is %s, which is not Throwable"
	msgAlreadyCaught                   = "%s is already caught by an earlier catch, so this one never runs"
	msgTemplateArgumentBelowLower      = "type %s in %s does not include the lower bound %s of template type %s of %s"
	msgCircularTypeAlias               = "type alias %s has a circular definition"
	msgImpossibleCoalesce              = "%s on the left side of ?? is always null or undefined"
	msgRedundantIsset                  = "%s in isset() is always set and never null"
	msgImpossibleIsset                 = "%s in isset() is never set"
	msgRedundantEmpty                  = "%s in empty() is always empty"
	msgImpossibleEmpty                 = "%s in empty() is never empty"
	msgInvalidInstanceOf               = "%s is %s, which instanceof cannot test against"
	msgUnknownVarTagVariable           = "@var names $%s, which this statement neither assigns nor can read"
	msgRequiredTemplateAfterOptional   = "template type %s of %s has no default but follows %s, which has one"
	msgMismatchingDocblockPropertyType = "@var of property %s is %s, which its native type %s does not allow"
	msgIncompatiblePropertyType        = "property %s is %s, which does not match the overridden %s"
	msgUnreadProperty                  = "private property %s::$%s is never read"
	msgInvalidDestructuring            = "destructuring %s, which might be no array"
	msgInvalidOffsetWrite              = "offset %s cannot be written to %s"
	msgInvalidOffsetValue              = "%s does not accept %s"
	msgInvalidAncestorType             = "%s in @%s is no generic class"
	msgInvalidRegex                    = "regex %s cannot be compiled: %s"
	msgChangedBehaviour                = "%s() %s since PHP %s"
	msgExponentialPattern              = "%s() tries exponentially many ways to match %s and fails on %s"
	msgUnwrittenProperty               = "private property %s::$%s is never written"
	msgExcessTypeArguments             = "%s gives %d type arguments, but %s takes %d"
	msgInvalidOffsetUnset              = "offset %s cannot be unset on %s"
	msgEmptyIterator                   = "foreach over %s, which is always empty"
	msgInvalidArrayUnpacking           = "unpacking %[2]s into an array, %[1]s"
	msgStringKeyUnpacking              = "unpacking %s into %s, which PHP %s is the first to allow with string keys"
	msgInvalidArgumentUnpacking        = "the arguments of %[1]s unpack %[3]s, %[2]s"
	msgExcessAliasTypeArguments        = "in a type alias, " + msgExcessTypeArguments
	msgAliasTypeArgumentOutOfBound     = "in a type alias, " + msgTemplateArgumentOutOfBound
	msgIncompleteAliasTypeArguments    = "in a type alias, " + msgIncompleteTypeArguments
	msgUnusedAssignment                = "value assigned to %s is never read"
	msgOverwrittenAssignment           = "value assigned to %s is overwritten before it is read"
	msgInvalidStepOperand              = "%s on %s"
	msgEmptyMagicConstant              = "%s is always empty here"
	msgUnusedExpression                = "the result of this expression is not used"
	msgInvalidEnumMember               = "enum %s cannot have %s"
	msgDuplicateEnumValue              = "%s repeats the value %s"
	msgInvalidAncestorKind             = "%s %s the %s %s"
	msgReadonlyMismatch                = "%s extends %s, but only one of them is readonly"
	msgDuplicateMember                 = "%s is declared more than once"
	msgIncompatiblePropertyOverride    = "%s overrides %s, %s"
	msgIncompatibleConstantOverride    = "%s overrides %s, %s"
	msgInvalidConstantValue            = "%s has the type %s, which does not accept its value %s"
	msgUnwritableProperty              = "property %s::$%s cannot be written"
	msgUnreadableProperty              = "property %s::$%s cannot be read"
	msgInvalidSetHookParameter         = "the set hook of %s takes %s, which does not cover the type %s of the property"
	msgTraitConstantAccess             = "constant %s::%s belongs to a trait and can only be read through a class using it"
	msgInvalidConstantName             = "%s names a class constant but is %s"
	msgInvalidAttributeTarget          = "#[%s] cannot be used on %s"
	msgRepeatedAttribute               = "#[%s] is repeated but is not repeatable"
	msgNotAnAttribute                  = "%s is used as an attribute but is not an attribute class"
	msgMissingArgument                 = "%s is called without its required parameter $%s"
	msgSkippedArgument                 = "%s has no known default for its skipped parameter $%s"
	msgDuplicateArgument               = "%s is given its parameter $%s twice"
	msgDisallowedNamedArgument         = "%s is given %s by name, which @no-named-arguments forbids"
	msgRequiredAfterOptional           = "required parameter $%s follows the optional $%s, which PHP %s deprecates"
	msgDeprecatedSyntax                = "%s is deprecated since PHP %s"
	msgMissingMagicSerialization       = "%s implements Serializable without %s(), which PHP 8.1 deprecates"
	msgIncompatibleTentativeReturn     = "%s returns %s, which the tentative return type %s does not cover"
	msgNonPublicMagicMethod            = "magic method %s::%s() must be public"
	msgFinalPrivateMethod              = "private method %s::%s() cannot be final: no class can override it"
	msgIgnoredArgument                 = "%s ignores its parameter $%s"
	msgInvalidClone                    = "cloning %s, which is %s and not an object"
	msgPipedReference                  = "|> cannot pass a value to $%s by reference"
	msgUnresolvableNativeType          = "%s has the type %s, which no value has"
	msgUnusedAssignmentFlow            = "value assigned to %s only flows into values that are never used"
	msgUnreadVariable                  = "variable %s is never read"
	msgRedundantAssignment             = "%s is assigned the value it already has"
	msgUnusedStep                      = "value of %s after the step is never read"
	msgOverwrittenStep                 = "value of %s after the step is overwritten before it is read"
	msgUnusedStepFlow                  = "value of %s after the step only flows into values that are never used"
	msgUnusedForeachValue              = "foreach value %s is never read"
	msgOverwrittenForeachValue         = "foreach value %s is overwritten before it is read"
	msgUnusedForeachValueFlow          = "foreach value %s only flows into values that are never used"
	msgUnusedForeachKey                = "foreach key %s is never read"
	msgOverwrittenForeachKey           = "foreach key %s is overwritten before it is read"
	msgUnusedForeachKeyFlow            = "foreach key %s only flows into values that are never used"
	msgUnusedCaughtFlow                = "caught %s only flows into values that are never used"
	msgUnusedArrayItem                 = "offset %s of the assigned array is never read"
	msgOverwrittenArrayItem            = "offset %s of the assigned array is overwritten before it is read"
	msgUnusedArrayItemFlow             = "offset %s of the assigned array only flows into values that are never used"
	msgForeachValueOverwrite           = "foreach value %s replaces a variable that is read after the loop"
	msgForeachKeyOverwrite             = "foreach key %s replaces a variable that is read after the loop"
	msgForOverwrite                    = "for loop replaces %s, which is read after the loop"
	msgIncompatibleOverride            = "%s::%s() %s, unlike the overridden method of %s"
	msgLessVisibleOverride             = "%s::%s() is %s, but the overridden method of %s is %s"
	msgAbstractCall                    = "%s::%s() is abstract and cannot be called"
	msgGenericEnum                     = "enum %s has a @template tag, but enums cannot be generic"
	msgSpecific                        = "%s"
	msgScopeBoundClosure               = "%s cannot be called through a closure: it works on the scope that calls it"
	msgMissingClosureParameterType     = "closure has parameter $%s with no type"
	msgMissingClosureReturnType        = "closure has no return type, and returns %s"
	msgMixedArrayOffset                = "the key used on %s has an unknown type"
	msgRiskyTruthyFalsyComparison      = "a condition of type %s is false for more than one kind of value"
	msgParameterNameMismatch           = "%s names a parameter $%s that the overridden method names $%s"
	msgInvalidReferenceAssignment      = "parameter &$%s of %s expects %s, %s given"
	msgTooWideReferenceType            = "%s never assigns %s to &$%s, so it can be removed from the parameter type"
	msgTooWidePropertyType             = "property %s::$%s is never assigned %s, so it can be removed from the property type"
	msgTooWideBool                     = "%s is never %s, so its type can be changed to %s"
	msgUnsupportedTemplateBound        = "template %s of %s is bound by %s, which cannot be a bound"
	msgReturnedValue                   = "the returned value"
)

type shape uint8

const (
	shapeName shape = iota
	shapeMember
	shapeCount
	shapeArgument
	shapeParameter
	shapeReturn
	shapeNameType
	shapeFormatted
	shapeSubjectName
	shapeSubjectNameType
	shapeNameTypes
	shapeType
)

type codeInfo struct {
	name   string
	psalm  string
	level  Level
	shape  shape
	format string
}

var codeTable = [MaxCodes]codeInfo{
	InvalidDocblock:                        {codeInvalidDocblock, psalmInvalidDocblock, 2, shapeName, msgSpecific},
	UndefinedVariable:                      {codeUndefinedVariable, psalmUndefinedVariable, 0, shapeName, msgUndefinedVariable},
	PossiblyUndefinedVariable:              {codePossiblyUndefinedVariable, psalmPossiblyUndefinedVariable, 1, shapeName, msgPossiblyUndefinedVariable},
	NonExistentClass:                       {codeNonExistentClass, psalmUndefinedClass, 0, shapeName, msgNonExistentClass},
	NonExistentFunction:                    {codeNonExistentFunction, psalmUndefinedFunction, 0, shapeName, msgNonExistentFunction},
	NonExistentMethod:                      {codeNonExistentMethod, psalmUndefinedMethod, 0, shapeMember, msgNonExistentMethod},
	NonExistentProperty:                    {codeNonExistentProperty, psalmUndefinedPropertyFetch, 2, shapeMember, msgNonExistentProperty},
	NonExistentClassConstant:               {codeNonExistentClassConstant, psalmUndefinedConstant, 0, shapeMember, msgNonExistentClassConstant},
	NonExistentConstant:                    {codeNonExistentConstant, psalmUndefinedConstant, 0, shapeName, msgNonExistentConstant},
	TooFewArguments:                        {codeTooFewArguments, psalmTooFewArguments, 0, shapeCount, msgTooFewArguments},
	TooManyArguments:                       {codeTooManyArguments, psalmTooManyArguments, 0, shapeCount, msgTooManyArguments},
	InvalidArgument:                        {codeInvalidArgument, psalmInvalidArgument, 5, shapeParameter, msgInvalidArgument},
	PossiblyInvalidArgument:                {codePossiblyInvalidArgument, psalmPossiblyInvalidArgument, 7, shapeParameter, msgInvalidArgument},
	InvalidReturnStatement:                 {codeInvalidReturnStatement, psalmInvalidReturnStatement, 3, shapeReturn, msgInvalidReturn},
	PossiblyInvalidReturnStatement:         {codePossiblyInvalidReturnStatement, psalmInvalidReturnStatement, 7, shapeReturn, msgInvalidReturn},
	NullMethodCall:                         {codeNullMethodCall, psalmNullReference, 2, shapeName, msgNullMethodCall},
	PossiblyNullMethodCall:                 {codePossiblyNullMethodCall, psalmPossiblyNullReference, 8, shapeNameType, msgPossiblyNullMethodCall},
	NullPropertyAccess:                     {codeNullPropertyAccess, psalmNullPropertyFetch, 2, shapeName, msgNullPropertyAccess},
	PossiblyNullPropertyAccess:             {codePossiblyNullPropertyAccess, psalmPossiblyNullPropertyFetch, 8, shapeNameType, msgPossiblyNullPropertyRead},
	InvalidMethodCall:                      {codeInvalidMethodCall, psalmInvalidMethodCall, 2, shapeNameType, msgInvalidMethodCall},
	InvalidPropertyAccess:                  {codeInvalidPropertyAccess, psalmInvalidPropertyFetch, 2, shapeNameType, msgInvalidPropertyAccess},
	UnusedPragma:                           {codeUnusedPragma, psalmUnusedPsalmSuppress, optional, shapeName, msgUnusedPragma},
	MissingReturnStatement:                 {codeMissingReturnStatement, psalmMissingReturnStatement, 0, shapeNameType, msgMissingReturn},
	UnreachableCode:                        {codeUnreachableCode, psalmUnreachableCode, 4, shapeName, msgUnreachableCode},
	RedundantCondition:                     {codeRedundantCondition, psalmRedundantCondition, 4, shapeName, msgRedundantCondition},
	ImpossibleCondition:                    {codeImpossibleCondition, psalmImpossibleCondition, 4, shapeName, msgImpossibleCondition},
	MatchNotExhaustive:                     {codeMatchNotExhaustive, psalmMatchNotExhaustive, 4, shapeNameType, msgMatchNotExhaustive},
	UnusedVariable:                         {codeUnusedVariable, psalmUnusedVariable, optional, shapeName, msgUnusedVariable},
	UnusedParameter:                        {codeUnusedParameter, psalmUnusedParameter, optional, shapeName, msgUnusedParameter},
	InaccessibleMethod:                     {codeInaccessibleMethod, psalmInaccessibleMethod, 0, shapeMember, msgInaccessibleMethod},
	InaccessibleProperty:                   {codeInaccessibleProperty, psalmInaccessibleProperty, 0, shapeMember, msgInaccessibleProperty},
	InaccessibleClassConstant:              {codeInaccessibleClassConstant, psalmInaccessibleClassConstant, 0, shapeMember, msgInaccessibleClassConstant},
	StaticCallToInstanceMethod:             {codeStaticCallToInstanceMethod, psalmStaticCallToInstanceMethod, 0, shapeMember, msgStaticCallToInstanceMethod},
	ReadonlyPropertyWrite:                  {codeReadonlyPropertyWrite, psalmReadonlyPropertyWrite, 3, shapeMember, msgReadonlyPropertyWrite},
	InvalidPropertyAssignmentValue:         {codeInvalidPropertyAssignmentValue, psalmInvalidPropertyAssignmentValue, 3, shapeArgument, msgInvalidPropertyAssignment},
	PossiblyInvalidPropertyAssignmentValue: {codePossiblyInvalidPropertyAssignmentValue, psalmPossiblyInvalidPropertyAssignmentValue, 7, shapeArgument, msgInvalidPropertyAssignment},
	AbstractInstantiation:                  {codeAbstractInstantiation, psalmAbstractInstantiation, 0, shapeName, msgAbstractInstantiation},
	InterfaceInstantiation:                 {codeInterfaceInstantiation, psalmInterfaceInstantiation, 0, shapeName, msgInterfaceInstantiation},
	EnumInstantiation:                      {codeEnumInstantiation, psalmEnumInstantiation, 0, shapeName, msgEnumInstantiation},
	UnimplementedAbstractMethod:            {codeUnimplementedAbstractMethod, psalmUnimplementedAbstractMethod, 0, shapeMember, msgUnimplementedAbstractMethod},
	IncompatibleParameterType:              {codeIncompatibleParameterType, psalmIncompatibleParameterType, 3, shapeArgument, msgIncompatibleParameterType},
	IncompatibleReturnType:                 {codeIncompatibleReturnType, psalmIncompatibleReturnType, 3, shapeReturn, msgIncompatibleReturnType},
	OverrideFinalMethod:                    {codeOverrideFinalMethod, psalmOverrideFinalMethod, 0, shapeMember, msgOverrideFinalMethod},
	ExtendFinalClass:                       {codeExtendFinalClass, psalmExtendFinalClass, 0, shapeName, msgExtendFinalClass},
	InvalidOverrideAttribute:               {codeInvalidOverrideAttribute, psalmInvalidOverrideAttribute, 0, shapeFormatted, msgInvalidOverrideAttribute},
	InvalidNamedArgument:                   {codeInvalidNamedArgument, psalmInvalidNamedArgument, 0, shapeMember, msgInvalidNamedArgument},
	UndefinedArrayIndex:                    {codeUndefinedArrayIndex, psalmUndefinedArrayIndex, 3, shapeNameType, msgUndefinedArrayIndex},
	PossiblyUndefinedArrayIndex:            {codePossiblyUndefinedArrayIndex, psalmPossiblyUndefinedArrayIndex, 7, shapeNameType, msgPossiblyUndefinedArrayIndex},
	InvalidArrayAccess:                     {codeInvalidArrayAccess, psalmInvalidArrayAccess, 3, shapeNameType, msgInvalidArrayAccess},
	InvalidOperand:                         {codeInvalidOperand, psalmInvalidOperand, 2, shapeReturn, msgInvalidOperand},
	ArrayToStringConversion:                {codeArrayToStringConversion, psalmArrayToStringConversion, 2, shapeNameType, msgArrayToStringConversion},
	ObjectToStringConversion:               {codeObjectToStringConversion, psalmObjectToStringConversion, 2, shapeNameType, msgObjectToStringConversion},
	DeprecatedUsage:                        {codeDeprecatedUsage, psalmDeprecatedUsage, optional, shapeName, msgDeprecatedUsage},
	InternalUsage:                          {codeInternalUsage, psalmInternalUsage, 2, shapeName, msgInternalUsage},
	MissingThrowsDocblock:                  {codeMissingThrowsDocblock, psalmMissingThrowsDocblock, optional, shapeNameType, msgMissingThrowsDocblock},
	ImpureFunctionCall:                     {codeImpureFunctionCall, psalmImpureFunctionCall, 2, shapeName, msgImpureFunctionCall},
	InvalidYield:                           {codeInvalidYield, psalmInvalidYield, 3, shapeReturn, msgInvalidYield},
	MismatchingDocblockParamType:           {codeMismatchingDocblockParamType, psalmMismatchingDocblockParamType, 2, shapeArgument, msgMismatchingDocblockParamType},
	MismatchingDocblockReturnType:          {codeMismatchingDocblockReturnType, psalmMismatchingDocblockReturnType, 2, shapeReturn, msgMismatchingDocblockReturnType},
	InvalidEnumCaseValue:                   {codeInvalidEnumCaseValue, psalmInvalidEnumCaseValue, 0, shapeNameType, msgInvalidEnumCaseValue},
	MissingTemplateParameter:               {codeMissingTemplateParameter, psalmMissingTemplateParameter, 6, shapeName, msgMissingTemplateParameter},
	MissingTypeArguments:                   {codeMissingTypeArguments, psalmMissingTypeArguments, 6, shapeSubjectNameType, msgMissingTypeArguments},
	MissingIterableValueType:               {codeMissingIterableValueType, psalmMissingIterableValueType, 6, shapeSubjectNameType, msgMissingIterableValueType},
	MissingParameterType:                   {codeMissingParameterType, psalmMissingParameterType, 6, shapeSubjectName, msgMissingParameterType},
	MissingReturnType:                      {codeMissingReturnType, psalmMissingReturnType, 6, shapeName, msgMissingReturnType},
	MissingPropertyType:                    {codeMissingPropertyType, psalmMissingPropertyType, 6, shapeName, msgMissingPropertyType},
	UnsafeNewStatic:                        {codeUnsafeNewStatic, psalmUnsafeNewStatic, 0, shapeName, msgUnsafeNewStatic},
	TemplateVarianceViolation:              {codeTemplateVarianceViolation, psalmTemplateVarianceViolation, 2, shapeFormatted, msgTemplateVarianceViolation},
	VoidResultUsed:                         {codeVoidResultUsed, psalmVoidResultUsed, 0, shapeName, msgVoidResultUsed},
	VoidReturnValue:                        {codeVoidReturnValue, psalmVoidReturnValue, 3, shapeReturn, msgVoidReturnValue},
	EmptyReturn:                            {codeEmptyReturn, psalmEmptyReturn, 3, shapeNameType, msgEmptyReturn},
	NeverReturnStatement:                   {codeNeverReturnStatement, psalmNeverReturnStatement, 0, shapeName, msgNeverReturnStatement},
	UnknownParamTag:                        {codeUnknownParamTag, psalmUnknownParamTag, 2, shapeFormatted, msgSpecific},
	InvalidIterator:                        {codeInvalidIterator, psalmInvalidIterator, 3, shapeType, msgInvalidIterator},
	PossiblyInvalidIterator:                {codePossiblyInvalidIterator, psalmPossiblyInvalidIterator, 7, shapeType, msgPossiblyInvalidIterator},
	InvalidFunctionCall:                    {codeInvalidFunctionCall, psalmInvalidFunctionCall, 2, shapeType, msgInvalidFunctionCall},
	PossiblyInvalidFunctionCall:            {codePossiblyInvalidFunctionCall, psalmPossiblyInvalidFunctionCall, 7, shapeType, msgPossiblyInvalidFunctionCall},
	InvalidThrow:                           {codeInvalidThrow, psalmInvalidThrow, 3, shapeType, msgInvalidThrow},
	PossiblyInvalidThrow:                   {codePossiblyInvalidThrow, psalmPossiblyInvalidThrow, 7, shapeType, msgPossiblyInvalidThrow},
	InvalidUnaryOperand:                    {codeInvalidUnaryOperand, psalmInvalidUnaryOperand, 2, shapeNameType, msgInvalidUnaryOperand},
	InvalidComparison:                      {codeInvalidComparison, psalmInvalidComparison, 2, shapeReturn, msgInvalidComparison},
	NonNullableCoalesce:                    {codeNonNullableCoalesce, psalmNonNullableCoalesce, 1, shapeName, msgNonNullableCoalesce},
	AbsentCoalescedOffset:                  {codeAbsentCoalescedOffset, psalmAbsentCoalescedOffset, 1, shapeName, msgAbsentCoalescedOffset},
	InvalidParamDefault:                    {codeInvalidParamDefault, psalmInvalidParamDefault, 2, shapeArgument, msgInvalidParamDefault},
	InvalidPropertyDefault:                 {codeInvalidPropertyDefault, psalmInvalidPropertyDefault, 3, shapeArgument, msgInvalidPropertyDefault},
	UnresolvableTemplate:                   {codeUnresolvableTemplate, psalmUnresolvableTemplate, 6, shapeSubjectName, msgUnresolvableTemplate},
	TemplateArgumentOutOfBound:             {codeTemplateArgumentOutOfBound, psalmTemplateArgumentOutOfBound, 2, shapeFormatted, msgTemplateArgumentOutOfBound},
	InvalidArrayOffset:                     {codeInvalidArrayOffset, psalmInvalidArrayOffset, 3, shapeNameType, msgInvalidArrayOffset},
	PossiblyInvalidArrayOffset:             {codePossiblyInvalidArrayOffset, psalmPossiblyInvalidArrayOffset, 7, shapeNameType, msgPossiblyInvalidArrayOffset},
	MissingRequiredAncestor:                {codeMissingRequiredAncestor, psalmMissingRequiredAncestor, 2, shapeFormatted, msgMissingRequiredAncestor},
	DisallowedSubtype:                      {codeDisallowedSubtype, psalmDisallowedSubtype, 0, shapeFormatted, msgDisallowedSubtype},
	UnusedPureResult:                       {codeUnusedPureResult, psalmUnusedPureResult, 4, shapeName, msgUnusedPureResult},
	DiscardedResult:                        {codeDiscardedResult, psalmDiscardedResult, 0, shapeName, msgDiscardedResult},
	UselessVoidCast:                        {codeUselessVoidCast, psalmUselessVoidCast, 0, shapeName, msgUselessVoidCast},
	InvalidNoDiscard:                       {codeInvalidNoDiscard, psalmInvalidNoDiscard, 0, shapeName, msgInvalidNoDiscard},
	TraitUnused:                            {codeTraitUnused, psalmTraitUnused, 4, shapeName, msgTraitUnused},
	TooWideReturnType:                      {codeTooWideReturnType, psalmTooWideReturnType, 4, shapeFormatted, msgTooWideReturnType},
	UnnecessaryNullsafe:                    {codeUnnecessaryNullsafe, psalmUnnecessaryNullsafe, 4, shapeName, msgUnnecessaryNullsafe},
	IncompleteTypeArguments:                {codeIncompleteTypeArguments, psalmIncompleteTypeArguments, 2, shapeFormatted, msgIncompleteTypeArguments},
	DeadCatch:                              {codeDeadCatch, psalmDeadCatch, 4, shapeName, msgDeadCatch},
	TooWideThrowsType:                      {codeTooWideThrowsType, psalmTooWideThrowsType, 4, shapeFormatted, msgTooWideThrowsType},
	InvalidThrowsTag:                       {codeInvalidThrowsTag, psalmInvalidThrowsTag, 2, shapeNameType, msgInvalidThrowsTag},
	TemplateArgumentBelowLowerBound:        {codeTemplateArgumentBelowLowerBound, psalmTemplateArgumentOutOfBound, 2, shapeFormatted, msgTemplateArgumentBelowLower},
	AlreadyCaught:                          {codeAlreadyCaught, psalmAlreadyCaught, 4, shapeName, msgAlreadyCaught},
	CircularTypeAlias:                      {codeCircularTypeAlias, psalmCircularTypeAlias, 0, shapeName, msgCircularTypeAlias},
	MixedMethodCall:                        {codeMixedMethodCall, psalmMixedMethodCall, mixedLevel, shapeNameType, msgInvalidMethodCall},
	MixedPropertyAccess:                    {codeMixedPropertyAccess, psalmMixedPropertyFetch, mixedLevel, shapeNameType, msgInvalidPropertyAccess},
	MixedArrayAccess:                       {codeMixedArrayAccess, psalmMixedArrayAccess, mixedLevel, shapeNameType, msgInvalidArrayAccess},
	MixedIterator:                          {codeMixedIterator, psalmMixedIterator, mixedLevel, shapeType, msgInvalidIterator},
	MixedConversion:                        {codeMixedConversion, psalmMixedConversion, mixedLevel, shapeNameType, msgMixedConversion},
	InvalidClassConstantFetch:              {codeInvalidClassConstantFetch, psalmClassConstantFetch, 2, shapeNameType, msgInvalidConstantFetch},
	PossiblyNullClassConstantFetch:         {codePossiblyNullClassConstantFetch, psalmClassConstantFetch, 8, shapeNameType, msgPossiblyNullConstantFetch},
	MixedClassConstantFetch:                {codeMixedClassConstantFetch, psalmClassConstantFetch, mixedLevel, shapeNameType, msgInvalidConstantFetch},
	MismatchingDocblockVarType:             {codeMismatchingDocblockVarType, psalmMismatchingDocblockVarType, 2, shapeNameTypes, msgMismatchingDocblockVarType},
	ThrowsVoidViolated:                     {codeThrowsVoidViolated, psalmThrowsVoidViolated, 3, shapeNameType, msgThrowsVoidViolated},
	GetHookNoRead:                          {codeGetHookNoRead, psalmGetHookNoRead, 3, shapeMember, msgGetHookNoRead},
	PossiblyInvalidMethodCall:              {codePossiblyInvalidMethodCall, psalmPossiblyInvalidMethodCall, 7, shapeNameType, msgPossiblyInvalidMethodCall},
	PossiblyInvalidPropertyAccess:          {codePossiblyInvalidPropertyAccess, psalmPossiblyInvalidPropertyFetch, 7, shapeNameType, msgPossiblyInvalidPropertyAccess},
	UncastableArrayValues:                  {codeUncastableArrayValues, psalmUncastableArrayValues, 5, shapeFormatted, msgUncastableArrayValues},
	ImplicitlyNullableParameter:            {codeImplicitlyNullableParameter, psalmImplicitlyNullableParameter, 0, shapeName, msgImplicitlyNullableParameter},
	NonExistentMagicMethod:                 {codeNonExistentMagicMethod, psalmNonExistentMagicMethod, 1, shapeMember, msgNonExistentMethod},
	ArrayValuesOfEmpty:                     {codeArrayValuesOfEmpty, psalmArrayValuesOfEmpty, 5, shapeFormatted, msgArrayValuesOfEmpty},
	ArrayValuesOfList:                      {codeArrayValuesOfList, psalmArrayValuesOfList, 5, shapeFormatted, msgArrayValuesOfList},
	ImpossibleCoalesce:                     {codeImpossibleCoalesce, psalmImpossibleCoalesce, 1, shapeName, msgImpossibleCoalesce},
	RedundantIsset:                         {codeRedundantIsset, psalmRedundantIsset, 4, shapeName, msgRedundantIsset},
	ImpossibleIsset:                        {codeImpossibleIsset, psalmImpossibleIsset, 4, shapeName, msgImpossibleIsset},
	RedundantEmpty:                         {codeRedundantEmpty, psalmRedundantEmpty, 4, shapeName, msgRedundantEmpty},
	ImpossibleEmpty:                        {codeImpossibleEmpty, psalmImpossibleEmpty, 4, shapeName, msgImpossibleEmpty},
	InvalidInstanceOf:                      {codeInvalidInstanceOf, psalmInvalidInstanceOf, 4, shapeNameType, msgInvalidInstanceOf},
	UnknownVarTagVariable:                  {codeUnknownVarTagVariable, psalmUnknownVarTagVariable, 2, shapeName, msgUnknownVarTagVariable},
	RequiredTemplateAfterOptional:          {codeRequiredTemplateAfterOptional, psalmRequiredTemplateAfterOptional, 2, shapeFormatted, msgRequiredTemplateAfterOptional},
	MismatchingDocblockPropertyType:        {codeMismatchingDocblockPropertyType, psalmMismatchingDocblockPropertyType, 2, shapeReturn, msgMismatchingDocblockPropertyType},
	IncompatiblePropertyType:               {codeIncompatiblePropertyType, psalmIncompatiblePropertyType, 3, shapeReturn, msgIncompatiblePropertyType},
	UnreadProperty:                         {codeUnreadProperty, psalmUnreadProperty, 4, shapeMember, msgUnreadProperty},
	InvalidDestructuring:                   {codeInvalidDestructuring, psalmInvalidDestructuring, 3, shapeType, msgInvalidDestructuring},
	InvalidOffsetWrite:                     {codeInvalidOffsetWrite, psalmInvalidOffsetWrite, 3, shapeNameType, msgInvalidOffsetWrite},
	InvalidOffsetValue:                     {codeInvalidOffsetValue, psalmInvalidOffsetValue, 3, shapeNameType, msgInvalidOffsetValue},
	InvalidAncestorType:                    {codeInvalidAncestorType, psalmInvalidAncestorType, 2, shapeFormatted, msgInvalidAncestorType},
	InvalidRegex:                           {codeInvalidRegex, psalmInvalidRegex, 0, shapeFormatted, msgInvalidRegex},
	UnwrittenProperty:                      {codeUnwrittenProperty, psalmUnwrittenProperty, 4, shapeMember, msgUnwrittenProperty},
	ExcessTypeArguments:                    {codeExcessTypeArguments, psalmExcessTypeArguments, 2, shapeFormatted, msgExcessTypeArguments},
	InvalidOffsetUnset:                     {codeInvalidOffsetUnset, psalmInvalidOffsetUnset, 0, shapeNameType, msgInvalidOffsetUnset},
	EmptyIterator:                          {codeEmptyIterator, psalmEmptyIterator, 4, shapeType, msgEmptyIterator},
	InvalidArrayUnpacking:                  {codeInvalidArrayUnpacking, psalmInvalidArrayUnpacking, 3, shapeNameType, msgInvalidArrayUnpacking},
	StringKeyUnpacking:                     {codeStringKeyUnpacking, psalmInvalidArrayUnpacking, 3, shapeFormatted, msgStringKeyUnpacking},
	InvalidArgumentUnpacking:               {codeInvalidArgumentUnpacking, psalmInvalidArgumentUnpacking, 5, shapeSubjectNameType, msgInvalidArgumentUnpacking},
	ExcessAliasTypeArguments:               {codeExcessAliasTypeArguments, psalmExcessAliasTypeArguments, 0, shapeFormatted, msgExcessAliasTypeArguments},
	AliasTypeArgumentOutOfBound:            {codeAliasTypeArgumentOutOfBound, psalmAliasTypeArgumentOutOfBound, 0, shapeFormatted, msgAliasTypeArgumentOutOfBound},
	IncompleteAliasTypeArguments:           {codeIncompleteAliasTypeArguments, psalmIncompleteAliasTypeArguments, 0, shapeFormatted, msgIncompleteAliasTypeArguments},
	UnresolvableArgument:                   {codeUnresolvableArgument, psalmUnresolvableArgument, 5, shapeParameter, msgUnresolvableArgument},
	UnusedAssignment:                       {codeUnusedAssignment, psalmUnusedAssignment, 4, shapeName, msgUnusedAssignment},
	OverwrittenAssignment:                  {codeOverwrittenAssignment, psalmOverwrittenAssignment, 4, shapeName, msgOverwrittenAssignment},
	InvalidStepOperand:                     {codeInvalidStepOperand, psalmInvalidStepOperand, 0, shapeNameType, msgInvalidStepOperand},
	EmptyMagicConstant:                     {codeEmptyMagicConstant, psalmEmptyMagicConstant, 0, shapeName, msgEmptyMagicConstant},
	UnusedExpression:                       {codeUnusedExpression, psalmUnusedExpression, 4, shapeFormatted, msgUnusedExpression},
	InvalidEnumMember:                      {codeInvalidEnumMember, psalmInvalidEnumMethod, 0, shapeFormatted, msgInvalidEnumMember},
	DuplicateEnumValue:                     {codeDuplicateEnumValue, psalmDuplicateEnumCaseValue, 0, shapeNameType, msgDuplicateEnumValue},
	InvalidAncestorKind:                    {codeInvalidAncestorKind, psalmDisallowedSubtype, 0, shapeFormatted, msgInvalidAncestorKind},
	ReadonlyMismatch:                       {codeReadonlyMismatch, psalmDisallowedSubtype, 0, shapeFormatted, msgReadonlyMismatch},
	DuplicateMember:                        {codeDuplicateMember, psalmDuplicateMethod, 0, shapeFormatted, msgDuplicateMember},
	IncompatiblePropertyOverride:           {codeIncompatiblePropertyOverride, psalmNonInvariantPropertyType, 0, shapeFormatted, msgIncompatiblePropertyOverride},
	IncompatibleConstantOverride:           {codeIncompatibleConstantOverride, psalmLessSpecificClassConstantType, 0, shapeFormatted, msgIncompatibleConstantOverride},
	InvalidConstantValue:                   {codeInvalidConstantValue, psalmInvalidConstantAssignmentValue, 2, shapeNameTypes, msgInvalidConstantValue},
	UnwritableProperty:                     {codeUnwritableProperty, psalmInvalidPropertyAssignment, 0, shapeMember, msgUnwritableProperty},
	UnreadableProperty:                     {codeUnreadableProperty, psalmInvalidPropertyFetch, 0, shapeMember, msgUnreadableProperty},
	InvalidSetHookParameter:                {codeInvalidSetHookParameter, psalmInvalidPropertyDefault, 0, shapeNameTypes, msgInvalidSetHookParameter},
	TraitConstantAccess:                    {codeTraitConstantAccess, psalmConstantDeclarationInTrait, 0, shapeMember, msgTraitConstantAccess},
	InvalidConstantName:                    {codeInvalidConstantName, psalmInvalidClassConstantType, 0, shapeFormatted, msgSpecific},
	InvalidAttributeTarget:                 {codeInvalidAttributeTarget, psalmInvalidNoDiscard, 0, shapeFormatted, msgInvalidAttributeTarget},
	RepeatedAttribute:                      {codeRepeatedAttribute, psalmInvalidNoDiscard, 0, shapeName, msgRepeatedAttribute},
	NotAnAttribute:                         {codeNotAnAttribute, psalmInvalidNoDiscard, 0, shapeName, msgNotAnAttribute},
	MissingArgument:                        {codeMissingArgument, psalmTooFewArguments, 0, shapeSubjectName, msgMissingArgument},
	SkippedArgument:                        {codeSkippedArgument, psalmTooFewArguments, 0, shapeSubjectName, msgSkippedArgument},
	DuplicateArgument:                      {codeDuplicateArgument, psalmInvalidNamedArgument, 0, shapeSubjectName, msgDuplicateArgument},
	DisallowedNamedArgument:                {codeDisallowedNamedArgument, psalmNamedArgumentNotAllowed, 0, shapeSubjectName, msgDisallowedNamedArgument},
	RequiredAfterOptional:                  {codeRequiredAfterOptional, psalmDeprecatedSyntax, 0, shapeFormatted, msgRequiredAfterOptional},
	LaterDeprecated:                        {codeLaterDeprecated, psalmDeprecatedUsage, psalmRules, shapeFormatted, msgDeprecatedSyntax},
	DeprecatedSyntax:                       {codeDeprecatedSyntax, psalmDeprecatedSyntax, 0, shapeFormatted, msgDeprecatedSyntax},
	MissingMagicSerialization:              {codeMissingMagicSerialization, psalmDeprecatedInterface, 0, shapeMember, msgMissingMagicSerialization},
	IncompatibleTentativeReturn:            {codeIncompatibleTentativeReturn, psalmMethodSignatureMustProvideReturnType, 0, shapeFormatted, msgIncompatibleTentativeReturn},
	FinalPrivateMethod:                     {codeFinalPrivateMethod, psalmPrivateFinalMethod, 0, shapeMember, msgFinalPrivateMethod},
	IgnoredArgument:                        {codeIgnoredArgument, psalmTooManyArguments, 0, shapeFormatted, msgIgnoredArgument},
	InvalidClone:                           {codeInvalidClone, psalmInvalidClone, 3, shapeNameType, msgInvalidClone},
	PipedReference:                         {codePipedReference, psalmInvalidPassByReference, 0, shapeName, msgPipedReference},
	UnresolvableNativeType:                 {codeUnresolvableNativeType, psalmReservedWord, 0, shapeFormatted, msgUnresolvableNativeType},
	UnusedAssignmentFlow:                   {codeUnusedAssignmentFlow, psalmUnusedAssignmentFlow, 4, shapeName, msgUnusedAssignmentFlow},
	UnreadVariable:                         {codeUnreadVariable, psalmUnreadVariable, 4, shapeName, msgUnreadVariable},
	RedundantAssignment:                    {codeRedundantAssignment, psalmRedundantAssignment, 4, shapeName, msgRedundantAssignment},
	UnusedStep:                             {codeUnusedStep, psalmUnusedStep, 4, shapeName, msgUnusedStep},
	OverwrittenStep:                        {codeOverwrittenStep, psalmOverwrittenStep, 4, shapeName, msgOverwrittenStep},
	UnusedStepFlow:                         {codeUnusedStepFlow, psalmUnusedStepFlow, 4, shapeName, msgUnusedStepFlow},
	UnusedForeachValue:                     {codeUnusedForeachValue, psalmUnusedForeachValue, 4, shapeName, msgUnusedForeachValue},
	OverwrittenForeachValue:                {codeOverwrittenForeachValue, psalmOverwrittenForeachValue, 4, shapeName, msgOverwrittenForeachValue},
	UnusedForeachValueFlow:                 {codeUnusedForeachValueFlow, psalmUnusedForeachValueFlow, 4, shapeName, msgUnusedForeachValueFlow},
	UnusedForeachKey:                       {codeUnusedForeachKey, psalmUnusedForeachKey, 4, shapeName, msgUnusedForeachKey},
	OverwrittenForeachKey:                  {codeOverwrittenForeachKey, psalmOverwrittenForeachKey, 4, shapeName, msgOverwrittenForeachKey},
	UnusedForeachKeyFlow:                   {codeUnusedForeachKeyFlow, psalmUnusedForeachKeyFlow, 4, shapeName, msgUnusedForeachKeyFlow},
	UnusedCaughtFlow:                       {codeUnusedCaughtFlow, psalmUnusedCaughtFlow, 4, shapeName, msgUnusedCaughtFlow},
	UnusedArrayItem:                        {codeUnusedArrayItem, psalmUnusedArrayItem, 4, shapeName, msgUnusedArrayItem},
	OverwrittenArrayItem:                   {codeOverwrittenArrayItem, psalmOverwrittenArrayItem, 4, shapeName, msgOverwrittenArrayItem},
	UnusedArrayItemFlow:                    {codeUnusedArrayItemFlow, psalmUnusedArrayItemFlow, 4, shapeName, msgUnusedArrayItemFlow},
	ForeachValueOverwrite:                  {codeForeachValueOverwrite, psalmForeachValueOverwrite, 0, shapeName, msgForeachValueOverwrite},
	ForeachKeyOverwrite:                    {codeForeachKeyOverwrite, psalmForeachKeyOverwrite, 0, shapeName, msgForeachKeyOverwrite},
	ForOverwrite:                           {codeForOverwrite, psalmForOverwrite, 0, shapeName, msgForOverwrite},
	IncompatibleOverride:                   {codeIncompatibleOverride, psalmIncompatibleOverride, 0, shapeFormatted, msgIncompatibleOverride},
	LessVisibleOverride:                    {codeLessVisibleOverride, psalmLessVisibleOverride, 0, shapeFormatted, msgLessVisibleOverride},
	DuplicateDeclaration:                   {codeDuplicateDeclaration, psalmDuplicateDeclaration, 0, shapeFormatted, msgSpecific},
	InvalidPropertyDeclaration:             {codeInvalidPropertyDeclaration, psalmInvalidPropertyDeclaration, 0, shapeFormatted, msgSpecific},
	InvalidConstructorDeclaration:          {codeInvalidConstructorDeclaration, psalmInvalidConstructorDeclaration, 0, shapeFormatted, msgSpecific},
	IncorrectNameCase:                      {codeIncorrectNameCase, psalmIncorrectNameCase, strictRules, shapeFormatted, msgSpecific},
	IncorrectClassCase:                     {codeIncorrectClassCase, psalmIncorrectClassCase, 2, shapeFormatted, msgSpecific},
	IncompatibleConstantType:               {codeIncompatibleConstantType, psalmIncompatibleConstantType, 3, shapeFormatted, msgSpecific},
	MismatchingDocblockConstantType:        {codeMismatchingDocblockConstantType, psalmMismatchingDocblockConstantType, 2, shapeFormatted, msgSpecific},
	InvalidVariableName:                    {codeInvalidVariableName, psalmInvalidVariableName, 0, shapeFormatted, msgSpecific},
	InvalidAssignmentTarget:                {codeInvalidAssignmentTarget, psalmInvalidAssignmentTarget, 0, shapeFormatted, msgSpecific},
	InvalidJump:                            {codeInvalidJump, psalmInvalidJump, 0, shapeFormatted, msgSpecific},
	UnusedLabel:                            {codeUnusedLabel, psalmUnusedLabel, optional, shapeFormatted, msgSpecific},
	OutsideClassScope:                      {codeOutsideClassScope, psalmOutsideClassScope, 0, shapeFormatted, msgSpecific},
	NestedFunction:                         {codeNestedFunction, psalmNestedFunction, 0, shapeFormatted, msgSpecific},
	InvalidDeclare:                         {codeInvalidDeclare, psalmInvalidDeclare, 0, shapeFormatted, msgSpecific},
	InvalidUnset:                           {codeInvalidUnset, psalmInvalidUnset, 0, shapeFormatted, msgSpecific},
	UnsafeStaticAccess:                     {codeUnsafeStaticAccess, psalmUnsafeStaticAccess, 2, shapeFormatted, msgSpecific},
	StaticAccessMismatch:                   {codeStaticAccessMismatch, psalmStaticAccessMismatch, 2, shapeFormatted, msgSpecific},
	InvalidTraitUse:                        {codeInvalidTraitUse, psalmInvalidTraitUse, 0, shapeFormatted, msgSpecific},
	InvalidCatch:                           {codeInvalidCatch, psalmInvalidCatch, 0, shapeFormatted, msgSpecific},
	LooseComparison:                        {codeLooseComparison, psalmLooseComparison, strictRules, shapeFormatted, msgSpecific},
	NonBooleanCondition:                    {codeNonBooleanCondition, psalmNonBooleanCondition, strictRules, shapeFormatted, msgSpecific},
	DynamicNameAccess:                      {codeDynamicNameAccess, psalmDynamicNameAccess, strictRules, shapeFormatted, msgSpecific},
	DisallowedConstruct:                    {codeDisallowedConstruct, psalmDisallowedConstruct, strictRules, shapeFormatted, msgSpecific},
	UselessCast:                            {codeUselessCast, psalmUselessCast, strictRules, shapeFormatted, msgSpecific},
	NonNumericOperand:                      {codeNonNumericOperand, psalmNonNumericOperand, strictRules, shapeFormatted, msgSpecific},
	DynamicStaticMethodCall:                {codeDynamicStaticMethodCall, psalmDynamicStaticMethodCall, strictRules, shapeFormatted, msgSpecific},
	ClosureUsesThis:                        {codeClosureUsesThis, psalmClosureUsesThis, strictRules, shapeFormatted, msgSpecific},
	ExplicitConstructorCall:                {codeExplicitConstructorCall, psalmExplicitConstructorCall, strictRules, shapeFormatted, msgSpecific},
	MissingParentConstructorCall:           {codeMissingParentConstructorCall, psalmMissingParentConstructorCall, strictRules, shapeFormatted, msgSpecific},
	LooseFunctionCall:                      {codeLooseFunctionCall, psalmLooseFunctionCall, strictRules, shapeFormatted, msgSpecific},
	ImplicitArrayCreation:                  {codeImplicitArrayCreation, psalmImplicitArrayCreation, strictRules, shapeFormatted, msgSpecific},
	SwitchTypeMismatch:                     {codeSwitchTypeMismatch, psalmSwitchTypeMismatch, strictRules, shapeFormatted, msgSpecific},
	DuplicateArrayKey:                      {codeDuplicateArrayKey, psalmDuplicateArrayKey, 0, shapeFormatted, msgSpecific},
	OverwrittenExitPoint:                   {codeOverwrittenExitPoint, psalmOverwrittenExitPoint, 4, shapeFormatted, msgSpecific},
	UnusedMethod:                           {codeUnusedMethod, psalmUnusedMethod, 4, shapeFormatted, msgSpecific},
	UnusedClassConstant:                    {codeUnusedClassConstant, psalmUnusedClassConstant, 4, shapeFormatted, msgSpecific},
	RedundantFunctionCall:                  {codeRedundantFunctionCall, psalmRedundantFunctionCall, 5, shapeFormatted, msgSpecific},
	UselessReturnValue:                     {codeUselessReturnValue, psalmUselessReturnValue, 4, shapeFormatted, msgSpecific},
	InvalidPassByReference:                 {codeInvalidPassByReference, psalmInvalidPassByReference, 5, shapeFormatted, msgSpecific},
	MisplacedYield:                         {codeMisplacedYield, psalmMisplacedYield, 3, shapeFormatted, msgSpecific},
	UninitializedReadonlyProperty:          {codeUninitializedReadonlyProperty, psalmUninitializedReadonlyProperty, 0, shapeFormatted, msgSpecific},
	InvalidInstantiation:                   {codeInvalidInstantiation, psalmInvalidInstantiation, 0, shapeFormatted, msgSpecific},
	GenericEnum:                            {codeGenericEnum, psalmGenericEnum, 2, shapeName, msgGenericEnum},
	ReadonlyDocWrite:                       {codeReadonlyDocWrite, psalmReadonlyDocWrite, 3, shapeMember, msgReadonlyPropertyWrite},
	InvalidDocblockTag:                     {codeInvalidDocblockTag, psalmInvalidDocblockTag, 2, shapeFormatted, msgSpecific},
	InvalidTemplateDeclaration:             {codeInvalidTemplateDeclaration, psalmInvalidTemplateDeclaration, 2, shapeFormatted, msgSpecific},
	UndeterminedTemplate:                   {codeUndeterminedTemplate, psalmUndeterminedTemplate, 0, shapeFormatted, msgSpecific},
	VoidExpressionUsed:                     {codeVoidExpressionUsed, psalmVoidExpressionUsed, 3, shapeName, msgVoidResultUsed},
	MismatchedPlaceholders:                 {codeMismatchedPlaceholders, psalmMismatchedPlaceholders, 0, shapeFormatted, msgSpecific},
	AbstractMethodCall:                     {codeAbstractMethodCall, psalmAbstractMethodCall, 0, shapeFormatted, msgSpecific},
	NonExistentMagicProperty:               {codeNonExistentMagicProperty, psalmNonExistentMagicProperty, 1, shapeMember, msgNonExistentProperty},
	MissingClosureParameterType:            {codeMissingClosureParameterType, psalmMissingClosureParameterType, psalmRules, shapeName, msgMissingClosureParameterType},
	MissingClosureReturnType:               {codeMissingClosureReturnType, psalmMissingClosureReturnType, psalmRules, shapeName, msgMissingClosureReturnType},
	MixedArrayOffset:                       {codeMixedArrayOffset, psalmMixedArrayOffset, psalmRules, shapeName, msgMixedArrayOffset},
	RiskyTruthyFalsyComparison:             {codeRiskyTruthyFalsyComparison, psalmRiskyTruthyFalsyComparison, psalmRules, shapeName, msgRiskyTruthyFalsyComparison},
	ParameterNameMismatch:                  {codeParameterNameMismatch, psalmParameterNameMismatch, psalmRules, shapeFormatted, msgParameterNameMismatch},
	ImpureOutput:                           {codeImpureOutput, psalmImpureOutput, 2, shapeFormatted, msgSpecific},
	ImpureExecution:                        {codeImpureExecution, psalmImpureExecution, 2, shapeFormatted, msgSpecific},
	ImpureStateAccess:                      {codeImpureStateAccess, psalmImpureStateAccess, 2, shapeFormatted, msgSpecific},
	ImpurePropertyWrite:                    {codeImpurePropertyWrite, psalmImpurePropertyWrite, 2, shapeFormatted, msgSpecific},
	ImpureGenerator:                        {codeImpureGenerator, psalmImpureGenerator, 2, shapeFormatted, msgSpecific},
	InvalidPurityTag:                       {codeInvalidPurityTag, psalmInvalidPurityTag, 2, shapeFormatted, msgSpecific},
	ImpureWithoutEffects:                   {codeImpureWithoutEffects, psalmImpureWithoutEffects, 2, shapeFormatted, msgSpecific},
	VoidWithoutEffects:                     {codeVoidWithoutEffects, psalmVoidWithoutEffects, 2, shapeFormatted, msgSpecific},
	ImpureOverride:                         {codeImpureOverride, psalmImpureOverride, 0, shapeFormatted, msgSpecific},
	ContinueTargetingSwitch:                {codeContinueTargetingSwitch, psalmContinueTargetingSwitch, psalmRules, shapeFormatted, msgSpecific},
	HiddenGeneratorReturn:                  {codeHiddenGeneratorReturn, psalmHiddenGeneratorReturn, psalmRules, shapeFormatted, msgSpecific},
	InvalidGlobal:                          {codeInvalidGlobal, psalmInvalidGlobal, psalmRules, shapeFormatted, msgSpecific},
	NonVariableReferenceReturn:             {codeNonVariableReferenceReturn, psalmNonVariableReferenceReturn, psalmRules, shapeFormatted, msgSpecific},
	InvalidTraversableImplementation:       {codeInvalidTraversableImplementation, psalmInvalidTraversableImplementation, 0, shapeFormatted, msgSpecific},
	AmbiguousConstantInheritance:           {codeAmbiguousConstantInheritance, psalmAmbiguousConstantInheritance, 0, shapeFormatted, msgSpecific},
	NoEnumProperties:                       {codeNoEnumProperties, psalmNoEnumProperties, psalmRules, shapeFormatted, msgSpecific},
	RiskyCast:                              {codeRiskyCast, psalmRiskyCast, psalmRules, shapeFormatted, msgSpecific},
	ImplicitFloatToIntCast:                 {codeImplicitFloatToIntCast, psalmImplicitFloatToIntCast, psalmRules, shapeFormatted, msgSpecific},
	InvalidLiteralArgument:                 {codeInvalidLiteralArgument, psalmInvalidLiteralArgument, psalmRules, shapeFormatted, msgSpecific},
	MixedStringOffsetAssignment:            {codeMixedStringOffsetAssignment, psalmMixedStringOffsetAssignment, psalmRules, shapeFormatted, msgSpecific},
	UnsafeGenericInstantiation:             {codeUnsafeGenericInstantiation, psalmUnsafeGenericInstantiation, psalmRules, shapeFormatted, msgSpecific},
	UnsafeDynamicInstantiation:             {codeUnsafeDynamicInstantiation, psalmUnsafeNewStatic, psalmRules, shapeFormatted, msgSpecific},
	UnusedConstructor:                      {codeUnusedConstructor, psalmUnusedConstructor, optional, shapeFormatted, msgSpecific},
	ImmutableDependency:                    {codeImmutableDependency, psalmImmutableDependency, psalmRules, shapeFormatted, msgSpecific},
	MutableDependency:                      {codeMutableDependency, psalmMutableDependency, psalmRules, shapeFormatted, msgSpecific},
	MissingInterfaceContract:               {codeMissingInterfaceContract, psalmMissingInterfaceContract, optional, shapeFormatted, msgSpecific},
	MissingMethodContract:                  {codeMissingMethodContract, psalmMissingMethodContract, optional, shapeFormatted, msgSpecific},
	CircularInheritance:                    {codeCircularInheritance, psalmCircularInheritance, psalmRules, shapeFormatted, msgSpecific},
	UninitializedProperty:                  {codeUninitializedProperty, psalmUninitializedProperty, psalmRules, shapeFormatted, msgSpecific},
	UnsetProperty:                          {codeUnsetProperty, psalmUnsetProperty, psalmRules, shapeFormatted, msgSpecific},
	InitializationCheck:                    {codeInitializationCheck, psalmInitializationCheck, psalmRules, shapeFormatted, msgSpecific},
	InvalidReturnDeclaration:               {codeInvalidReturnDeclaration, psalmInvalidReturnDeclaration, psalmRules, shapeFormatted, msgSpecific},
	ImplicitStringCast:                     {codeImplicitStringCast, psalmImplicitStringCast, psalmRules, shapeFormatted, msgSpecific},
	UnresolvableConstant:                   {codeUnresolvableConstant, psalmUnresolvableConstant, 2, shapeFormatted, msgSpecific},
	UndefinedTypeAlias:                     {codeUndefinedTypeAlias, psalmUndefinedTypeAlias, 0, shapeFormatted, msgSpecific},
	LoopVariableReassigned:                 {codeLoopVariableReassigned, psalmLoopVariableReassigned, psalmRules, shapeFormatted, msgSpecific},
	ArrayKeyCoercion:                       {codeArrayKeyCoercion, psalmArrayKeyCoercion, psalmRules, shapeFormatted, msgSpecific},
	IntMaskComparison:                      {codeIntMaskComparison, psalmIntMaskComparison, psalmRules, shapeFormatted, msgSpecific},
	UninitializedRead:                      {codeUninitializedRead, psalmUninitializedRead, psalmRules, shapeFormatted, msgSpecific},
	IfThisIsMismatch:                       {codeIfThisIsMismatch, psalmIfThisIsMismatch, psalmRules, shapeFormatted, msgSpecific},
	RedundantFilterFlag:                    {codeRedundantFilterFlag, psalmRedundantFilterFlag, psalmRules, shapeFormatted, msgSpecific},
	UnnecessaryVarAnnotation:               {codeUnnecessaryVarAnnotation, psalmUnnecessaryVarAnnotation, optional, shapeFormatted, msgSpecific},
	MissingOverrideAttribute:               {codeMissingOverrideAttribute, psalmMissingOverrideAttribute, psalmRules, shapeFormatted, msgMissingOverrideAttribute},
	UntypedClassConstant:                   {codeUntypedClassConstant, psalmUntypedClassConstant, psalmRules, shapeFormatted, msgSpecific},
	WeakHash:                               {codeWeakHash, psalmWeakHash, psalmRules, shapeFormatted, msgSpecific},
	WeakCipher:                             {codeWeakCipher, psalmWeakCipher, psalmRules, shapeFormatted, msgSpecific},
	WeakRandom:                             {codeWeakRandom, psalmWeakRandom, psalmRules, shapeFormatted, msgSpecific},
	InsecureCookie:                         {codeInsecureCookie, psalmInsecureCookie, psalmRules, shapeFormatted, msgSpecific},
	ExternalEntities:                       {codeExternalEntities, psalmExternalEntities, psalmRules, shapeFormatted, msgSpecific},
	StringAsClass:                          {codeStringAsClass, psalmStringAsClass, psalmRules, shapeFormatted, msgSpecific},
	InvalidDynamicName:                     {codeInvalidDynamicName, psalmInvalidDynamicName, 0, shapeFormatted, msgSpecific},
	UnnecessaryCoalesce:                    {codeUnnecessaryCoalesce, psalmUnnecessaryCoalesce, 1, shapeFormatted, msgSpecific},
	DuplicateSwitchCase:                    {codeDuplicateSwitchCase, psalmDuplicateSwitchCase, 4, shapeFormatted, msgSpecific},
	RedundantSwitchCase:                    {codeRedundantSwitchCase, psalmRedundantSwitchCase, 4, shapeFormatted, msgSpecific},
	ImpossibleSwitchCase:                   {codeImpossibleSwitchCase, psalmImpossibleSwitchCase, 4, shapeFormatted, msgSpecific},
	SortWithoutEffect:                      {codeSortWithoutEffect, psalmSortWithoutEffect, 5, shapeFormatted, msgSpecific},
	TooFewReplacements:                     {codeTooFewReplacements, psalmTooFewReplacements, 5, shapeFormatted, msgSpecific},
	InvalidPlaceholderValue:                {codeInvalidPlaceholderValue, psalmInvalidPlaceholderValue, 5, shapeFormatted, msgSpecific},
	AbstractNewStatic:                      {codeAbstractNewStatic, psalmAbstractNewStatic, 0, shapeName, msgAbstractNewStatic},
	ImpossibleHaystackValue:                {codeImpossibleHaystackValue, psalmImpossibleHaystackValue, 4, shapeFormatted, msgSpecific},
	InvalidReferenceAssignment:             {codeInvalidReferenceAssignment, psalmInvalidReferenceAssignment, 3, shapeFormatted, msgInvalidReferenceAssignment},
	TooWideReferenceType:                   {codeTooWideReferenceType, psalmTooWideReferenceType, 4, shapeFormatted, msgTooWideReferenceType},
	TooWidePropertyType:                    {codeTooWidePropertyType, psalmTooWidePropertyType, 4, shapeFormatted, msgTooWidePropertyType},
	TooWideBool:                            {codeTooWideBool, psalmTooWideBool, 4, shapeFormatted, msgTooWideBool},
	FileWhitespace:                         {codeFileWhitespace, psalmFileWhitespace, 0, shapeFormatted, msgSpecific},
	UnsupportedTemplateBound:               {codeUnsupportedTemplateBound, psalmUnsupportedTemplateBound, 2, shapeFormatted, msgUnsupportedTemplateBound},
	MismatchedVarTag:                       {codeMismatchedVarTag, psalmMismatchedVarTag, strictRules, shapeNameTypes, msgMismatchingDocblockVarType},
	MixedAssignment:                        {codeMixedAssignment, psalmMixedAssignment, psalmRules, shapeFormatted, msgSpecific},
	MixedArgumentCoercion:                  {codeMixedArgumentCoercion, psalmMixedArgumentTypeCoercion, psalmRules, shapeFormatted, msgSpecific},
	MixedReturnCoercion:                    {codeMixedReturnCoercion, psalmMixedReturnTypeCoercion, psalmRules, shapeFormatted, msgSpecific},
	MixedPropertyCoercion:                  {codeMixedPropertyCoercion, psalmMixedPropertyTypeCoercion, psalmRules, shapeFormatted, msgSpecific},
	CallbackTakesReference:                 {codeCallbackTakesReference, psalmCallableByReferenceMismatch, psalmRules, shapeFormatted, msgSpecific},
	PossiblyNullConcatenation:              {codePossiblyNullConcatenation, psalmPossiblyNullOperand, psalmRules, shapeFormatted, msgSpecific},
	ImplicitNumberConversion:               {codeImplicitNumberConversion, psalmImplicitNumberConversion, psalmRules, shapeFormatted, msgSpecific},
	ForbiddenFunction:                      {codeForbiddenFunction, psalmForbiddenFunction, psalmRules, shapeFormatted, msgForbiddenFunction},
	UnprovenArgument:                       {codeUnprovenArgument, psalmUnprovenArgument, psalmRules, shapeFormatted, msgSpecific},
	PossiblyFalseConcatenation:             {codePossiblyFalseConcatenation, psalmPossiblyFalseOperand, psalmRules, shapeFormatted, msgSpecific},
	CircularTemplate:                       {codeCircularTemplate, psalmCircularTemplate, 2, shapeFormatted, msgSpecific},
	TemplateDefaultOutOfBound:              {codeTemplateDefaultOutOfBound, psalmTemplateDefaultOutOfBound, 2, shapeFormatted, msgSpecific},
	InvalidCallSiteVariance:                {codeInvalidCallSiteVariance, psalmInvalidCallSiteVariance, 2, shapeFormatted, msgSpecific},
	ConflictingTemplateArguments:           {codeConflictingTemplateArguments, psalmConflictingTemplateArguments, 2, shapeFormatted, msgSpecific},
	RedundantConditionalType:               {codeRedundantConditionalType, psalmRedundantConditionalType, 2, shapeFormatted, msgSpecific},
	ImpossibleConditionalType:              {codeImpossibleConditionalType, psalmImpossibleConditionalType, 2, shapeFormatted, msgSpecific},
	ForeignConditionalSubject:              {codeForeignConditionalSubject, psalmForeignConditionalSubject, 2, shapeFormatted, msgSpecific},
	ForeachReferenceOverwrite:              {codeForeachReferenceOverwrite, psalmForeachReferenceOverwrite, 1, shapeFormatted, msgSpecific},
	UnassignedSetHook:                      {codeUnassignedSetHook, psalmUnassignedSetHook, 3, shapeFormatted, msgSpecific},
	InvalidDate:                            {codeInvalidDate, psalmInvalidDate, 5, shapeFormatted, msgSpecific},
	InvalidDuration:                        {codeInvalidDuration, psalmInvalidDuration, 5, shapeFormatted, msgSpecific},
	ConflictingFilterFlags:                 {codeConflictingFilterFlags, psalmConflictingFilterFlags, 0, shapeFormatted, msgSpecific},
	ReturnChangedByFinally:                 {codeReturnChangedByFinally, psalmReturnChangedByFinally, 3, shapeFormatted, msgSpecific},
	AppendRead:                             {codeAppendRead, psalmAppendRead, 0, shapeFormatted, msgSpecific},
	ClassNameOfString:                      {codeClassNameOfString, psalmClassNameOfString, 0, shapeFormatted, msgSpecific},
	InvalidDelegation:                      {codeInvalidDelegation, psalmInvalidDelegation, 3, shapeFormatted, msgSpecific},
	DuplicateFunction:                      {codeDuplicateFunction, psalmDuplicateFunction, 0, shapeFormatted, msgSpecific},
	UnusedLocalParameter:                   {codeUnusedLocalParameter, psalmUnusedLocalParameter, 4, shapeFormatted, msgSpecific},
	UnusedLocalParameterFlow:               {codeUnusedLocalParameterFlow, psalmUnusedLocalParameterFlow, 4, shapeFormatted, msgSpecific},
	UnusedConstructorParameter:             {codeUnusedConstructorParameter, psalmUnusedConstructorParameter, 1, shapeFormatted, msgSpecific},
	UnusedConstructorParameterFlow:         {codeUnusedConstructorParameterFlow, psalmUnusedConstructorParameterFlow, 1, shapeFormatted, msgSpecific},
	InvalidTypeAlias:                       {codeInvalidTypeAlias, psalmInvalidTypeAlias, 0, shapeFormatted, msgSpecific},
	RedundantAssertTag:                     {codeRedundantAssertTag, psalmRedundantAssertTag, 2, shapeFormatted, msgSpecific},
	ImpossibleAssertTag:                    {codeImpossibleAssertTag, psalmImpossibleAssertTag, 2, shapeFormatted, msgSpecific},
	WeakerAssertTag:                        {codeWeakerAssertTag, psalmWeakerAssertTag, 0, shapeFormatted, msgSpecific},
	StaticClosureArgument:                  {codeStaticClosureArgument, psalmStaticClosureArgument, 5, shapeFormatted, msgSpecific},
	UnescapedPatternDelimiter:              {codeUnescapedPatternDelimiter, psalmUnescapedPatternDelimiter, 5, shapeFormatted, msgSpecific},
	UnresolvableReturn:                     {codeUnresolvableReturn, psalmUnresolvableReturn, 0, shapeFormatted, msgSpecific},
	UnusedClosureUse:                       {codeUnusedClosureUse, psalmUnusedClosureUse, 1, shapeFormatted, msgSpecific},
	UnusedClosureUseFlow:                   {codeUnusedClosureUseFlow, psalmUnusedClosureUseFlow, 1, shapeFormatted, msgSpecific},
	ForbiddenDynamicCall:                   {codeForbiddenDynamicCall, psalmForbiddenDynamicCall, 0, shapeFormatted, msgSpecific},
	PrefixedClass:                          {codePrefixedClass, psalmPrefixedClass, 0, shapeFormatted, msgSpecific},
	UnusedClosureParameter:                 {codeUnusedClosureParameter, psalmUnusedClosureParameter, optional, shapeName, msgUnusedParameter},
	PossibleIntegerOverflow:                {codePossibleIntegerOverflow, psalmPossibleIntegerOverflow, proofRules, shapeFormatted, msgSpecific},
	UnprovenOffset:                         {codeUnprovenOffset, psalmUnprovenOffset, proofRules, shapeFormatted, msgSpecific},
	PossiblyNumericKey:                     {codePossiblyNumericKey, psalmPossiblyNumericKey, proofRules, shapeFormatted, msgSpecific},
	UnprovenVarTag:                         {codeUnprovenVarTag, psalmUnprovenVarTag, proofRules, shapeFormatted, msgSpecific},
	UnprovenReturn:                         {codeUnprovenReturn, psalmUnprovenReturn, proofRules, shapeFormatted, msgSpecific},
	UncaughtError:                          {codeUncaughtError, psalmUncaughtError, proofRules, shapeFormatted, msgSpecific},
	UnprovenCall:                           {codeUnprovenCall, psalmUnprovenCall, proofRules, shapeFormatted, msgSpecific},
	UnprovenMember:                         {codeUnprovenMember, psalmUnprovenMember, proofRules, shapeFormatted, msgSpecific},
	UnprovenCast:                           {codeUnprovenCast, psalmUnprovenCast, proofRules, shapeFormatted, msgSpecific},
	UnprovenWrite:                          {codeUnprovenWrite, psalmUnprovenWrite, proofRules, shapeFormatted, msgSpecific},
	UnprovenOperand:                        {codeUnprovenOperand, psalmUnprovenOperand, proofRules, shapeFormatted, msgSpecific},
	UnprovenAssertion:                      {codeUnprovenAssertion, psalmUnprovenAssertion, proofRules, shapeFormatted, msgSpecific},
	SpentValue:                             {codeSpentValue, psalmSpentValue, proofRules, shapeFormatted, msgSpecific},
	RefusedByPHP:                           {codeRefusedByPHP, psalmRefusedByPHP, proofRules, shapeFormatted, msgSpecific},
	KeptReference:                          {codeKeptReference, psalmKeptReference, proofRules, shapeFormatted, msgSpecific},
	SwappedArguments:                       {codeSwappedArguments, psalmSwappedArguments, optional, shapeFormatted, msgSpecific},
	ExponentialPattern:                     {codeExponentialPattern, psalmExponentialPattern, optional, shapeFormatted, msgExponentialPattern},
	OpenTransaction:                        {codeOpenTransaction, psalmOpenTransaction, optional, shapeFormatted, msgSpecific},
	FailingArgument:                        {codeFailingArgument, psalmFailingArgument, 0, shapeFormatted, msgSpecific},
	ChangedBehaviour:                       {codeChangedBehaviour, psalmChangedBehaviour, optional, shapeFormatted, msgChangedBehaviour},
	NonPublicMagicMethod:                   {codeNonPublicMagicMethod, psalmNonPublicMagicMethod, 0, shapeMember, msgNonPublicMagicMethod},
	InvalidNativeType:                      {codeInvalidNativeType, psalmInvalidNativeType, 0, shapeFormatted, msgSpecific},
	UnimplementedProperty:                  {codeUnimplementedProperty, psalmUnimplementedProperty, 0, shapeFormatted, msgSpecific},
	InvalidTraitComposition:                {codeInvalidTraitComposition, psalmInvalidTraitComposition, 0, shapeFormatted, msgSpecific},
	InvalidImplementation:                  {codeInvalidImplementation, psalmInvalidImplementation, 0, shapeFormatted, msgSpecific},
	NonVariableReferenceAssignment:         {codeNonVariableReferenceAssignment, psalmNonVariableReferenceAssignment, 0, shapeFormatted, msgNonVariableReferenceAssignment},
	InvalidEval:                            {codeInvalidEval, psalmInvalidEval, 0, shapeFormatted, msgInvalidEval},
	BufferingInOutputHandler:               {codeBufferingInOutputHandler, psalmBufferingInOutputHandler, 0, shapeFormatted, msgBufferingInOutputHandler},
	InvalidClassAlias:                      {codeInvalidClassAlias, psalmInvalidClassAlias, 0, shapeFormatted, msgInvalidClassAlias},
}

const (
	MaxCodes          = 1 << 9
	errCodeRegistered = "analyzer: code %q is already registered"
	errCodesExhausted = "analyzer: registering %q: all %d codes are taken"
)

// CodeSpec describes a Code: its name, the Level from which on it is reported, the text of its
// message and what PHPStan calls it.
type CodeSpec struct {
	Name    string
	Level   Level
	Format  string
	PHPStan string
}

var registry = struct {
	sync.Mutex
	next int
}{next: int(numCodes)}

// RegisterCode adds a code for the issues of an extension. It panics when the name is taken or
// MaxCodes are in use.
func RegisterCode(spec CodeSpec) Code {
	registry.Lock()
	defer registry.Unlock()
	if _, taken := ParseCode(spec.Name); taken {
		panic(fmt.Sprintf(errCodeRegistered, spec.Name))
	}
	if registry.next == MaxCodes {
		panic(fmt.Sprintf(errCodesExhausted, spec.Name, MaxCodes))
	}
	c := Code(registry.next)
	registry.next++
	codeTable[c] = codeInfo{name: spec.Name, level: spec.Level, shape: shapeFormatted, format: spec.Format}
	if spec.PHPStan != token.TextNone {
		addIdentifier(identifier{spec.PHPStan, []Code{c}})
	}
	return c
}

func registeredCodes() iter.Seq[Code] {
	return func(yield func(Code) bool) {
		for c := range registry.next {
			if !yield(Code(c)) {
				return
			}
		}
	}
}

// String is the name of the code in reports, baselines and Config, such as undefined-variable.
func (c Code) String() string { return codeTable[c].name }

// ParseCode finds the code whose String is name.
func ParseCode(name string) (Code, bool) {
	for c := range registeredCodes() {
		if codeTable[c].name == name {
			return c, true
		}
	}
	return 0, false
}

type Severity uint8

const (
	Off Severity = iota
	Info
	Warning
	Error
)

type subject struct {
	class string
	name  string
	value types.Type
}

func (s subject) String() string {
	switch {
	case !s.value.IsNil():
		return s.value.Describe()
	case s.class != token.TextNone:
		var buf [foldBuffer]byte
		return string(s.appendName(buf[:0]))
	}
	return s.name
}

func (s subject) appendName(dst []byte) []byte {
	if s.class != token.TextNone {
		dst = append(append(dst, s.class...), token.TextDoubleColon...)
	}
	return append(dst, s.name...)
}

type Issue struct {
	Code       Code
	Severity   Severity
	documented bool
	Span       ast.Span
	subject    subject
	name       string
	position   int
	types      [2]types.Type
	counts     [2]int
	focus      ast.Span
}

// Focus gives the part of the Span that is wrong, for an issue which stands at a larger place
// as PHPStan has it, and else the Span.
func (i Issue) Focus() ast.Span {
	if i.focus == (ast.Span{}) {
		return i.Span
	}
	return i.focus
}

// RestsOnPHPDoc tells whether the issue would be gone if a docblock were wrong.
func (i Issue) RestsOnPHPDoc() bool { return i.documented }

func (i Issue) tellsSame(other Issue) bool {
	if i.Code != other.Code || i.Span != other.Span {
		return false
	}
	return i.subject == other.subject && i.name == other.name && i.position == other.position && i.counts == other.counts &&
		types.Equal(i.types[0], other.types[0]) && types.Equal(i.types[1], other.types[1]) || i.Message() == other.Message()
}

// Message describes the issue in one line without its place.
func (i Issue) Message() string {
	info := &codeTable[i.Code]
	switch info.shape {
	case shapeMember:
		return fmt.Sprintf(info.format, i.subject.class, i.subject.name)
	case shapeCount:
		return fmt.Sprintf(info.format, i.subject, i.counts[0], i.counts[1])
	case shapeArgument:
		return fmt.Sprintf(info.format, i.name, i.subject, i.types[0].Describe(), i.types[1].Describe())
	case shapeParameter:
		return fmt.Sprintf(info.format, i.parameter(), i.subject, i.types[0].Describe(), i.types[1].Describe())
	case shapeReturn:
		return fmt.Sprintf(info.format, i.subject, i.types[0].Describe(), i.types[1].Describe())
	case shapeNameType:
		return fmt.Sprintf(info.format, i.name, i.types[0].Describe())
	case shapeNameTypes:
		return fmt.Sprintf(info.format, i.name, i.types[0].Describe(), i.types[1].Describe())
	case shapeSubjectName:
		return fmt.Sprintf(info.format, i.subject, i.name)
	case shapeSubjectNameType:
		return fmt.Sprintf(info.format, i.subject, i.name, i.types[0].Describe())
	case shapeType:
		return fmt.Sprintf(info.format, i.types[0].Describe())
	case shapeFormatted:
		return i.name
	}
	return fmt.Sprintf(info.format, i.name)
}

var subjectShapes = [...]bool{shapeMember: true, shapeCount: true, shapeArgument: true, shapeParameter: true, shapeReturn: true, shapeSubjectName: true, shapeSubjectNameType: true}

func (i Issue) differsInClass(o Issue) bool {
	if shape := int(codeTable[i.Code].shape); shape >= len(subjectShapes) || !subjectShapes[shape] || !i.subject.value.IsNil() || i.subject.class == o.subject.class {
		return false
	}
	named := i.subject.class != token.TextNone && o.subject.class != token.TextNone
	i.subject.class = o.subject.class
	return named && i == o
}

func (i Issue) parameter() string {
	if i.name != token.TextNone {
		return token.TextVariablePrefix + i.name
	}
	return string(token.CharHash) + strconv.Itoa(i.position)
}

func named(code Code, at ast.Span, name string) Issue {
	return Issue{Code: code, Span: at, name: name}
}

func member(code Code, at ast.Span, class, name string) Issue {
	return Issue{Code: code, Span: at, subject: subject{class: class, name: name}}
}

func described(code Code, at ast.Span, t types.Type) Issue {
	return Issue{Code: code, Span: at, types: [2]types.Type{t}}
}

func typed(code Code, at ast.Span, name string, t types.Type) Issue {
	return Issue{Code: code, Span: at, name: name, types: [2]types.Type{t}}
}

const (
	superServer  = "_SERVER"
	superGet     = "_GET"
	superPost    = "_POST"
	superFiles   = "_FILES"
	superCookie  = "_COOKIE"
	superSession = "_SESSION"
	superRequest = "_REQUEST"
	superEnv     = "_ENV"
)

// Superglobal tells whether a variable of this name is the same in every function.
func Superglobal(name string) bool { return superglobals[name] }

var superglobals = map[string]bool{
	token.TextGlobals: true, superServer: true, superGet: true, superPost: true, superFiles: true,
	superCookie: true, superSession: true, superRequest: true, superEnv: true,
}

const (
	argv = "argv"
	argc = "argc"
)
