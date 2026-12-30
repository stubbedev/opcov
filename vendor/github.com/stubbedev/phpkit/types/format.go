package types

import (
	"bytes"
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
)

const (
	wordNonNull     = "nonnull"
	wordRecursion   = "*RECURSION*"
	sortedMembers   = 16
	memberWidth     = 16
	wordThis        = phpdoc.TextThis
	floatPoint      = string(rune(token.CharDot)) + string(rune(token.CharDigitZero))
	decimal         = 10
	floatFormat     = 'f'
	floatDigits     = token.CharLowerE
	floatExponent   = token.CharUpperE
	shortestFloat   = -1
	float64Bits     = 64
	fixedFloatMin   = -4
	fixedFloatMax   = 17
	keywordBuffer   = 64
	controlLettered = 7
	controlLetters  = "abtnvfr"
	octalShift      = 3
	octalDigit      = 7
	describedLimit  = 4096
)

var (
	resourceWords = [...]string{AnyResource: phpdoc.KeywordResource, OpenResource: phpdoc.KeywordOpenResource, ClosedResource: phpdoc.KeywordClosedResource}
	filterWords   = [numClassFilters]string{
		AnyClass: phpdoc.KeywordClassString, ClassOnly: phpdoc.KeywordClassString, InterfaceOnly: phpdoc.KeywordInterfaceString,
		TraitOnly: phpdoc.KeywordTraitString, EnumOnly: phpdoc.KeywordEnumString,
	}
	mixedWords = [...]string{
		MixedAny: token.TextMixed, MixedNonNull: wordNonNull, MixedTruthy: phpdoc.KeywordNonEmptyMixed, MixedFalsy: phpdoc.KeywordEmpty,
	}
	operatorWords = [numOperators]string{
		KeyOf: phpdoc.KeywordKeyOf, ValueOf: phpdoc.KeywordValueOf, IntMask: phpdoc.KeywordIntMask, IntMaskOf: phpdoc.KeywordIntMaskOf,
		PropertiesOf: phpdoc.KeywordPropertiesOf, New: phpdoc.KeywordNew, TemplateType: phpdoc.KeywordTemplateType,
		CovariantArg: phpdoc.KeywordCovariant, ContravariantArg: phpdoc.KeywordContravariant,
	}
	simpleWords = [numKinds]string{
		KindNever: token.TextNever, KindVoid: token.TextVoid, KindNull: token.TextNull, KindBool: token.TextBool,
		KindTrue: token.TextTrue, KindFalse: token.TextFalse, KindNumeric: phpdoc.KeywordNumeric,
		KindArrayKey: phpdoc.KeywordArrayKey,
	}
	stringParts = [...]struct {
		flag StringFlags
		word string
	}{
		{CallableString, phpdoc.KeywordCallableString},
		{DecimalInt, phpdoc.KeywordDecimalIntString},
		{Literal, phpdoc.KeywordLiteralString},
		{Lowercase, phpdoc.KeywordLowercaseString},
		{NonDecimalInt, phpdoc.KeywordNonDecimalIntString},
		{NonEmpty, phpdoc.KeywordNonEmptyString},
		{NonFalsy, phpdoc.KeywordNonFalsyString},
		{Numeric, phpdoc.KeywordNumericString},
		{Uppercase, phpdoc.KeywordUppercaseString},
	}
	grouped = kinds(KindUnion, KindIntersection)
)

type verbosity uint8

const (
	precise verbosity = iota
	valueLevel
	// asSource is precise with full names, as code in any namespace and class writes them.
	asSource
)

const caseFlags = Lowercase | Uppercase

func (v verbosity) full(b []byte) bool { return v == valueLevel && len(b) >= describedLimit }

func (v verbosity) shown(text string) (string, bool) {
	if v != valueLevel || len(text) <= describedLimit {
		return text, true
	}
	end := describedLimit
	for !utf8.RuneStart(text[end]) && end > describedLimit-utf8.UTFMax {
		end--
	}
	return text[:end], false
}

func appendText(b []byte, text string, v verbosity) []byte {
	shown, whole := v.shown(text)
	if b = appendQuoted(b, shown); !whole {
		b = append(b, token.TextEllipsis...)
	}
	return b
}

// String writes the type as a docblock does, with all that is known of it.
func (t Type) String() string { return string(t.AppendTo(nil)) }

// Describe writes the type for a person to read, as PHPStan does in its messages:
// a benevolent union is in parentheses, and refinements such as lowercase are
// left out. It stops at a length. String keeps everything, and can be parsed again.
func (t Type) Describe() string { return string(t.appendAt(nil, valueLevel)) }

// AppendSource appends String to b as a docblock in any namespace writes it: with a leading
// separator before the names of classes, and static and $this without their class.
func (t Type) AppendSource(b []byte) []byte { return t.appendAt(b, asSource) }

func (v verbosity) appendClass(b []byte, class string) []byte {
	if v == asSource && !token.IsClassFetchWord(class) && !strings.HasPrefix(class, token.TextNamespaceSeparator) {
		b = append(b, token.CharBackslash)
	}
	return append(b, class...)
}

// AppendTo appends String to b.
func (t Type) AppendTo(b []byte) []byte { return t.appendAt(b, precise) }

func (t Type) appendAt(b []byte, v verbosity) []byte {
	switch {
	case t.IsNil():
		return b
	case v.full(b):
		return append(b, token.TextEllipsis...)
	}
	k := t.Kind()
	if w := simpleWords[k]; w != token.TextNone {
		return append(b, w...)
	}
	switch k {
	case KindMixed:
		if v == valueLevel && t.Mixed() != MixedFalsy {
			return append(b, token.TextMixed...)
		}
		b = append(b, mixedWords[t.Mixed()]...)
		if subtracted := t.Subtracted(); !subtracted.IsNil() {
			b = appendOperand(append(b, token.CharTilde), subtracted, v)
		}
		return b
	case KindObject:
		b = append(b, token.TextObject...)
		if subtracted := t.Subtracted(); !subtracted.IsNil() && v != valueLevel {
			b = appendOperand(append(b, token.CharTilde), subtracted, v)
		}
		return b
	case KindScalar:
		if t.Truthy() {
			return append(b, phpdoc.KeywordNonEmptyScalar...)
		}
		return append(b, phpdoc.KeywordScalar...)
	case KindInt:
		return t.appendRange(b)
	case KindIntLit:
		return strconv.AppendInt(b, t.IntValue(), decimal)
	case KindFloat:
		return t.appendFloatRange(b)
	case KindFloatLit:
		return appendFloat(b, t.FloatValue())
	case KindString:
		return appendStringFlags(b, t.StringFlags(), v)
	case KindStringLit:
		return appendText(b, t.Literal(), v)
	case KindClassString:
		b = append(b, filterWords[t.Filter()]...)
		if of := t.Of(); !of.IsNil() {
			b = appendAngled(b, of, v)
		}
		return b
	case KindClassStringLit:
		if v == valueLevel {
			return appendQuoted(b, t.Class())
		}
		return append(append(v.appendClass(b, t.Class()), token.TextDoubleColon...), token.TextClass...)
	case KindResource:
		return append(b, resourceWords[t.Resource()]...)
	case KindObjectShape:
		return t.appendShape(append(b, token.TextObject...), v)
	case KindNamed:
		return t.appendNamed(b, v)
	case KindEnumCase, KindClassConst:
		if class := t.Class(); class != token.TextNone {
			b = append(v.appendClass(b, class), token.TextDoubleColon...)
			return append(b, t.Name()...)
		}
		return v.appendClass(b, t.Name())
	case KindTemplate:
		b = append(b, t.Name()...)
		if t.has(flagNarrowed) {
			b = appendOperand(append(b, phpdoc.TextIntersection...), t.Bound(), v)
		}
		return b
	case KindAlias:
		return append(b, t.Name()...)
	case KindAppliedAlias:
		b = append(b, t.Alias().Name()...)
		return append(t.appendElems(append(b, token.CharLessThan), v), token.CharGreaterThan)
	case KindParamRef:
		return append(append(b, token.CharDollar), t.Name()...)
	case KindIntersection:
		return t.appendJoined(b, phpdoc.TextIntersection, v)
	case KindUnion:
		switch {
		case !t.Benevolent():
			return t.appendUnion(b, v)
		case v == valueLevel:
			return append(t.appendUnion(append(b, token.CharLeftParen), v), token.CharRightParen)
		}
		b = append(append(b, phpdoc.KeywordBenevolent...), token.CharLessThan)
		return append(t.appendUnion(b, v), token.CharGreaterThan)
	case KindArray:
		return t.appendArray(b, v)
	case KindList:
		return t.appendList(b, v)
	case KindIterable:
		b = append(b, token.TextIterable...)
		switch key, value := t.Key(), t.Value(); {
		case isMixed(key) && isImplicitMixed(value):
		case isMixed(key):
			b = appendAngled(b, value, v)
		default:
			b = append(t.appendKeyValue(append(b, token.CharLessThan), v), token.CharGreaterThan)
		}
		return b
	case KindShape:
		word := token.TextArray
		switch list := t.describedAsList() || v != valueLevel && t.IsList() && t.Unsealed(); {
		case t.has(flagNonEmpty) && list:
			word = phpdoc.KeywordNonEmptyList
		case t.has(flagNonEmpty):
			word = phpdoc.KeywordNonEmptyArray
		case list:
			word = phpdoc.KeywordList
		}
		return t.appendShape(append(b, word...), v)
	case KindShapeItem:
		return t.appendItem(b, v)
	case KindCallable:
		return t.appendCallable(b, v)
	case KindParam:
		return t.appendParam(b, v)
	case KindConditional:
		return t.appendConditional(b, v)
	case KindOperator:
		return t.appendOperator(b, v)
	case KindRecursive:
		if self, _ := boundRecursion(t.Body(), 1); v == valueLevel || self.Name() != token.TextNone {
			return t.Body().appendAt(b, v)
		}
		return appendAngled(append(b, phpdoc.KeywordRecursive...), t.Body(), v)
	case KindRecursion:
		if name := t.Name(); name != token.TextNone {
			return append(b, name...)
		}
		if v == valueLevel {
			return append(b, wordRecursion...)
		}
		b = append(b, phpdoc.KeywordRecursion...)
		if level := t.Level(); level > 1 {
			b = append(strconv.AppendUint(append(b, token.CharLessThan), uint64(level), decimal), token.CharGreaterThan)
		}
		return b
	}
	return b
}

func isMixed(t Type) bool {
	return t.Kind() == KindMixed && t.Mixed() == MixedAny && t.Subtracted().IsNil()
}

func isImplicitMixed(t Type) bool { return isMixed(t) && !t.Explicit() }

func appendAngled(b []byte, t Type, v verbosity) []byte {
	return append(t.appendAt(append(b, token.CharLessThan), v), token.CharGreaterThan)
}

type bound func([]byte) []byte

func appendInterval(b []byte, word string, low, high bound) []byte {
	b = append(append(b, word...), token.CharLessThan)
	if low == nil {
		b = append(b, phpdoc.KeywordMin...)
	} else {
		b = low(b)
	}
	b = append(b, phpdoc.TextListSeparator...)
	if high == nil {
		b = append(b, phpdoc.KeywordMax...)
	} else {
		b = high(b)
	}
	return append(b, token.CharGreaterThan)
}

func (t Type) appendRange(b []byte) []byte {
	r := t.Range()
	if !r.HasMin && !r.HasMax {
		return append(b, token.TextInt...)
	}
	var low, high bound
	if r.HasMin {
		low = func(b []byte) []byte { return strconv.AppendInt(b, r.Min, decimal) }
	}
	if r.HasMax {
		high = func(b []byte) []byte { return strconv.AppendInt(b, r.Max, decimal) }
	}
	return appendInterval(b, token.TextInt, low, high)
}

func (t Type) appendFloatRange(b []byte) []byte {
	r, ok := t.FloatRange()
	if !ok {
		return append(b, token.TextFloat...)
	}
	var low, high bound
	if !math.IsInf(r.Min, -1) {
		low = func(b []byte) []byte { return appendFloat(b, r.Min) }
	}
	if !math.IsInf(r.Max, 1) {
		high = func(b []byte) []byte { return appendFloat(b, r.Max) }
	}
	return appendInterval(b, token.TextFloat, low, high)
}

func appendFloat(b []byte, v float64) []byte {
	switch {
	case math.IsNaN(v):
		return append(b, token.TextNan...)
	case math.IsInf(v, 0):
		if v < 0 {
			b = append(b, token.CharMinus)
		}
		return append(b, token.TextInf...)
	}
	start := len(b)
	b = strconv.AppendFloat(b, v, floatDigits, shortestFloat, float64Bits)
	at := bytes.IndexByte(b[start:], floatDigits) + start
	exponent, _ := strconv.Atoi(string(b[at+1:]))
	if exponent >= fixedFloatMin && exponent < fixedFloatMax {
		b = strconv.AppendFloat(b[:start], v, floatFormat, shortestFloat, float64Bits)
		if bytes.IndexByte(b[start:], token.CharDot) < 0 {
			b = append(b, floatPoint...)
		}
		return b
	}
	b = b[:at]
	if bytes.IndexByte(b[start:], token.CharDot) < 0 {
		b = append(b, floatPoint...)
	}
	b = append(b, floatExponent)
	if exponent >= 0 {
		b = append(b, token.CharPlus)
	}
	return strconv.AppendInt(b, int64(exponent), decimal)
}

func shownStringPart(part, f StringFlags, v verbosity) bool {
	return f&part != 0 && (v != valueLevel || part&caseFlags == 0) && !impliedPart(part, f)
}

func shownStringParts(f StringFlags, v verbosity) int {
	n := 0
	for _, part := range stringParts {
		if shownStringPart(part.flag, f, v) {
			n++
		}
	}
	return n
}

func appendStringFlags(b []byte, f StringFlags, v verbosity) []byte {
	start := len(b)
	for _, part := range stringParts {
		if !shownStringPart(part.flag, f, v) {
			continue
		}
		if len(b) > start {
			b = append(b, phpdoc.TextIntersection...)
		}
		b = append(b, part.word...)
	}
	if len(b) == start {
		b = append(b, token.TextString...)
	}
	return b
}

func impliedPart(part, f StringFlags) bool {
	for _, other := range stringParts {
		if other.flag != part && f&other.flag != 0 && normalFlags(other.flag)&part != 0 {
			return true
		}
	}
	return false
}

func appendQuoted(b []byte, s string) []byte {
	if strings.ContainsFunc(s, func(r rune) bool { return r < token.CharSpace }) {
		return appendEscaped(b, s)
	}
	b = append(b, token.CharSingleQuote)
	for i := range len(s) {
		if s[i] == token.CharSingleQuote || s[i] == token.CharBackslash {
			b = append(b, token.CharBackslash)
		}
		b = append(b, s[i])
	}
	return append(b, token.CharSingleQuote)
}

func appendEscaped(b []byte, s string) []byte {
	b = append(b, token.CharDoubleQuote)
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= controlLettered && c < controlLettered+byte(len(controlLetters)):
			b = append(b, token.CharBackslash, controlLetters[c-controlLettered])
		case c < token.CharSpace:
			b = append(b, token.CharBackslash, token.CharDigitZero+c>>octalShift>>octalShift, token.CharDigitZero+c>>octalShift&octalDigit, token.CharDigitZero+c&octalDigit)
		case c == token.CharDoubleQuote || c == token.CharBackslash:
			b = append(b, token.CharBackslash, c)
		default:
			b = append(b, c)
		}
	}
	return append(b, token.CharDoubleQuote)
}

func (t Type) appendNamed(b []byte, v verbosity) []byte {
	late := t.Late()
	if v == asSource && late != Exact {
		if late == This {
			return append(b, token.TextVariablePrefix+token.TextThis...)
		}
		return append(b, token.TextStatic...)
	}
	switch late {
	case Static:
		b = append(append(b, token.TextStatic...), token.CharLeftParen)
	case This:
		b = append(append(b, wordThis...), token.CharLeftParen)
	}
	if class := t.Class(); v == asSource {
		b = v.appendClass(b, class)
	} else if keywordName(class) {
		b = append(append(b, token.CharBackslash), class...)
	} else {
		b = append(b, class...)
	}
	if t.Len() > 0 {
		b = append(t.appendElems(append(b, token.CharLessThan), v), token.CharGreaterThan)
	}
	if late != Exact {
		b = append(b, token.CharRightParen)
	}
	return b
}

func keywordName(class string) bool {
	if len(class) > keywordBuffer {
		return false
	}
	var buf [keywordBuffer]byte
	_, ok := keywordTypes[string(token.AppendLowerASCII(buf[:0], class))]
	return ok
}

func (t Type) appendElems(b []byte, v verbosity) []byte {
	return t.appendEach(b, v, func(b []byte, elem Type) []byte { return elem.appendAt(b, v) })
}

func (t Type) appendEach(b []byte, v verbosity, write func(b []byte, elem Type) []byte) []byte {
	for i, id := range t.ids() {
		if i > 0 {
			b = append(b, phpdoc.TextListSeparator...)
		}
		if v.full(b) {
			return append(b, token.TextEllipsis...)
		}
		b = write(b, Type{t.a, id})
	}
	return b
}

func appendOperand(b []byte, t Type, v verbosity) []byte {
	if t.is(grouped) || t.Narrowed() {
		return append(t.appendAt(append(b, token.CharLeftParen), v), token.CharRightParen)
	}
	return t.appendAt(b, v)
}

func (t Type) appendJoined(b []byte, sep string, v verbosity) []byte {
	for i, id := range t.ids() {
		if i > 0 {
			b = append(b, sep...)
		}
		b = appendOperand(b, Type{t.a, id}, v)
	}
	return b
}

func (t Type) appendUnion(b []byte, v verbosity) []byte {
	var stack [sortedMembers]describedMember
	members := stack[:0]
	text := make([]byte, 0, len(t.ids())*memberWidth)
	for _, id := range t.ids() {
		if v.full(text) {
			break
		}
		start, member := len(text), Type{t.a, id}
		if member.Kind() == KindCallable && member.HasSignature() {
			text = append(member.appendAt(append(text, token.CharLeftParen), v), token.CharRightParen)
		} else {
			text = appendOperand(text, member, v)
		}
		members = append(members, describedMember{t: member, start: start, end: len(text)})
	}
	slices.SortStableFunc(members, func(x, y describedMember) int {
		return compareDescribed(x.t, y.t, string(text[x.start:x.end]), string(text[y.start:y.end]))
	})
	for i, m := range members {
		if i > 0 {
			b = append(b, phpdoc.TextUnion...)
		}
		if m.t.Kind() == KindString && shownStringParts(m.t.StringFlags(), v) > 1 {
			b = append(append(append(b, token.CharLeftParen), text[m.start:m.end]...), token.CharRightParen)
			continue
		}
		b = append(b, text[m.start:m.end]...)
	}
	if len(members) < len(t.ids()) {
		b = append(append(b, phpdoc.TextUnion...), token.TextEllipsis...)
	}
	return b
}

func (t Type) appendKeyValue(b []byte, v verbosity) []byte {
	b = append(t.Key().appendAt(b, v), phpdoc.TextListSeparator...)
	return t.Value().appendAt(b, v)
}

func (t Type) appendArray(b []byte, v verbosity) []byte {
	word := token.TextArray
	if t.NonEmpty() {
		word = phpdoc.KeywordNonEmptyArray
	}
	b = append(b, word...)
	key, value := t.Key(), t.Value()
	switch {
	case key.Kind() == KindArrayKey && isImplicitMixed(value):
		return b
	case key.Kind() == KindArrayKey:
		return appendAngled(b, value, v)
	}
	return append(t.appendKeyValue(append(b, token.CharLessThan), v), token.CharGreaterThan)
}

func (t Type) appendList(b []byte, v verbosity) []byte {
	word := phpdoc.KeywordList
	if t.NonEmpty() {
		word = phpdoc.KeywordNonEmptyList
	}
	b = append(b, word...)
	if value := t.Value(); !isImplicitMixed(value) {
		b = appendAngled(b, value, v)
	}
	return b
}

func (t Type) describedAsList() bool {
	if !t.IsList() || t.Len() < 2 {
		return false
	}
	return slices.ContainsFunc(t.ids(), func(id ID) bool { return Type{t.a, id}.Optional() })
}

func sequential(n int, at func(int) Type) bool {
	for i := range n {
		item := at(i)
		if item.Optional() || !isPlace(item.Key(), i) {
			return false
		}
	}
	return true
}

func (t Type) appendShape(b []byte, v verbosity) []byte {
	b = append(b, token.CharLeftBrace)
	if t.Kind() == KindShape && sequential(t.Len(), t.At) {
		b = t.appendEach(b, v, func(b []byte, item Type) []byte { return item.Value().appendAt(b, v) })
	} else {
		b = t.appendElems(b, v)
	}
	if !t.Unsealed() {
		return append(b, token.CharRightBrace)
	}
	if t.Len() > 0 {
		b = append(b, phpdoc.TextListSeparator...)
	}
	b = append(b, token.TextEllipsis...)
	if value := t.Value(); !value.IsNil() {
		b = append(b, token.CharLessThan)
		if key := t.Key(); !key.IsNil() && !t.IsList() {
			b = append(key.appendAt(b, v), phpdoc.TextListSeparator...)
		}
		b = append(value.appendAt(b, v), token.CharGreaterThan)
	}
	return append(b, token.CharRightBrace)
}

func (t Type) appendItem(b []byte, v verbosity) []byte {
	key := t.Key()
	if key.Kind() == KindStringLit {
		b = appendShapeKey(b, key.Literal())
	} else {
		b = key.appendAt(b, v)
	}
	if t.Optional() {
		b = append(b, token.CharQuestion)
	}
	return t.Value().appendAt(append(b, phpdoc.TextTypeSeparator...), v)
}

func appendShapeKey(b []byte, key string) []byte {
	quote := byte(token.CharSingleQuote)
	switch {
	case strings.ContainsRune(key, token.CharDoubleQuote):
	case strings.ContainsRune(key, token.CharSingleQuote):
		quote = token.CharDoubleQuote
	case keyIdentifier(key):
		return append(b, key...)
	}
	return append(append(append(b, quote), key...), quote)
}

func keyIdentifier(key string) bool {
	head := true
	for i := range len(key) {
		c := key[i]
		identifier := token.IsLetterASCII(c) || c == token.CharUnderscore || c >= utf8.RuneSelf
		switch {
		case c == token.CharBackslash:
			if head && i > 0 {
				return false
			}
			head = true
		case head:
			if !identifier {
				return false
			}
			head = false
		case !identifier && !token.IsDigit(c) && c != token.CharMinus:
			return false
		}
	}
	return !head
}

func (t Type) appendCallable(b []byte, v verbosity) []byte {
	if v == asSource && t.Form() == Closure {
		b = append(b, token.CharBackslash)
	}
	if !t.HasSignature() {
		return append(b, callableWord(t)...)
	}
	if v == valueLevel && t.Form() == Closure {
		b = append(b, token.TextClosure...)
	} else {
		b = append(b, callableWord(t)...)
	}
	if templates := t.templateIDs(); len(templates) > 0 {
		b = append(b, token.CharLessThan)
		for i, id := range templates {
			if i > 0 {
				b = append(b, phpdoc.TextListSeparator...)
			}
			b = Type{t.a, id}.appendDeclaration(b, v)
		}
		b = append(b, token.CharGreaterThan)
	}
	b = append(t.appendElems(append(b, token.CharLeftParen), v), token.CharRightParen)
	if r := t.Return(); !r.IsNil() {
		b = appendOperand(append(b, phpdoc.TextTypeSeparator...), r, v)
	}
	return b
}

func (t Type) appendDeclaration(b []byte, v verbosity) []byte {
	b = append(b, t.Name()...)
	if bound := t.Bound(); !bound.IsNil() {
		b = bound.appendAt(append(b, phpdoc.TextOf...), v)
	}
	return b
}

func (t Type) appendParam(b []byte, v verbosity) []byte {
	b = t.ParamType().appendAt(b, v)
	name, byRef := t.Name(), t.ByRef()
	if v == valueLevel {
		name, byRef = token.TextNone, false
	}
	if byRef || t.Variadic() || name != token.TextNone {
		b = append(b, token.CharSpace)
	}
	if byRef {
		b = append(b, token.CharAmpersand)
	}
	if t.Variadic() {
		b = append(b, token.TextEllipsis...)
	}
	if name != token.TextNone {
		b = append(append(b, token.CharDollar), name...)
	}
	if t.Optional() {
		b = append(b, token.CharEquals)
	}
	return b
}

func (t Type) appendConditional(b []byte, v verbosity) []byte {
	b = t.Subject().appendAt(append(b, token.CharLeftParen), v)
	b = append(b, phpdoc.TextIs...)
	if t.Negated() {
		b = append(b, phpdoc.TextNot...)
	}
	b = t.Target().appendAt(b, v)
	b = t.Then().appendAt(append(b, phpdoc.TextThen...), v)
	b = t.Else().appendAt(append(b, phpdoc.TextElse...), v)
	return append(b, token.CharRightParen)
}

func (t Type) appendOperator(b []byte, v verbosity) []byte {
	switch t.Operator() {
	case OffsetOf, Item:
		b = t.At(0).appendAt(b, v)
		return append(t.At(1).appendAt(append(b, token.CharLeftBracket), v), token.CharRightBracket)
	case Spread:
		return append(t.appendElems(append(append(b, token.CharLeftBracket), token.TextEllipsis...), v), token.CharRightBracket)
	case CovariantArg, ContravariantArg:
		return t.At(0).appendAt(append(append(b, operatorWords[t.Operator()]...), token.CharSpace), v)
	case AnyArg:
		return append(b, phpdoc.TextWildcard...)
	case ClassOr:
		return t.At(0).appendAt(b, v)
	case CaseName:
		return append(append(t.At(0).appendAt(b, v), token.TextObjectOperator...), token.TextEnumName...)
	}
	if symbol := binaryTokens[t.Operator()]; symbol != token.Invalid {
		b = append(append(append(t.At(0).appendAt(b, v), token.CharSpace), symbol.Text()...), token.CharSpace)
		return t.At(1).appendAt(b, v)
	}
	b = append(b, operatorWords[t.Operator()]...)
	return append(t.appendElems(append(b, token.CharLessThan), v), token.CharGreaterThan)
}

type describedMember struct {
	t          Type
	start, end int
}

func compareDescribed(x, y Type, tx, ty string) int {
	kx, ky := x.Kind(), y.Kind()
	switch {
	case kx == KindNull:
		return 1
	case ky == KindNull:
		return -1
	}
	if c := cmp.Compare(boolOrder(boolLiterals.has(kx)), boolOrder(boolLiterals.has(ky))); c != 0 {
		return c
	}
	if c := cmp.Compare(boolOrder(!scalarLiterals.has(kx)), boolOrder(!scalarLiterals.has(ky))); c != 0 {
		return c
	}
	switch {
	case numberLiterals.has(kx) && numberLiterals.has(ky):
		return compareNumbers(x, y)
	case kx == KindInt && ky == KindInt:
		return compareRanges(x.Range(), y.Range())
	case stringLiterals.has(kx) && stringLiterals.has(ky):
		return compareText(literalText(x), literalText(y))
	case kx == KindEnumCase && ky == KindEnumCase, kx == KindCallable && ky == KindCallable, stringKinds.has(kx) && stringKinds.has(ky):
		return compareText(tx, ty)
	case kx == KindFloat && ky == KindFloat:
		return compareFloatRanges(x, y)
	case kx == KindShape && ky == KindShape:
		if c := cmp.Compare(boolOrder(x.Len() > 0 || x.Unsealed()), boolOrder(y.Len() > 0 || y.Unsealed())); c != 0 {
			return c
		}
		return compareText(tx, ty)
	}
	return compareText(typeOnly(x, tx), typeOnly(y, ty))
}

var (
	boolLiterals   = kinds(KindTrue, KindFalse)
	numberLiterals = kinds(KindIntLit, KindFloatLit)
	stringLiterals = kinds(KindStringLit, KindClassStringLit)
	scalarLiterals = boolLiterals | numberLiterals | stringLiterals
)

func compareNumbers(x, y Type) int {
	vx, _ := x.NumberValue()
	vy, _ := y.NumberValue()
	if nx, ny := math.IsNaN(vx), math.IsNaN(vy); nx || ny {
		return cmp.Compare(boolOrder(nx), boolOrder(ny))
	}
	if x.Kind() == KindIntLit && y.Kind() == KindIntLit {
		return cmp.Compare(x.IntValue(), y.IntValue())
	}
	if c := cmp.Compare(vx, vy); c != 0 {
		return c
	}
	return cmp.Compare(boolOrder(x.Kind() == KindFloatLit), boolOrder(y.Kind() == KindFloatLit))
}

func compareRanges(x, y Range) int {
	if c := cmp.Compare(boolOrder(x.HasMin || x.HasMax), boolOrder(y.HasMin || y.HasMax)); c != 0 {
		return c
	}
	return cmp.Compare(rangeMin(x), rangeMin(y))
}

func rangeMin(r Range) int64 {
	if r.HasMin {
		return r.Min
	}
	return math.MinInt64
}

func compareFloatRanges(x, y Type) int {
	rx, okX := x.FloatRange()
	ry, okY := y.FloatRange()
	if !okX || !okY {
		return 0
	}
	return cmp.Compare(rx.Min, ry.Min)
}

func literalText(t Type) string {
	if t.Kind() == KindClassStringLit {
		return t.Class()
	}
	return t.Literal()
}

func typeOnly(t Type, described string) string {
	switch k := t.Kind(); {
	case intKinds.has(k):
		return token.TextInt
	case floatKinds.has(k):
		return token.TextFloat
	case boolKinds.has(k):
		return token.TextBool
	case k == KindString, stringLiterals.has(k):
		return token.TextString
	case k == KindArray, k == KindShape:
		return token.TextArray
	case k == KindNamed && t.Late() == Exact:
		return t.Class()
	case k == KindCallable:
		return callableWord(t)
	}
	return described
}

func compareText(x, y string) int {
	if c := token.CompareFoldASCII(x, y); c != 0 {
		return c
	}
	return strings.Compare(x, y)
}
