package strictjson

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	errFormat        = "%s at line %d column %d"
	msgExpectedValue = "expected value"
	msgEOFValue      = "EOF while parsing a value"
	msgEOFString     = "EOF while parsing a string"
	msgEOFList       = "EOF while parsing a list"
	msgEOFObject     = "EOF while parsing an object"
	msgExpectedIdent = "expected ident"
	msgInvalidNumber = "invalid number"
	msgInvalidEscape = "invalid escape"
	msgControlChar   = "control character (\\u0000-\\u001F) found while parsing a string"
	msgInvalidCode   = "invalid unicode code point"
	msgLoneSurrogate = "lone leading surrogate in hex escape"
	msgListComma     = "expected `,` or `]`"
	msgObjectComma   = "expected `,` or `}`"
	msgColon         = "expected `:`"
	msgKeyString     = "key must be a string"
	msgTrailingComma = "trailing comma"
	msgTrailing      = "trailing characters"
	msgInvalidType   = "invalid type: %s, expected %s"
	msgInvalidValue  = "invalid value: %s, expected %s"
	msgMissingField  = "missing field `%s`"
	msgDuplicate     = "duplicate field `%s`"
	msgUnknownField  = "unknown field `%s`, %s"
	msgUnknownVar    = "unknown variant `%s`, %s"
	msgInvalidLength = "invalid length %d, expected %s"
	msgNoFields      = "there are no fields"
	msgNoVariants    = "there are no variants"
	msgExpectedOne   = "expected `%s`"
	msgExpectedTwo   = "expected `%s` or `%s`"
	msgExpectedMany  = "expected one of "
	listSeparator    = ", "
	nameQuote        = "`"
	unexpectedNull   = "null"
	unexpectedBool   = "boolean `%t`"
	unexpectedInt    = "integer `%s`"
	unexpectedFloat  = "floating point `%s`"
	unexpectedString = "string %s"
	unexpectedSeq    = "sequence"
	unexpectedMap    = "map"
	lineBreak        = '\n'
	firstLine        = 1
)

type Error struct {
	Line   int
	Column int
	Msg    string
	Err    error
}

func (e *Error) Error() string {
	return fmt.Sprintf(errFormat, e.Msg, e.Line, e.Column)
}

func (e *Error) Unwrap() error {
	return e.Err
}

func (d *Decoder) errorAt(column int, message string, cause error) *Error {
	consumed := d.data[:min(column, len(d.data))]
	line := firstLine + bytes.Count(consumed, []byte{lineBreak})
	start := bytes.LastIndexByte(consumed, lineBreak) + 1
	return &Error{Line: line, Column: column - start, Msg: message, Err: cause}
}

func (d *Decoder) peekError(message string) *Error {
	return d.errorAt(min(d.pos+1, len(d.data)), message, nil)
}

func (d *Decoder) consumedError(message string) *Error {
	return d.errorAt(d.pos, message, nil)
}

func (d *Decoder) Custom(err error) error {
	return d.errorAt(d.pos, err.Error(), err)
}

func oneOf(names []string, none string) string {
	switch len(names) {
	case 0:
		return none
	case 1:
		return fmt.Sprintf(msgExpectedOne, names[0])
	case 2:
		return fmt.Sprintf(msgExpectedTwo, names[0], names[1])
	}
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = nameQuote + name + nameQuote
	}
	return msgExpectedMany + strings.Join(quoted, listSeparator)
}
