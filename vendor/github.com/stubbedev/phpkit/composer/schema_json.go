package composer

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

type valueKind uint8

const (
	kindNull valueKind = iota
	kindBool
	kindInt
	kindFloat
	kindString
	kindArray
	kindObject
)

type jsonValue struct {
	kind  valueKind
	b     bool
	i     int64
	f     float64
	s     string
	first int32
	count int32
}

func (v jsonValue) isset() bool { return v.kind != kindNull }

func (v jsonValue) truthy() bool {
	switch v.kind {
	case kindBool:
		return v.b
	case kindInt:
		return v.i != 0
	case kindFloat:
		return v.f != 0
	case kindString:
		return phpTruthyString(v.s)
	case kindArray, kindObject:
		return v.count > 0
	}
	return false
}

type jsonMember struct {
	key   string
	value int32
}

type jsonDoc struct {
	values  []jsonValue
	members []jsonMember
}

const jsonRoot int32 = 0

func (d *jsonDoc) membersOf(v int32) []jsonMember {
	val := d.values[v]
	return d.members[val.first : val.first+val.count]
}

func (d *jsonDoc) member(v int32, key string) (int32, bool) {
	for _, m := range d.membersOf(v) {
		if m.key == key {
			return m.value, true
		}
	}
	return 0, false
}

const (
	phpJSONMaxDepth       = 512
	phpEncodeMaxFixed     = 1e17
	dedupeLinearLimit     = 16
	hexDigits             = 4
	escapeUnicode         = 'u'
	escapeBackspace       = 'b'
	escapeFormFeed        = 'f'
	escapeNewline         = 'n'
	escapeCarriageReturn  = 'r'
	escapeTab             = 't'
	jsonBackspace         = '\b'
	exponentLower         = 'e'
	exponentUpper         = 'E'
	firstControlCharacter = 0x20
	hexBase               = 16
	decimalBase           = 10
	int64Bits             = 64

	errJSONSyntax       = "composer.json is not valid JSON: %s at offset %d: %w"
	errJSONPHPNull      = "PHP decodes composer.json to null because of %s at offset %d, and null is not an object: %w"
	reasonUnexpected    = "an unexpected character"
	reasonUnexpectedEnd = "an unexpected end"
	reasonControlChar   = "a control character in a string"
	reasonInvalidUTF8   = "invalid UTF-8"
	reasonEscape        = "an invalid escape sequence"
	reasonSurrogate     = "an unpaired UTF-16 surrogate"
	reasonNULKey        = "a property name starting with a NUL byte"
	reasonDepth         = "nesting deeper than json_decode's limit"
	reasonInfinity      = "a number json_encode cannot encode"
)

type jsonDecoder struct {
	src     string
	at      int
	depth   int
	doc     jsonDoc
	pending []jsonMember
	err     error
}

func decodePHPJSON(src string) (*jsonDoc, error) {
	d := jsonDecoder{src: src, depth: 1}
	d.skipSpace()
	d.value()
	if d.err == nil {
		d.skipSpace()
		if d.at < len(d.src) {
			d.syntax(reasonUnexpected)
		}
	}
	if d.err != nil {
		return nil, d.err
	}
	return &d.doc, nil
}

func (d *jsonDecoder) syntax(reason string) {
	if d.err == nil {
		d.err = fmt.Errorf(errJSONSyntax, reason, d.at, ErrSchema)
	}
}

func (d *jsonDecoder) phpNull(reason string) {
	if d.err == nil {
		d.err = fmt.Errorf(errJSONPHPNull, reason, d.at, ErrSchema)
	}
}

func (d *jsonDecoder) skipSpace() {
	for d.at < len(d.src) {
		switch d.src[d.at] {
		case token.CharSpace, token.CharTab, token.CharNewline, token.CharCarriageReturn:
			d.at++
		default:
			return
		}
	}
}

func (d *jsonDecoder) add(v jsonValue) int32 {
	d.doc.values = append(d.doc.values, v)
	return int32(len(d.doc.values) - 1)
}

func (d *jsonDecoder) value() int32 {
	if d.at >= len(d.src) {
		d.syntax(reasonUnexpectedEnd)
		return 0
	}
	switch c := d.src[d.at]; {
	case c == token.CharLeftBrace:
		return d.container(kindObject, token.CharRightBrace)
	case c == token.CharLeftBracket:
		return d.container(kindArray, token.CharRightBracket)
	case c == token.CharDoubleQuote:
		s, ok := d.string()
		if !ok {
			return 0
		}
		return d.add(jsonValue{kind: kindString, s: s})
	case c == token.CharMinus || (c >= token.CharDigitZero && c <= token.CharDigitNine):
		return d.number()
	case strings.HasPrefix(d.src[d.at:], token.TextNull):
		d.at += len(token.TextNull)
		return d.add(jsonValue{kind: kindNull})
	case strings.HasPrefix(d.src[d.at:], token.TextTrue):
		d.at += len(token.TextTrue)
		return d.add(jsonValue{kind: kindBool, b: true})
	case strings.HasPrefix(d.src[d.at:], token.TextFalse):
		d.at += len(token.TextFalse)
		return d.add(jsonValue{kind: kindBool})
	}
	d.syntax(reasonUnexpected)
	return 0
}

func (d *jsonDecoder) container(kind valueKind, closing byte) int32 {
	if d.depth >= phpJSONMaxDepth {
		d.phpNull(reasonDepth)
		return 0
	}
	d.depth++
	self := d.add(jsonValue{kind: kind})
	base := len(d.pending)
	d.at++
	d.skipSpace()
	if d.at < len(d.src) && d.src[d.at] == closing {
		d.at++
	} else {
		d.elements(kind, closing)
	}
	d.depth--
	if d.err != nil {
		return 0
	}
	members := d.pending[base:]
	if kind == kindObject {
		members = dedupe(members)
	}
	d.doc.values[self].first = int32(len(d.doc.members))
	d.doc.values[self].count = int32(len(members))
	d.doc.members = append(d.doc.members, members...)
	d.pending = d.pending[:base]
	return self
}

func (d *jsonDecoder) elements(kind valueKind, closing byte) {
	for d.err == nil {
		var key string
		if kind == kindObject {
			key = d.key()
		}
		if d.err != nil {
			return
		}
		v := d.value()
		if d.err != nil {
			return
		}
		d.pending = append(d.pending, jsonMember{key: key, value: v})
		d.skipSpace()
		if d.at >= len(d.src) {
			d.syntax(reasonUnexpectedEnd)
			return
		}
		switch d.src[d.at] {
		case token.CharComma:
			d.at++
			d.skipSpace()
		case closing:
			d.at++
			return
		default:
			d.syntax(reasonUnexpected)
		}
	}
}

func (d *jsonDecoder) key() string {
	if d.at >= len(d.src) || d.src[d.at] != token.CharDoubleQuote {
		d.syntax(reasonUnexpected)
		return token.TextNone
	}
	key, ok := d.string()
	if !ok {
		return token.TextNone
	}
	d.skipSpace()
	if d.at >= len(d.src) || d.src[d.at] != token.CharColon {
		d.syntax(reasonUnexpected)
		return token.TextNone
	}
	if key != token.TextNone && key[0] == 0 {
		d.phpNull(reasonNULKey)
		return token.TextNone
	}
	d.at++
	d.skipSpace()
	return key
}

func dedupe(members []jsonMember) []jsonMember {
	if len(members) < 2 {
		return members
	}
	if len(members) <= dedupeLinearLimit {
		out := members[:0]
		for _, m := range members {
			if i := indexOfKey(out, m.key); i >= 0 {
				out[i].value = m.value
				continue
			}
			out = append(out, m)
		}
		return out
	}
	seen := make(map[string]int, len(members))
	out := members[:0]
	for _, m := range members {
		if i, ok := seen[m.key]; ok {
			out[i].value = m.value
			continue
		}
		seen[m.key] = len(out)
		out = append(out, m)
	}
	return out
}

func indexOfKey(members []jsonMember, key string) int {
	for i, m := range members {
		if m.key == key {
			return i
		}
	}
	return -1
}

func (d *jsonDecoder) string() (string, bool) {
	d.at++
	start := d.at
	for d.at < len(d.src) {
		c := d.src[d.at]
		switch {
		case c == token.CharDoubleQuote:
			s := d.src[start:d.at]
			d.at++
			return s, true
		case c == token.CharBackslash:
			return d.escapedString(start)
		case c < firstControlCharacter:
			d.syntax(reasonControlChar)
			return token.TextNone, false
		case c < utf8.RuneSelf:
			d.at++
		default:
			r, size := utf8.DecodeRuneInString(d.src[d.at:])
			if r == utf8.RuneError && size == 1 {
				d.syntax(reasonInvalidUTF8)
				return token.TextNone, false
			}
			d.at += size
		}
	}
	d.syntax(reasonUnexpectedEnd)
	return token.TextNone, false
}

func (d *jsonDecoder) escapedString(start int) (string, bool) {
	var b strings.Builder
	b.WriteString(d.src[start:d.at])
	for d.at < len(d.src) {
		c := d.src[d.at]
		switch {
		case c == token.CharDoubleQuote:
			d.at++
			return b.String(), true
		case c == token.CharBackslash:
			if !d.escape(&b) {
				return token.TextNone, false
			}
		case c < firstControlCharacter:
			d.syntax(reasonControlChar)
			return token.TextNone, false
		default:
			r, size := utf8.DecodeRuneInString(d.src[d.at:])
			if r == utf8.RuneError && size == 1 {
				d.syntax(reasonInvalidUTF8)
				return token.TextNone, false
			}
			b.WriteString(d.src[d.at : d.at+size])
			d.at += size
		}
	}
	d.syntax(reasonUnexpectedEnd)
	return token.TextNone, false
}

func (d *jsonDecoder) escape(b *strings.Builder) bool {
	d.at++
	if d.at >= len(d.src) {
		d.syntax(reasonUnexpectedEnd)
		return false
	}
	c := d.src[d.at]
	d.at++
	switch c {
	case token.CharDoubleQuote, token.CharBackslash, token.CharSlash:
		b.WriteByte(c)
	case escapeBackspace:
		b.WriteByte(jsonBackspace)
	case escapeFormFeed:
		b.WriteByte(token.CharFormFeed)
	case escapeNewline:
		b.WriteByte(token.CharNewline)
	case escapeCarriageReturn:
		b.WriteByte(token.CharCarriageReturn)
	case escapeTab:
		b.WriteByte(token.CharTab)
	case escapeUnicode:
		return d.unicodeEscape(b)
	default:
		d.syntax(reasonEscape)
		return false
	}
	return true
}

func (d *jsonDecoder) unicodeEscape(b *strings.Builder) bool {
	r, ok := d.hex4()
	if !ok {
		return false
	}
	if utf16.IsSurrogate(r) {
		low, paired := d.lowSurrogate(r)
		if !paired {
			d.phpNull(reasonSurrogate)
			return false
		}
		r = utf16.DecodeRune(r, low)
	}
	b.WriteRune(r)
	return true
}

func (d *jsonDecoder) lowSurrogate(high rune) (rune, bool) {
	if high >= utf16LowSurrogateStart {
		return 0, false
	}
	rest := d.src[d.at:]
	if len(rest) < 2 || rest[0] != token.CharBackslash || rest[1] != escapeUnicode {
		return 0, false
	}
	d.at += 2
	low, ok := d.hex4()
	if !ok || low < utf16LowSurrogateStart || low > utf16LowSurrogateEnd {
		return 0, false
	}
	return low, true
}

const (
	utf16LowSurrogateStart = 0xDC00
	utf16LowSurrogateEnd   = 0xDFFF
)

func (d *jsonDecoder) hex4() (rune, bool) {
	if len(d.src)-d.at < hexDigits {
		d.syntax(reasonEscape)
		return 0, false
	}
	var r rune
	for _, c := range []byte(d.src[d.at : d.at+hexDigits]) {
		v, ok := hexValue(c)
		if !ok {
			d.syntax(reasonEscape)
			return 0, false
		}
		r = r*hexBase + v
	}
	d.at += hexDigits
	return r, true
}

func hexValue(c byte) (rune, bool) {
	switch {
	case c >= token.CharDigitZero && c <= token.CharDigitNine:
		return rune(c - token.CharDigitZero), true
	case c >= token.CharLowerA && c <= token.CharLowerF:
		return rune(c-token.CharLowerA) + decimalBase, true
	case c >= token.CharUpperA && c <= token.CharUpperF:
		return rune(c-token.CharUpperA) + decimalBase, true
	}
	return 0, false
}

func (d *jsonDecoder) digits() int {
	start := d.at
	for d.at < len(d.src) && d.src[d.at] >= token.CharDigitZero && d.src[d.at] <= token.CharDigitNine {
		d.at++
	}
	return d.at - start
}

func (d *jsonDecoder) number() int32 {
	start := d.at
	if d.src[d.at] == token.CharMinus {
		d.at++
	}
	if d.at < len(d.src) && d.src[d.at] == token.CharDigitZero {
		d.at++
	} else if d.digits() == 0 {
		d.syntax(reasonUnexpected)
		return 0
	}
	integral := true
	if d.at < len(d.src) && d.src[d.at] == token.CharDot {
		d.at++
		if d.digits() == 0 {
			d.syntax(reasonUnexpected)
			return 0
		}
		integral = false
	}
	if d.at < len(d.src) && (d.src[d.at] == exponentLower || d.src[d.at] == exponentUpper) {
		d.at++
		if d.at < len(d.src) && (d.src[d.at] == token.CharPlus || d.src[d.at] == token.CharMinus) {
			d.at++
		}
		if d.digits() == 0 {
			d.syntax(reasonUnexpected)
			return 0
		}
		integral = false
	}
	text := d.src[start:d.at]
	if integral {
		if n, err := strconv.ParseInt(text, decimalBase, int64Bits); err == nil {
			return d.add(jsonValue{kind: kindInt, i: n})
		}
	}
	f, err := strconv.ParseFloat(text, int64Bits)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		d.syntax(reasonUnexpected)
		return 0
	}
	if math.IsInf(f, 0) {
		d.phpNull(reasonInfinity)
		return 0
	}
	if f == math.Trunc(f) && math.Abs(f) < phpEncodeMaxFixed {
		return d.add(jsonValue{kind: kindInt, i: int64(f)})
	}
	return d.add(jsonValue{kind: kindFloat, f: f})
}
