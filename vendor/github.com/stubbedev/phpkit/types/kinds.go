package types

import "github.com/stubbedev/phpkit/token"

const falsyDigit = string(rune(token.CharDigitZero))

type Kind uint8

const (
	KindNone Kind = iota
	KindMixed
	KindNever
	KindVoid
	KindBool
	KindTrue
	KindFalse
	KindInt
	KindIntLit
	KindFloat
	KindFloatLit
	KindString
	KindStringLit
	KindClassString
	KindClassStringLit
	KindScalar
	KindNumeric
	KindArrayKey
	KindResource
	KindObject
	KindObjectShape
	KindNamed
	KindEnumCase
	KindIntersection
	KindArray
	KindList
	KindShape
	KindShapeItem
	KindIterable
	KindCallable
	KindParam
	KindTemplate
	KindParamRef
	KindConditional
	KindOperator
	KindClassConst
	KindAlias
	KindAppliedAlias
	KindRecursive
	KindRecursion
	KindNull
	KindUnion
	numKinds
)

type kindSet uint64

func kinds(ks ...Kind) kindSet {
	var s kindSet
	for _, k := range ks {
		s |= 1 << k
	}
	return s
}

func (s kindSet) has(k Kind) bool { return s&(1<<k) != 0 }

var (
	textKinds        = kinds(KindStringLit, KindClassStringLit, KindParamRef, KindNamed, KindEnumCase, KindClassConst, KindAlias, KindTemplate)
	secondKinds      = kinds(KindEnumCase, KindClassConst, KindAlias, KindTemplate, KindRecursion)
	listKinds        = kinds(KindUnion, KindIntersection, KindNamed, KindShape, KindObjectShape, KindCallable, KindConditional, KindOperator, KindAppliedAlias)
	keyedKinds       = kinds(KindArray, KindIterable, KindShape, KindShapeItem)
	valuedKinds      = kinds(KindArray, KindList, KindIterable, KindShape, KindShapeItem)
	objectKinds      = kinds(KindObject, KindObjectShape, KindNamed, KindEnumCase)
	subtractingKinds = kinds(KindMixed, KindObject)
	elementKinds     = kinds(KindArray, KindList, KindIterable)
	arrayKinds       = kinds(KindArray, KindList, KindShape)
	intKinds         = kinds(KindInt, KindIntLit)
	floatKinds       = kinds(KindFloat, KindFloatLit)
	stringKinds      = kinds(KindString, KindStringLit, KindClassString, KindClassStringLit)
	boolKinds        = kinds(KindBool, KindTrue, KindFalse)
	literalKeys      = kinds(KindIntLit, KindStringLit)
	literalKinds     = kinds(KindIntLit, KindFloatLit, KindStringLit)
	constantKinds    = kinds(KindIntLit, KindFloatLit, KindStringLit, KindClassStringLit, KindTrue, KindFalse, KindNull, KindEnumCase, KindShape)
	scalarKinds      = intKinds | floatKinds | stringKinds | boolKinds | kinds(KindScalar, KindNumeric, KindArrayKey)
	operandKinds     = scalarKinds | kinds(KindMixed, KindNull, KindClassConst)
	numericKinds     = intKinds | floatKinds | kinds(KindNumeric)
	arrayKeyKinds    = intKinds | stringKinds | kinds(KindArrayKey)
	unresolved       = kinds(KindTemplate, KindConditional, KindIntersection, KindOperator, KindClassConst, KindAlias, KindAppliedAlias)
)

// MixedKind tells what is known of a mixed.
type MixedKind uint8

const (
	MixedAny MixedKind = iota
	MixedNonNull
	MixedTruthy
	MixedFalsy
)

// StringFlags are what is known of a string: that it is not empty, is numeric, and so on.
type StringFlags uint16

const (
	NonEmpty StringFlags = 1 << iota
	NonFalsy
	Numeric
	Lowercase
	Uppercase
	Literal
	CallableString
	DecimalInt
	NonDecimalInt
)

const decimalFlags = DecimalInt | NonDecimalInt

// ClassFilter tells which kind of class a class-string names.
type ClassFilter uint8

const (
	AnyClass ClassFilter = iota
	ClassOnly
	InterfaceOnly
	TraitOnly
	EnumOnly
	numClassFilters
)

// Late tells a class from static and $this, which are of a class below in one.
type Late uint8

const (
	Exact Late = iota
	Static
	This
)

type ResourceState uint8

const (
	AnyResource ResourceState = iota
	OpenResource
	ClosedResource
)

type CallableForm uint8

const (
	AnyCallable CallableForm = iota
	Closure
)

type Purity uint8

const (
	UnknownPurity Purity = iota
	Impure
	Pure
)

type callableBits uint8

const (
	callableClosure callableBits = 1 << iota
	callablePure
	callableImpure
	callableSignature
	callableStatic
	callableNoDiscard
)

type Variance uint8

const (
	Invariant Variance = iota
	Covariant
	Contravariant
)

type Operator uint8

const (
	KeyOf Operator = iota
	ValueOf
	IntMask
	IntMaskOf
	PropertiesOf
	New
	TemplateType
	OffsetOf
	CovariantArg
	ContravariantArg
	AnyArg
	Concatenation
	CaseName
	// ClassOr holds a class and the keyword its name spells, which it means when
	// the class does not exist.
	ClassOr
	Sum
	Difference
	Product
	Quotient
	Remainder
	Power
	LeftShift
	RightShift
	BitwiseAnd
	BitwiseOr
	BitwiseXor
	Item
	Spread
	numOperators
)

type flag uint32

const (
	flagNonEmpty flag = 1 << iota
	flagOptional
	flagByRef
	flagVariadic
	flagUnsealed
	flagListShape
	flagNegated
	flagHasMin
	flagHasMax
	flagTruthy
	flagTemplate
	flagFallback
	flagBenevolent
	flagExplicit
	flagOversized
	flagInstance
	flagUnorderedKeys
	flagCountsOn
	flagOwnTemplates
	flagPrefixed
	flagUnresolved
	flagApart
	flagNarrowed
	flagJoined
	flagJoinedNull
	flagJoinedItems
	flagBesideUntyped
	flagAlike
	flagUntold

	derivedFlags = flagTemplate | flagPrefixed | flagAlike
	alikeFlags   = flagPrefixed | flagAlike
	mixedOrigin  = flagExplicit | flagUnresolved | flagUntold | joinedOrigin
)
