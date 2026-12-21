package strictjson

import (
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/quote"
)

const (
	hexDigits      = "0123456789abcdef"
	unicodePrefix  = `\u00`
	escapedQuote   = `\"`
	escapedSlash   = `\\`
	escapedBack    = `\b`
	escapedTab     = `\t`
	escapedNewline = `\n`
	escapedFeed    = `\f`
	escapedReturn  = `\r`
	errInvalidUTF8 = "cannot write %s as JSON: it is not valid UTF-8"
	nibbleBits     = 4
	nibbleMask     = 0x0F
)

type InvalidUTF8Error struct {
	Text string
}

func (e *InvalidUTF8Error) Error() string {
	return fmt.Sprintf(errInvalidUTF8, quote.Debug(e.Text))
}

type container struct {
	array bool
	count int
}

type Encoder struct {
	buf   []byte
	stack []container
	err   error
}

func (e *Encoder) Reset() {
	e.buf = e.buf[:0]
	e.stack = e.stack[:0]
	e.err = nil
}

func (e *Encoder) Bytes() ([]byte, error) {
	return e.buf, e.err
}

func (e *Encoder) Take() ([]byte, error) {
	taken, err := e.buf, e.err
	e.buf = e.buf[len(e.buf):]
	return taken, err
}

func (e *Encoder) value() {
	if len(e.stack) == 0 {
		return
	}
	top := &e.stack[len(e.stack)-1]
	if !top.array {
		return
	}
	if top.count > 0 {
		e.buf = append(e.buf, charComma)
	}
	top.count++
}

func (e *Encoder) BeginObject() {
	e.value()
	e.buf = append(e.buf, charOpenObject)
	e.stack = append(e.stack, container{})
}

func (e *Encoder) EndObject() {
	e.stack = e.stack[:len(e.stack)-1]
	e.buf = append(e.buf, charCloseObject)
}

func (e *Encoder) BeginArray() {
	e.value()
	e.buf = append(e.buf, charOpenArray)
	e.stack = append(e.stack, container{array: true})
}

func (e *Encoder) EndArray() {
	e.stack = e.stack[:len(e.stack)-1]
	e.buf = append(e.buf, charCloseArray)
}

func (e *Encoder) Key(name string) {
	top := &e.stack[len(e.stack)-1]
	if top.count > 0 {
		e.buf = append(e.buf, charComma)
	}
	top.count++
	e.appendString(name)
	e.buf = append(e.buf, charColon)
}

func (e *Encoder) String(text string) {
	e.value()
	e.appendString(text)
}

func (e *Encoder) Uint(number uint64) {
	e.value()
	e.buf = strconv.AppendUint(e.buf, number, decimalBase)
}

func (e *Encoder) Int(number int64) {
	e.value()
	e.buf = strconv.AppendInt(e.buf, number, decimalBase)
}

func (e *Encoder) Bool(flag bool) {
	e.value()
	e.buf = strconv.AppendBool(e.buf, flag)
}

func (e *Encoder) Null() {
	e.value()
	e.buf = append(e.buf, literalNull...)
}

func (e *Encoder) appendString(text string) {
	if e.err == nil && !utf8.ValidString(text) {
		e.err = &InvalidUTF8Error{Text: text}
	}
	e.buf = append(e.buf, charQuote)
	start := 0
	for i := range len(text) {
		c := text[i]
		if c >= controlLimit && c != charQuote && c != charBackslash {
			continue
		}
		e.buf = append(e.buf, text[start:i]...)
		e.buf = appendEscape(e.buf, c)
		start = i + 1
	}
	e.buf = append(e.buf, text[start:]...)
	e.buf = append(e.buf, charQuote)
}

func appendEscape(buf []byte, c byte) []byte {
	switch c {
	case charQuote:
		return append(buf, escapedQuote...)
	case charBackslash:
		return append(buf, escapedSlash...)
	case backspaceByte:
		return append(buf, escapedBack...)
	case charTab:
		return append(buf, escapedTab...)
	case charNewline:
		return append(buf, escapedNewline...)
	case formFeedByte:
		return append(buf, escapedFeed...)
	case charReturn:
		return append(buf, escapedReturn...)
	}
	buf = append(buf, unicodePrefix...)
	return append(buf, hexDigits[c>>nibbleBits], hexDigits[c&nibbleMask])
}

func EncodeSlice[T any](e *Encoder, items []T, item func(*Encoder, T)) {
	e.BeginArray()
	for _, value := range items {
		item(e, value)
	}
	e.EndArray()
}
