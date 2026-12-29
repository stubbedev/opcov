package token

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Version is a minor version of PHP.
type Version uint8

var ErrFutureVersion = errors.New(msgFutureVersion)

const (
	PHP74 Version = iota
	PHP80
	PHP81
	PHP82
	PHP83
	PHP84
	PHP85
	PHP86
	Latest = PHP86
)

// ParseVersion takes major.minor, with or without more behind it. One before 7.4 counts as
// PHP74 and a later PHP 8 than is known as Latest. One after PHP 8 is an error.
func ParseVersion(s string) (Version, error) {
	parts := strings.SplitN(s, VersionSeparator, 3)
	if len(parts) < 2 {
		return 0, fmt.Errorf(errVersionFormat, s)
	}
	major, errMajor := strconv.ParseUint(parts[0], 10, 8)
	minor, errMinor := strconv.ParseUint(parts[1], 10, 8)
	if err := errors.Join(errMajor, errMinor); err != nil {
		return 0, fmt.Errorf(errVersionNumber, s, err)
	}
	switch {
	case major < 8:
		return PHP74, nil
	case major > 8:
		return 0, fmt.Errorf(errVersionNumber, s, ErrFutureVersion)
	case minor > uint64(Latest-PHP80):
		return Latest, nil
	}
	return PHP80 + Version(minor), nil
}

const (
	VersionSeparator   = "."
	versionOnwards     = "+"
	MajorIDStep        = 10000
	MinorIDStep        = 100
	msgFutureVersion   = "a major version after PHP 8"
	errVersionFormat   = "PHP version %q: want major.minor"
	errVersionNumber   = errVersionFormat + ": %w"
	msgKeywordOverflow = "token: %d keywords overflow the keyword table"
)

func (v Version) String() string {
	major, minor := v.parts()
	return major + VersionSeparator + minor
}

// Onwards is String with a plus, as in 8.1+.
func (v Version) Onwards() string { return v.String() + versionOnwards }

// Digits is String without the dot, as in 81.
func (v Version) Digits() string {
	major, minor := v.parts()
	return major + minor
}

func (v Version) parts() (major, minor string) {
	x, y := v.numbers()
	return strconv.Itoa(x), strconv.Itoa(y)
}

func (v Version) numbers() (major, minor int) {
	if v == PHP74 {
		return 7, 4
	}
	return 8, int(v - PHP80)
}

// ID is the PHP_VERSION_ID of the first release.
func (v Version) ID() int64 {
	major, minor := v.numbers()
	return int64(major)*MajorIDStep + int64(minor)*MinorIDStep
}

type Kind uint8

const (
	Invalid Kind = iota

	InlineHTML
	OpenTag
	OpenTagWithEcho
	CloseTag
	Whitespace
	Comment
	DocComment
	BadCharacter

	Variable
	Identifier
	NameQualified
	NameFullyQualified
	NameRelative
	IntegerLiteral
	FloatLiteral
	ConstantString
	EncapsedAndWhitespace
	StringVarname
	NumString
	StartHeredoc
	EndHeredoc
	DollarOpenCurlyBraces
	CurlyOpen

	Abstract
	And
	Array
	As
	Break
	Callable
	Case
	Catch
	Class
	Clone
	Const
	Continue
	Declare
	Default
	Do
	Echo
	Else
	ElseIf
	Empty
	EndDeclare
	EndFor
	EndForeach
	EndIf
	EndSwitch
	EndWhile
	Enum
	Eval
	Exit
	Extends
	Final
	Finally
	Fn
	For
	Foreach
	Function
	Global
	Goto
	HaltCompiler
	If
	Implements
	Include
	IncludeOnce
	InstanceOf
	InsteadOf
	Interface
	Isset
	List
	Match
	Namespace
	New
	Or
	Print
	Private
	PrivateSet
	Protected
	ProtectedSet
	Public
	PublicSet
	Readonly
	Require
	RequireOnce
	Return
	Static
	Switch
	Throw
	Trait
	Try
	Unset
	Use
	Var
	While
	Xor
	Yield
	YieldFrom

	ClassConst
	DirConst
	FileConst
	FunctionConst
	LineConst
	MethodConst
	NamespaceConst
	PropertyConst
	TraitConst

	IntCast
	FloatCast
	StringCast
	ArrayCast
	ObjectCast
	BoolCast
	UnsetCast
	VoidCast

	Attribute
	PlusEqual
	MinusEqual
	MulEqual
	DivEqual
	ConcatEqual
	ModEqual
	AndEqual
	OrEqual
	XorEqual
	ShiftLeftEqual
	ShiftRightEqual
	CoalesceEqual
	PowEqual
	BooleanOr
	BooleanAnd
	IsEqual
	IsNotEqual
	IsIdentical
	IsNotIdentical
	IsSmallerOrEqual
	IsGreaterOrEqual
	Spaceship
	ShiftLeft
	ShiftRight
	Increment
	Decrement
	ObjectOperator
	NullsafeObjectOperator
	DoubleArrow
	DoubleColon
	NamespaceSeparator
	Ellipsis
	Coalesce
	Pow
	Pipe
	AmpersandFollowedByVarOrVararg
	AmpersandNotFollowedByVarOrVararg

	Semicolon
	Colon
	Comma
	Dot
	LeftBracket
	RightBracket
	LeftParen
	RightParen
	BitwiseOr
	BitwiseXor
	Plus
	Minus
	Slash
	Asterisk
	Equals
	Percent
	Bang
	Tilde
	Dollar
	LessThan
	GreaterThan
	Question
	At
	LeftBrace
	RightBrace
	DoubleQuote
	Backtick
	Ampersand

	NumKinds
)

var _ [math.MaxUint8 + 1 - int(NumKinds)]struct{}

type spec struct {
	php  string
	text string
}

const (
	phpInvalid                           = "T_INVALID"
	phpInlineHTML                        = "T_INLINE_HTML"
	phpOpenTag                           = "T_OPEN_TAG"
	phpOpenTagWithEcho                   = "T_OPEN_TAG_WITH_ECHO"
	phpCloseTag                          = "T_CLOSE_TAG"
	phpWhitespace                        = "T_WHITESPACE"
	phpComment                           = "T_COMMENT"
	phpDocComment                        = "T_DOC_COMMENT"
	phpBadCharacter                      = "T_BAD_CHARACTER"
	phpVariable                          = "T_VARIABLE"
	phpIdentifier                        = "T_STRING"
	phpNameQualified                     = "T_NAME_QUALIFIED"
	phpNameFullyQualified                = "T_NAME_FULLY_QUALIFIED"
	phpNameRelative                      = "T_NAME_RELATIVE"
	phpIntegerLiteral                    = "T_LNUMBER"
	phpFloatLiteral                      = "T_DNUMBER"
	phpConstantString                    = "T_CONSTANT_ENCAPSED_STRING"
	phpEncapsedAndWhitespace             = "T_ENCAPSED_AND_WHITESPACE"
	phpStringVarname                     = "T_STRING_VARNAME"
	phpNumString                         = "T_NUM_STRING"
	phpStartHeredoc                      = "T_START_HEREDOC"
	phpEndHeredoc                        = "T_END_HEREDOC"
	phpDollarOpenCurlyBraces             = "T_DOLLAR_OPEN_CURLY_BRACES"
	phpCurlyOpen                         = "T_CURLY_OPEN"
	phpAbstract                          = "T_ABSTRACT"
	phpAnd                               = "T_LOGICAL_AND"
	phpArray                             = "T_ARRAY"
	phpAs                                = "T_AS"
	phpBreak                             = "T_BREAK"
	phpCallable                          = "T_CALLABLE"
	phpCase                              = "T_CASE"
	phpCatch                             = "T_CATCH"
	phpClass                             = "T_CLASS"
	phpClone                             = "T_CLONE"
	phpConst                             = "T_CONST"
	phpContinue                          = "T_CONTINUE"
	phpDeclare                           = "T_DECLARE"
	phpDefault                           = "T_DEFAULT"
	phpDo                                = "T_DO"
	phpEcho                              = "T_ECHO"
	phpElse                              = "T_ELSE"
	phpElseIf                            = "T_ELSEIF"
	phpEmpty                             = "T_EMPTY"
	phpEndDeclare                        = "T_ENDDECLARE"
	phpEndFor                            = "T_ENDFOR"
	phpEndForeach                        = "T_ENDFOREACH"
	phpEndIf                             = "T_ENDIF"
	phpEndSwitch                         = "T_ENDSWITCH"
	phpEndWhile                          = "T_ENDWHILE"
	phpEnum                              = "T_ENUM"
	phpEval                              = "T_EVAL"
	phpExit                              = "T_EXIT"
	phpExtends                           = "T_EXTENDS"
	phpFinal                             = "T_FINAL"
	phpFinally                           = "T_FINALLY"
	phpFn                                = "T_FN"
	phpFor                               = "T_FOR"
	phpForeach                           = "T_FOREACH"
	phpFunction                          = "T_FUNCTION"
	phpGlobal                            = "T_GLOBAL"
	phpGoto                              = "T_GOTO"
	phpHaltCompiler                      = "T_HALT_COMPILER"
	phpIf                                = "T_IF"
	phpImplements                        = "T_IMPLEMENTS"
	phpInclude                           = "T_INCLUDE"
	phpIncludeOnce                       = "T_INCLUDE_ONCE"
	phpInstanceOf                        = "T_INSTANCEOF"
	phpInsteadOf                         = "T_INSTEADOF"
	phpInterface                         = "T_INTERFACE"
	phpIsset                             = "T_ISSET"
	phpList                              = "T_LIST"
	phpMatch                             = "T_MATCH"
	phpNamespace                         = "T_NAMESPACE"
	phpNew                               = "T_NEW"
	phpOr                                = "T_LOGICAL_OR"
	phpPrint                             = "T_PRINT"
	phpPrivate                           = "T_PRIVATE"
	phpPrivateSet                        = "T_PRIVATE_SET"
	phpProtected                         = "T_PROTECTED"
	phpProtectedSet                      = "T_PROTECTED_SET"
	phpPublic                            = "T_PUBLIC"
	phpPublicSet                         = "T_PUBLIC_SET"
	phpReadonly                          = "T_READONLY"
	phpRequire                           = "T_REQUIRE"
	phpRequireOnce                       = "T_REQUIRE_ONCE"
	phpReturn                            = "T_RETURN"
	phpStatic                            = "T_STATIC"
	phpSwitch                            = "T_SWITCH"
	phpThrow                             = "T_THROW"
	phpTrait                             = "T_TRAIT"
	phpTry                               = "T_TRY"
	phpUnset                             = "T_UNSET"
	phpUse                               = "T_USE"
	phpVar                               = "T_VAR"
	phpWhile                             = "T_WHILE"
	phpXor                               = "T_LOGICAL_XOR"
	phpYield                             = "T_YIELD"
	phpYieldFrom                         = "T_YIELD_FROM"
	phpClassConst                        = "T_CLASS_C"
	phpDirConst                          = "T_DIR"
	phpFileConst                         = "T_FILE"
	phpFunctionConst                     = "T_FUNC_C"
	phpLineConst                         = "T_LINE"
	phpMethodConst                       = "T_METHOD_C"
	phpNamespaceConst                    = "T_NS_C"
	phpPropertyConst                     = "T_PROPERTY_C"
	phpTraitConst                        = "T_TRAIT_C"
	phpIntCast                           = "T_INT_CAST"
	phpFloatCast                         = "T_DOUBLE_CAST"
	phpStringCast                        = "T_STRING_CAST"
	phpArrayCast                         = "T_ARRAY_CAST"
	phpObjectCast                        = "T_OBJECT_CAST"
	phpBoolCast                          = "T_BOOL_CAST"
	phpUnsetCast                         = "T_UNSET_CAST"
	phpVoidCast                          = "T_VOID_CAST"
	phpAttribute                         = "T_ATTRIBUTE"
	phpPlusEqual                         = "T_PLUS_EQUAL"
	phpMinusEqual                        = "T_MINUS_EQUAL"
	phpMulEqual                          = "T_MUL_EQUAL"
	phpDivEqual                          = "T_DIV_EQUAL"
	phpConcatEqual                       = "T_CONCAT_EQUAL"
	phpModEqual                          = "T_MOD_EQUAL"
	phpAndEqual                          = "T_AND_EQUAL"
	phpOrEqual                           = "T_OR_EQUAL"
	phpXorEqual                          = "T_XOR_EQUAL"
	phpShiftLeftEqual                    = "T_SL_EQUAL"
	phpShiftRightEqual                   = "T_SR_EQUAL"
	phpCoalesceEqual                     = "T_COALESCE_EQUAL"
	phpPowEqual                          = "T_POW_EQUAL"
	phpBooleanOr                         = "T_BOOLEAN_OR"
	phpBooleanAnd                        = "T_BOOLEAN_AND"
	phpIsEqual                           = "T_IS_EQUAL"
	phpIsNotEqual                        = "T_IS_NOT_EQUAL"
	phpIsIdentical                       = "T_IS_IDENTICAL"
	phpIsNotIdentical                    = "T_IS_NOT_IDENTICAL"
	phpIsSmallerOrEqual                  = "T_IS_SMALLER_OR_EQUAL"
	phpIsGreaterOrEqual                  = "T_IS_GREATER_OR_EQUAL"
	phpSpaceship                         = "T_SPACESHIP"
	phpShiftLeft                         = "T_SL"
	phpShiftRight                        = "T_SR"
	phpIncrement                         = "T_INC"
	phpDecrement                         = "T_DEC"
	phpObjectOperator                    = "T_OBJECT_OPERATOR"
	phpNullsafeObjectOperator            = "T_NULLSAFE_OBJECT_OPERATOR"
	phpDoubleArrow                       = "T_DOUBLE_ARROW"
	phpDoubleColon                       = "T_DOUBLE_COLON"
	phpNamespaceSeparator                = "T_NS_SEPARATOR"
	phpEllipsis                          = "T_ELLIPSIS"
	phpCoalesce                          = "T_COALESCE"
	phpPow                               = "T_POW"
	phpPipe                              = "T_PIPE"
	phpAmpersandFollowedByVarOrVararg    = "T_AMPERSAND_FOLLOWED_BY_VAR_OR_VARARG"
	phpAmpersandNotFollowedByVarOrVararg = "T_AMPERSAND_NOT_FOLLOWED_BY_VAR_OR_VARARG"
)

func charSpec(c byte) spec {
	text := string(rune(c))
	return spec{text, text}
}

func castSpec(php, name string) spec {
	return spec{php, TextLeftParen + name + TextRightParen}
}

var specs = [NumKinds]spec{
	Invalid:               {php: phpInvalid},
	InlineHTML:            {php: phpInlineHTML},
	OpenTag:               {php: phpOpenTag},
	OpenTagWithEcho:       {phpOpenTagWithEcho, TextOpenTagWithEcho},
	CloseTag:              {php: phpCloseTag},
	Whitespace:            {php: phpWhitespace},
	Comment:               {php: phpComment},
	DocComment:            {php: phpDocComment},
	BadCharacter:          {php: phpBadCharacter},
	Variable:              {php: phpVariable},
	Identifier:            {php: phpIdentifier},
	NameQualified:         {php: phpNameQualified},
	NameFullyQualified:    {php: phpNameFullyQualified},
	NameRelative:          {php: phpNameRelative},
	IntegerLiteral:        {php: phpIntegerLiteral},
	FloatLiteral:          {php: phpFloatLiteral},
	ConstantString:        {php: phpConstantString},
	EncapsedAndWhitespace: {php: phpEncapsedAndWhitespace},
	StringVarname:         {php: phpStringVarname},
	NumString:             {php: phpNumString},
	StartHeredoc:          {php: phpStartHeredoc},
	EndHeredoc:            {php: phpEndHeredoc},
	DollarOpenCurlyBraces: {phpDollarOpenCurlyBraces, TextDollarOpenCurlyBraces},
	CurlyOpen:             {php: phpCurlyOpen},

	Abstract:     {phpAbstract, TextAbstract},
	And:          {phpAnd, TextAnd},
	Array:        {phpArray, TextArray},
	As:           {phpAs, TextAs},
	Break:        {phpBreak, TextBreak},
	Callable:     {phpCallable, TextCallable},
	Case:         {phpCase, TextCase},
	Catch:        {phpCatch, TextCatch},
	Class:        {phpClass, TextClass},
	Clone:        {phpClone, TextClone},
	Const:        {phpConst, TextConst},
	Continue:     {phpContinue, TextContinue},
	Declare:      {phpDeclare, TextDeclare},
	Default:      {phpDefault, TextDefault},
	Do:           {phpDo, TextDo},
	Echo:         {phpEcho, TextEcho},
	Else:         {phpElse, TextElse},
	ElseIf:       {phpElseIf, TextElseIf},
	Empty:        {phpEmpty, TextEmpty},
	EndDeclare:   {phpEndDeclare, TextEndDeclare},
	EndFor:       {phpEndFor, TextEndFor},
	EndForeach:   {phpEndForeach, TextEndForeach},
	EndIf:        {phpEndIf, TextEndIf},
	EndSwitch:    {phpEndSwitch, TextEndSwitch},
	EndWhile:     {phpEndWhile, TextEndWhile},
	Enum:         {php: phpEnum},
	Eval:         {phpEval, TextEval},
	Exit:         {phpExit, TextExit},
	Extends:      {phpExtends, TextExtends},
	Final:        {phpFinal, TextFinal},
	Finally:      {phpFinally, TextFinally},
	Fn:           {phpFn, TextFn},
	For:          {phpFor, TextFor},
	Foreach:      {phpForeach, TextForeach},
	Function:     {phpFunction, TextFunction},
	Global:       {phpGlobal, TextGlobal},
	Goto:         {phpGoto, TextGoto},
	HaltCompiler: {phpHaltCompiler, TextHaltCompiler},
	If:           {phpIf, TextIf},
	Implements:   {phpImplements, TextImplements},
	Include:      {phpInclude, TextInclude},
	IncludeOnce:  {phpIncludeOnce, TextIncludeOnce},
	InstanceOf:   {phpInstanceOf, TextInstanceOf},
	InsteadOf:    {phpInsteadOf, TextInsteadOf},
	Interface:    {phpInterface, TextInterface},
	Isset:        {phpIsset, TextIsset},
	List:         {phpList, TextList},
	Match:        {phpMatch, TextMatch},
	Namespace:    {phpNamespace, TextNamespace},
	New:          {phpNew, TextNew},
	Or:           {phpOr, TextOr},
	Print:        {phpPrint, TextPrint},
	Private:      {phpPrivate, TextPrivate},
	PrivateSet:   {phpPrivateSet, TextPrivateSet},
	Protected:    {phpProtected, TextProtected},
	ProtectedSet: {phpProtectedSet, TextProtectedSet},
	Public:       {phpPublic, TextPublic},
	PublicSet:    {phpPublicSet, TextPublicSet},
	Readonly:     {phpReadonly, TextReadonly},
	Require:      {phpRequire, TextRequire},
	RequireOnce:  {phpRequireOnce, TextRequireOnce},
	Return:       {phpReturn, TextReturn},
	Static:       {phpStatic, TextStatic},
	Switch:       {phpSwitch, TextSwitch},
	Throw:        {phpThrow, TextThrow},
	Trait:        {phpTrait, TextTrait},
	Try:          {phpTry, TextTry},
	Unset:        {phpUnset, TextUnset},
	Use:          {phpUse, TextUse},
	Var:          {phpVar, TextVar},
	While:        {phpWhile, TextWhile},
	Xor:          {phpXor, TextXor},
	Yield:        {phpYield, TextYield},
	YieldFrom:    {php: phpYieldFrom},

	ClassConst:     {phpClassConst, TextClassConst},
	DirConst:       {phpDirConst, TextDirConst},
	FileConst:      {phpFileConst, TextFileConst},
	FunctionConst:  {phpFunctionConst, TextFunctionConst},
	LineConst:      {phpLineConst, TextLineConst},
	MethodConst:    {phpMethodConst, TextMethodConst},
	NamespaceConst: {phpNamespaceConst, TextNamespaceConst},
	PropertyConst:  {phpPropertyConst, TextPropertyConst},
	TraitConst:     {phpTraitConst, TextTraitConst},

	IntCast:    castSpec(phpIntCast, TextInt),
	FloatCast:  castSpec(phpFloatCast, TextFloat),
	StringCast: castSpec(phpStringCast, TextString),
	ArrayCast:  castSpec(phpArrayCast, TextArray),
	ObjectCast: castSpec(phpObjectCast, TextObject),
	BoolCast:   castSpec(phpBoolCast, TextBool),
	UnsetCast:  castSpec(phpUnsetCast, TextUnset),
	VoidCast:   castSpec(phpVoidCast, TextVoid),

	Attribute:                         {phpAttribute, TextAttribute},
	PlusEqual:                         {phpPlusEqual, TextPlusEqual},
	MinusEqual:                        {phpMinusEqual, TextMinusEqual},
	MulEqual:                          {phpMulEqual, TextMulEqual},
	DivEqual:                          {phpDivEqual, TextDivEqual},
	ConcatEqual:                       {phpConcatEqual, TextConcatEqual},
	ModEqual:                          {phpModEqual, TextModEqual},
	AndEqual:                          {phpAndEqual, TextAndEqual},
	OrEqual:                           {phpOrEqual, TextOrEqual},
	XorEqual:                          {phpXorEqual, TextXorEqual},
	ShiftLeftEqual:                    {phpShiftLeftEqual, TextShiftLeftEqual},
	ShiftRightEqual:                   {phpShiftRightEqual, TextShiftRightEqual},
	CoalesceEqual:                     {phpCoalesceEqual, TextCoalesceEqual},
	PowEqual:                          {phpPowEqual, TextPowEqual},
	BooleanOr:                         {phpBooleanOr, TextBooleanOr},
	BooleanAnd:                        {phpBooleanAnd, TextBooleanAnd},
	IsEqual:                           {phpIsEqual, TextIsEqual},
	IsNotEqual:                        {phpIsNotEqual, TextIsNotEqual},
	IsIdentical:                       {phpIsIdentical, TextIsIdentical},
	IsNotIdentical:                    {phpIsNotIdentical, TextIsNotIdentical},
	IsSmallerOrEqual:                  {phpIsSmallerOrEqual, TextIsSmallerOrEqual},
	IsGreaterOrEqual:                  {phpIsGreaterOrEqual, TextIsGreaterOrEqual},
	Spaceship:                         {phpSpaceship, TextSpaceship},
	ShiftLeft:                         {phpShiftLeft, TextShiftLeft},
	ShiftRight:                        {phpShiftRight, TextShiftRight},
	Increment:                         {phpIncrement, TextIncrement},
	Decrement:                         {phpDecrement, TextDecrement},
	ObjectOperator:                    {phpObjectOperator, TextObjectOperator},
	NullsafeObjectOperator:            {phpNullsafeObjectOperator, TextNullsafeObjectOperator},
	DoubleArrow:                       {phpDoubleArrow, TextDoubleArrow},
	DoubleColon:                       {phpDoubleColon, TextDoubleColon},
	NamespaceSeparator:                {phpNamespaceSeparator, string(CharBackslash)},
	Ellipsis:                          {phpEllipsis, TextEllipsis},
	Coalesce:                          {phpCoalesce, TextCoalesce},
	Pow:                               {phpPow, TextPow},
	Pipe:                              {phpPipe, TextPipe},
	AmpersandFollowedByVarOrVararg:    {php: phpAmpersandFollowedByVarOrVararg},
	AmpersandNotFollowedByVarOrVararg: {php: phpAmpersandNotFollowedByVarOrVararg},

	Semicolon:    charSpec(CharSemicolon),
	Colon:        charSpec(CharColon),
	Comma:        charSpec(CharComma),
	Dot:          charSpec(CharDot),
	LeftBracket:  charSpec(CharLeftBracket),
	RightBracket: charSpec(CharRightBracket),
	LeftParen:    charSpec(CharLeftParen),
	RightParen:   charSpec(CharRightParen),
	BitwiseOr:    charSpec(CharVerticalBar),
	BitwiseXor:   charSpec(CharCaret),
	Plus:         charSpec(CharPlus),
	Minus:        charSpec(CharMinus),
	Slash:        charSpec(CharSlash),
	Asterisk:     charSpec(CharAsterisk),
	Equals:       charSpec(CharEquals),
	Percent:      charSpec(CharPercent),
	Bang:         charSpec(CharBang),
	Tilde:        charSpec(CharTilde),
	Dollar:       charSpec(CharDollar),
	LessThan:     charSpec(CharLessThan),
	GreaterThan:  charSpec(CharGreaterThan),
	Question:     charSpec(CharQuestion),
	At:           charSpec(CharAt),
	LeftBrace:    charSpec(CharLeftBrace),
	RightBrace:   charSpec(CharRightBrace),
	DoubleQuote:  charSpec(CharDoubleQuote),
	Backtick:     charSpec(CharBacktick),
	Ampersand:    charSpec(CharAmpersand),
}

// String is the name that PHP gives the token, as token_name() does, or the character for
// one that has none.
func (k Kind) String() string {
	return specs[k].php
}

var introduced = [NumKinds]Version{
	NameQualified:                     PHP80,
	NameFullyQualified:                PHP80,
	NameRelative:                      PHP80,
	Match:                             PHP80,
	Attribute:                         PHP80,
	NullsafeObjectOperator:            PHP80,
	Enum:                              PHP81,
	PrivateSet:                        PHP84,
	ProtectedSet:                      PHP84,
	PublicSet:                         PHP84,
	Readonly:                          PHP81,
	PropertyConst:                     PHP84,
	VoidCast:                          PHP85,
	Pipe:                              PHP85,
	AmpersandFollowedByVarOrVararg:    PHP81,
	AmpersandNotFollowedByVarOrVararg: PHP81,
}

// Canonical is Ampersand for both tokens that PHP makes of it, and any other kind as it is.
func (k Kind) Canonical() Kind {
	switch k {
	case AmpersandFollowedByVarOrVararg, AmpersandNotFollowedByVarOrVararg:
		return Ampersand
	}
	return k
}

// Connective is BooleanAnd for && and and, BooleanOr for || and or, and Invalid for any
// other.
func (k Kind) Connective() Kind {
	switch k {
	case BooleanAnd, And:
		return BooleanAnd
	case BooleanOr, Or:
		return BooleanOr
	}
	return Invalid
}

// Text is how the token is written, and empty where that differs from one to the next.
func (k Kind) Text() string {
	return specs[k].text
}

// In tells whether PHP has the token in a version.
func (k Kind) In(v Version) bool {
	return introduced[k] <= v
}

// IsCharacter tells whether token_get_all() gives the token as a string and not as an array.
func (k Kind) IsCharacter() bool {
	return specs[k].php == specs[k].text
}

func (k Kind) IsTrivia() bool {
	return k == Whitespace || k == Comment || k == DocComment
}

// IsAssignment tells whether the token is = or one such as +=.
func (k Kind) IsAssignment() bool {
	return k == Equals || k >= PlusEqual && k <= PowEqual
}

func (k Kind) IsVisibility() bool {
	return k == Public || k == Protected || k == Private
}

// IsSemiReserved tells whether a member may have the token as its name.
func (k Kind) IsSemiReserved() bool {
	return k == Identifier || k >= Abstract && k <= TraitConst && k != HaltCompiler
}

const LongestKeyword = len(TextHaltCompiler)

type keyword struct {
	text string
	kind Kind
}

type keywordBucket struct{ from, to uint8 }

type keywordTable struct {
	buckets [LongestKeyword + 1][utf8.RuneSelf]keywordBucket
	entries []keyword
}

func keywordText(k Kind) (string, bool) {
	text := specs[k].text
	return text, text != TextNone && !isModifierSet(text)
}

var keywords = func() (t keywordTable) {
	t.entries = []keyword{{TextDie, Exit}}
	for k := Abstract; k <= TraitConst; k++ {
		if text, ok := keywordText(k); ok {
			t.entries = append(t.entries, keyword{text, k})
		}
	}
	slices.SortFunc(t.entries, func(a, b keyword) int {
		return cmp.Or(cmp.Compare(len(a.text), len(b.text)), cmp.Compare(a.text, b.text))
	})
	if len(t.entries) > math.MaxUint8 {
		panic(fmt.Sprintf(msgKeywordOverflow, len(t.entries)))
	}
	for i, e := range t.entries {
		b := &t.buckets[len(e.text)][e.text[0]]
		if b.to == 0 {
			b.from = uint8(i)
		}
		b.to = uint8(i + 1)
	}
	return t
}()

// Keyword finds the kind of a word, without regard to case, in the latest version: Kind.In
// tells for others.
func Keyword(label string) (Kind, bool) {
	if len(label) == 0 || len(label) > LongestKeyword || label[0] >= utf8.RuneSelf {
		return Invalid, false
	}
	b := keywords.buckets[len(label)][LowerASCII(label[0])]
	for _, e := range keywords.entries[b.from:b.to] {
		if EqualFoldASCII(label, e.text) {
			return e.kind, true
		}
	}
	return Invalid, false
}

func IsUpperASCII(c byte) bool { return CharUpperA <= c && c <= CharUpperZ }

func IsLowerASCII(c byte) bool { return CharLowerA <= c && c <= CharLowerZ }

func IsLetterASCII(c byte) bool { return IsUpperASCII(c) || IsLowerASCII(c) }

func LowerASCII(c byte) byte {
	if IsUpperASCII(c) {
		return c + CharLowerA - CharUpperA
	}
	return c
}

func UpperASCII(c byte) byte {
	if IsLowerASCII(c) {
		return c - (CharLowerA - CharUpperA)
	}
	return c
}

const longestPunctuator = 3

type punctuator struct {
	bytes, mask uint32
	n           uint8
	kind        Kind
}

func packPunctuator(src string) uint32 {
	var w uint32
	for i := range min(len(src), longestPunctuator) {
		w |= uint32(src[i]) << (8 * i)
	}
	return w
}

var punctuators = func() (byFirst [256][]punctuator) {
	for n := longestPunctuator; n > 0; n-- {
		for k := Attribute; k < NumKinds; k++ {
			if text := specs[k].text; len(text) == n {
				byFirst[text[0]] = append(byFirst[text[0]], punctuator{
					bytes: packPunctuator(text),
					mask:  1<<(8*n) - 1,
					n:     uint8(n),
					kind:  k,
				})
			}
		}
	}
	return byFirst
}()

var loneCharacters = func() (alone [256]Kind) {
	for c, candidates := range punctuators {
		if len(candidates) == 1 && candidates[0].n == 1 && candidates[0].kind.In(PHP74) {
			alone[c] = candidates[0].kind
		}
	}
	return alone
}()

// Punctuator gives the longest operator or character that src, which is not empty, starts
// with, and its length.
func Punctuator(src string, v Version) (Kind, int) {
	if k := loneCharacters[src[0]]; k != Invalid {
		return k, 1
	}
	w := packPunctuator(src)
	for _, p := range punctuators[src[0]] {
		if w&p.mask == p.bytes && p.kind.In(v) {
			return p.kind, int(p.n)
		}
	}
	return Invalid, 0
}

func isModifierSet(text string) bool {
	return strings.IndexByte(text, CharLeftParen) >= 0
}

var modifierSets = func() map[string]Kind {
	m := map[string]Kind{}
	for k := Abstract; k <= TraitConst; k++ {
		if text := specs[k].text; isModifierSet(text) {
			m[text] = k
		}
	}
	return m
}()

// ModifierSet finds the kind of private(set) and the like, in lower case without spaces.
func ModifierSet(lower string) (Kind, bool) {
	k, ok := modifierSets[lower]
	return k, ok
}
