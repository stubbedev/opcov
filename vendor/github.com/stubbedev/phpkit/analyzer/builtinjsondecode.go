package analyzer

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	jsonTextArg         = 0
	jsonAssociativeArg  = 1
	jsonDepthArg        = 2
	jsonDecodeFlagsArg  = 3
	jsonDefaultDepth    = 512
	jsonObjectAsArray   = 1
	jsonBigIntAsString  = 2
	jsonThrowOnError    = 4194304
	jsonTextLimit       = 4096
	jsonEscapeDigits    = 4
	jsonEscapeLength    = 2 + jsonEscapeDigits
	jsonFractionMarkers = ".eE"
	jsonHiddenName      = "\x00"
	jsonUnicodeMark     = 'u'
)

type jsonReading uint8

const (
	jsonRead jsonReading = iota
	jsonMalformed
	jsonUndecided
)

type jsonReader struct {
	in          *json.Decoder
	from        *Analyzer
	depth       int64
	flags       int64
	associative bool
	items       int
}

func jsonDecoded(c Call) (types.Type, bool) {
	associative, certain := c.jsonAssociative()
	if certain {
		if decoded, ok := c.jsonTexts(associative); ok {
			return decoded, true
		}
	}
	decoded, narrowed := jsonThrowing(jsonDecodeFlagsArg)(c)
	if !certain || !associative {
		return decoded, narrowed
	}
	if !narrowed {
		decoded = c.Returns
	}
	return c.from.check.Subtract(c.Arena, decoded, c.Arena.Object(), &c.from.cases), true
}

func (c Call) jsonFlags() (int64, bool) {
	if len(c.Args) <= jsonDecodeFlagsArg {
		return 0, true
	}
	return c.intArg(jsonDecodeFlagsArg)
}

func (c Call) jsonAssociative() (associative, certain bool) {
	if len(c.Args) > jsonAssociativeArg && c.Args[jsonAssociativeArg].Kind() != types.KindNull {
		return c.flagAt(jsonAssociativeArg)
	}
	flags, ok := c.jsonFlags()
	return flags&jsonObjectAsArray != 0, ok
}

func (c Call) jsonTexts(associative bool) (types.Type, bool) {
	text, ok := c.arg(jsonTextArg)
	flags, okFlags := c.jsonFlags()
	depth, okDepth := int64(jsonDefaultDepth), true
	if len(c.Args) > jsonDepthArg {
		depth, okDepth = c.intArg(jsonDepthArg)
	}
	if !ok || !okFlags || !okDepth || depth <= 0 || text.NumAtoms() > pairedAtomsLimit {
		return types.Type{}, false
	}
	var buf [pairedAtomsLimit]types.Type
	decoded := buf[:0]
	for atom := range text.Atoms() {
		if atom.Kind() != types.KindStringLit || len(atom.Literal()) > jsonTextLimit || !utf8.ValidString(atom.Literal()) {
			return types.Type{}, false
		}
		value, reading := c.from.jsonText(atom.Literal(), jsonReader{depth: depth, flags: flags, associative: associative})
		switch {
		case reading == jsonUndecided:
			return types.Type{}, false
		case reading == jsonMalformed && flags&jsonThrowOnError != 0:
			value = c.Arena.Never()
		case reading == jsonMalformed:
			value = c.Arena.Null()
		}
		decoded = append(decoded, value)
	}
	return c.Arena.Union(decoded...), true
}

func (a *Analyzer) jsonText(text string, r jsonReader) (types.Type, jsonReading) {
	if !json.Valid([]byte(text)) || namesHalfCharacter(text) {
		return types.Type{}, jsonMalformed
	}
	r.in = json.NewDecoder(strings.NewReader(text))
	r.in.UseNumber()
	r.from = a
	return r.value(1)
}

func namesHalfCharacter(text string) bool {
	for {
		start := strings.IndexByte(text, token.CharBackslash)
		if start < 0 {
			return false
		}
		text = text[start:]
		half, ok := escapedUnit(text)
		switch {
		case !ok:
			text = text[2:]
			continue
		case !utf16.IsSurrogate(half):
			text = text[jsonEscapeLength:]
			continue
		}
		text = text[jsonEscapeLength:]
		other, _ := escapedUnit(text)
		if utf16.DecodeRune(half, other) == unicode.ReplacementChar {
			return true
		}
		text = text[jsonEscapeLength:]
	}
}

func escapedUnit(text string) (rune, bool) {
	if len(text) < jsonEscapeLength || text[0] != token.CharBackslash || text[1] != jsonUnicodeMark {
		return 0, false
	}
	unit, err := strconv.ParseUint(text[2:jsonEscapeLength], 16, 16)
	return rune(unit), err == nil
}

func (r *jsonReader) value(nesting int64) (types.Type, jsonReading) {
	if r.items++; r.items > arrayCountLimit {
		return types.Type{}, jsonUndecided
	}
	ar := r.from.arena
	read, err := r.in.Token()
	if err != nil {
		return types.Type{}, jsonUndecided
	}
	switch v := read.(type) {
	case json.Delim:
		if nesting >= r.depth {
			return types.Type{}, jsonMalformed
		}
		if rune(v) == token.CharLeftBracket {
			return r.list(nesting + 1)
		}
		return r.object(nesting + 1)
	case json.Number:
		return r.number(v.String()), jsonRead
	case string:
		return ar.StringLit(v), jsonRead
	case bool:
		if v {
			return ar.True(), jsonRead
		}
		return ar.False(), jsonRead
	}
	return ar.Null(), jsonRead
}

func (r *jsonReader) number(digits string) types.Type {
	ar := r.from.arena
	if !strings.ContainsAny(digits, jsonFractionMarkers) {
		if n, err := strconv.ParseInt(digits, 10, 64); err == nil {
			return ar.IntLit(n)
		}
		if r.flags&jsonBigIntAsString != 0 {
			return ar.StringLit(digits)
		}
	}
	n, _ := strconv.ParseFloat(digits, 64)
	return ar.FloatLit(n)
}

func (r *jsonReader) list(nesting int64) (types.Type, jsonReading) {
	a := r.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for r.in.More() {
		value, reading := r.value(nesting)
		if reading != jsonRead {
			return types.Type{}, reading
		}
		a.typeBuf = append(a.typeBuf, value)
	}
	if _, err := r.in.Token(); err != nil {
		return types.Type{}, jsonUndecided
	}
	return fixedList(a.arena, a.typeBuf[mark:]), jsonRead
}

func (r *jsonReader) object(nesting int64) (types.Type, jsonReading) {
	a := r.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for r.in.More() {
		read, err := r.in.Token()
		name, ok := read.(string)
		if err != nil || !ok {
			return types.Type{}, jsonUndecided
		}
		if !r.associative && strings.HasPrefix(name, jsonHiddenName) {
			return types.Type{}, jsonMalformed
		}
		value, reading := r.value(nesting)
		if reading != jsonRead {
			return types.Type{}, reading
		}
		if r.associative {
			key := a.arena.ArrayKeyLit(name)
			a.typeBuf = append(a.typeBuf, a.arena.ShapeItem(key, value, false), key, value)
		}
	}
	if _, err := r.in.Token(); err != nil {
		return types.Type{}, jsonUndecided
	}
	if !r.associative {
		return a.arena.Named(token.TextStdClass, types.Exact), jsonRead
	}
	return a.entriesShape(mark), jsonRead
}
