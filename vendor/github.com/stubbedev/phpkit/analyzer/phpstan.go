package analyzer

import "iter"

const (
	idVariableUndefined                              = "variable.undefined"
	idClassNotFound                                  = "class.notFound"
	idInterfaceNotFound                              = "interface.notFound"
	idTraitNotFound                                  = "trait.notFound"
	idFunctionNotFound                               = "function.notFound"
	idMethodNotFound                                 = "method.notFound"
	idStaticMethodNotFound                           = "staticMethod.notFound"
	idPropertyNotFound                               = "property.notFound"
	idStaticPropertyNotFound                         = "staticProperty.notFound"
	idClassConstantNotFound                          = "classConstant.notFound"
	idConstantNotFound                               = "constant.notFound"
	idArgumentsCount                                 = "arguments.count"
	idArgumentType                                   = "argument.type"
	idReturnType                                     = "return.type"
	idMethodNonObject                                = "method.nonObject"
	idStaticMethodNonObject                          = "staticMethod.nonObject"
	idPropertyNonObject                              = "property.nonObject"
	idStaticPropertyNonObject                        = "staticProperty.nonObject"
	idClassConstantNonObject                         = "classConstant.nonObject"
	idVarTagNativeType                               = "varTag.nativeType"
	idPhpDocParseError                               = "phpDoc.parseError"
	idParameterUnresolvableType                      = "parameter.unresolvableType"
	idReturnUnresolvableType                         = "return.unresolvableType"
	idPropertyUnresolvableType                       = "property.unresolvableType"
	idVarTagUnresolvableType                         = "varTag.unresolvableType"
	idIgnoreUnmatched                                = "ignore.unmatched"
	idReturnMissing                                  = "return.missing"
	idDeadCodeUnreachable                            = "deadCode.unreachable"
	idIfAlwaysTrue                                   = "if.alwaysTrue"
	idIfAlwaysFalse                                  = "if.alwaysFalse"
	idElseIfAlwaysTrue                               = "elseif.alwaysTrue"
	idElseIfAlwaysFalse                              = "elseif.alwaysFalse"
	idTernaryAlwaysTrue                              = "ternary.alwaysTrue"
	idTernaryAlwaysFalse                             = "ternary.alwaysFalse"
	idBooleanAndAlwaysTrue                           = "booleanAnd.alwaysTrue"
	idBooleanAndAlwaysFalse                          = "booleanAnd.alwaysFalse"
	idBooleanOrAlwaysTrue                            = "booleanOr.alwaysTrue"
	idBooleanOrAlwaysFalse                           = "booleanOr.alwaysFalse"
	idBooleanAndLeftAlwaysTrue                       = "booleanAnd.leftAlwaysTrue"
	idArrayValuesEmpty                               = "arrayValues.empty"
	idArrayValuesList                                = "arrayValues.list"
	idBooleanAndLeftAlwaysFalse                      = "booleanAnd.leftAlwaysFalse"
	idBooleanAndRightAlwaysTrue                      = "booleanAnd.rightAlwaysTrue"
	idBooleanAndRightAlwaysFalse                     = "booleanAnd.rightAlwaysFalse"
	idBooleanOrLeftAlwaysTrue                        = "booleanOr.leftAlwaysTrue"
	idBooleanOrLeftAlwaysFalse                       = "booleanOr.leftAlwaysFalse"
	idBooleanOrRightAlwaysTrue                       = "booleanOr.rightAlwaysTrue"
	idBooleanOrRightAlwaysFalse                      = "booleanOr.rightAlwaysFalse"
	idBooleanNotAlwaysTrue                           = "booleanNot.alwaysTrue"
	idBooleanNotAlwaysFalse                          = "booleanNot.alwaysFalse"
	idIdenticalAlwaysTrue                            = "identical.alwaysTrue"
	idIdenticalAlwaysFalse                           = "identical.alwaysFalse"
	idNotIdenticalAlwaysTrue                         = "notIdentical.alwaysTrue"
	idNotIdenticalAlwaysFalse                        = "notIdentical.alwaysFalse"
	idEqualAlwaysTrue                                = "equal.alwaysTrue"
	idEqualAlwaysFalse                               = "equal.alwaysFalse"
	idNotEqualAlwaysTrue                             = "notEqual.alwaysTrue"
	idNotEqualAlwaysFalse                            = "notEqual.alwaysFalse"
	idInstanceofAlwaysTrue                           = "instanceof.alwaysTrue"
	idInstanceofAlwaysFalse                          = "instanceof.alwaysFalse"
	idFunctionAlreadyNarrowed                        = "function.alreadyNarrowedType"
	idFunctionImpossible                             = "function.impossibleType"
	idMethodAlreadyNarrowed                          = "method.alreadyNarrowedType"
	idMethodImpossible                               = "method.impossibleType"
	idStaticMethodAlreadyNarrowed                    = "staticMethod.alreadyNarrowedType"
	idStaticMethodImpossible                         = "staticMethod.impossibleType"
	idMatchUnhandled                                 = "match.unhandled"
	idMethodPrivate                                  = "method.private"
	idMethodProtected                                = "method.protected"
	idStaticMethodPrivate                            = "staticMethod.private"
	idStaticMethodProtected                          = "staticMethod.protected"
	idPropertyPrivate                                = "property.private"
	idPropertyProtected                              = "property.protected"
	idAssignPropertyPrivateSet                       = "assign.propertyPrivateSet"
	idAssignPropertyProtectedSet                     = "assign.propertyProtectedSet"
	idStaticPropertyPrivate                          = "staticProperty.private"
	idStaticPropertyProtected                        = "staticProperty.protected"
	idAssignStaticPropertyPrivateSet                 = "assign.staticPropertyPrivateSet"
	idAssignStaticPropertyProtectedSet               = "assign.staticPropertyProtectedSet"
	idClassConstantPrivate                           = "classConstant.private"
	idClassConstantProtected                         = "classConstant.protected"
	idStaticMethodNonStatic                          = "staticMethod.nonStatic"
	idReadOnlyOutOfClass                             = "property.readOnlyAssignOutOfClass"
	idReadOnlyNotInConstructor                       = "property.readOnlyAssignNotInConstructor"
	idAssignPropertyType                             = "assign.propertyType"
	idNewAbstract                                    = "new.abstract"
	idNewInterface                                   = "new.interface"
	idNewEnum                                        = "new.enum"
	idNewNoConstructor                               = "new.noConstructor"
	idNewPrivateConstructor                          = "new.privateConstructor"
	idNewProtectedConstructor                        = "new.protectedConstructor"
	idChildParameterType                             = "method.childParameterType"
	idChildReturnType                                = "method.childReturnType"
	idParentMethodFinal                              = "method.parentMethodFinal"
	idExtendsFinalClass                              = "class.extendsFinal"
	idArgumentUnknown                                = "argument.unknown"
	idOffsetNotFound                                 = "offsetAccess.notFound"
	idOffsetNonAccessible                            = "offsetAccess.nonOffsetAccessible"
	idBinaryOpInvalid                                = "binaryOp.invalid"
	idAssignOpInvalid                                = "assignOp.invalid"
	idEchoNonString                                  = "echo.nonString"
	idPrintNonString                                 = "print.nonString"
	idCastInt                                        = "cast.int"
	idCastDouble                                     = "cast.double"
	idCastString                                     = "cast.string"
	idEncapsedStringPart                             = "encapsedStringPart.nonString"
	idGeneratorValueType                             = "generator.valueType"
	idGeneratorKeyType                               = "generator.keyType"
	idParameterPhpDocType                            = "parameter.phpDocType"
	idReturnPhpDocType                               = "return.phpDocType"
	idMissingGenerics                                = "missingType.generics"
	idMissingIterableValue                           = "missingType.iterableValue"
	idMissingParameter                               = "missingType.parameter"
	idMissingReturn                                  = "missingType.return"
	idMissingProperty                                = "missingType.property"
	idNewStatic                                      = "new.static"
	idGenericsVariance                               = "generics.variance"
	idFunctionVoid                                   = "function.void"
	idMethodVoid                                     = "method.void"
	idStaticMethodVoid                               = "staticMethod.void"
	idCallableVoid                                   = "callable.void"
	idReturnVoid                                     = "return.void"
	idReturnEmpty                                    = "return.empty"
	idReturnNever                                    = "return.never"
	idParameterNotFound                              = "parameter.notFound"
	idSmallerAlwaysTrue                              = "smaller.alwaysTrue"
	idSmallerAlwaysFalse                             = "smaller.alwaysFalse"
	idSmallerOrEqualAlwaysTrue                       = "smallerOrEqual.alwaysTrue"
	idSmallerOrEqualAlwaysFalse                      = "smallerOrEqual.alwaysFalse"
	idGreaterAlwaysTrue                              = "greater.alwaysTrue"
	idGreaterAlwaysFalse                             = "greater.alwaysFalse"
	idGreaterOrEqualAlwaysTrue                       = "greaterOrEqual.alwaysTrue"
	idGreaterOrEqualAlwaysFalse                      = "greaterOrEqual.alwaysFalse"
	idForeachNonIterable                             = "foreach.nonIterable"
	idCallableNonCallable                            = "callable.nonCallable"
	idThrowNotThrowable                              = "throw.notThrowable"
	idUnaryOpInvalid                                 = "unaryOp.invalid"
	idEqualInvalid                                   = "equal.invalid"
	idNotEqualInvalid                                = "notEqual.invalid"
	idSmallerInvalid                                 = "smaller.invalid"
	idSmallerOrEqualInvalid                          = "smallerOrEqual.invalid"
	idGreaterInvalid                                 = "greater.invalid"
	idGreaterOrEqualInvalid                          = "greaterOrEqual.invalid"
	idSpaceshipInvalid                               = "spaceship.invalid"
	idNullCoalesceVariable                           = "nullCoalesce.variable"
	idNullCoalesceOffset                             = "nullCoalesce.offset"
	idNullCoalesceExpr                               = "nullCoalesce.expr"
	idParameterDefaultValue                          = "parameter.defaultValue"
	idPropertyDefaultValue                           = "property.defaultValue"
	idArgumentTemplateType                           = "argument.templateType"
	idGenericsNotSubtype                             = "generics.notSubtype"
	idOffsetInvalidOffset                            = "offsetAccess.invalidOffset"
	idClassMissingExtends                            = "class.missingExtends"
	idClassMissingImplements                         = "class.missingImplements"
	idClassDisallowedSubtype                         = "class.disallowedSubtype"
	idInterfaceDisallowedSubtype                     = "interface.disallowedSubtype"
	idEnumDisallowedSubtype                          = "enum.disallowedSubtype"
	idFunctionResultUnused                           = "function.resultUnused"
	idFunctionResultDiscarded                        = "function.resultDiscarded"
	idMethodResultDiscarded                          = "method.resultDiscarded"
	idStaticResultDiscarded                          = "staticMethod.resultDiscarded"
	idCallableResultDiscarded                        = "callable.resultDiscarded"
	idFunctionInVoidCast                             = "function.inVoidCast"
	idMethodInVoidCast                               = "method.inVoidCast"
	idStaticMethodInVoidCast                         = "staticMethod.inVoidCast"
	idCallableInVoidCast                             = "callable.inVoidCast"
	idAttributeTarget                                = "attribute.target"
	idTraitUnused                                    = "trait.unused"
	idReturnUnusedType                               = "return.unusedType"
	idNullsafeNeverNull                              = "nullsafe.neverNull"
	idGenericsLessTypes                              = "generics.lessTypes"
	idMethodResultUnused                             = "method.resultUnused"
	idStaticMethodResultUnused                       = "staticMethod.resultUnused"
	idNewResultUnused                                = "new.resultUnused"
	idExprResultUnused                               = "expr.resultUnused"
	idCatchNeverThrown                               = "catch.neverThrown"
	idCatchAlreadyCaught                             = "catch.alreadyCaught"
	idTypeAliasTrait                                 = "typeAlias.trait"
	idTypeAliasCircular                              = "typeAlias.circular"
	idTypeAliasNotFound                              = "typeAlias.notFound"
	idThrowsUnusedType                               = "throws.unusedType"
	idThrowsNotThrowable                             = "throws.notThrowable"
	idThrowsVoid                                     = "throws.void"
	idPropertyGetHookNoRead                          = "propertyGetHook.noRead"
	idImpureFunctionCall                             = "impure.functionCall"
	idImpureMethodCall                               = "impure.methodCall"
	idParameterImplicitlyNullable                    = "parameter.implicitlyNullable"
	idNullCoalesceProperty                           = "nullCoalesce.property"
	idNullCoalesceInitializedProperty                = "nullCoalesce.initializedProperty"
	idIssetVariable                                  = "isset.variable"
	idIssetOffset                                    = "isset.offset"
	idIssetProperty                                  = "isset.property"
	idIssetInitializedProperty                       = "isset.initializedProperty"
	idIssetExpr                                      = "isset.expr"
	idEmptyVariable                                  = "empty.variable"
	idEmptyOffset                                    = "empty.offset"
	idEmptyProperty                                  = "empty.property"
	idEmptyInitializedProperty                       = "empty.initializedProperty"
	idEmptyExpr                                      = "empty.expr"
	idInstanceofInvalidExprType                      = "instanceof.invalidExprType"
	idVarTagVariableNotFound                         = "varTag.variableNotFound"
	idVarTagDifferentVariable                        = "varTag.differentVariable"
	idGenericsRequiredTypeAfterOptional              = "generics.requiredTypeAfterOptional"
	idPropertyPhpDocType                             = "property.phpDocType"
	idPropertyOnlyWritten                            = "property.onlyWritten"
	idPropertyUnused                                 = "property.unused"
	idPropertyNeverRead                              = "property.neverRead"
	idPropertyOnlyRead                               = "property.onlyRead"
	idPropertyNeverWritten                           = "property.neverWritten"
	idGenericsNotGeneric                             = "generics.notGeneric"
	idGenericsMoreTypes                              = "generics.moreTypes"
	idOffsetNonArray                                 = "offsetAccess.nonArray"
	idOffsetAssignDim                                = "offsetAssign.dimType"
	idOffsetAssignValue                              = "offsetAssign.valueType"
	idGenericsNotCompatible                          = "generics.notCompatible"
	idRegexpPattern                                  = "regexp.pattern"
	idUnsetOffset                                    = "unset.offset"
	idForeachEmptyArray                              = "foreach.emptyArray"
	idArrayUnpackNonIterable                         = "arrayUnpacking.nonIterable"
	idArgumentUnpackNonIterable                      = "argument.unpackNonIterable"
	idArgumentUnresolvableType                       = "argument.unresolvableType"
	idAssignUnused                                   = "assign.unused"
	idAssignOverwritten                              = "assign.overwritten"
	idPreIncType                                     = "preInc.type"
	idPostIncType                                    = "postInc.type"
	idPreDecType                                     = "preDec.type"
	idPostDecType                                    = "postDec.type"
	idMagicOutOfClass                                = "magicConstant.outOfClass"
	idMagicOutOfTrait                                = "magicConstant.outOfTrait"
	idMagicOutOfFunction                             = "magicConstant.outOfFunction"
	idMagicOutOfNamespace                            = "magicConstant.outOfNamespace"
	idBooleanAndResultUnused                         = "booleanAnd.resultUnused"
	idBooleanOrResultUnused                          = "booleanOr.resultUnused"
	idLogicalAndResultUnused                         = "logicalAnd.resultUnused"
	idLogicalOrResultUnused                          = "logicalOr.resultUnused"
	idLogicalXorResultUnused                         = "logicalXor.resultUnused"
	idTernaryResultUnused                            = "ternary.resultUnused"
	idMatchAlwaysTrue                                = "match.alwaysTrue"
	idMatchAlwaysFalse                               = "match.alwaysFalse"
	idArrayInvalidKey                                = "array.invalidKey"
	idArrayUnpackStringOffset                        = "arrayUnpacking.stringOffset"
	idEnumConstructor                                = "enum.constructor"
	idEnumDestructor                                 = "enum.destructor"
	idEnumMagicMethod                                = "enum.magicMethod"
	idEnumDebugInfoNotSupported                      = "enum.debugInfoNotSupported"
	idEnumMethodRedeclaration                        = "enum.methodRedeclaration"
	idEnumSerializable                               = "enum.serializable"
	idEnumDuplicateValue                             = "enum.duplicateValue"
	idClassExtendsEnum                               = "class.extendsEnum"
	idClassExtendsInterface                          = "class.extendsInterface"
	idClassExtendsTrait                              = "class.extendsTrait"
	idClassImplementsClass                           = "classImplements.class"
	idClassImplementsTrait                           = "classImplements.trait"
	idClassImplementsEnum                            = "classImplements.enum"
	idEnumImplementsClass                            = "enumImplements.class"
	idEnumImplementsTrait                            = "enumImplements.trait"
	idEnumImplementsEnum                             = "enumImplements.enum"
	idInterfaceExtendsClass                          = "interfaceExtends.class"
	idInterfaceExtendsTrait                          = "interfaceExtends.trait"
	idInterfaceExtendsEnum                           = "interfaceExtends.enum"
	idTraitUseClass                                  = "traitUse.class"
	idTraitUseInterface                              = "traitUse.interface"
	idTraitUseEnum                                   = "traitUse.enum"
	idClassReadOnly                                  = "class.readOnly"
	idClassNonReadOnly                               = "class.nonReadOnly"
	idClassDuplicateMethod                           = "class.duplicateMethod"
	idClassDuplicateProperty                         = "class.duplicateProperty"
	idClassDuplicateConstant                         = "class.duplicateConstant"
	idEnumDuplicateMethod                            = "enum.duplicateMethod"
	idEnumDuplicateConstant                          = "enum.duplicateConstant"
	idEnumDuplicateEnumCase                          = "enum.duplicateEnumCase"
	idInterfaceDuplicateMethod                       = "interface.duplicateMethod"
	idInterfaceDuplicateConstant                     = "interface.duplicateConstant"
	idInterfaceDuplicateProperty                     = "interface.duplicateProperty"
	idTraitDuplicateMethod                           = "trait.duplicateMethod"
	idTraitDuplicateProperty                         = "trait.duplicateProperty"
	idTraitDuplicateConstant                         = "trait.duplicateConstant"
	idPropertyStatic                                 = "property.static"
	idPropertyNonStatic                              = "property.nonStatic"
	idPropertyReadOnly                               = "property.readOnly"
	idPropertyReadWrite                              = "property.readWrite"
	idPropertyNotReadable                            = "property.notReadable"
	idPropertyNotWritable                            = "property.notWritable"
	idPropertyVisibility                             = "property.visibility"
	idPropertySetVisibility                          = "property.setVisibility"
	idPropertyNativeType                             = "property.nativeType"
	idPropertyMissingNativeType                      = "property.missingNativeType"
	idPropertyExtraNativeType                        = "property.extraNativeType"
	idPropertyParentPropertyFinal                    = "property.parentPropertyFinal"
	idClassConstantFinal                             = "classConstant.final"
	idClassConstantNonFinal                          = "classConstant.nonFinal"
	idClassConstantVisibility                        = "classConstant.visibility"
	idClassConstantNativeType                        = "classConstant.nativeType"
	idClassConstantMissingNativeType                 = "classConstant.missingNativeType"
	idClassConstantValue                             = "classConstant.value"
	idAssignPropertyReadOnly                         = "assign.propertyReadOnly"
	idPropertyWriteOnly                              = "property.writeOnly"
	idPropertySetHookNativeParameterType             = "propertySetHook.nativeParameterType"
	idClassConstantOnTrait                           = "classConstant.onTrait"
	idClassConstantNameType                          = "classConstant.nameType"
	idClassDeprecatedAttribute                       = "class.deprecatedAttribute"
	idEnumDeprecatedAttribute                        = "enum.deprecatedAttribute"
	idInterfaceDeprecatedAttribute                   = "interface.deprecatedAttribute"
	idTraitDeprecatedAttribute                       = "trait.deprecatedAttribute"
	idClassAllowDynamicPropertiesReadonly            = "class.allowDynamicPropertiesReadonly"
	idEnumAllowDynamicProperties                     = "enum.allowDynamicProperties"
	idInterfaceAllowDynamicProperties                = "interface.allowDynamicProperties"
	idTraitAllowDynamicProperties                    = "trait.allowDynamicProperties"
	idClassConstantOverrideAttribute                 = "classConstant.overrideAttribute"
	idEnumCaseOverrideAttribute                      = "enum.caseOverrideAttribute"
	idPropertyOverrideAttribute                      = "property.overrideAttribute"
	idAttributeNonRepeatable                         = "attribute.nonRepeatable"
	idAttributeNotAttribute                          = "attribute.notAttribute"
	idArgumentNamedNotSupported                      = "argument.namedNotSupported"
	idArgumentMissing                                = "argument.missing"
	idArgumentUnknownDefaultValue                    = "argument.unknownDefaultValue"
	idArgumentDuplicate                              = "argument.duplicate"
	idArgumentNamed                                  = "argument.named"
	idParameterRequiredAfterOptional                 = "parameter.requiredAfterOptional"
	idCastDeprecated                                 = "cast.deprecated"
	idAttributeDeprecated                            = "attribute.deprecated"
	idAttributeInternalClass                         = "attribute.internalClass"
	idBacktickDeprecated                             = "backtick.deprecated"
	idFinallyDeprecatedReturn                        = "finally.deprecatedReturn"
	idFinallyExitPoint                               = "finally.exitPoint"
	idClassSerializable                              = "class.serializable"
	idMethodTentativeReturnType                      = "method.tentativeReturnType"
	idMethodFinalPrivate                             = "method.finalPrivate"
	idArgumentUnused                                 = "argument.unused"
	idCloneNonObject                                 = "clone.nonObject"
	idPipeByRef                                      = "pipe.byRef"
	idParameterUnresolvableNativeType                = "parameter.unresolvableNativeType"
	idAttributeNotFound                              = "attribute.notFound"
	idAttributeNoConstructor                         = "attribute.noConstructor"
	idAttributeConstructorNotPublic                  = "attribute.constructorNotPublic"
	idPropertyOverride                               = "property.override"
	idClassConstantOverride                          = "classConstant.override"
	idEnumCaseOverride                               = "enum.caseOverride"
	idPropertyAssignByRef                            = "property.assignByRef"
	idAssignReadOnlyProperty                         = "assign.readOnlyProperty"
	idPropertySetHookParameterType                   = "propertySetHook.parameterType"
	idParameterNoParent                              = "parameter.noParent"
	idReturnNoParent                                 = "return.noParent"
	idReturnUnresolvableNativeType                   = "return.unresolvableNativeType"
	idPropertyUnresolvableNativeType                 = "property.unresolvableNativeType"
	idParameterMissing                               = "parameter.missing"
	idParameterByRef                                 = "parameter.byRef"
	idParameterNotByRef                              = "parameter.notByRef"
	idParameterNotOptional                           = "parameter.notOptional"
	idParameterNotVariadic                           = "parameter.notVariadic"
	idParameterVariadic                              = "parameter.variadic"
	idMethodStatic                                   = "method.static"
	idMethodNonStatic                                = "method.nonStatic"
	idMethodAbstractOverridingNonAbstract            = "method.abstractOverridingNonAbstract"
	idMethodReturnByRef                              = "method.returnByRef"
	idMethodVisibility                               = "method.visibility"
	idInterfaceTraitUse                              = "interface.traitUse"
	idClassExtendsFinalByPhpDoc                      = "class.extendsFinalByPhpDoc"
	idParameterDuplicate                             = "parameter.duplicate"
	idClosureUseDuplicate                            = "closure.useDuplicate"
	idPropertyAbstractFinal                          = "property.abstractFinal"
	idPropertyVirtualDefault                         = "property.virtualDefault"
	idPropertyAbstractInInterface                    = "property.abstractInInterface"
	idPropertyAbstractFinalHook                      = "property.abstractFinalHook"
	idPropertyReadOnlyByPhpDocDefaultValue           = "property.readOnlyByPhpDocDefaultValue"
	idMethodAbstract                                 = "method.abstract"
	idConstructorReturnType                          = "constructor.returnType"
	idConsistentConstructorPrivate                   = "consistentConstructor.private"
	idPropertyParentPropertyFinalByPhpDoc            = "property.parentPropertyFinalByPhpDoc"
	idPropertyAbstractOverridingNonAbstractHook      = "property.abstractOverridingNonAbstractHook"
	idClassConstantType                              = "classConstant.type"
	idEnumCaseOverridesFinal                         = "enum.caseOverridesFinal"
	idEnumCaseNativeType                             = "enum.caseNativeType"
	idAttributeAbstract                              = "attribute.abstract"
	idAttributeInterface                             = "attribute.interface"
	idAttributeTrait                                 = "attribute.trait"
	idAttributeEnum                                  = "attribute.enum"
	idMethodParentMethodFinalByPhpDoc                = "method.parentMethodFinalByPhpDoc"
	idClassNameCase                                  = "class.nameCase"
	idInterfaceNameCase                              = "interface.nameCase"
	idTraitNameCase                                  = "trait.nameCase"
	idEnumNameCase                                   = "enum.nameCase"
	idFunctionNameCase                               = "function.nameCase"
	idMethodNameCase                                 = "method.nameCase"
	idStaticMethodNameCase                           = "staticMethod.nameCase"
	idClassConstantPhpDocType                        = "classConstant.phpDocType"
	idMethodMissingOverride                          = "method.missingOverride"
	idPropertyMissingOverride                        = "property.missingOverride"
	idClassConstantMissingOverride                   = "classConstant.missingOverride"
	idMethodOverride                                 = "method.override"
	idParameterSuperglobal                           = "parameter.superglobal"
	idParameterThis                                  = "parameter.this"
	idClosureUseThis                                 = "closure.useThis"
	idClosureUseSuperGlobal                          = "closure.useSuperGlobal"
	idAssignThis                                     = "assign.this"
	idGlobalThis                                     = "global.this"
	idStaticThis                                     = "static.this"
	idAssignInvalidExpr                              = "assign.invalidExpr"
	idGotoLabelUndefined                             = "goto.labelUndefined"
	idBreakOutOfLoop                                 = "break.outOfLoop"
	idContinueOutOfLoop                              = "continue.outOfLoop"
	idLabelUnused                                    = "label.unused"
	idClassNoParent                                  = "class.noParent"
	idOutOfClassSelf                                 = "outOfClass.self"
	idOutOfClassStatic                               = "outOfClass.static"
	idOutOfClassParent                               = "outOfClass.parent"
	idFunctionInner                                  = "function.inner"
	idDeclareStrictTypesNotFirst                     = "declareStrictTypes.notFirst"
	idDeclareStrictTypesValue                        = "declareStrictTypes.value"
	idUnsetReadOnlyProperty                          = "unset.readOnlyProperty"
	idUnsetReadOnlyPropertyByPhpDoc                  = "unset.readOnlyPropertyByPhpDoc"
	idUnsetHookedProperty                            = "unset.hookedProperty"
	idUnsetPossiblyHookedProperty                    = "unset.possiblyHookedProperty"
	idUnsetVariable                                  = "unset.variable"
	idStaticClassAccessPrivateConstant               = "staticClassAccess.privateConstant"
	idStaticClassAccessPrivateMethod                 = "staticClassAccess.privateMethod"
	idStaticClassAccessPrivateProperty               = "staticClassAccess.privateProperty"
	idPropertyStaticAccess                           = "property.staticAccess"
	idStaticPropertyNonStaticAccess                  = "staticProperty.nonStaticAccess"
	idInstanceofTrait                                = "instanceof.trait"
	idNewTrait                                       = "new.trait"
	idPropertyTrait                                  = "property.trait"
	idParameterTrait                                 = "parameter.trait"
	idReturnTrait                                    = "return.trait"
	idCatchNotThrowable                              = "catch.notThrowable"
	idClassNameInUse                                 = "class.nameInUse"
	idInterfaceNameInUse                             = "interface.nameInUse"
	idTraitNameInUse                                 = "trait.nameInUse"
	idEnumNameInUse                                  = "enum.nameInUse"
	idMethodTagTrait                                 = "methodTag.trait"
	idPropertyTagTrait                               = "propertyTag.trait"
	idUseNameInUse                                   = "use.nameInUse"
	idEqualNotAllowed                                = "equal.notAllowed"
	idNotEqualNotAllowed                             = "notEqual.notAllowed"
	idBooleanAndLeftNotBoolean                       = "booleanAnd.leftNotBoolean"
	idBooleanAndRightNotBoolean                      = "booleanAnd.rightNotBoolean"
	idLogicalAndLeftNotBoolean                       = "logicalAnd.leftNotBoolean"
	idLogicalAndRightNotBoolean                      = "logicalAnd.rightNotBoolean"
	idBooleanOrLeftNotBoolean                        = "booleanOr.leftNotBoolean"
	idBooleanOrRightNotBoolean                       = "booleanOr.rightNotBoolean"
	idLogicalOrLeftNotBoolean                        = "logicalOr.leftNotBoolean"
	idLogicalOrRightNotBoolean                       = "logicalOr.rightNotBoolean"
	idBooleanNotExprNotBoolean                       = "booleanNot.exprNotBoolean"
	idDoWhileCondNotBoolean                          = "doWhile.condNotBoolean"
	idWhileCondNotBoolean                            = "while.condNotBoolean"
	idIfCondNotBoolean                               = "if.condNotBoolean"
	idElseifCondNotBoolean                           = "elseif.condNotBoolean"
	idTernaryCondNotBoolean                          = "ternary.condNotBoolean"
	idVariableDynamicName                            = "variable.dynamicName"
	idPropertyDynamicName                            = "property.dynamicName"
	idMethodDynamicName                              = "method.dynamicName"
	idStaticMethodDynamicName                        = "staticMethod.dynamicName"
	idStaticPropertyDynamicName                      = "staticProperty.dynamicName"
	idEmptyNotAllowed                                = "empty.notAllowed"
	idBacktickNotAllowed                             = "backtick.notAllowed"
	idTernaryShortNotAllowed                         = "ternary.shortNotAllowed"
	idCastUseless                                    = "cast.useless"
	idPlusLeftNonNumeric                             = "plus.leftNonNumeric"
	idPlusRightNonNumeric                            = "plus.rightNonNumeric"
	idMinusLeftNonNumeric                            = "minus.leftNonNumeric"
	idMinusRightNonNumeric                           = "minus.rightNonNumeric"
	idMulLeftNonNumeric                              = "mul.leftNonNumeric"
	idMulRightNonNumeric                             = "mul.rightNonNumeric"
	idDivLeftNonNumeric                              = "div.leftNonNumeric"
	idDivRightNonNumeric                             = "div.rightNonNumeric"
	idModLeftNonNumeric                              = "mod.leftNonNumeric"
	idModRightNonNumeric                             = "mod.rightNonNumeric"
	idPowLeftNonNumeric                              = "pow.leftNonNumeric"
	idPowRightNonNumeric                             = "pow.rightNonNumeric"
	idUnaryMinusNonNumeric                           = "unaryMinus.nonNumeric"
	idUnaryPlusNonNumeric                            = "unaryPlus.nonNumeric"
	idPreIncNonNumeric                               = "preInc.nonNumeric"
	idPreDecNonNumeric                               = "preDec.nonNumeric"
	idPostIncNonNumeric                              = "postInc.nonNumeric"
	idPostDecNonNumeric                              = "postDec.nonNumeric"
	idStaticMethodDynamicCall                        = "staticMethod.dynamicCall"
	idConstructorCall                                = "constructor.call"
	idConstructorMissingParentCall                   = "constructor.missingParentCall"
	idFunctionStrict                                 = "function.strict"
	idArrayFilterStrict                              = "arrayFilter.strict"
	idVariableImplicitArray                          = "variable.implicitArray"
	idSwitchType                                     = "switch.type"
	idArrayDuplicateKey                              = "array.duplicateKey"
	idMethodUnused                                   = "method.unused"
	idClassConstantUnused                            = "classConstant.unused"
	idArrayFilterEmpty                               = "arrayFilter.empty"
	idArrayFilterSame                                = "arrayFilter.same"
	idArrayFilterAlwaysEmpty                         = "arrayFilter.alwaysEmpty"
	idFunctionUselessReturnValue                     = "function.uselessReturnValue"
	idArgumentByRef                                  = "argument.byRef"
	idGeneratorOutOfFunction                         = "generator.outOfFunction"
	idGeneratorReturnType                            = "generator.returnType"
	idGeneratorVoid                                  = "generator.void"
	idMatchVoid                                      = "match.void"
	idGeneratorNonIterable                           = "generator.nonIterable"
	idPropertyReadOnlyAssignNotOnThis                = "property.readOnlyAssignNotOnThis"
	idPropertyReadOnlyAssignByRef                    = "property.readOnlyAssignByRef"
	idPropertyUninitialized                          = "property.uninitialized"
	idPropertyUninitializedReadonly                  = "property.uninitializedReadonly"
	idPropertyUninitializedReadonlyByPhpDoc          = "property.uninitializedReadonlyByPhpDoc"
	idNewNonObject                                   = "new.nonObject"
	idEnumGeneric                                    = "enum.generic"
	idEnumCaseType                                   = "enum.caseType"
	idMethodStaticCall                               = "method.staticCall"
	idNewStaticInAbstractClassStaticMethod           = "new.staticInAbstractClassStaticMethod"
	idPropertyReadOnlyByPhpDocAssignNotOnThis        = "property.readOnlyByPhpDocAssignNotOnThis"
	idPropertyReadOnlyByPhpDocAssignOutOfClass       = "property.readOnlyByPhpDocAssignOutOfClass"
	idPropertyReadOnlyByPhpDocAssignNotInConstructor = "property.readOnlyByPhpDocAssignNotInConstructor"
	idPropertyReadOnlyByPhpDocAssignByRef            = "property.readOnlyByPhpDocAssignByRef"
	idVarTagMisplaced                                = "varTag.misplaced"
	idVarTagMultipleTags                             = "varTag.multipleTags"
	idVarTagNoVariable                               = "varTag.noVariable"
	idRequireExtendsDuplicate                        = "requireExtends.duplicate"
	idRequireExtendsNonObject                        = "requireExtends.nonObject"
	idRequireExtendsInterface                        = "requireExtends.interface"
	idRequireExtendsTrait                            = "requireExtends.trait"
	idRequireExtendsEnum                             = "requireExtends.enum"
	idRequireExtendsFinalClass                       = "requireExtends.finalClass"
	idRequireExtendsOnClass                          = "requireExtends.onClass"
	idRequireExtendsOnEnum                           = "requireExtends.onEnum"
	idRequireImplementsClass                         = "requireImplements.class"
	idRequireImplementsTrait                         = "requireImplements.trait"
	idRequireImplementsEnum                          = "requireImplements.enum"
	idRequireImplementsNonObject                     = "requireImplements.nonObject"
	idRequireImplementsOnClass                       = "requireImplements.onClass"
	idRequireImplementsOnInterface                   = "requireImplements.onInterface"
	idRequireImplementsOnEnum                        = "requireImplements.onEnum"
	idSealedOnTrait                                  = "sealed.onTrait"
	idSealedOnEnum                                   = "sealed.onEnum"
	idSealedNonObject                                = "sealed.nonObject"
	idMixinNonObject                                 = "mixin.nonObject"
	idMethodShadowTemplate                           = "method.shadowTemplate"
	idMethodTagShadowTemplate                        = "methodTag.shadowTemplate"
	idGenericsExistingTypeAlias                      = "generics.existingTypeAlias"
	idMethodTemplateTypeNotInParameter               = "method.templateTypeNotInParameter"
	idLogicalAndAlwaysTrue                           = "logicalAnd.alwaysTrue"
	idLogicalAndLeftAlwaysTrue                       = "logicalAnd.leftAlwaysTrue"
	idLogicalAndRightAlwaysTrue                      = "logicalAnd.rightAlwaysTrue"
	idLogicalOrAlwaysTrue                            = "logicalOr.alwaysTrue"
	idLogicalOrLeftAlwaysTrue                        = "logicalOr.leftAlwaysTrue"
	idLogicalOrRightAlwaysTrue                       = "logicalOr.rightAlwaysTrue"
	idLogicalXorLeftAlwaysTrue                       = "logicalXor.leftAlwaysTrue"
	idLogicalXorRightAlwaysTrue                      = "logicalXor.rightAlwaysTrue"
	idLogicalAndAlwaysFalse                          = "logicalAnd.alwaysFalse"
	idLogicalAndLeftAlwaysFalse                      = "logicalAnd.leftAlwaysFalse"
	idLogicalAndRightAlwaysFalse                     = "logicalAnd.rightAlwaysFalse"
	idLogicalOrAlwaysFalse                           = "logicalOr.alwaysFalse"
	idLogicalOrLeftAlwaysFalse                       = "logicalOr.leftAlwaysFalse"
	idLogicalOrRightAlwaysFalse                      = "logicalOr.rightAlwaysFalse"
	idLogicalXorLeftAlwaysFalse                      = "logicalXor.leftAlwaysFalse"
	idLogicalXorRightAlwaysFalse                     = "logicalXor.rightAlwaysFalse"
	idWhileAlwaysTrue                                = "while.alwaysTrue"
	idDoWhileAlwaysTrue                              = "doWhile.alwaysTrue"
	idWhileAlwaysFalse                               = "while.alwaysFalse"
	idDoWhileAlwaysFalse                             = "doWhile.alwaysFalse"
	idClassConstantNameNotString                     = "classConstant.nameNotString"
	idGenericsNoParent                               = "generics.noParent"
	idGenericsWrongParent                            = "generics.wrongParent"
	idSelfOutStatic                                  = "selfOut.static"
	idAssertNonBool                                  = "assert.nonBool"
	idCallableInaccessibleMethod                     = "callable.inaccessibleMethod"
	idArgumentSprintf                                = "argument.sprintf"
	idArgumentPrintf                                 = "argument.printf"
	idArgumentVsprintf                               = "argument.vsprintf"
	idArgumentVprintf                                = "argument.vprintf"
	idArgumentSscanf                                 = "argument.sscanf"
	idArgumentFscanf                                 = "argument.fscanf"
	idStaticMethodCallToAbstract                     = "staticMethod.callToAbstract"
	idMethodCallToAbstract                           = "method.callToAbstract"
	idAssignUnusedFlow                               = "assign.unusedFlow"
	idVariableUnused                                 = "variable.unused"
	idAssignRedundant                                = "assign.redundant"
	idPreIncUnused                                   = "preInc.unused"
	idPostIncUnused                                  = "postInc.unused"
	idPreDecUnused                                   = "preDec.unused"
	idPostDecUnused                                  = "postDec.unused"
	idPreIncOverwritten                              = "preInc.overwritten"
	idPostIncOverwritten                             = "postInc.overwritten"
	idPreDecOverwritten                              = "preDec.overwritten"
	idPostDecOverwritten                             = "postDec.overwritten"
	idPreIncUnusedFlow                               = "preInc.unusedFlow"
	idPostIncUnusedFlow                              = "postInc.unusedFlow"
	idPreDecUnusedFlow                               = "preDec.unusedFlow"
	idPostDecUnusedFlow                              = "postDec.unusedFlow"
	idForeachUnusedValue                             = "foreach.unusedValue"
	idForeachValueOverwritten                        = "foreach.valueOverwritten"
	idForeachUnusedValueFlow                         = "foreach.unusedValueFlow"
	idForeachUnusedKey                               = "foreach.unusedKey"
	idForeachKeyOverwritten                          = "foreach.keyOverwritten"
	idForeachUnusedKeyFlow                           = "foreach.unusedKeyFlow"
	idCatchUnusedVariableFlow                        = "catch.unusedVariableFlow"
	idArrayUnusedOffset                              = "array.unusedOffset"
	idArrayOffsetOverwritten                         = "array.offsetOverwritten"
	idArrayUnusedOffsetFlow                          = "array.unusedOffsetFlow"
	idForeachValueOverwrite                          = "foreach.valueOverwrite"
	idForeachKeyOverwrite                            = "foreach.keyOverwrite"
	idForVariableOverwrite                           = "for.variableOverwrite"
	idImpureEcho                                     = "impure.echo"
	idImpurePrint                                    = "impure.print"
	idImpureBetweenPhpTags                           = "impure.betweenPhpTags"
	idImpureEval                                     = "impure.eval"
	idImpureInclude                                  = "impure.include"
	idImpureRequire                                  = "impure.require"
	idImpureExit                                     = "impure.exit"
	idImpureDie                                      = "impure.die"
	idImpureShellExec                                = "impure.shellExec"
	idImpureGlobal                                   = "impure.global"
	idImpureStatic                                   = "impure.static"
	idImpureSuperglobal                              = "impure.superglobal"
	idImpureStaticPropertyAccess                     = "impure.staticPropertyAccess"
	idImpurePropertyAssign                           = "impure.propertyAssign"
	idPossiblyImpurePropertyAssignByRef              = "possiblyImpure.propertyAssignByRef"
	idImpurePropertyUnset                            = "impure.propertyUnset"
	idImpureYield                                    = "impure.yield"
	idImpureYieldFrom                                = "impure.yieldFrom"
	idImpureNew                                      = "impure.new"
	idPossiblyImpureFunctionCall                     = "possiblyImpure.functionCall"
	idPossiblyImpureMethodCall                       = "possiblyImpure.methodCall"
	idPossiblyImpureNew                              = "possiblyImpure.new"
	idPureFunctionRedundantUnlessCallable            = "pureFunction.redundantUnlessCallable"
	idPureMethodRedundantUnlessCallable              = "pureMethod.redundantUnlessCallable"
	idPureFunctionNonOptionalParameterPassed         = "pureFunction.nonOptionalParameterPassed"
	idPureMethodNonOptionalParameterPassed           = "pureMethod.nonOptionalParameterPassed"
	idPureFunctionUnlessByValue                      = "pureFunction.parameterPassedNotByRef"
	idPureMethodUnlessByValue                        = "pureMethod.parameterPassedNotByRef"
	idPureFunctionParameterByRef                     = "pureFunction.parameterByRef"
	idPureMethodParameterByRef                       = "pureMethod.parameterByRef"
	idPureFunctionVoid                               = "pureFunction.void"
	idPureMethodVoid                                 = "pureMethod.void"
	idImpureFunctionPure                             = "impureFunction.pure"
	idImpureMethodPure                               = "impureMethod.pure"
	idVoidPure                                       = "void.pure"
	idMethodImpure                                   = "method.impure"
	idMethodImpureOverridePureUnlessCallable         = "method.impureOverridePureUnlessCallable"
	idMethodImpureOverrideConditional                = "method.impureOverridePureUnlessParameterPassed"
	idPropertyNameNotString                          = "property.nameNotString"
	idMethodNameNotString                            = "method.nameNotString"
	idStaticMethodNameNotString                      = "staticMethod.nameNotString"
	idStaticPropertyNameNotString                    = "staticProperty.nameNotString"
	idVariableNameNotString                          = "variable.nameNotString"
	idNullCoalesceUnnecessary                        = "nullCoalesce.unnecessary"
	idSwitchDuplicateCase                            = "switch.duplicateCase"
	idSwitchAlwaysTrue                               = "switch.alwaysTrue"
	idSwitchAlwaysFalse                              = "switch.alwaysFalse"
	idSortArrayEmpty                                 = "sortArray.empty"
	idSortArrayList                                  = "sortArray.list"
	idSortArrayNoop                                  = "sortArray.noop"
	idArgumentReplaceCount                           = "argument.replaceCount"
	idFunctionImpossibleHaystackValue                = "function.impossibleHaystackValue"
	idParameterByRefType                             = "parameterByRef.type"
	idParamOutType                                   = "paramOut.type"
	idParameterByRefUnusedType                       = "parameterByRef.unusedType"
	idParamOutUnusedType                             = "paramOut.unusedType"
	idPropertyUnusedType                             = "property.unusedType"
	idReturnTooWideBool                              = "return.tooWideBool"
	idPropertyTooWideBool                            = "property.tooWideBool"
	idParameterByRefTooWideBool                      = "parameterByRef.tooWideBool"
	idParamOutTooWideBool                            = "paramOut.tooWideBool"
	idWhitespaceBom                                  = "whitespace.bom"
	idWhitespaceFileEnd                              = "whitespace.fileEnd"
	idGenericsNotSupportedBound                      = "generics.notSupportedBound"
	idVarTagType                                     = "varTag.type"
	idGenericsCircularBound                          = "generics.circularBound"
	idGenericsCircularDefault                        = "generics.circularDefault"
	idGenericsExistingClass                          = "generics.existingClass"
	idGenericsInterfaceConflict                      = "generics.interfaceConflict"
	idGenericsTemplateDefaultOutOfBounds             = "generics.templateDefaultOutOfBounds"
	idGenericsTrait                                  = "generics.trait"
	idGenericsTraitBound                             = "generics.traitBound"
	idGenericsCallSiteVarianceConflict               = "generics.callSiteVarianceConflict"
	idGenericsCallSiteVarianceNotAllowed             = "generics.callSiteVarianceNotAllowed"
	idGenericsCallSiteVarianceRedundant              = "generics.callSiteVarianceRedundant"
	idFunctionVariance                               = "function.variance"
	idMethodVariance                                 = "method.variance"
	idConditionalTypeAlwaysTrue                      = "conditionalType.alwaysTrue"
	idConditionalTypeAlwaysFalse                     = "conditionalType.alwaysFalse"
	idConditionalTypeSubjectNotFound                 = "conditionalType.subjectNotFound"
	idAssignByRefForeachExpr                         = "assign.byRefForeachExpr"
	idSelfOutType                                    = "selfOut.type"
	idSelfOutTrait                                   = "selfOut.trait"
	idMixinTrait                                     = "mixin.trait"
	idVarTagTrait                                    = "varTag.trait"
	idOffsetAccessNoDim                              = "offsetAccess.noDim"
	idPropertySetHookNoAssign                        = "propertySetHook.noAssign"
	idPropertyBackedGetHookByRef                     = "property.backedGetHookByRef"
	idReturnByRefFinally                             = "return.byRefFinally"
	idGeneratorSendType                              = "generator.sendType"
	idFilterVarNullOnFailureAndThrowOnFailure        = "filterVar.nullOnFailureAndThrowOnFailure"
	idClassConstantDynamicString                     = "classConstant.dynamicString"
	idNewDateTime                                    = "new.dateTime"
	idNewDateTimeImmutable                           = "new.dateTimeImmutable"
	idNewDateInterval                                = "new.dateInterval"
	idFunctionUnusedParameter                        = "function.unusedParameter"
	idMethodUnusedParameter                          = "method.unusedParameter"
	idFunctionUnusedParameterFlow                    = "function.unusedParameterFlow"
	idMethodUnusedParameterFlow                      = "method.unusedParameterFlow"
	idConstructorUnusedParameter                     = "constructor.unusedParameter"
	idConstructorUnusedParameterFlow                 = "constructor.unusedParameterFlow"
	idTypeAliasDuplicate                             = "typeAlias.duplicate"
	idTypeAliasInvalidName                           = "typeAlias.invalidName"
	idTypeAliasInvalidType                           = "typeAlias.invalidType"
	idTypeAliasUnresolvableType                      = "typeAlias.unresolvableType"
	idTypeAliasShadowTemplate                        = "typeAlias.shadowTemplate"
	idTypeAliasImportedTemplateType                  = "typeAlias.importedTemplateType"
	idAssertAlreadyNarrowedType                      = "assert.alreadyNarrowedType"
	idAssertImpossibleType                           = "assert.impossibleType"
	idMethodChildAssertType                          = "method.childAssertType"
	idAssertUnknownExpr                              = "assert.unknownExpr"
	idAssertUnresolvableType                         = "assert.unresolvableType"
	idAssertTrait                                    = "assert.trait"
	idAssertProperty                                 = "assert.property"
	idAssertSetHook                                  = "assert.setHook"
	idSelfOutUnresolvableType                        = "selfOut.unresolvableType"
	idParamClosureThisNonClosure                     = "paramClosureThis.nonClosure"
	idParamImmediatelyInvokedCallableNonCallable     = "paramImmediatelyInvokedCallable.nonCallable"
	idParamLaterInvokedCallableNonCallable           = "paramLaterInvokedCallable.nonCallable"
	idPhpDocPhpstanTag                               = "phpDoc.phpstanTag"
	idAssignReadOnlyPropertyByPhpDoc                 = "assign.readOnlyPropertyByPhpDoc"
	idArgumentStaticClosure                          = "argument.staticClosure"
	idArgumentInvalidPregQuote                       = "argument.invalidPregQuote"
	idFunctionUnresolvableReturnType                 = "function.unresolvableReturnType"
	idMethodUnresolvableReturnType                   = "method.unresolvableReturnType"
	idStaticMethodUnresolvableReturnType             = "staticMethod.unresolvableReturnType"
	idCallableUnresolvableReturnType                 = "callable.unresolvableReturnType"
	idGenericsUnresolvable                           = "generics.unresolvable"
	idMixinUnresolvableType                          = "mixin.unresolvableType"
	idPropertyTagUnresolvableType                    = "propertyTag.unresolvableType"
	idMethodTagUnresolvableType                      = "methodTag.unresolvableType"
	idClassConstantUnresolvableType                  = "classConstant.unresolvableType"
	idClassConstantInternal                          = "classConstant.internal"
	idFunctionInternal                               = "function.internal"
	idMethodInternal                                 = "method.internal"
	idPropertyInternal                               = "property.internal"
	idStaticMethodInternal                           = "staticMethod.internal"
	idStaticPropertyInternal                         = "staticProperty.internal"
	idNewInternalClass                               = "new.internalClass"
	idTraitUseInternalTrait                          = "traitUse.internalTrait"
	idClosureUnusedUse                               = "closure.unusedUse"
	idClosureUnusedUseFlow                           = "closure.unusedUseFlow"
	idCallableNotSupported                           = "callable.notSupported"
	idClassPrefixed                                  = "class.prefixed"
)

type identifier struct {
	name  string
	codes []Code
}

var (
	undefinedVariable   = []Code{UndefinedVariable, PossiblyUndefinedVariable}
	nonExistentClass    = []Code{NonExistentClass}
	nonExistentMethod   = []Code{NonExistentMethod, NonExistentMagicMethod}
	nonExistentProp     = []Code{NonExistentProperty, NonExistentMagicProperty}
	argumentCount       = []Code{TooFewArguments, TooManyArguments}
	argumentType        = []Code{InvalidArgument, PossiblyInvalidArgument, UncastableArrayValues, InvalidPlaceholderValue}
	returnType          = []Code{InvalidReturnStatement, PossiblyInvalidReturnStatement}
	textConversion      = []Code{ArrayToStringConversion, ObjectToStringConversion, MixedConversion}
	methodOnNonObject   = []Code{NullMethodCall, PossiblyNullMethodCall, InvalidMethodCall, PossiblyInvalidMethodCall, MixedMethodCall}
	readOnNonObject     = []Code{NullPropertyAccess, PossiblyNullPropertyAccess, InvalidPropertyAccess, PossiblyInvalidPropertyAccess, MixedPropertyAccess}
	invalidDocblock     = []Code{InvalidDocblock}
	unresolvableDocType = []Code{InvalidDocblock, UnresolvableConstant, InvalidDocblockTag}
)

var phpstanIdentifiers = []identifier{
	{idVariableUndefined, undefinedVariable},
	{idClassNotFound, nonExistentClass},
	{idInterfaceNotFound, nonExistentClass},
	{idTraitNotFound, nonExistentClass},
	{idFunctionNotFound, []Code{NonExistentFunction}},
	{idMethodNotFound, nonExistentMethod},
	{idStaticMethodNotFound, nonExistentMethod},
	{idPropertyNotFound, nonExistentProp},
	{idStaticPropertyNotFound, nonExistentProp},
	{idClassConstantNotFound, []Code{NonExistentClassConstant}},
	{idConstantNotFound, []Code{NonExistentConstant}},
	{idArgumentsCount, argumentCount},
	{idArgumentType, argumentType},
	{idReturnType, returnType},
	{idMethodNonObject, methodOnNonObject},
	{idStaticMethodNonObject, methodOnNonObject},
	{idPropertyNonObject, readOnNonObject},
	{idStaticPropertyNonObject, readOnNonObject},
	{idClassConstantNonObject, []Code{InvalidClassConstantFetch, PossiblyNullClassConstantFetch, MixedClassConstantFetch}},
	{idVarTagNativeType, []Code{MismatchingDocblockVarType}},
	{idPhpDocParseError, invalidDocblock},
	{idParameterUnresolvableType, unresolvableDocType},
	{idReturnUnresolvableType, unresolvableDocType},
	{idPropertyUnresolvableType, unresolvableDocType},
	{idVarTagUnresolvableType, unresolvableDocType},
	{idIgnoreUnmatched, []Code{UnusedPragma}},
	{idReturnMissing, []Code{MissingReturnStatement}},
	{idDeadCodeUnreachable, []Code{UnreachableCode}},
	{idIfAlwaysTrue, []Code{RedundantCondition}},
	{idIfAlwaysFalse, []Code{ImpossibleCondition}},
	{idElseIfAlwaysTrue, []Code{RedundantCondition}},
	{idElseIfAlwaysFalse, []Code{ImpossibleCondition}},
	{idTernaryAlwaysTrue, []Code{RedundantCondition}},
	{idTernaryAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanAndAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanAndAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanOrAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanOrAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanAndLeftAlwaysTrue, []Code{RedundantCondition}},
	{idArrayValuesEmpty, []Code{ArrayValuesOfEmpty}},
	{idArrayValuesList, []Code{ArrayValuesOfList}},
	{idBooleanAndLeftAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanAndRightAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanAndRightAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanOrLeftAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanOrLeftAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanOrRightAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanOrRightAlwaysFalse, []Code{ImpossibleCondition}},
	{idBooleanNotAlwaysTrue, []Code{RedundantCondition}},
	{idBooleanNotAlwaysFalse, []Code{ImpossibleCondition}},
	{idIdenticalAlwaysTrue, []Code{RedundantCondition}},
	{idMatchAlwaysTrue, []Code{RedundantCondition}},
	{idIdenticalAlwaysFalse, []Code{ImpossibleCondition}},
	{idMatchAlwaysFalse, []Code{ImpossibleCondition}},
	{idNotIdenticalAlwaysTrue, []Code{RedundantCondition}},
	{idNotIdenticalAlwaysFalse, []Code{ImpossibleCondition}},
	{idEqualAlwaysTrue, []Code{RedundantCondition}},
	{idEqualAlwaysFalse, []Code{ImpossibleCondition}},
	{idNotEqualAlwaysTrue, []Code{RedundantCondition}},
	{idNotEqualAlwaysFalse, []Code{ImpossibleCondition}},
	{idInstanceofAlwaysTrue, []Code{RedundantCondition}},
	{idInstanceofAlwaysFalse, []Code{ImpossibleCondition}},
	{idFunctionAlreadyNarrowed, []Code{RedundantCondition}},
	{idFunctionImpossible, []Code{ImpossibleCondition}},
	{idMethodAlreadyNarrowed, []Code{RedundantCondition}},
	{idMethodImpossible, []Code{ImpossibleCondition}},
	{idStaticMethodAlreadyNarrowed, []Code{RedundantCondition}},
	{idStaticMethodImpossible, []Code{ImpossibleCondition}},
	{idMatchUnhandled, []Code{MatchNotExhaustive}},
	{idMethodPrivate, []Code{InaccessibleMethod}},
	{idMethodProtected, []Code{InaccessibleMethod}},
	{idStaticMethodPrivate, []Code{InaccessibleMethod}},
	{idStaticMethodProtected, []Code{InaccessibleMethod}},
	{idPropertyPrivate, []Code{InaccessibleProperty}},
	{idPropertyProtected, []Code{InaccessibleProperty}},
	{idAssignPropertyPrivateSet, []Code{InaccessibleProperty}},
	{idAssignPropertyProtectedSet, []Code{InaccessibleProperty}},
	{idStaticPropertyPrivate, []Code{InaccessibleProperty}},
	{idStaticPropertyProtected, []Code{InaccessibleProperty}},
	{idAssignStaticPropertyPrivateSet, []Code{InaccessibleProperty}},
	{idAssignStaticPropertyProtectedSet, []Code{InaccessibleProperty}},
	{idClassConstantPrivate, []Code{InaccessibleClassConstant}},
	{idClassConstantProtected, []Code{InaccessibleClassConstant}},
	{idStaticMethodNonStatic, []Code{StaticCallToInstanceMethod}},
	{idReadOnlyOutOfClass, []Code{ReadonlyPropertyWrite}},
	{idReadOnlyNotInConstructor, []Code{ReadonlyPropertyWrite}},
	{idAssignPropertyType, []Code{InvalidPropertyAssignmentValue, PossiblyInvalidPropertyAssignmentValue}},
	{idNewAbstract, []Code{AbstractInstantiation}},
	{idNewInterface, []Code{InterfaceInstantiation}},
	{idNewEnum, []Code{EnumInstantiation}},
	{idNewNoConstructor, []Code{TooManyArguments}},
	{idNewPrivateConstructor, []Code{InaccessibleMethod}},
	{idNewProtectedConstructor, []Code{InaccessibleMethod}},
	{idChildParameterType, []Code{IncompatibleParameterType, IncompatibleOverride}},
	{idChildReturnType, []Code{IncompatibleReturnType, IncompatibleOverride}},
	{idParentMethodFinal, []Code{OverrideFinalMethod, IncompatiblePropertyOverride}},
	{idExtendsFinalClass, []Code{ExtendFinalClass}},
	{idArgumentUnknown, []Code{InvalidNamedArgument}},
	{idOffsetNotFound, []Code{UndefinedArrayIndex, PossiblyUndefinedArrayIndex}},
	{idOffsetNonAccessible, []Code{InvalidArrayAccess, MixedArrayAccess}},
	{idBinaryOpInvalid, []Code{InvalidOperand}},
	{idAssignOpInvalid, []Code{InvalidOperand}},
	{idEchoNonString, textConversion},
	{idPrintNonString, textConversion},
	{idCastString, textConversion},
	{idCastInt, []Code{MixedConversion}},
	{idCastDouble, []Code{MixedConversion}},
	{idEncapsedStringPart, textConversion},
	{idGeneratorValueType, []Code{InvalidYield}},
	{idGeneratorKeyType, []Code{InvalidYield}},
	{idParameterPhpDocType, []Code{MismatchingDocblockParamType}},
	{idReturnPhpDocType, []Code{MismatchingDocblockReturnType}},
	{idMissingGenerics, []Code{MissingTemplateParameter, MissingTypeArguments}},
	{idMissingIterableValue, []Code{MissingIterableValueType}},
	{idMissingParameter, []Code{MissingParameterType}},
	{idMissingReturn, []Code{MissingReturnType}},
	{idMissingProperty, []Code{MissingPropertyType}},
	{idNewStatic, []Code{UnsafeNewStatic}},
	{idGenericsVariance, []Code{TemplateVarianceViolation}},
	{idFunctionVoid, []Code{VoidResultUsed}},
	{idMethodVoid, []Code{VoidResultUsed}},
	{idStaticMethodVoid, []Code{VoidResultUsed}},
	{idCallableVoid, []Code{VoidResultUsed}},
	{idReturnVoid, []Code{VoidReturnValue}},
	{idReturnEmpty, []Code{EmptyReturn}},
	{idReturnNever, []Code{NeverReturnStatement, MissingReturnStatement}},
	{idParameterNotFound, []Code{UnknownParamTag}},
	{idSmallerAlwaysTrue, []Code{RedundantCondition}},
	{idSmallerAlwaysFalse, []Code{ImpossibleCondition}},
	{idSmallerOrEqualAlwaysTrue, []Code{RedundantCondition}},
	{idSmallerOrEqualAlwaysFalse, []Code{ImpossibleCondition}},
	{idGreaterAlwaysTrue, []Code{RedundantCondition}},
	{idGreaterAlwaysFalse, []Code{ImpossibleCondition}},
	{idGreaterOrEqualAlwaysTrue, []Code{RedundantCondition}},
	{idGreaterOrEqualAlwaysFalse, []Code{ImpossibleCondition}},
	{idForeachNonIterable, []Code{InvalidIterator, PossiblyInvalidIterator, MixedIterator}},
	{idCallableNonCallable, []Code{InvalidFunctionCall, PossiblyInvalidFunctionCall}},
	{idThrowNotThrowable, []Code{InvalidThrow, PossiblyInvalidThrow}},
	{idUnaryOpInvalid, []Code{InvalidUnaryOperand}},
	{idEqualInvalid, []Code{InvalidComparison}},
	{idNotEqualInvalid, []Code{InvalidComparison}},
	{idSmallerInvalid, []Code{InvalidComparison}},
	{idSmallerOrEqualInvalid, []Code{InvalidComparison}},
	{idGreaterInvalid, []Code{InvalidComparison}},
	{idGreaterOrEqualInvalid, []Code{InvalidComparison}},
	{idSpaceshipInvalid, []Code{InvalidComparison}},
	{idNullCoalesceVariable, []Code{NonNullableCoalesce, ImpossibleCoalesce}},
	{idNullCoalesceOffset, []Code{NonNullableCoalesce, AbsentCoalescedOffset, ImpossibleCoalesce}},
	{idNullCoalesceExpr, []Code{NonNullableCoalesce, ImpossibleCoalesce}},
	{idParameterDefaultValue, []Code{InvalidParamDefault}},
	{idPropertyDefaultValue, []Code{InvalidPropertyDefault}},
	{idArgumentTemplateType, []Code{UnresolvableTemplate}},
	{idGenericsNotSubtype, []Code{TemplateArgumentOutOfBound, AliasTypeArgumentOutOfBound}},
	{idOffsetInvalidOffset, []Code{InvalidArrayOffset, PossiblyInvalidArrayOffset}},
	{idArrayInvalidKey, []Code{InvalidArrayOffset, PossiblyInvalidArrayOffset}},
	{idClassMissingExtends, []Code{MissingRequiredAncestor}},
	{idClassMissingImplements, []Code{MissingRequiredAncestor}},
	{idClassDisallowedSubtype, []Code{DisallowedSubtype}},
	{idInterfaceDisallowedSubtype, []Code{DisallowedSubtype}},
	{idEnumDisallowedSubtype, []Code{DisallowedSubtype}},
	{idFunctionResultUnused, []Code{UnusedPureResult}},
	{idMethodResultUnused, []Code{UnusedPureResult}},
	{idStaticMethodResultUnused, []Code{UnusedPureResult}},
	{idNewResultUnused, []Code{UnusedPureResult}},
	{idExprResultUnused, []Code{UnusedPureResult, UnusedExpression}},
	{idImpureFunctionCall, []Code{ImpureFunctionCall}},
	{idImpureMethodCall, []Code{ImpureFunctionCall}},
	{idFunctionResultDiscarded, []Code{DiscardedResult}},
	{idMethodResultDiscarded, []Code{DiscardedResult}},
	{idStaticResultDiscarded, []Code{DiscardedResult}},
	{idCallableResultDiscarded, []Code{DiscardedResult}},
	{idFunctionInVoidCast, []Code{UselessVoidCast}},
	{idMethodInVoidCast, []Code{UselessVoidCast}},
	{idStaticMethodInVoidCast, []Code{UselessVoidCast}},
	{idCallableInVoidCast, []Code{UselessVoidCast}},
	{idAttributeTarget, []Code{InvalidNoDiscard, InvalidAttributeTarget}},
	{idTraitUnused, []Code{TraitUnused}},
	{idReturnUnusedType, []Code{TooWideReturnType}},
	{idNullsafeNeverNull, []Code{UnnecessaryNullsafe}},
	{idGenericsLessTypes, []Code{IncompleteTypeArguments, IncompleteAliasTypeArguments}},
	{idCatchNeverThrown, []Code{DeadCatch}},
	{idCatchAlreadyCaught, []Code{AlreadyCaught}},
	{idTypeAliasTrait, []Code{InvalidDocblockTag}},
	{idTypeAliasNotFound, []Code{UndefinedTypeAlias}},
	{idTypeAliasCircular, []Code{CircularTypeAlias}},
	{idThrowsUnusedType, []Code{TooWideThrowsType}},
	{idThrowsNotThrowable, []Code{InvalidThrowsTag}},
	{idThrowsVoid, []Code{ThrowsVoidViolated}},
	{idPropertyGetHookNoRead, []Code{GetHookNoRead}},
	{idParameterImplicitlyNullable, []Code{ImplicitlyNullableParameter}},
	{idNullCoalesceProperty, []Code{NonNullableCoalesce, ImpossibleCoalesce}},
	{idNullCoalesceInitializedProperty, []Code{NonNullableCoalesce, ImpossibleCoalesce}},
	{idIssetVariable, []Code{RedundantIsset, ImpossibleIsset}},
	{idIssetOffset, []Code{RedundantIsset, ImpossibleIsset}},
	{idIssetProperty, []Code{RedundantIsset, ImpossibleIsset}},
	{idIssetInitializedProperty, []Code{RedundantIsset, ImpossibleIsset}},
	{idIssetExpr, []Code{RedundantIsset, ImpossibleIsset}},
	{idEmptyVariable, []Code{RedundantEmpty, ImpossibleEmpty}},
	{idEmptyOffset, []Code{RedundantEmpty, ImpossibleEmpty}},
	{idEmptyProperty, []Code{RedundantEmpty, ImpossibleEmpty}},
	{idEmptyInitializedProperty, []Code{RedundantEmpty, ImpossibleEmpty}},
	{idEmptyExpr, []Code{RedundantEmpty, ImpossibleEmpty}},
	{idInstanceofInvalidExprType, []Code{InvalidInstanceOf}},
	{idVarTagVariableNotFound, []Code{UnknownVarTagVariable}},
	{idVarTagDifferentVariable, []Code{UnknownVarTagVariable}},
	{idGenericsRequiredTypeAfterOptional, []Code{RequiredTemplateAfterOptional}},
	{idPropertyPhpDocType, []Code{MismatchingDocblockPropertyType, IncompatiblePropertyType}},
	{idPropertyOnlyWritten, []Code{UnreadProperty}},
	{idPropertyUnused, []Code{UnreadProperty}},
	{idPropertyNeverRead, []Code{UnreadProperty}},
	{idPropertyOnlyRead, []Code{UnwrittenProperty}},
	{idPropertyNeverWritten, []Code{UnwrittenProperty}},
	{idGenericsNotGeneric, []Code{ExcessTypeArguments, ExcessAliasTypeArguments}},
	{idGenericsMoreTypes, []Code{ExcessTypeArguments, ExcessAliasTypeArguments}},
	{idOffsetNonArray, []Code{InvalidDestructuring}},
	{idOffsetAssignDim, []Code{InvalidOffsetWrite}},
	{idOffsetAssignValue, []Code{InvalidOffsetValue}},
	{idGenericsNotCompatible, []Code{InvalidAncestorType}},
	{idRegexpPattern, []Code{InvalidRegex}},
	{idUnsetOffset, []Code{InvalidOffsetUnset}},
	{idForeachEmptyArray, []Code{EmptyIterator}},
	{idArrayUnpackNonIterable, []Code{InvalidArrayUnpacking}},
	{idArrayUnpackStringOffset, []Code{StringKeyUnpacking}},
	{idArgumentUnpackNonIterable, []Code{InvalidArgumentUnpacking}},
	{idArgumentUnresolvableType, []Code{UnresolvableArgument}},
	{idAssignUnused, []Code{UnusedAssignment}},
	{idAssignOverwritten, []Code{OverwrittenAssignment}},
	{idPreIncType, []Code{InvalidStepOperand}},
	{idPostIncType, []Code{InvalidStepOperand}},
	{idPreDecType, []Code{InvalidStepOperand}},
	{idPostDecType, []Code{InvalidStepOperand}},
	{idMagicOutOfClass, []Code{EmptyMagicConstant}},
	{idMagicOutOfTrait, []Code{EmptyMagicConstant}},
	{idMagicOutOfFunction, []Code{EmptyMagicConstant}},
	{idMagicOutOfNamespace, []Code{EmptyMagicConstant}},
	{idBooleanAndResultUnused, []Code{UnusedExpression}},
	{idBooleanOrResultUnused, []Code{UnusedExpression}},
	{idLogicalAndResultUnused, []Code{UnusedExpression}},
	{idLogicalOrResultUnused, []Code{UnusedExpression}},
	{idLogicalXorResultUnused, []Code{UnusedExpression}},
	{idTernaryResultUnused, []Code{UnusedExpression}},
	{idEnumConstructor, []Code{InvalidEnumMember}},
	{idEnumDestructor, []Code{InvalidEnumMember}},
	{idEnumMagicMethod, []Code{InvalidEnumMember}},
	{idEnumDebugInfoNotSupported, []Code{InvalidEnumMember}},
	{idEnumMethodRedeclaration, []Code{InvalidEnumMember}},
	{idEnumSerializable, []Code{InvalidEnumMember}},
	{idEnumDuplicateValue, []Code{DuplicateEnumValue}},
	{idClassExtendsEnum, []Code{InvalidAncestorKind}},
	{idClassExtendsInterface, []Code{InvalidAncestorKind}},
	{idClassExtendsTrait, []Code{InvalidAncestorKind}},
	{idClassImplementsClass, []Code{InvalidAncestorKind}},
	{idClassImplementsTrait, []Code{InvalidAncestorKind}},
	{idClassImplementsEnum, []Code{InvalidAncestorKind}},
	{idEnumImplementsClass, []Code{InvalidAncestorKind}},
	{idEnumImplementsTrait, []Code{InvalidAncestorKind}},
	{idEnumImplementsEnum, []Code{InvalidAncestorKind}},
	{idInterfaceExtendsClass, []Code{InvalidAncestorKind}},
	{idInterfaceExtendsTrait, []Code{InvalidAncestorKind}},
	{idInterfaceExtendsEnum, []Code{InvalidAncestorKind}},
	{idTraitUseClass, []Code{InvalidAncestorKind}},
	{idTraitUseInterface, []Code{InvalidAncestorKind}},
	{idTraitUseEnum, []Code{InvalidAncestorKind}},
	{idClassReadOnly, []Code{ReadonlyMismatch}},
	{idClassNonReadOnly, []Code{ReadonlyMismatch}},
	{idClassDuplicateMethod, []Code{DuplicateMember}},
	{idClassDuplicateProperty, []Code{DuplicateMember}},
	{idClassDuplicateConstant, []Code{DuplicateMember}},
	{idEnumDuplicateMethod, []Code{DuplicateMember}},
	{idEnumDuplicateConstant, []Code{DuplicateMember}},
	{idEnumDuplicateEnumCase, []Code{DuplicateMember}},
	{idInterfaceDuplicateMethod, []Code{DuplicateMember}},
	{idInterfaceDuplicateConstant, []Code{DuplicateMember}},
	{idInterfaceDuplicateProperty, []Code{DuplicateMember}},
	{idTraitDuplicateMethod, []Code{DuplicateMember}},
	{idTraitDuplicateProperty, []Code{DuplicateMember}},
	{idTraitDuplicateConstant, []Code{DuplicateMember}},
	{idPropertyStatic, []Code{IncompatiblePropertyOverride}},
	{idPropertyNonStatic, []Code{IncompatiblePropertyOverride}},
	{idPropertyReadOnly, []Code{IncompatiblePropertyOverride}},
	{idPropertyReadWrite, []Code{IncompatiblePropertyOverride}},
	{idPropertyNotReadable, []Code{IncompatiblePropertyOverride}},
	{idPropertyNotWritable, []Code{IncompatiblePropertyOverride}},
	{idPropertyVisibility, []Code{IncompatiblePropertyOverride}},
	{idPropertySetVisibility, []Code{IncompatiblePropertyOverride}},
	{idPropertyNativeType, []Code{IncompatiblePropertyOverride}},
	{idPropertyMissingNativeType, []Code{IncompatiblePropertyOverride}},
	{idPropertyExtraNativeType, []Code{IncompatiblePropertyOverride}},
	{idPropertyParentPropertyFinal, []Code{IncompatiblePropertyOverride}},
	{idClassConstantFinal, []Code{IncompatibleConstantOverride}},
	{idClassConstantNonFinal, []Code{IncompatibleConstantOverride}},
	{idClassConstantVisibility, []Code{IncompatibleConstantOverride}},
	{idClassConstantNativeType, []Code{IncompatibleConstantOverride}},
	{idClassConstantMissingNativeType, []Code{IncompatibleConstantOverride}},
	{idClassConstantValue, []Code{IncompatibleConstantOverride, InvalidConstantValue}},
	{idAssignPropertyReadOnly, []Code{UnwritableProperty}},
	{idPropertyWriteOnly, []Code{UnreadableProperty}},
	{idPropertySetHookNativeParameterType, []Code{InvalidSetHookParameter}},
	{idClassConstantOnTrait, []Code{TraitConstantAccess}},
	{idClassConstantNameType, []Code{InvalidConstantName}},
	{idClassDeprecatedAttribute, []Code{InvalidAttributeTarget}},
	{idEnumDeprecatedAttribute, []Code{InvalidAttributeTarget}},
	{idInterfaceDeprecatedAttribute, []Code{InvalidAttributeTarget}},
	{idTraitDeprecatedAttribute, []Code{InvalidAttributeTarget}},
	{idClassAllowDynamicPropertiesReadonly, []Code{InvalidAttributeTarget}},
	{idEnumAllowDynamicProperties, []Code{InvalidAttributeTarget}},
	{idInterfaceAllowDynamicProperties, []Code{InvalidAttributeTarget}},
	{idTraitAllowDynamicProperties, []Code{InvalidAttributeTarget}},
	{idClassConstantOverrideAttribute, []Code{InvalidAttributeTarget}},
	{idEnumCaseOverrideAttribute, []Code{InvalidAttributeTarget}},
	{idPropertyOverrideAttribute, []Code{InvalidAttributeTarget}},
	{idAttributeNonRepeatable, []Code{RepeatedAttribute}},
	{idAttributeNotAttribute, []Code{NotAnAttribute}},
	{idArgumentMissing, []Code{MissingArgument}},
	{idArgumentUnknownDefaultValue, []Code{SkippedArgument}},
	{idArgumentNamedNotSupported, []Code{StringKeyUnpacking}},
	{idArgumentDuplicate, []Code{DuplicateArgument}},
	{idArgumentNamed, []Code{DisallowedNamedArgument}},
	{idParameterRequiredAfterOptional, []Code{RequiredAfterOptional}},
	{idCastDeprecated, []Code{DeprecatedSyntax}},
	{idAttributeDeprecated, []Code{DeprecatedUsage}},
	{idAttributeInternalClass, []Code{InternalUsage}},
	{idBacktickDeprecated, []Code{DeprecatedSyntax}},
	{idFinallyDeprecatedReturn, []Code{DeprecatedSyntax}},
	{idFinallyExitPoint, []Code{OverwrittenExitPoint}},
	{idClassSerializable, []Code{MissingMagicSerialization}},
	{idMethodTentativeReturnType, []Code{IncompatibleTentativeReturn}},
	{idMethodFinalPrivate, []Code{FinalPrivateMethod}},
	{idArgumentUnused, []Code{IgnoredArgument}},
	{idCloneNonObject, []Code{InvalidClone}},
	{idPipeByRef, []Code{PipedReference}},
	{idParameterUnresolvableNativeType, []Code{UnresolvableNativeType}},
	{idAttributeNotFound, []Code{NonExistentClass}},
	{idAttributeNoConstructor, []Code{TooManyArguments}},
	{idAttributeConstructorNotPublic, []Code{InaccessibleMethod}},
	{idPropertyOverride, []Code{InvalidOverrideAttribute}},
	{idClassConstantOverride, []Code{InvalidOverrideAttribute}},
	{idEnumCaseOverride, []Code{InvalidOverrideAttribute}},
	{idPropertyAssignByRef, []Code{InaccessibleProperty}},
	{idAssignReadOnlyProperty, []Code{ReadonlyPropertyWrite}},
	{idPropertySetHookParameterType, []Code{InvalidSetHookParameter}},
	{idParameterNoParent, []Code{OutsideClassScope}},
	{idReturnNoParent, []Code{OutsideClassScope}},
	{idReturnUnresolvableNativeType, []Code{UnresolvableNativeType}},
	{idPropertyUnresolvableNativeType, []Code{UnresolvableNativeType}},
	{idParameterMissing, []Code{IncompatibleOverride}},
	{idParameterByRef, []Code{IncompatibleOverride}},
	{idParameterNotByRef, []Code{IncompatibleOverride}},
	{idParameterNotOptional, []Code{IncompatibleOverride}},
	{idParameterNotVariadic, []Code{IncompatibleOverride}},
	{idParameterVariadic, []Code{IncompatibleOverride}},
	{idMethodStatic, []Code{IncompatibleOverride}},
	{idMethodNonStatic, []Code{IncompatibleOverride}},
	{idMethodAbstractOverridingNonAbstract, []Code{IncompatibleOverride}},
	{idMethodReturnByRef, []Code{IncompatibleOverride}},
	{idMethodVisibility, []Code{LessVisibleOverride}},
	{idInterfaceTraitUse, []Code{InvalidAncestorKind}},
	{idClassExtendsFinalByPhpDoc, []Code{ExtendFinalClass}},
	{idParameterDuplicate, []Code{DuplicateDeclaration}},
	{idClosureUseDuplicate, []Code{DuplicateDeclaration}},
	{idPropertyAbstractFinal, []Code{InvalidPropertyDeclaration}},
	{idPropertyVirtualDefault, []Code{InvalidPropertyDeclaration}},
	{idPropertyAbstractInInterface, []Code{InvalidPropertyDeclaration}},
	{idPropertyAbstractFinalHook, []Code{InvalidPropertyDeclaration}},
	{idPropertyReadOnlyByPhpDocDefaultValue, []Code{InvalidPropertyDeclaration}},
	{idMethodAbstract, []Code{UnimplementedAbstractMethod}},
	{idConstructorReturnType, []Code{InvalidConstructorDeclaration}},
	{idConsistentConstructorPrivate, []Code{InvalidConstructorDeclaration}},
	{idPropertyParentPropertyFinalByPhpDoc, []Code{IncompatiblePropertyOverride}},
	{idPropertyAbstractOverridingNonAbstractHook, []Code{IncompatiblePropertyOverride}},
	{idClassConstantType, []Code{IncompatibleConstantType}},
	{idEnumCaseOverridesFinal, []Code{IncompatibleConstantOverride}},
	{idEnumCaseNativeType, []Code{IncompatibleConstantOverride}},
	{idAttributeAbstract, []Code{AbstractInstantiation, InvalidAttributeTarget}},
	{idAttributeInterface, []Code{NotAnAttribute, InvalidAttributeTarget}},
	{idAttributeTrait, []Code{NotAnAttribute, InvalidAttributeTarget}},
	{idAttributeEnum, []Code{NotAnAttribute, InvalidAttributeTarget}},
	{idMethodParentMethodFinalByPhpDoc, []Code{OverrideFinalMethod}},
	{idClassNameCase, []Code{IncorrectNameCase, IncorrectClassCase}},
	{idInterfaceNameCase, []Code{IncorrectNameCase, IncorrectClassCase}},
	{idTraitNameCase, []Code{IncorrectNameCase, IncorrectClassCase}},
	{idEnumNameCase, []Code{IncorrectNameCase, IncorrectClassCase}},
	{idFunctionNameCase, []Code{IncorrectNameCase}},
	{idMethodNameCase, []Code{IncorrectNameCase}},
	{idStaticMethodNameCase, []Code{IncorrectNameCase}},
	{idClassConstantPhpDocType, []Code{MismatchingDocblockConstantType}},
	{idMethodMissingOverride, []Code{MissingOverrideAttribute}},
	{idPropertyMissingOverride, []Code{MissingOverrideAttribute}},
	{idClassConstantMissingOverride, []Code{MissingOverrideAttribute}},
	{idMethodOverride, []Code{InvalidOverrideAttribute}},
	{idParameterSuperglobal, []Code{InvalidVariableName}},
	{idParameterThis, []Code{InvalidVariableName}},
	{idClosureUseThis, []Code{InvalidVariableName, ClosureUsesThis}},
	{idClosureUseSuperGlobal, []Code{InvalidVariableName}},
	{idAssignThis, []Code{InvalidVariableName}},
	{idGlobalThis, []Code{InvalidVariableName}},
	{idStaticThis, []Code{InvalidVariableName}},
	{idAssignInvalidExpr, []Code{InvalidAssignmentTarget}},
	{idGotoLabelUndefined, []Code{InvalidJump}},
	{idBreakOutOfLoop, []Code{InvalidJump}},
	{idContinueOutOfLoop, []Code{InvalidJump}},
	{idLabelUnused, []Code{UnusedLabel}},
	{idClassNoParent, []Code{OutsideClassScope}},
	{idOutOfClassSelf, []Code{OutsideClassScope}},
	{idOutOfClassStatic, []Code{OutsideClassScope}},
	{idOutOfClassParent, []Code{OutsideClassScope}},
	{idFunctionInner, []Code{NestedFunction}},
	{idDeclareStrictTypesNotFirst, []Code{InvalidDeclare}},
	{idDeclareStrictTypesValue, []Code{InvalidDeclare}},
	{idUnsetReadOnlyProperty, []Code{InvalidUnset}},
	{idUnsetReadOnlyPropertyByPhpDoc, []Code{InvalidUnset}},
	{idUnsetHookedProperty, []Code{InvalidUnset}},
	{idUnsetPossiblyHookedProperty, []Code{InvalidUnset}},
	{idUnsetVariable, []Code{UndefinedVariable}},
	{idStaticClassAccessPrivateConstant, []Code{UnsafeStaticAccess}},
	{idStaticClassAccessPrivateMethod, []Code{UnsafeStaticAccess}},
	{idStaticClassAccessPrivateProperty, []Code{UnsafeStaticAccess}},
	{idPropertyStaticAccess, []Code{StaticAccessMismatch}},
	{idStaticPropertyNonStaticAccess, []Code{StaticAccessMismatch}},
	{idInstanceofTrait, []Code{InvalidTraitUse}},
	{idNewTrait, []Code{InvalidTraitUse}},
	{idPropertyTrait, []Code{InvalidTraitUse}},
	{idParameterTrait, []Code{InvalidTraitUse}},
	{idReturnTrait, []Code{InvalidTraitUse}},
	{idCatchNotThrowable, []Code{InvalidCatch}},
	{idClassNameInUse, []Code{DuplicateDeclaration}},
	{idInterfaceNameInUse, []Code{DuplicateDeclaration}},
	{idTraitNameInUse, []Code{DuplicateDeclaration}},
	{idEnumNameInUse, []Code{DuplicateDeclaration}},
	{idMethodTagTrait, []Code{InvalidDocblockTag}},
	{idPropertyTagTrait, []Code{InvalidDocblockTag}},
	{idUseNameInUse, []Code{DuplicateDeclaration}},
	{idEqualNotAllowed, []Code{LooseComparison}},
	{idNotEqualNotAllowed, []Code{LooseComparison}},
	{idBooleanAndLeftNotBoolean, []Code{NonBooleanCondition}},
	{idBooleanAndRightNotBoolean, []Code{NonBooleanCondition}},
	{idLogicalAndLeftNotBoolean, []Code{NonBooleanCondition}},
	{idLogicalAndRightNotBoolean, []Code{NonBooleanCondition}},
	{idBooleanOrLeftNotBoolean, []Code{NonBooleanCondition}},
	{idBooleanOrRightNotBoolean, []Code{NonBooleanCondition}},
	{idLogicalOrLeftNotBoolean, []Code{NonBooleanCondition}},
	{idLogicalOrRightNotBoolean, []Code{NonBooleanCondition}},
	{idBooleanNotExprNotBoolean, []Code{NonBooleanCondition}},
	{idDoWhileCondNotBoolean, []Code{NonBooleanCondition}},
	{idWhileCondNotBoolean, []Code{NonBooleanCondition}},
	{idIfCondNotBoolean, []Code{NonBooleanCondition}},
	{idElseifCondNotBoolean, []Code{NonBooleanCondition}},
	{idTernaryCondNotBoolean, []Code{NonBooleanCondition}},
	{idVariableDynamicName, []Code{DynamicNameAccess}},
	{idPropertyDynamicName, []Code{DynamicNameAccess}},
	{idMethodDynamicName, []Code{DynamicNameAccess}},
	{idStaticMethodDynamicName, []Code{DynamicNameAccess}},
	{idStaticPropertyDynamicName, []Code{DynamicNameAccess}},
	{idEmptyNotAllowed, []Code{DisallowedConstruct}},
	{idBacktickNotAllowed, []Code{DisallowedConstruct}},
	{idTernaryShortNotAllowed, []Code{DisallowedConstruct}},
	{idCastUseless, []Code{UselessCast}},
	{idPlusLeftNonNumeric, []Code{NonNumericOperand}},
	{idPlusRightNonNumeric, []Code{NonNumericOperand}},
	{idMinusLeftNonNumeric, []Code{NonNumericOperand}},
	{idMinusRightNonNumeric, []Code{NonNumericOperand}},
	{idMulLeftNonNumeric, []Code{NonNumericOperand}},
	{idMulRightNonNumeric, []Code{NonNumericOperand}},
	{idDivLeftNonNumeric, []Code{NonNumericOperand}},
	{idDivRightNonNumeric, []Code{NonNumericOperand}},
	{idModLeftNonNumeric, []Code{NonNumericOperand}},
	{idModRightNonNumeric, []Code{NonNumericOperand}},
	{idPowLeftNonNumeric, []Code{NonNumericOperand}},
	{idPowRightNonNumeric, []Code{NonNumericOperand}},
	{idUnaryMinusNonNumeric, []Code{NonNumericOperand}},
	{idUnaryPlusNonNumeric, []Code{NonNumericOperand}},
	{idPreIncNonNumeric, []Code{NonNumericOperand}},
	{idPreDecNonNumeric, []Code{NonNumericOperand}},
	{idPostIncNonNumeric, []Code{NonNumericOperand}},
	{idPostDecNonNumeric, []Code{NonNumericOperand}},
	{idStaticMethodDynamicCall, []Code{DynamicStaticMethodCall}},
	{idConstructorCall, []Code{ExplicitConstructorCall}},
	{idConstructorMissingParentCall, []Code{MissingParentConstructorCall}},
	{idFunctionStrict, []Code{LooseFunctionCall}},
	{idArrayFilterStrict, []Code{LooseFunctionCall}},
	{idVariableImplicitArray, []Code{ImplicitArrayCreation}},
	{idSwitchType, []Code{SwitchTypeMismatch}},
	{idArrayDuplicateKey, []Code{DuplicateArrayKey}},
	{idMethodUnused, []Code{UnusedMethod}},
	{idClassConstantUnused, []Code{UnusedClassConstant}},
	{idArrayFilterEmpty, []Code{RedundantFunctionCall}},
	{idArrayFilterSame, []Code{RedundantFunctionCall}},
	{idArrayFilterAlwaysEmpty, []Code{RedundantFunctionCall}},
	{idFunctionUselessReturnValue, []Code{UselessReturnValue}},
	{idArgumentByRef, []Code{InvalidPassByReference}},
	{idGeneratorOutOfFunction, []Code{MisplacedYield}},
	{idGeneratorReturnType, []Code{MisplacedYield}},
	{idGeneratorVoid, []Code{VoidExpressionUsed}},
	{idMatchVoid, []Code{VoidExpressionUsed}},
	{idGeneratorNonIterable, []Code{InvalidIterator, PossiblyInvalidIterator}},
	{idPropertyReadOnlyAssignNotOnThis, []Code{ReadonlyPropertyWrite}},
	{idPropertyReadOnlyAssignByRef, []Code{ReadonlyPropertyWrite}},
	{idPropertyUninitialized, []Code{UninitializedProperty, UninitializedRead}},
	{idPropertyUninitializedReadonly, []Code{UninitializedReadonlyProperty}},
	{idPropertyUninitializedReadonlyByPhpDoc, []Code{UninitializedReadonlyProperty}},
	{idNewNonObject, []Code{InvalidInstantiation, MixedMethodCall}},
	{idEnumGeneric, []Code{GenericEnum}},
	{idEnumCaseType, []Code{InvalidEnumCaseValue}},
	{idMethodStaticCall, []Code{StaticCallToInstanceMethod}},
	{idNewStaticInAbstractClassStaticMethod, []Code{AbstractNewStatic}},
	{idPropertyReadOnlyByPhpDocAssignNotOnThis, []Code{ReadonlyDocWrite}},
	{idPropertyReadOnlyByPhpDocAssignOutOfClass, []Code{ReadonlyDocWrite}},
	{idPropertyReadOnlyByPhpDocAssignNotInConstructor, []Code{ReadonlyDocWrite}},
	{idPropertyReadOnlyByPhpDocAssignByRef, []Code{ReadonlyDocWrite}},
	{idVarTagMisplaced, []Code{InvalidDocblockTag}},
	{idVarTagMultipleTags, []Code{InvalidDocblockTag}},
	{idVarTagNoVariable, []Code{InvalidDocblockTag}},
	{idRequireExtendsDuplicate, []Code{InvalidDocblockTag}},
	{idRequireExtendsNonObject, []Code{InvalidDocblock}},
	{idRequireExtendsInterface, []Code{InvalidDocblockTag}},
	{idRequireExtendsTrait, []Code{InvalidDocblockTag}},
	{idRequireExtendsEnum, []Code{InvalidDocblockTag}},
	{idRequireExtendsFinalClass, []Code{InvalidDocblockTag}},
	{idRequireExtendsOnClass, []Code{InvalidDocblockTag}},
	{idRequireExtendsOnEnum, []Code{InvalidDocblockTag}},
	{idRequireImplementsClass, []Code{InvalidDocblockTag}},
	{idRequireImplementsTrait, []Code{InvalidDocblockTag}},
	{idRequireImplementsEnum, []Code{InvalidDocblockTag}},
	{idRequireImplementsNonObject, []Code{InvalidDocblock}},
	{idRequireImplementsOnClass, []Code{InvalidDocblockTag}},
	{idRequireImplementsOnInterface, []Code{InvalidDocblockTag}},
	{idRequireImplementsOnEnum, []Code{InvalidDocblockTag}},
	{idSealedOnTrait, []Code{InvalidDocblockTag}},
	{idSealedOnEnum, []Code{InvalidDocblockTag}},
	{idSealedNonObject, []Code{InvalidDocblock}},
	{idMixinNonObject, []Code{InvalidDocblockTag}},
	{idMethodShadowTemplate, []Code{InvalidTemplateDeclaration}},
	{idMethodTagShadowTemplate, []Code{InvalidTemplateDeclaration}},
	{idGenericsExistingTypeAlias, []Code{InvalidTemplateDeclaration}},
	{idMethodTemplateTypeNotInParameter, []Code{UndeterminedTemplate}},
	{idLogicalAndAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalAndLeftAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalAndRightAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalOrAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalOrLeftAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalOrRightAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalXorLeftAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalXorRightAlwaysTrue, []Code{RedundantCondition}},
	{idLogicalAndAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalAndLeftAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalAndRightAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalOrAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalOrLeftAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalOrRightAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalXorLeftAlwaysFalse, []Code{ImpossibleCondition}},
	{idLogicalXorRightAlwaysFalse, []Code{ImpossibleCondition}},
	{idWhileAlwaysTrue, []Code{RedundantCondition}},
	{idDoWhileAlwaysTrue, []Code{RedundantCondition}},
	{idWhileAlwaysFalse, []Code{ImpossibleCondition}},
	{idDoWhileAlwaysFalse, []Code{ImpossibleCondition}},
	{idClassConstantNameNotString, []Code{InvalidConstantName}},
	{idGenericsNoParent, []Code{InvalidDocblockTag}},
	{idGenericsWrongParent, []Code{InvalidDocblockTag}},
	{idSelfOutStatic, []Code{InvalidDocblockTag}},
	{idAssertNonBool, []Code{InvalidDocblockTag}},
	{idCallableInaccessibleMethod, []Code{PossiblyInvalidFunctionCall, InvalidFunctionCall}},
	{idArgumentSprintf, []Code{MismatchedPlaceholders}},
	{idArgumentPrintf, []Code{MismatchedPlaceholders}},
	{idArgumentVsprintf, []Code{MismatchedPlaceholders}},
	{idArgumentVprintf, []Code{MismatchedPlaceholders}},
	{idArgumentSscanf, []Code{MismatchedPlaceholders}},
	{idArgumentFscanf, []Code{MismatchedPlaceholders}},
	{idStaticMethodCallToAbstract, []Code{AbstractMethodCall}},
	{idMethodCallToAbstract, []Code{AbstractMethodCall}},
	{idAssignUnusedFlow, []Code{UnusedAssignmentFlow}},
	{idVariableUnused, []Code{UnreadVariable}},
	{idAssignRedundant, []Code{RedundantAssignment}},
	{idPreIncUnused, []Code{UnusedStep}},
	{idPostIncUnused, []Code{UnusedStep}},
	{idPreDecUnused, []Code{UnusedStep}},
	{idPostDecUnused, []Code{UnusedStep}},
	{idPreIncOverwritten, []Code{OverwrittenStep}},
	{idPostIncOverwritten, []Code{OverwrittenStep}},
	{idPreDecOverwritten, []Code{OverwrittenStep}},
	{idPostDecOverwritten, []Code{OverwrittenStep}},
	{idPreIncUnusedFlow, []Code{UnusedStepFlow}},
	{idPostIncUnusedFlow, []Code{UnusedStepFlow}},
	{idPreDecUnusedFlow, []Code{UnusedStepFlow}},
	{idPostDecUnusedFlow, []Code{UnusedStepFlow}},
	{idForeachUnusedValue, []Code{UnusedForeachValue}},
	{idForeachValueOverwritten, []Code{OverwrittenForeachValue}},
	{idForeachUnusedValueFlow, []Code{UnusedForeachValueFlow}},
	{idForeachUnusedKey, []Code{UnusedForeachKey}},
	{idForeachKeyOverwritten, []Code{OverwrittenForeachKey}},
	{idForeachUnusedKeyFlow, []Code{UnusedForeachKeyFlow}},
	{idCatchUnusedVariableFlow, []Code{UnusedCaughtFlow}},
	{idArrayUnusedOffset, []Code{UnusedArrayItem}},
	{idArrayOffsetOverwritten, []Code{OverwrittenArrayItem}},
	{idArrayUnusedOffsetFlow, []Code{UnusedArrayItemFlow}},
	{idForeachValueOverwrite, []Code{ForeachValueOverwrite}},
	{idForeachKeyOverwrite, []Code{ForeachKeyOverwrite}},
	{idForVariableOverwrite, []Code{ForOverwrite}},
	{idImpureEcho, []Code{ImpureOutput}},
	{idImpurePrint, []Code{ImpureOutput}},
	{idImpureBetweenPhpTags, []Code{ImpureOutput}},
	{idImpureEval, []Code{ImpureExecution}},
	{idImpureInclude, []Code{ImpureExecution}},
	{idImpureRequire, []Code{ImpureExecution}},
	{idImpureExit, []Code{ImpureExecution}},
	{idImpureDie, []Code{ImpureExecution}},
	{idImpureShellExec, []Code{ImpureExecution}},
	{idImpureGlobal, []Code{ImpureStateAccess}},
	{idImpureStatic, []Code{ImpureStateAccess}},
	{idImpureSuperglobal, []Code{ImpureStateAccess}},
	{idImpureStaticPropertyAccess, []Code{ImpureStateAccess}},
	{idImpurePropertyAssign, []Code{ImpurePropertyWrite}},
	{idPossiblyImpurePropertyAssignByRef, []Code{ImpurePropertyWrite}},
	{idImpurePropertyUnset, []Code{ImpurePropertyWrite}},
	{idImpureYield, []Code{ImpureGenerator}},
	{idImpureYieldFrom, []Code{ImpureGenerator}},
	{idImpureNew, []Code{ImpureFunctionCall}},
	{idPossiblyImpureFunctionCall, []Code{ImpureFunctionCall}},
	{idPossiblyImpureMethodCall, []Code{ImpureFunctionCall}},
	{idPossiblyImpureNew, []Code{ImpureFunctionCall}},
	{idPureFunctionRedundantUnlessCallable, []Code{InvalidPurityTag}},
	{idPureMethodRedundantUnlessCallable, []Code{InvalidPurityTag}},
	{idPureFunctionNonOptionalParameterPassed, []Code{InvalidPurityTag}},
	{idPureMethodNonOptionalParameterPassed, []Code{InvalidPurityTag}},
	{idPureFunctionUnlessByValue, []Code{InvalidPurityTag}},
	{idPureMethodUnlessByValue, []Code{InvalidPurityTag}},
	{idPureFunctionParameterByRef, []Code{InvalidPurityTag}},
	{idPureMethodParameterByRef, []Code{InvalidPurityTag}},
	{idPureFunctionVoid, []Code{InvalidPurityTag}},
	{idPureMethodVoid, []Code{InvalidPurityTag}},
	{idImpureFunctionPure, []Code{ImpureWithoutEffects}},
	{idImpureMethodPure, []Code{ImpureWithoutEffects}},
	{idVoidPure, []Code{VoidWithoutEffects}},
	{idMethodImpure, []Code{ImpureOverride}},
	{idMethodImpureOverridePureUnlessCallable, []Code{ImpureOverride}},
	{idMethodImpureOverrideConditional, []Code{ImpureOverride}},
	{idPropertyNameNotString, []Code{InvalidDynamicName}},
	{idMethodNameNotString, []Code{InvalidDynamicName}},
	{idStaticMethodNameNotString, []Code{InvalidDynamicName}},
	{idStaticPropertyNameNotString, []Code{InvalidDynamicName}},
	{idVariableNameNotString, []Code{InvalidDynamicName}},
	{idNullCoalesceUnnecessary, []Code{UnnecessaryCoalesce}},
	{idSwitchDuplicateCase, []Code{DuplicateSwitchCase}},
	{idSwitchAlwaysTrue, []Code{RedundantSwitchCase}},
	{idSwitchAlwaysFalse, []Code{ImpossibleSwitchCase}},
	{idSortArrayEmpty, []Code{SortWithoutEffect}},
	{idSortArrayList, []Code{SortWithoutEffect}},
	{idSortArrayNoop, []Code{SortWithoutEffect}},
	{idArgumentReplaceCount, []Code{TooFewReplacements}},
	{idFunctionImpossibleHaystackValue, []Code{ImpossibleHaystackValue}},
	{idParameterByRefType, []Code{InvalidReferenceAssignment}},
	{idParamOutType, []Code{InvalidReferenceAssignment}},
	{idParameterByRefUnusedType, []Code{TooWideReferenceType}},
	{idParamOutUnusedType, []Code{TooWideReferenceType}},
	{idPropertyUnusedType, []Code{TooWidePropertyType}},
	{idReturnTooWideBool, []Code{TooWideBool}},
	{idPropertyTooWideBool, []Code{TooWideBool}},
	{idParameterByRefTooWideBool, []Code{TooWideBool}},
	{idParamOutTooWideBool, []Code{TooWideBool}},
	{idWhitespaceBom, []Code{FileWhitespace}},
	{idWhitespaceFileEnd, []Code{FileWhitespace}},
	{idGenericsNotSupportedBound, []Code{UnsupportedTemplateBound}},
	{idVarTagType, []Code{MismatchedVarTag}},
	{idGenericsCircularBound, []Code{CircularTemplate}},
	{idGenericsCircularDefault, []Code{CircularTemplate}},
	{idGenericsExistingClass, []Code{InvalidTemplateDeclaration}},
	{idGenericsInterfaceConflict, []Code{ConflictingTemplateArguments}},
	{idGenericsTemplateDefaultOutOfBounds, []Code{TemplateDefaultOutOfBound}},
	{idGenericsTrait, []Code{InvalidDocblockTag}},
	{idGenericsTraitBound, []Code{InvalidDocblockTag}},
	{idGenericsCallSiteVarianceConflict, []Code{InvalidCallSiteVariance}},
	{idGenericsCallSiteVarianceNotAllowed, []Code{InvalidCallSiteVariance}},
	{idGenericsCallSiteVarianceRedundant, []Code{InvalidCallSiteVariance}},
	{idFunctionVariance, []Code{TemplateVarianceViolation}},
	{idMethodVariance, []Code{TemplateVarianceViolation}},
	{idConditionalTypeAlwaysTrue, []Code{RedundantConditionalType}},
	{idConditionalTypeAlwaysFalse, []Code{ImpossibleConditionalType}},
	{idConditionalTypeSubjectNotFound, []Code{ForeignConditionalSubject}},
	{idAssignByRefForeachExpr, []Code{ForeachReferenceOverwrite}},
	{idSelfOutType, []Code{InvalidDocblockTag}},
	{idSelfOutTrait, []Code{InvalidTraitUse}},
	{idMixinTrait, []Code{InvalidDocblockTag}},
	{idVarTagTrait, []Code{InvalidDocblockTag}},
	{idOffsetAccessNoDim, []Code{AppendRead}},
	{idPropertySetHookNoAssign, []Code{UnassignedSetHook}},
	{idPropertyBackedGetHookByRef, []Code{InvalidPropertyDeclaration}},
	{idReturnByRefFinally, []Code{ReturnChangedByFinally}},
	{idGeneratorSendType, []Code{InvalidDelegation}},
	{idFilterVarNullOnFailureAndThrowOnFailure, []Code{ConflictingFilterFlags}},
	{idClassConstantDynamicString, []Code{ClassNameOfString}},
	{idNewDateTime, []Code{InvalidDate}},
	{idNewDateTimeImmutable, []Code{InvalidDate}},
	{idNewDateInterval, []Code{InvalidDuration}},
	{idFunctionUnusedParameter, []Code{UnusedLocalParameter}},
	{idMethodUnusedParameter, []Code{UnusedLocalParameter}},
	{idFunctionUnusedParameterFlow, []Code{UnusedLocalParameterFlow}},
	{idMethodUnusedParameterFlow, []Code{UnusedLocalParameterFlow}},
	{idConstructorUnusedParameter, []Code{UnusedConstructorParameter}},
	{idConstructorUnusedParameterFlow, []Code{UnusedConstructorParameterFlow}},
	{idTypeAliasDuplicate, []Code{InvalidTypeAlias}},
	{idTypeAliasInvalidName, []Code{InvalidTypeAlias}},
	{idTypeAliasInvalidType, []Code{InvalidTypeAlias}},
	{idTypeAliasUnresolvableType, []Code{InvalidTypeAlias}},
	{idTypeAliasShadowTemplate, []Code{InvalidTypeAlias}},
	{idTypeAliasImportedTemplateType, []Code{InvalidTypeAlias}},
	{idAssertAlreadyNarrowedType, []Code{RedundantAssertTag}},
	{idAssertImpossibleType, []Code{ImpossibleAssertTag}},
	{idMethodChildAssertType, []Code{WeakerAssertTag}},
	{idAssertUnknownExpr, []Code{InvalidDocblockTag}},
	{idAssertUnresolvableType, []Code{InvalidDocblockTag}},
	{idAssertTrait, []Code{InvalidDocblockTag}},
	{idAssertProperty, []Code{InvalidDocblockTag}},
	{idAssertSetHook, []Code{InvalidDocblockTag}},
	{idSelfOutUnresolvableType, []Code{InvalidDocblockTag}},
	{idParamClosureThisNonClosure, []Code{InvalidDocblockTag}},
	{idParamImmediatelyInvokedCallableNonCallable, []Code{InvalidDocblockTag}},
	{idParamLaterInvokedCallableNonCallable, []Code{InvalidDocblockTag}},
	{idPhpDocPhpstanTag, []Code{InvalidDocblockTag}},
	{idAssignReadOnlyPropertyByPhpDoc, []Code{ReadonlyPropertyWrite}},
	{idArgumentStaticClosure, []Code{StaticClosureArgument}},
	{idArgumentInvalidPregQuote, []Code{UnescapedPatternDelimiter}},
	{idFunctionUnresolvableReturnType, []Code{UnresolvableReturn}},
	{idMethodUnresolvableReturnType, []Code{UnresolvableReturn}},
	{idStaticMethodUnresolvableReturnType, []Code{UnresolvableReturn}},
	{idCallableUnresolvableReturnType, []Code{UnresolvableReturn}},
	{idGenericsUnresolvable, []Code{InvalidDocblockTag}},
	{idMixinUnresolvableType, []Code{InvalidDocblockTag}},
	{idPropertyTagUnresolvableType, []Code{InvalidDocblockTag}},
	{idMethodTagUnresolvableType, []Code{InvalidDocblockTag}},
	{idClassConstantUnresolvableType, []Code{InvalidDocblockTag}},
	{idClassConstantInternal, []Code{InternalUsage}},
	{idFunctionInternal, []Code{InternalUsage}},
	{idMethodInternal, []Code{InternalUsage}},
	{idPropertyInternal, []Code{InternalUsage}},
	{idStaticMethodInternal, []Code{InternalUsage}},
	{idStaticPropertyInternal, []Code{InternalUsage}},
	{idNewInternalClass, []Code{InternalUsage}},
	{idTraitUseInternalTrait, []Code{InternalUsage}},
	{idClosureUnusedUse, []Code{UnusedClosureUse}},
	{idClosureUnusedUseFlow, []Code{UnusedClosureUseFlow}},
	{idCallableNotSupported, []Code{ForbiddenDynamicCall}},
	{idClassPrefixed, []Code{PrefixedClass}},
}

var identifierCodes = func() map[string]codeSet {
	m := make(map[string]codeSet, len(phpstanIdentifiers))
	for _, id := range phpstanIdentifiers {
		m[id.name] = m[id.name].union(codes(id.codes...))
	}
	return m
}()

func addIdentifier(id identifier) {
	phpstanIdentifiers = append(phpstanIdentifiers, id)
	identifierCodes[id.name] = identifierCodes[id.name].union(codes(id.codes...))
}

// PHPStanIdentifiers gives each identifier of a PHPStan error with the codes that stand for
// it.
func PHPStanIdentifiers() iter.Seq2[string, []Code] { return identifiers(phpstanIdentifiers) }

func identifiers(list []identifier) iter.Seq2[string, []Code] {
	return func(yield func(string, []Code) bool) {
		for _, id := range list {
			if !yield(id.name, id.codes) {
				return
			}
		}
	}
}
