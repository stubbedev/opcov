package strictjson

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/quote"
)

type Kind uint8

const (
	KindNull Kind = iota
	KindBool
	KindNumber
	KindString
	KindArray
	KindObject
)

const (
	charQuote        = '"'
	charBackslash    = '\\'
	charSlash        = '/'
	charComma        = ','
	charColon        = ':'
	charOpenArray    = '['
	charCloseArray   = ']'
	charOpenObject   = '{'
	charCloseObject  = '}'
	charMinus        = '-'
	charPlus         = '+'
	charDot          = '.'
	charZero         = '0'
	charNine         = '9'
	charExponent     = 'e'
	charExponentUp   = 'E'
	charSpace        = ' '
	charTab          = '\t'
	charNewline      = '\n'
	charReturn       = '\r'
	charNullStart    = 'n'
	charTrueStart    = 't'
	charFalseStart   = 'f'
	escapeBackspace  = 'b'
	escapeFormFeed   = 'f'
	escapeNewline    = 'n'
	escapeReturn     = 'r'
	escapeTab        = 't'
	escapeUnicode    = 'u'
	controlLimit     = 0x20
	hexEscapeDigits  = 4
	hexBase          = 16
	decimalBase      = 10
	uint8Bits        = 8
	uint32Bits       = 32
	uint64Bits       = 64
	hexEscapeBits    = 16
	floatFormat      = 'f'
	floatPrecision   = -1
	floatSuffix      = ".0"
	literalNull      = "null"
	literalTrue      = "true"
	literalFalse     = "false"
	backspaceByte    = '\b'
	formFeedByte     = '\f'
	ExpectString     = "a string"
	ExpectBool       = "a boolean"
	ExpectSequence   = "a sequence"
	ExpectMap        = "a map"
	ExpectU8         = "u8"
	ExpectU32        = "u32"
	ExpectUsize      = "usize"
	ExpectNonZeroU32 = "a nonzero u32"
	expectStructName = "struct "
	expectEnumName   = "enum "
	noText           = ""
)

type Decoder struct {
	data []byte
	pos  int
}

func NewDecoder(data []byte) *Decoder {
	return &Decoder{data: data}
}

func Decode(data []byte, value func(*Decoder) error) error {
	d := NewDecoder(data)
	if err := value(d); err != nil {
		return err
	}
	return d.end()
}

func (d *Decoder) end() error {
	d.skipSpace()
	if d.pos < len(d.data) {
		return d.peekError(msgTrailing)
	}
	return nil
}

func (d *Decoder) skipSpace() {
	for d.pos < len(d.data) {
		switch d.data[d.pos] {
		case charSpace, charTab, charNewline, charReturn:
			d.pos++
		default:
			return
		}
	}
}

func (d *Decoder) Peek() (Kind, error) {
	d.skipSpace()
	if d.pos >= len(d.data) {
		return KindNull, d.peekError(msgEOFValue)
	}
	switch c := d.data[d.pos]; {
	case c == charNullStart:
		return KindNull, nil
	case c == charTrueStart || c == charFalseStart:
		return KindBool, nil
	case c == charQuote:
		return KindString, nil
	case c == charOpenArray:
		return KindArray, nil
	case c == charOpenObject:
		return KindObject, nil
	case c == charMinus || (c >= charZero && c <= charNine):
		return KindNumber, nil
	}
	return KindNull, d.peekError(msgExpectedValue)
}

func (d *Decoder) literal(text string) error {
	for i := range len(text) {
		if d.pos >= len(d.data) {
			return d.consumedError(msgEOFValue)
		}
		if d.data[d.pos] != text[i] {
			return d.peekError(msgExpectedIdent)
		}
		d.pos++
	}
	return nil
}

func (d *Decoder) Null() (bool, error) {
	kind, err := d.Peek()
	if err != nil || kind != KindNull {
		return false, err
	}
	return true, d.literal(literalNull)
}

func (d *Decoder) Bool() (bool, error) {
	kind, err := d.Peek()
	if err != nil {
		return false, err
	}
	if kind != KindBool {
		return false, d.invalidType(kind, ExpectBool)
	}
	if d.data[d.pos] == charTrueStart {
		return true, d.literal(literalTrue)
	}
	return false, d.literal(literalFalse)
}

type number struct {
	text     string
	negative bool
	float    bool
}

func (d *Decoder) number() (number, error) {
	start := d.pos
	n := number{}
	if d.pos < len(d.data) && d.data[d.pos] == charMinus {
		n.negative = true
		d.pos++
	}
	if d.pos >= len(d.data) || !isDigit(d.data[d.pos]) {
		return n, d.peekError(msgInvalidNumber)
	}
	if d.data[d.pos] == charZero {
		d.pos++
		if d.pos < len(d.data) && isDigit(d.data[d.pos]) {
			return n, d.peekError(msgInvalidNumber)
		}
	} else {
		d.digits()
	}
	if d.pos < len(d.data) && d.data[d.pos] == charDot {
		n.float = true
		d.pos++
		if d.pos >= len(d.data) || !isDigit(d.data[d.pos]) {
			return n, d.peekError(msgInvalidNumber)
		}
		d.digits()
	}
	if d.pos < len(d.data) && (d.data[d.pos] == charExponent || d.data[d.pos] == charExponentUp) {
		n.float = true
		d.pos++
		if d.pos < len(d.data) && (d.data[d.pos] == charPlus || d.data[d.pos] == charMinus) {
			d.pos++
		}
		if d.pos >= len(d.data) || !isDigit(d.data[d.pos]) {
			return n, d.peekError(msgInvalidNumber)
		}
		d.digits()
	}
	n.text = string(d.data[start:d.pos])
	return n, nil
}

func (d *Decoder) digits() {
	for d.pos < len(d.data) && isDigit(d.data[d.pos]) {
		d.pos++
	}
}

func isDigit(c byte) bool {
	return c >= charZero && c <= charNine
}

func (d *Decoder) unsigned(bits int, expected string) (uint64, error) {
	kind, err := d.Peek()
	if err != nil {
		return 0, err
	}
	if kind != KindNumber {
		return 0, d.invalidType(kind, expected)
	}
	n, err := d.number()
	if err != nil {
		return 0, err
	}
	if n.float {
		return 0, d.consumedError(fmt.Sprintf(msgInvalidType, floatUnexpected(n.text), expected))
	}
	if n.negative {
		value, err := strconv.ParseInt(n.text, decimalBase, uint64Bits)
		if err != nil || value == 0 {
			return 0, d.consumedError(fmt.Sprintf(msgInvalidType, floatUnexpected(n.text), expected))
		}
		return 0, d.consumedError(fmt.Sprintf(msgInvalidValue, fmt.Sprintf(unexpectedInt, n.text), expected))
	}
	value, err := strconv.ParseUint(n.text, decimalBase, bits)
	if err == nil {
		return value, nil
	}
	if _, err := strconv.ParseUint(n.text, decimalBase, uint64Bits); err != nil {
		return 0, d.consumedError(fmt.Sprintf(msgInvalidType, floatUnexpected(n.text), expected))
	}
	return 0, d.consumedError(fmt.Sprintf(msgInvalidValue, fmt.Sprintf(unexpectedInt, n.text), expected))
}

func floatUnexpected(text string) string {
	value, err := strconv.ParseFloat(text, uint64Bits)
	if err != nil {
		return fmt.Sprintf(unexpectedFloat, text)
	}
	formatted := strconv.FormatFloat(value, floatFormat, floatPrecision, uint64Bits)
	if !strings.ContainsRune(formatted, charDot) {
		formatted += floatSuffix
	}
	return fmt.Sprintf(unexpectedFloat, formatted)
}

func (d *Decoder) Uint8() (uint8, error) {
	value, err := d.unsigned(uint8Bits, ExpectU8)
	return uint8(value), err
}

func (d *Decoder) Uint32() (uint32, error) {
	value, err := d.unsigned(uint32Bits, ExpectU32)
	return uint32(value), err
}

func (d *Decoder) NonZeroUint32() (uint32, error) {
	value, err := d.unsigned(uint32Bits, ExpectNonZeroU32)
	if err == nil && value == 0 {
		return 0, d.consumedError(fmt.Sprintf(msgInvalidValue, fmt.Sprintf(unexpectedInt, strconv.FormatUint(value, decimalBase)), ExpectNonZeroU32))
	}
	return uint32(value), err
}

func (d *Decoder) Usize() (int, error) {
	value, err := d.unsigned(strconv.IntSize-1, ExpectUsize)
	return int(value), err
}

func (d *Decoder) String() (string, error) {
	return d.StringAs(ExpectString)
}

func (d *Decoder) StringAs(expected string) (string, error) {
	kind, err := d.Peek()
	if err != nil {
		return noText, err
	}
	if kind != KindString {
		return noText, d.invalidType(kind, expected)
	}
	return d.text()
}

func (d *Decoder) text() (string, error) {
	d.pos++
	start := d.pos
	for d.pos < len(d.data) {
		c := d.data[d.pos]
		if c == charQuote {
			raw := d.data[start:d.pos]
			if !utf8.Valid(raw) {
				return noText, d.consumedError(msgInvalidCode)
			}
			d.pos++
			return string(raw), nil
		}
		if c == charBackslash {
			return d.escapedText(start)
		}
		if c < controlLimit {
			return noText, d.peekError(msgControlChar)
		}
		d.pos++
	}
	return noText, d.consumedError(msgEOFString)
}

func (d *Decoder) escapedText(start int) (string, error) {
	out := append([]byte(nil), d.data[start:d.pos]...)
	for d.pos < len(d.data) {
		c := d.data[d.pos]
		switch {
		case c == charQuote:
			if !utf8.Valid(out) {
				return noText, d.consumedError(msgInvalidCode)
			}
			d.pos++
			return string(out), nil
		case c == charBackslash:
			d.pos++
			var err error
			if out, err = d.escape(out); err != nil {
				return noText, err
			}
		case c < controlLimit:
			return noText, d.peekError(msgControlChar)
		default:
			out = append(out, c)
			d.pos++
		}
	}
	return noText, d.consumedError(msgEOFString)
}

func (d *Decoder) escape(out []byte) ([]byte, error) {
	if d.pos >= len(d.data) {
		return nil, d.consumedError(msgEOFString)
	}
	c := d.data[d.pos]
	d.pos++
	switch c {
	case charQuote, charBackslash, charSlash:
		return append(out, c), nil
	case escapeBackspace:
		return append(out, backspaceByte), nil
	case escapeFormFeed:
		return append(out, formFeedByte), nil
	case escapeNewline:
		return append(out, charNewline), nil
	case escapeReturn:
		return append(out, charReturn), nil
	case escapeTab:
		return append(out, charTab), nil
	case escapeUnicode:
		return d.unicodeEscape(out)
	}
	return nil, d.consumedError(msgInvalidEscape)
}

func (d *Decoder) hex4() (rune, error) {
	if d.pos+hexEscapeDigits > len(d.data) {
		d.pos = len(d.data)
		return 0, d.consumedError(msgEOFString)
	}
	value, err := strconv.ParseUint(string(d.data[d.pos:d.pos+hexEscapeDigits]), hexBase, hexEscapeBits)
	if err != nil {
		return 0, d.peekError(msgInvalidEscape)
	}
	d.pos += hexEscapeDigits
	return rune(value), nil
}

func (d *Decoder) unicodeEscape(out []byte) ([]byte, error) {
	first, err := d.hex4()
	if err != nil {
		return nil, err
	}
	if !utf16.IsSurrogate(first) {
		return utf8.AppendRune(out, first), nil
	}
	if first >= surrogateLow {
		return nil, d.consumedError(msgInvalidCode)
	}
	if d.pos+1 >= len(d.data) || d.data[d.pos] != charBackslash || d.data[d.pos+1] != escapeUnicode {
		return nil, d.consumedError(msgLoneSurrogate)
	}
	d.pos += 2
	second, err := d.hex4()
	if err != nil {
		return nil, err
	}
	combined := utf16.DecodeRune(first, second)
	if combined == utf8.RuneError {
		return nil, d.consumedError(msgInvalidCode)
	}
	return utf8.AppendRune(out, combined), nil
}

const surrogateLow = 0xDC00

func (d *Decoder) invalidType(kind Kind, expected string) error {
	unexpected, err := d.describe(kind)
	if err != nil {
		return err
	}
	return d.consumedError(fmt.Sprintf(msgInvalidType, unexpected, expected))
}

func (d *Decoder) describe(kind Kind) (string, error) {
	switch kind {
	case KindNull:
		return unexpectedNull, d.literal(literalNull)
	case KindBool:
		value, err := d.Bool()
		return fmt.Sprintf(unexpectedBool, value), err
	case KindNumber:
		n, err := d.number()
		if err != nil {
			return noText, err
		}
		if n.float {
			return floatUnexpected(n.text), nil
		}
		return fmt.Sprintf(unexpectedInt, n.text), nil
	case KindString:
		text, err := d.text()
		return fmt.Sprintf(unexpectedString, quote.Debug(text)), err
	case KindArray:
		d.pos++
		return unexpectedSeq, nil
	}
	d.pos++
	return unexpectedMap, nil
}

func (d *Decoder) Array(expected string, item func() error) error {
	kind, err := d.Peek()
	if err != nil {
		return err
	}
	if kind != KindArray {
		return d.invalidType(kind, expected)
	}
	d.pos++
	for first := true; ; first = false {
		d.skipSpace()
		if d.pos >= len(d.data) {
			return d.consumedError(msgEOFList)
		}
		if d.data[d.pos] == charCloseArray {
			d.pos++
			return nil
		}
		if !first {
			if d.data[d.pos] != charComma {
				return d.peekError(msgListComma)
			}
			d.pos++
			d.skipSpace()
			if d.pos < len(d.data) && d.data[d.pos] == charCloseArray {
				return d.peekError(msgTrailingComma)
			}
		}
		if err := item(); err != nil {
			return err
		}
	}
}

func (d *Decoder) Object(expected string, member func(key string) error) error {
	kind, err := d.Peek()
	if err != nil {
		return err
	}
	if kind != KindObject {
		return d.invalidType(kind, expected)
	}
	d.pos++
	for first := true; ; first = false {
		d.skipSpace()
		if d.pos >= len(d.data) {
			return d.consumedError(msgEOFObject)
		}
		if d.data[d.pos] == charCloseObject {
			d.pos++
			return nil
		}
		if !first {
			if d.data[d.pos] != charComma {
				return d.peekError(msgObjectComma)
			}
			d.pos++
			d.skipSpace()
			if d.pos < len(d.data) && d.data[d.pos] == charCloseObject {
				return d.peekError(msgTrailingComma)
			}
		}
		if d.pos >= len(d.data) {
			return d.consumedError(msgEOFObject)
		}
		if d.data[d.pos] != charQuote {
			return d.peekError(msgKeyString)
		}
		key, err := d.text()
		if err != nil {
			return err
		}
		d.skipSpace()
		if d.pos >= len(d.data) {
			return d.consumedError(msgEOFObject)
		}
		if d.data[d.pos] != charColon {
			return d.peekError(msgColon)
		}
		d.pos++
		if err := member(key); err != nil {
			return err
		}
	}
}

func (d *Decoder) Skip() error {
	kind, err := d.Peek()
	if err != nil {
		return err
	}
	switch kind {
	case KindNull:
		return d.literal(literalNull)
	case KindBool:
		_, err := d.Bool()
		return err
	case KindNumber:
		_, err := d.number()
		return err
	case KindString:
		_, err := d.text()
		return err
	case KindArray:
		return d.Array(ExpectSequence, d.Skip)
	}
	return d.Object(ExpectMap, func(string) error { return d.Skip() })
}

type Field struct {
	Name     string
	Optional bool
}

type Struct struct {
	Name        string
	Fields      []Field
	DenyUnknown bool
}

func Fields(names ...string) []Field {
	fields := make([]Field, len(names))
	for index, name := range names {
		fields[index] = Field{Name: name}
	}
	return fields
}

func (s Struct) names() []string {
	names := make([]string, len(s.Fields))
	for i, field := range s.Fields {
		names[i] = field.Name
	}
	return names
}

func (d *Decoder) Struct(spec Struct, field func(index int) error) error {
	seen := make([]bool, len(spec.Fields))
	err := d.Object(expectStructName+spec.Name, func(key string) error {
		index := -1
		for i, candidate := range spec.Fields {
			if candidate.Name == key {
				index = i
				break
			}
		}
		if index < 0 {
			if spec.DenyUnknown {
				return d.consumedError(fmt.Sprintf(msgUnknownField, key, oneOf(spec.names(), msgNoFields)))
			}
			return d.Skip()
		}
		if seen[index] {
			return d.consumedError(fmt.Sprintf(msgDuplicate, key))
		}
		seen[index] = true
		return field(index)
	})
	if err != nil {
		return err
	}
	for i, present := range seen {
		if !present && !spec.Fields[i].Optional {
			return d.consumedError(fmt.Sprintf(msgMissingField, spec.Fields[i].Name))
		}
	}
	return nil
}

func (d *Decoder) Variant(enum string, names []string) (int, error) {
	name, err := d.StringAs(expectEnumName + enum)
	if err != nil {
		return 0, err
	}
	return d.variantIndex(name, names)
}

func (d *Decoder) variantIndex(name string, names []string) (int, error) {
	for i, candidate := range names {
		if candidate == name {
			return i, nil
		}
	}
	return 0, d.consumedError(fmt.Sprintf(msgUnknownVar, name, oneOf(names, msgNoVariants)))
}

func (d *Decoder) Tagged(enum string, unit func(name string) error, newtype func(name string) error) error {
	kind, err := d.Peek()
	if err != nil {
		return err
	}
	if kind == KindString {
		name, err := d.text()
		if err != nil {
			return err
		}
		return unit(name)
	}
	if kind != KindObject {
		return d.invalidType(kind, expectEnumName+enum)
	}
	members := 0
	err = d.Object(expectEnumName+enum, func(name string) error {
		members++
		if members > 1 {
			return d.peekError(msgObjectComma)
		}
		return newtype(name)
	})
	if err != nil {
		return err
	}
	if members == 0 {
		return d.peekError(msgExpectedValue)
	}
	return nil
}

func (d *Decoder) UnknownVariant(name string, names []string) error {
	_, err := d.variantIndex(name, names)
	return err
}

func (d *Decoder) InvalidLength(length int, expected string) error {
	return d.consumedError(fmt.Sprintf(msgInvalidLength, length, expected))
}

func Slice[T any](d *Decoder, item func(*Decoder) (T, error)) ([]T, error) {
	var items []T
	err := d.Array(ExpectSequence, func() error {
		value, err := item(d)
		items = append(items, value)
		return err
	})
	return items, err
}

func Optional[T any](d *Decoder, decode func(*Decoder) (T, error)) (*T, error) {
	null, err := d.Null()
	if err != nil || null {
		return nil, err
	}
	value, err := decode(d)
	if err != nil {
		return nil, err
	}
	return &value, nil
}
