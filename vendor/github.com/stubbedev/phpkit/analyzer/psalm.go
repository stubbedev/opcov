package analyzer

import (
	"iter"
	"slices"
)

const (
	psalmUndefinedGlobalVariable              = "UndefinedGlobalVariable"
	psalmPossiblyUndefinedGlobalVariable      = "PossiblyUndefinedGlobalVariable"
	psalmUndefinedDocblockClass               = "UndefinedDocblockClass"
	psalmUndefinedTrait                       = "UndefinedTrait"
	psalmUndefinedInterfaceMethod             = "UndefinedInterfaceMethod"
	psalmUndefinedMagicMethod                 = "UndefinedMagicMethod"
	psalmPossiblyUndefinedMethod              = "PossiblyUndefinedMethod"
	psalmUndefinedPropertyAssignment          = "UndefinedPropertyAssignment"
	psalmUndefinedThisPropertyFetch           = "UndefinedThisPropertyFetch"
	psalmUndefinedThisPropertyAssignment      = "UndefinedThisPropertyAssignment"
	psalmUndefinedMagicPropertyFetch          = "UndefinedMagicPropertyFetch"
	psalmUndefinedMagicPropertyAssignment     = "UndefinedMagicPropertyAssignment"
	psalmNoInterfaceProperties                = "NoInterfaceProperties"
	psalmInvalidScalarArgument                = "InvalidScalarArgument"
	psalmNullArgument                         = "NullArgument"
	psalmPossiblyNullArgument                 = "PossiblyNullArgument"
	psalmPossiblyFalseArgument                = "PossiblyFalseArgument"
	psalmArgumentTypeCoercion                 = "ArgumentTypeCoercion"
	psalmMixedArgument                        = "MixedArgument"
	psalmMixedArgumentTypeCoercion            = "MixedArgumentTypeCoercion"
	psalmNullableReturnStatement              = "NullableReturnStatement"
	psalmFalsableReturnStatement              = "FalsableReturnStatement"
	psalmLessSpecificReturnStatement          = "LessSpecificReturnStatement"
	psalmMixedReturnStatement                 = "MixedReturnStatement"
	psalmMixedReturnTypeCoercion              = "MixedReturnTypeCoercion"
	psalmPossiblyInvalidMethodCall            = "PossiblyInvalidMethodCall"
	psalmMixedMethodCall                      = "MixedMethodCall"
	psalmPossiblyInvalidPropertyFetch         = "PossiblyInvalidPropertyFetch"
	psalmMixedPropertyFetch                   = "MixedPropertyFetch"
	psalmMixedPropertyAssignment              = "MixedPropertyAssignment"
	psalmMissingDocblockType                  = "MissingDocblockType"
	psalmRedundantConditionGivenDocblockType  = "RedundantConditionGivenDocblockType"
	psalmDocblockTypeContradiction            = "DocblockTypeContradiction"
	psalmParadoxicalCondition                 = "ParadoxicalCondition"
	psalmNonStaticSelfCall                    = "NonStaticSelfCall"
	psalmPossiblyNullPropertyAssignmentValue  = "PossiblyNullPropertyAssignmentValue"
	psalmPossiblyFalsePropertyAssignmentValue = "PossiblyFalsePropertyAssignmentValue"
	psalmPropertyTypeCoercion                 = "PropertyTypeCoercion"
	psalmMixedPropertyTypeCoercion            = "MixedPropertyTypeCoercion"
	psalmUnimplementedInterfaceMethod         = "UnimplementedInterfaceMethod"
	psalmMoreSpecificImplementedParamType     = "MoreSpecificImplementedParamType"
	psalmImplementedParamTypeMismatch         = "ImplementedParamTypeMismatch"
	psalmLessSpecificImplementedReturnType    = "LessSpecificImplementedReturnType"
	psalmPossiblyUndefinedIntArrayOffset      = "PossiblyUndefinedIntArrayOffset"
	psalmPossiblyUndefinedStringArrayOffset   = "PossiblyUndefinedStringArrayOffset"
	psalmUnusedMethodCall                     = "UnusedMethodCall"
	psalmImpureMethodCall                     = "ImpureMethodCall"
	psalmImpureStaticVariable                 = "ImpureStaticVariable"
	psalmImpureGlobalVariable                 = "ImpureGlobalVariable"
	psalmImpureByReferenceAssignment          = "ImpureByReferenceAssignment"
	psalmPossiblyInvalidArrayAccess           = "PossiblyInvalidArrayAccess"
	psalmNullArrayAccess                      = "NullArrayAccess"
	psalmPossiblyNullArrayAccess              = "PossiblyNullArrayAccess"
	psalmMixedArrayAccess                     = "MixedArrayAccess"
	psalmInvalidArrayAssignment               = "InvalidArrayAssignment"
	psalmPossiblyInvalidArrayAssignment       = "PossiblyInvalidArrayAssignment"
	psalmMixedArrayAssignment                 = "MixedArrayAssignment"
	psalmPossiblyInvalidOperand               = "PossiblyInvalidOperand"
	psalmPossiblyNullOperand                  = "PossiblyNullOperand"
	psalmPossiblyFalseOperand                 = "PossiblyFalseOperand"
	psalmMixedOperand                         = "MixedOperand"
	psalmNullIterator                         = "NullIterator"
	psalmPossiblyNullIterator                 = "PossiblyNullIterator"
	psalmPossiblyFalseIterator                = "PossiblyFalseIterator"
	psalmPossiblyNullFunctionCall             = "PossiblyNullFunctionCall"
	psalmMixedFunctionCall                    = "MixedFunctionCall"
	psalmRedundantNullsafeOperator            = "RedundantNullsafeOperator"
	psalmUndefinedInterface                   = "UndefinedInterface"
	psalmInvalidInterfaceImplementation       = "InvalidInterfaceImplementation"
	psalmDuplicateConstant                    = "DuplicateConstant"
	psalmDuplicateProperty                    = "DuplicateProperty"
	psalmDuplicateParam                       = "DuplicateParam"
	psalmDuplicateEnumCase                    = "DuplicateEnumCase"
	psalmMethodSignatureMustOmitReturnType    = "MethodSignatureMustOmitReturnType"
	psalmOverriddenPropertyAccess             = "OverriddenPropertyAccess"
	psalmOverriddenFinalProperty              = "OverriddenFinalProperty"
	psalmNonInvariantDocblockPropertyType     = "NonInvariantDocblockPropertyType"
	psalmOverriddenInterfaceConstant          = "OverriddenInterfaceConstant"
	psalmReferenceConstraintViolation         = "ReferenceConstraintViolation"
	psalmOverriddenFinalConstant              = "OverriddenFinalConstant"
	psalmUndefinedAttributeClass              = "UndefinedAttributeClass"
	psalmParentNotFound                       = "ParentNotFound"
	psalmStringIncrement                      = "StringIncrement"
	psalmExtensionRequirementViolation        = "ExtensionRequirementViolation"
	psalmImplementationRequirementViolation   = "ImplementationRequirementViolation"
	psalmInheritorViolation                   = "InheritorViolation"
	psalmTooManyTemplateParams                = "TooManyTemplateParams"
	psalmEmptyArrayAccess                     = "EmptyArrayAccess"
	psalmNullArrayOffset                      = "NullArrayOffset"
	psalmDeprecatedClass                      = "DeprecatedClass"
	psalmDeprecatedFunction                   = "DeprecatedFunction"
	psalmDeprecatedProperty                   = "DeprecatedProperty"
	psalmDeprecatedConstant                   = "DeprecatedConstant"
	psalmRawObjectIteration                   = "RawObjectIteration"
	psalmPossibleRawObjectIteration           = "PossibleRawObjectIteration"
	psalmMixedClone                           = "MixedClone"
	psalmPossiblyInvalidClone                 = "PossiblyInvalidClone"
	psalmNullFunctionCall                     = "NullFunctionCall"
	psalmInternalClass                        = "InternalClass"
	psalmInternalFunction                     = "InternalFunction"
	psalmInternalProperty                     = "InternalProperty"

	psalmCallableByReferenceMismatch            = "CallableByReferenceMismatch"
	psalmDeprecatedTrait                        = "DeprecatedTrait"
	psalmFalseOperand                           = "FalseOperand"
	psalmNullOperand                            = "NullOperand"
	psalmInvalidFalsableReturnType              = "InvalidFalsableReturnType"
	psalmInvalidNullableReturnType              = "InvalidNullableReturnType"
	psalmMoreSpecificReturnType                 = "MoreSpecificReturnType"
	psalmInvalidToString                        = "InvalidToString"
	psalmNullPropertyAssignment                 = "NullPropertyAssignment"
	psalmPossiblyNullPropertyAssignment         = "PossiblyNullPropertyAssignment"
	psalmPossiblyInvalidPropertyAssignment      = "PossiblyInvalidPropertyAssignment"
	psalmPossiblyNullArrayAssignment            = "PossiblyNullArrayAssignment"
	psalmPossiblyNullArrayOffset                = "PossiblyNullArrayOffset"
	psalmPossiblyFalseReference                 = "PossiblyFalseReference"
	psalmPossiblyInvalidCast                    = "PossiblyInvalidCast"
	psalmRedundantCastGivenDocblockType         = "RedundantCastGivenDocblockType"
	psalmRedundantFunctionCallGivenDocblockType = "RedundantFunctionCallGivenDocblockType"
	psalmInvalidDocblockParamName               = "InvalidDocblockParamName"
	psalmUnusedDocblockParam                    = "UnusedDocblockParam"
	psalmInvalidParent                          = "InvalidParent"
	psalmLoopInvalidation                       = "LoopInvalidation"
	psalmTraitMethodSignatureMismatch           = "TraitMethodSignatureMismatch"
	psalmConstructorSignatureMismatch           = "ConstructorSignatureMismatch"
	psalmIncompatibleTypeParameters             = "IncompatibleTypeParameters"
)

var (
	psalmOperand           = []Code{InvalidOperand, NonNumericOperand, InvalidStepOperand}
	psalmConvertedOperand  = append([]Code{ImplicitNumberConversion, InvalidArrayUnpacking}, psalmOperand...)
	psalmSignature         = []Code{IncompatibleOverride, IncompatibleParameterType, IncompatibleReturnType}
	psalmArgument          = []Code{InvalidArgument, PossiblyInvalidArgument, InvalidArgumentUnpacking}
	psalmReturnDeclaration = append(slices.Clip(psalmReturnStatement), InvalidReturnDeclaration)
	psalmReturnStatement   = []Code{InvalidReturnStatement, PossiblyInvalidReturnStatement}
	psalmTextConversion    = []Code{ArrayToStringConversion, ObjectToStringConversion}
	psalmMethodCall        = []Code{NullMethodCall, PossiblyNullMethodCall, InvalidMethodCall, PossiblyInvalidMethodCall}
	psalmPropertyAccess    = []Code{NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess}
	psalmAlwaysOrNever     = []Code{RedundantCondition, ImpossibleCondition}
	psalmAlwaysHolds       = []Code{RedundantCondition, RedundantIsset, NonNullableCoalesce}
	psalmPropertyValue     = []Code{InvalidPropertyAssignmentValue, PossiblyInvalidPropertyAssignmentValue, InvalidPropertyDefault}
	psalmUnsetProperties   = []Code{UninitializedProperty, UnsetProperty, UninitializedReadonlyProperty}
	psalmUndefinedIndex    = []Code{UndefinedArrayIndex, PossiblyUndefinedArrayIndex}
	psalmArrayOffset       = []Code{InvalidArrayOffset, PossiblyInvalidArrayOffset}
	psalmIterator          = []Code{InvalidIterator, PossiblyInvalidIterator}
	psalmFunctionCall      = []Code{InvalidFunctionCall, PossiblyInvalidFunctionCall}
	psalmSignatureParam    = []Code{IncompatibleParameterType}
	psalmSignatureReturn   = []Code{IncompatibleReturnType}
	psalmNonExistentProp   = []Code{NonExistentProperty}
	psalmAnyMissingProp    = []Code{NonExistentProperty, NonExistentMagicProperty}
	psalmNonExistentMeth   = []Code{NonExistentMethod}
	psalmNonExistentClass  = []Code{NonExistentClass}
)

var psalmIssueTypes = []identifier{
	{psalmUndefinedVariable, undefinedVariable},
	{psalmUndefinedGlobalVariable, undefinedVariable},
	{psalmPossiblyUndefinedVariable, undefinedVariable},
	{psalmPossiblyUndefinedGlobalVariable, undefinedVariable},
	{psalmUndefinedClass, append([]Code{EnumInstantiation, InvalidAncestorKind, InvalidTraitUse, NonExistentMethod}, psalmNonExistentClass...)},
	{psalmUndefinedDocblockClass, append([]Code{InvalidThrowsTag}, psalmNonExistentClass...)},
	{psalmUndefinedAttributeClass, psalmNonExistentClass},
	{psalmUndefinedTrait, append([]Code{InvalidAncestorKind}, psalmNonExistentClass...)},
	{psalmUndefinedFunction, []Code{NonExistentFunction}},
	{psalmUndefinedMethod, append([]Code{InvalidMethodCall}, psalmNonExistentMeth...)},
	{psalmUndefinedInterfaceMethod, psalmNonExistentMeth},
	{psalmUndefinedMagicMethod, []Code{NonExistentMagicMethod}},
	{psalmPossiblyUndefinedMethod, psalmNonExistentMeth},
	{psalmUndefinedPropertyFetch, psalmAnyMissingProp},
	{psalmUndefinedPropertyAssignment, psalmAnyMissingProp},
	{psalmUndefinedThisPropertyFetch, psalmAnyMissingProp},
	{psalmUndefinedThisPropertyAssignment, psalmNonExistentProp},
	{psalmUndefinedMagicPropertyFetch, []Code{NonExistentMagicProperty}},
	{psalmUndefinedMagicPropertyAssignment, []Code{NonExistentMagicProperty}},
	{psalmNoInterfaceProperties, psalmNonExistentProp},
	{psalmUndefinedConstant, []Code{NonExistentConstant, NonExistentClassConstant}},
	{psalmTooFewArguments, []Code{TooFewArguments, MissingArgument, SkippedArgument, MismatchedPlaceholders}},
	{psalmTooManyArguments, []Code{TooManyArguments, IgnoredArgument, MismatchedPlaceholders}},
	{psalmInvalidArgument, append([]Code{UncastableArrayValues}, psalmArgument...)},
	{psalmInvalidScalarArgument, psalmArgument},
	{psalmNullArgument, psalmArgument},
	{psalmPossiblyInvalidArgument, psalmArgument},
	{psalmIncompatibleTypeParameters, slices.Concat(psalmArgument, psalmReturnStatement, psalmPropertyValue)},
	{psalmPossiblyNullArgument, append([]Code{PossiblyNullConcatenation}, psalmArgument...)},
	{psalmPossiblyFalseArgument, append([]Code{PossiblyFalseConcatenation}, psalmArgument...)},
	{psalmArgumentTypeCoercion, append([]Code{UnprovenArgument}, psalmArgument...)},
	{psalmMixedArgument, append([]Code{MixedConversion}, psalmArgument...)},
	{psalmMixedArgumentTypeCoercion, append([]Code{MixedArgumentCoercion, UncastableArrayValues}, psalmArgument...)},
	{psalmInvalidReturnStatement, append([]Code{VoidResultUsed, VoidReturnValue}, psalmReturnStatement...)},
	{psalmNullableReturnStatement, psalmReturnStatement},
	{psalmFalsableReturnStatement, psalmReturnStatement},
	{psalmLessSpecificReturnStatement, psalmReturnStatement},
	{psalmMixedReturnStatement, psalmReturnStatement},
	{psalmMixedReturnTypeCoercion, append([]Code{MixedReturnCoercion}, psalmReturnDeclaration...)},
	{psalmNullReference, psalmMethodCall},
	{psalmPossiblyNullReference, psalmMethodCall},
	{psalmInvalidMethodCall, psalmMethodCall},
	{psalmPossiblyInvalidMethodCall, psalmMethodCall},
	{psalmMixedMethodCall, []Code{MixedMethodCall, NonExistentMethod}},
	{psalmNullPropertyFetch, psalmPropertyAccess},
	{psalmPossiblyNullPropertyFetch, psalmPropertyAccess},
	{psalmInvalidPropertyFetch, append([]Code{UnreadableProperty}, psalmPropertyAccess...)},
	{psalmPossiblyInvalidPropertyFetch, psalmPropertyAccess},
	{psalmMixedPropertyFetch, []Code{MixedPropertyAccess}},
	{psalmMixedPropertyAssignment, []Code{MixedPropertyAccess}},
	{psalmInvalidDocblock, invalidDocblock},
	{psalmMissingDocblockType, invalidDocblock},
	{psalmUnusedPsalmSuppress, []Code{UnusedPragma}},
	{psalmUnreachableCode, []Code{UnreachableCode}},
	{psalmRedundantCondition, psalmAlwaysHolds},
	{psalmRedundantConditionGivenDocblockType, psalmAlwaysHolds},
	{psalmImpossibleCondition, psalmAlwaysOrNever},
	{psalmNonNullableCoalesce, []Code{ImpossibleCondition}},
	{psalmDocblockTypeContradiction, psalmAlwaysOrNever},
	{psalmParadoxicalCondition, psalmAlwaysOrNever},
	{psalmMatchNotExhaustive, []Code{MatchNotExhaustive}},
	{psalmInaccessibleMethod, []Code{InaccessibleMethod}},
	{psalmInaccessibleProperty, []Code{InaccessibleProperty, ReadonlyPropertyWrite, ReadonlyDocWrite, InvalidUnset}},
	{psalmInaccessibleClassConstant, []Code{InaccessibleClassConstant}},
	{psalmNonStaticSelfCall, []Code{StaticCallToInstanceMethod, OutsideClassScope}},
	{psalmStaticCallToInstanceMethod, []Code{StaticCallToInstanceMethod}},
	{psalmInvalidPropertyAssignmentValue, append([]Code{InvalidSetHookParameter}, psalmPropertyValue...)},
	{psalmPossiblyInvalidPropertyAssignmentValue, psalmPropertyValue},
	{psalmPossiblyNullPropertyAssignmentValue, psalmPropertyValue},
	{psalmPossiblyFalsePropertyAssignmentValue, psalmPropertyValue},
	{psalmPropertyTypeCoercion, psalmPropertyValue},
	{psalmMixedPropertyTypeCoercion, append([]Code{MixedPropertyCoercion}, psalmPropertyValue...)},
	{psalmAbstractInstantiation, []Code{AbstractInstantiation}},
	{psalmInterfaceInstantiation, []Code{InterfaceInstantiation}},
	{psalmUnimplementedAbstractMethod, []Code{UnimplementedAbstractMethod}},
	{psalmUnimplementedInterfaceMethod, []Code{UnimplementedAbstractMethod}},
	{psalmMoreSpecificImplementedParamType, psalmSignatureParam},
	{psalmImplementedParamTypeMismatch, psalmSignatureParam},
	{psalmIncompatibleReturnType, psalmSignatureReturn},
	{psalmLessSpecificImplementedReturnType, psalmSignatureReturn},
	{psalmIncompatibleParameterType, []Code{IncompatibleParameterType, IncompatibleReturnType, OverrideFinalMethod}},
	{psalmExtendFinalClass, []Code{ExtendFinalClass, InvalidAncestorKind, ReadonlyMismatch}},
	{psalmInvalidOverrideAttribute, []Code{InvalidOverrideAttribute}},
	{psalmInvalidNamedArgument, []Code{InvalidNamedArgument, DuplicateArgument}},
	{psalmPossiblyUndefinedArrayIndex, psalmUndefinedIndex},
	{psalmPossiblyUndefinedIntArrayOffset, psalmUndefinedIndex},
	{psalmPossiblyUndefinedStringArrayOffset, psalmUndefinedIndex},
	{psalmInvalidArrayOffset, append([]Code{UndefinedArrayIndex, AbsentCoalescedOffset, InvalidDestructuring}, psalmArrayOffset...)},
	{psalmPossiblyInvalidArrayOffset, append(slices.Clip(psalmArrayOffset), psalmUndefinedIndex...)},
	{psalmMixedArrayOffset, []Code{MixedArrayOffset}},
	{psalmInvalidArrayAccess, []Code{InvalidArrayAccess, InvalidOffsetUnset, InvalidDestructuring}},
	{psalmPossiblyInvalidArrayAccess, []Code{InvalidArrayAccess, InvalidDestructuring, MixedArrayAccess}},
	{psalmNullArrayAccess, []Code{InvalidArrayAccess}},
	{psalmPossiblyNullArrayAccess, append([]Code{InvalidArrayAccess, InvalidDestructuring}, psalmUndefinedIndex...)},
	{psalmMixedArrayAccess, []Code{MixedArrayAccess, InvalidDestructuring}},
	{psalmInvalidArrayAssignment, []Code{InvalidArrayAccess, InvalidOffsetUnset}},
	{psalmPossiblyInvalidArrayAssignment, []Code{InvalidArrayAccess, InvalidOffsetUnset}},
	{psalmMixedArrayAssignment, []Code{InvalidArrayAccess, MixedArrayAccess}},
	{psalmInvalidOperand, psalmConvertedOperand},
	{psalmPossiblyInvalidOperand, psalmConvertedOperand},
	{psalmPossiblyNullOperand, append([]Code{PossiblyNullConcatenation}, psalmOperand...)},
	{psalmPossiblyFalseOperand, append([]Code{PossiblyFalseConcatenation}, psalmOperand...)},
	{psalmMixedOperand, []Code{InvalidOperand, InvalidStepOperand, MixedConversion}},
	{psalmMismatchingDocblockParamType, []Code{MismatchingDocblockParamType}},
	{psalmMismatchingDocblockReturnType, []Code{MismatchingDocblockReturnType}},
	{psalmInvalidEnumCaseValue, []Code{InvalidEnumCaseValue}},
	{psalmMissingTemplateParameter, []Code{MissingTemplateParameter}},
	{psalmMissingParameterType, []Code{MissingParameterType}},
	{psalmMissingClosureParameterType, []Code{MissingClosureParameterType}},
	{psalmMissingReturnType, []Code{MissingReturnType}},
	{psalmMissingClosureReturnType, []Code{MissingClosureReturnType}},
	{psalmMissingPropertyType, []Code{MissingPropertyType}},
	{psalmUnsafeNewStatic, []Code{UnsafeNewStatic, UnsafeDynamicInstantiation}},
	{psalmTemplateVarianceViolation, []Code{TemplateVarianceViolation, TemplateArgumentOutOfBound}},
	{psalmVoidResultUsed, []Code{VoidResultUsed, VoidExpressionUsed}},
	{psalmInvalidIterator, psalmIterator},
	{psalmNullIterator, psalmIterator},
	{psalmPossiblyInvalidIterator, psalmIterator},
	{psalmPossiblyNullIterator, psalmIterator},
	{psalmPossiblyFalseIterator, psalmIterator},
	{psalmInvalidFunctionCall, psalmFunctionCall},
	{psalmPossiblyInvalidFunctionCall, psalmFunctionCall},
	{psalmPossiblyNullFunctionCall, append(slices.Clip(psalmFunctionCall), PossiblyInvalidArgument)},
	{psalmMixedFunctionCall, psalmFunctionCall},
	{psalmInvalidThrow, []Code{InvalidThrow, PossiblyInvalidThrow}},
	{psalmInvalidParamDefault, []Code{InvalidParamDefault}},
	{psalmRedundantNullsafeOperator, []Code{UnnecessaryNullsafe}},
	{psalmUnresolvableArgument, []Code{UnresolvableArgument}},
	{psalmInvalidEnumMethod, []Code{InvalidEnumMember}},
	{psalmDuplicateEnumCaseValue, []Code{DuplicateEnumValue}},
	{psalmDuplicateMethod, []Code{DuplicateMember}},
	{psalmNonInvariantPropertyType, []Code{IncompatiblePropertyOverride}},
	{psalmLessSpecificClassConstantType, []Code{IncompatibleConstantOverride, IncompatibleConstantType}},
	{psalmInvalidConstantAssignmentValue, []Code{InvalidConstantValue, MismatchingDocblockConstantType}},
	{psalmInvalidPropertyAssignment, []Code{UnwritableProperty}},
	{psalmConstantDeclarationInTrait, []Code{TraitConstantAccess}},
	{psalmInvalidClassConstantType, []Code{InvalidConstantName, IncompatibleConstantType}},
	{psalmInvalidNoDiscard, []Code{InvalidAttributeTarget, RepeatedAttribute, NotAnAttribute, InvalidNoDiscard}},
	{psalmNamedArgumentNotAllowed, []Code{DisallowedNamedArgument}},
	{psalmDeprecatedSyntax, []Code{RequiredAfterOptional, DeprecatedSyntax}},
	{psalmDeprecatedInterface, []Code{MissingMagicSerialization, DeprecatedUsage, LaterDeprecated}},
	{psalmMethodSignatureMustProvideReturnType, []Code{IncompatibleTentativeReturn}},
	{psalmPrivateFinalMethod, []Code{FinalPrivateMethod}},
	{psalmInvalidClone, []Code{InvalidClone}},
	{psalmInvalidPassByReference, []Code{PipedReference, InvalidPassByReference}},
	{psalmReservedWord, []Code{UnresolvableNativeType}},
	{psalmUndefinedInterface, []Code{InvalidAncestorKind}},
	{psalmInvalidInterfaceImplementation, []Code{InvalidAncestorKind}},
	{psalmDuplicateConstant, []Code{DuplicateMember, DuplicateDeclaration}},
	{psalmDuplicateProperty, []Code{DuplicateMember, DuplicateDeclaration}},
	{psalmDuplicateParam, []Code{DuplicateMember, DuplicateDeclaration}},
	{psalmDuplicateEnumCase, []Code{DuplicateMember, DuplicateDeclaration}},
	{psalmMethodSignatureMustOmitReturnType, []Code{InvalidConstructorDeclaration}},
	{psalmOverriddenPropertyAccess, []Code{IncompatiblePropertyOverride}},
	{psalmOverriddenFinalProperty, []Code{IncompatiblePropertyOverride}},
	{psalmNonInvariantDocblockPropertyType, []Code{IncompatiblePropertyOverride}},
	{psalmOverriddenFinalConstant, []Code{IncompatibleConstantOverride}},
	{psalmOverriddenInterfaceConstant, []Code{IncompatibleConstantOverride}},
	{psalmReferenceConstraintViolation, []Code{InvalidReferenceAssignment}},
	{psalmUnusedForeachValue, []Code{UnusedForeachValue, UnusedForeachValueFlow, OverwrittenForeachValue}},
	{psalmParentNotFound, []Code{OutsideClassScope}},
	{psalmStringIncrement, psalmOperand},
	{psalmIncorrectNameCase, []Code{IncorrectNameCase}},
	{psalmIncorrectClassCase, []Code{IncorrectClassCase, IncorrectNameCase}},
	{psalmInvalidDeclare, []Code{InvalidDeclare}},
	{psalmLooseComparison, []Code{LooseComparison}},
	{psalmLooseFunctionCall, []Code{LooseFunctionCall}},
	{psalmDuplicateDeclaration, []Code{DuplicateMember, DuplicateDeclaration}},
	{psalmInvalidJump, []Code{InvalidJump}},
	{psalmInvalidCatch, []Code{InvalidCatch}},
	{psalmExplicitConstructorCall, []Code{ExplicitConstructorCall}},
	{psalmUselessCast, []Code{UselessCast}},
	{psalmDisallowedConstruct, []Code{DisallowedConstruct, ForbiddenFunction}},
	{psalmDuplicateArrayKey, []Code{DuplicateArrayKey}},
	{psalmUnusedMethod, []Code{UnusedMethod}},
	{psalmRedundantFunctionCall, []Code{RedundantFunctionCall, ArrayValuesOfList}},
	{psalmInvalidDocblockTag, []Code{InvalidDocblockTag}},
	{psalmLessVisibleOverride, []Code{LessVisibleOverride}},
	{psalmInvalidVariableName, append([]Code{InvalidVariableName}, undefinedVariable...)},
	{psalmExtensionRequirementViolation, []Code{MissingRequiredAncestor}},
	{psalmImplementationRequirementViolation, []Code{MissingRequiredAncestor}},
	{psalmInheritorViolation, []Code{DisallowedSubtype}},
	{psalmTooManyTemplateParams, []Code{ExcessTypeArguments, InvalidAncestorType}},
	{psalmEmptyArrayAccess, []Code{UndefinedArrayIndex}},
	{psalmNullArrayOffset, []Code{UndefinedArrayIndex}},
	{psalmDeprecatedUsage, []Code{DeprecatedUsage, LaterDeprecated}},
	{psalmDeprecatedClass, []Code{DeprecatedUsage, LaterDeprecated}},
	{psalmDeprecatedFunction, []Code{DeprecatedUsage, LaterDeprecated}},
	{psalmDeprecatedProperty, []Code{DeprecatedUsage}},
	{psalmDeprecatedConstant, []Code{DeprecatedUsage, LaterDeprecated}},
	{psalmRawObjectIteration, []Code{InvalidIterator}},
	{psalmPossibleRawObjectIteration, []Code{PossiblyInvalidIterator}},
	{psalmMixedClone, []Code{InvalidClone}},
	{psalmPossiblyInvalidClone, []Code{InvalidClone}},
	{psalmNullFunctionCall, []Code{InvalidFunctionCall}},
	{psalmInternalClass, []Code{InternalUsage}},
	{psalmInternalFunction, []Code{InternalUsage}},
	{psalmInternalProperty, []Code{InternalUsage}},
	{psalmImpureFunctionCall, []Code{ImpureFunctionCall, ImpureOutput, ImpureExecution, ImpureGenerator}},
	{psalmUnusedMethodCall, []Code{UnusedPureResult}},
	{psalmUnusedPureResult, []Code{UnusedPureResult}},
	{psalmImpureMethodCall, []Code{ImpureFunctionCall}},
	{psalmImpureStaticVariable, []Code{ImpureStateAccess}},
	{psalmImpureStateAccess, []Code{ImpureStateAccess, ImpurePropertyWrite}},
	{psalmImpureGlobalVariable, []Code{ImpureStateAccess}},
	{psalmImpurePropertyWrite, []Code{ImpurePropertyWrite}},
	{psalmImpureByReferenceAssignment, []Code{ImpurePropertyWrite}},
	{psalmRiskyTruthyFalsyComparison, []Code{RiskyTruthyFalsyComparison}},
	{psalmParameterNameMismatch, []Code{ParameterNameMismatch}},
	{psalmCallableByReferenceMismatch, []Code{CallbackTakesReference}},
	{psalmDeprecatedTrait, []Code{DeprecatedUsage}},
	{psalmFalseOperand, psalmOperand},
	{psalmNullOperand, psalmOperand},
	{psalmInvalidFalsableReturnType, psalmReturnDeclaration},
	{psalmInvalidNullableReturnType, psalmReturnDeclaration},
	{psalmMoreSpecificReturnType, psalmReturnDeclaration},
	{psalmInvalidToString, psalmReturnStatement},
	{psalmNullPropertyAssignment, psalmPropertyAccess},
	{psalmPossiblyNullPropertyAssignment, psalmPropertyAccess},
	{psalmPossiblyInvalidPropertyAssignment, psalmPropertyAccess},
	{psalmPossiblyNullArrayAssignment, []Code{InvalidArrayAccess}},
	{psalmPossiblyNullArrayOffset, append(slices.Clip(psalmArrayOffset), psalmUndefinedIndex...)},
	{psalmPossiblyFalseReference, psalmMethodCall},
	{psalmArrayToStringConversion, psalmTextConversion},
	{psalmPossiblyInvalidCast, psalmTextConversion},
	{psalmRedundantCastGivenDocblockType, []Code{UselessCast}},
	{psalmRedundantFunctionCallGivenDocblockType, []Code{RedundantFunctionCall, ArrayValuesOfList}},
	{psalmInvalidDocblockParamName, []Code{UnknownParamTag}},
	{psalmUnusedDocblockParam, []Code{UnknownParamTag}},
	{psalmInvalidParent, []Code{OutsideClassScope}},
	{psalmLoopInvalidation, []Code{LoopVariableReassigned, ForOverwrite, ForeachValueOverwrite, ForeachKeyOverwrite}},
	{psalmTraitMethodSignatureMismatch, psalmSignature},
	{psalmConstructorSignatureMismatch, psalmSignature},
	{psalmContinueTargetingSwitch, []Code{ContinueTargetingSwitch}},
	{psalmHiddenGeneratorReturn, []Code{HiddenGeneratorReturn}},
	{psalmInvalidGlobal, []Code{InvalidGlobal}},
	{psalmNonVariableReferenceReturn, []Code{NonVariableReferenceReturn}},
	{psalmInvalidTraversableImplementation, []Code{InvalidTraversableImplementation}},
	{psalmAmbiguousConstantInheritance, []Code{AmbiguousConstantInheritance}},
	{psalmNoEnumProperties, []Code{NoEnumProperties}},
	{psalmRiskyCast, []Code{RiskyCast}},
	{psalmImplicitFloatToIntCast, []Code{ImplicitFloatToIntCast}},
	{psalmInvalidLiteralArgument, []Code{InvalidLiteralArgument}},
	{psalmMixedStringOffsetAssignment, []Code{MixedStringOffsetAssignment}},
	{psalmUnsafeGenericInstantiation, []Code{UnsafeGenericInstantiation}},
	{psalmUnusedConstructor, []Code{UnusedConstructor}},
	{psalmImmutableDependency, []Code{ImmutableDependency, ImpureOverride}},
	{psalmMutableDependency, []Code{MutableDependency}},
	{psalmMissingInterfaceContract, []Code{MissingInterfaceContract}},
	{psalmMissingMethodContract, []Code{MissingMethodContract}},
	{psalmCircularInheritance, []Code{CircularInheritance}},
	{psalmUninitializedProperty, psalmUnsetProperties},
	{psalmUninitializedReadonlyProperty, psalmUnsetProperties},
	{psalmInitializationCheck, []Code{InitializationCheck, RedundantIsset, NonNullableCoalesce}},
	{psalmMissingReturnStatement, append(slices.Clip(psalmReturnDeclaration), MissingReturnStatement, MixedReturnCoercion)},
	{psalmImplicitStringCast, []Code{ImplicitStringCast}},
	{psalmUnresolvableConstant, []Code{UnresolvableConstant}},
	{psalmUndefinedTypeAlias, []Code{UndefinedTypeAlias}},
	{psalmArrayKeyCoercion, []Code{ArrayKeyCoercion}},
	{psalmIntMaskComparison, []Code{IntMaskComparison}},
	{psalmUninitializedRead, []Code{UninitializedRead}},
	{psalmIfThisIsMismatch, []Code{IfThisIsMismatch}},
	{psalmRedundantFilterFlag, []Code{RedundantFilterFlag}},
	{psalmUnnecessaryVarAnnotation, []Code{UnnecessaryVarAnnotation}},
	{psalmMissingOverrideAttribute, []Code{MissingOverrideAttribute}},
	{psalmUntypedClassConstant, []Code{UntypedClassConstant}},
	{psalmWeakHash, []Code{WeakHash}},
	{psalmWeakCipher, []Code{WeakCipher}},
	{psalmWeakRandom, []Code{WeakRandom}},
	{psalmInsecureCookie, []Code{InsecureCookie}},
	{psalmExternalEntities, []Code{ExternalEntities}},
	{psalmStringAsClass, []Code{StringAsClass}},
	{psalmMixedAssignment, []Code{MixedAssignment}},
	{psalmForeachReferenceOverwrite, []Code{ForeachReferenceOverwrite}},
	{psalmDuplicateFunction, []Code{DuplicateFunction}},
}

// PsalmIssueTypes gives each issue type of Psalm with the codes that stand for it.
func PsalmIssueTypes() iter.Seq2[string, []Code] { return identifiers(psalmIssueTypes) }

// PsalmRestated gives the issue type that Psalm has already reported where it reports this one
// too: of a value of which a part is unknown it says that it does not match the declared return
// type, and that it is unknown.
func PsalmRestated(issueType string) (string, bool) {
	return psalmInvalidReturnStatement, issueType == psalmMixedReturnStatement
}
