package analyzer

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionVsprintf    = "vsprintf"
	printfValuesArg     = 1
	printfDefaultDigits = 6
	printfNextArg       = -1
	printfLong          = 'l'
	printfString        = 's'
	printfChar          = 'c'
	printfDecimal       = 'd'
	printfUnsigned      = 'u'
	printfBinary        = 'b'
	printfOctal         = 'o'
	printfHex           = 'x'
	printfHexUpper      = 'X'
	printfShort         = 'h'
	printfShortUpper    = 'H'
	printfFloat         = 'f'
	printfFloatUpper    = 'F'
	printfExp           = 'e'
	printfExpUpper      = 'E'
	printfSpecifiers    = "bcdeEfFgGhHosuxX%"
	printfSigns         = "+-"
	printfEscaped       = token.TextPercent + token.TextPercent
	printfTrue          = "1"
	printfZero          = string(rune(token.CharDigitZero))
	printfScalarsLimit  = 256
	printfBuffer        = 8
	decimalBase         = 10
	binaryBase          = 2
	octalBase           = 8
	hexBase             = 16
)

type placeholder struct {
	arg       int
	specifier byte
	pad       byte
	width     int
	precision int
	precise   bool
	left      bool
	plus      bool
	flagged   bool
}

type printfFormat struct {
	pieces       []string
	placeholders []placeholder
	required     int
	unprintable  bool
	valid        bool
}

func (a *Analyzer) printfFormat(format string) printfFormat {
	f, parsed := a.printfFormats[format]
	if !parsed {
		f = a.parsePrintf(format)
		a.printfFormats[format] = f
	}
	return f
}

func (a *Analyzer) parsePrintf(format string) printfFormat {
	var f printfFormat
	pieces, placeholders := len(a.printfPieces), len(a.placed)
	next, piece := 0, 0
	for i := 0; i < len(format); i++ {
		if format[i] != token.CharPercent {
			continue
		}
		start := i
		i++
		if i < len(format) && format[i] == token.CharPercent {
			continue
		}
		p := placeholder{pad: token.CharSpace}
		at, end, ok := printfPosition(format, i)
		if !ok {
			return printfFormat{}
		}
		i = p.flags(format, end)
		if p.width, i, ok = f.measure(format, i, &next); !ok {
			return printfFormat{}
		}
		if i < len(format) && format[i] == token.CharDot {
			if p.precision, i, ok = f.measure(format, i+1, &next); !ok {
				return printfFormat{}
			}
			p.precise = true
		}
		if i < len(format) && format[i] == printfLong {
			i++
		}
		if p.arg = at; at == printfNextArg {
			p.arg = next
			next++
		}
		f.required = max(f.required, p.arg+1)
		if i >= len(format) || !strings.ContainsRune(printfSpecifiers, rune(format[i])) {
			return printfFormat{}
		}
		p.specifier = format[i]
		f.unprintable = f.unprintable || p.specifier == token.CharPercent
		a.printfPieces = append(a.printfPieces, printfPiece(format[piece:start]))
		piece = i + 1
		a.placed = append(a.placed, p)
	}
	a.printfPieces = append(a.printfPieces, printfPiece(format[piece:]))
	f.pieces, f.placeholders, f.valid = slices.Clip(a.printfPieces[pieces:]), slices.Clip(a.placed[placeholders:]), true
	return f
}

func printfPiece(text string) string {
	return strings.ReplaceAll(text, printfEscaped, token.TextPercent)
}

func printfPosition(format string, i int) (int, int, bool) {
	n, end := digits(format, i)
	if end == i || end >= len(format) || format[end] != token.CharDollar {
		return printfNextArg, i, true
	}
	return n - 1, end + 1, n > 0
}

func (f *printfFormat) measure(format string, i int, next *int) (int, int, bool) {
	if i >= len(format) || format[i] != token.CharAsterisk {
		n, end := digits(format, i)
		return n, end, true
	}
	f.unprintable = true
	arg, end, ok := printfPosition(format, i+1)
	if arg == printfNextArg {
		arg = *next
		*next++
	}
	f.required = max(f.required, arg+1)
	return 0, end, ok
}

func (p *placeholder) flags(format string, i int) int {
	for ; i < len(format); i++ {
		switch format[i] {
		case token.CharMinus:
			p.left, p.flagged = true, true
		case token.CharPlus:
			p.plus, p.flagged = true, true
		case token.CharDigitZero:
			p.pad = format[i]
		case token.CharSpace:
			p.pad, p.flagged = format[i], true
		case token.CharSingleQuote:
			if i+1 >= len(format) {
				return i
			}
			i++
			p.pad, p.flagged = format[i], true
		default:
			return i
		}
	}
	return i
}

func digits(s string, i int) (int, int) {
	end := i
	for end < len(s) && token.IsDigit(s[end]) {
		end++
	}
	if end == i {
		return 0, end
	}
	n, _ := strconv.Atoi(s[i:end])
	return n, end
}

func (f printfFormat) uses(specifier byte) bool {
	for _, p := range f.placeholders {
		if p.specifier == specifier {
			return true
		}
	}
	return false
}

func (f printfFormat) truncatesEveryValue() bool {
	for _, p := range f.placeholders {
		if p.specifier != printfString || !p.precise || p.precision != 0 {
			return false
		}
	}
	return len(f.placeholders) > 0
}

type scalar struct {
	text   string
	number int64
}

func scalarOf(atom types.Type) (scalar, bool) {
	switch atom.Kind() {
	case types.KindStringLit:
		return scalar{text: atom.Literal(), number: leadingInt(atom.Literal())}, true
	case types.KindIntLit:
		return scalar{text: strconv.FormatInt(atom.IntValue(), decimalBase), number: atom.IntValue()}, true
	case types.KindTrue:
		return scalar{text: printfTrue, number: 1}, true
	case types.KindFalse, types.KindNull:
		return scalar{}, true
	}
	return scalar{}, false
}

func leadingInt(text string) int64 {
	text = strings.TrimLeft(text, token.TextSpaces)
	end := 0
	if end < len(text) && strings.ContainsRune(printfSigns, rune(text[end])) {
		end++
	}
	for end < len(text) && token.IsDigit(text[end]) {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(text[:end], decimalBase, 64)
	return n
}

func (f printfFormat) appendTo(out []byte, values []scalar, limit int) ([]byte, bool) {
	for i, p := range f.placeholders {
		out = append(out, f.pieces[i]...)
		if p.arg >= len(values) {
			return out, false
		}
		text, ok := p.print(values[p.arg])
		if !ok || len(out)+len(text) > limit {
			return out, false
		}
		out = append(out, text...)
	}
	return append(out, f.pieces[len(f.pieces)-1]...), true
}

func (p placeholder) print(value scalar) (string, bool) {
	if max(p.width, p.precision) > types.TextLimit {
		return token.TextNone, false
	}
	text, ok := p.converted(value)
	if !ok || len(text) >= p.width {
		return text, ok
	}
	padding := strings.Repeat(string(rune(p.pad)), p.width-len(text))
	switch {
	case p.left:
		return text + padding, true
	case p.pad == token.CharDigitZero && p.specifier != printfString && strings.ContainsRune(printfSigns, rune(text[0])):
		return text[:1] + padding + text[1:], true
	}
	return padding + text, true
}

func (p placeholder) converted(value scalar) (string, bool) {
	n := value.number
	switch p.specifier {
	case printfString:
		if p.precise && p.precision < len(value.text) {
			return value.text[:p.precision], true
		}
		return value.text, true
	case printfChar:
		return string([]byte{byte(n)}), true
	case printfUnsigned:
		return strconv.FormatUint(uint64(n), decimalBase), true
	case printfBinary:
		return strconv.FormatUint(uint64(n), binaryBase), true
	case printfOctal:
		return strconv.FormatUint(uint64(n), octalBase), true
	case printfHex:
		return strconv.FormatUint(uint64(n), hexBase), true
	case printfHexUpper:
		return strings.ToUpper(strconv.FormatUint(uint64(n), hexBase)), true
	case printfDecimal:
		return p.signed(strconv.FormatInt(n, decimalBase), n), true
	case printfFloat, printfFloatUpper:
		return p.signed(strconv.FormatFloat(float64(n), printfFloat, p.digits(), 64), n), true
	case printfExp, printfExpUpper:
		mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(float64(n), printfExp, p.digits(), 64), string(rune(printfExp)))
		magnitude := strings.TrimLeft(exponent[1:], printfZero)
		if magnitude == token.TextNone {
			magnitude = printfZero
		}
		return p.signed(mantissa+string(rune(p.specifier))+exponent[:1]+magnitude, n), true
	}
	if n == 0 {
		return p.signed(printfZero, n), true
	}
	return token.TextNone, false
}

func (p placeholder) digits() int {
	if p.precise {
		return p.precision
	}
	return printfDefaultDigits
}

func (p placeholder) signed(text string, n int64) string {
	if p.plus && n >= 0 {
		return string(rune(token.CharPlus)) + text
	}
	return text
}

type printfCall struct {
	c      Call
	values []types.Type
	count  int
	known  bool
}

func (c Call) printfValues() printfCall {
	if c.Callee.Name == token.TextSprintf {
		values := c.Args[min(len(c.Args), printfValuesArg):]
		known := !slices.ContainsFunc(c.args, func(arg argument) bool { return arg.unpack })
		return printfCall{c: c, values: values, count: len(values), known: known}
	}
	values, ok := c.arg(printfValuesArg)
	if !ok {
		return printfCall{c: c}
	}
	_, value := c.from.keyValue(values)
	call := printfCall{c: c, values: []types.Type{value}}
	if types.IsSealedShape(values) && requiredItems(values) == values.Len() {
		call.count, call.known = values.Len(), true
	}
	return call
}

func (p printfCall) all(fits func(types.Type) bool) bool {
	if len(p.values) == 0 {
		return false
	}
	for _, v := range p.values {
		if !p.c.from.allOf(v, fits) {
			return false
		}
	}
	return true
}

func (p printfCall) value(arg int) (types.Type, bool) {
	if p.c.Callee.Name == token.TextSprintf {
		if arg >= len(p.values) {
			return types.Type{}, false
		}
		return p.values[arg], true
	}
	values := p.c.Args[printfValuesArg]
	if values.Kind() == types.KindShape {
		if arg >= values.Len() {
			return types.Type{}, false
		}
		return values.At(arg).Value(), true
	}
	return p.values[0], true
}

func printed(c Call) (types.Type, bool) {
	format, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	var formatBuf [printfBuffer]printfFormat
	formats := formatBuf[:0]
	for atom := range format.Atoms() {
		if atom.Kind() != types.KindStringLit {
			continue
		}
		parsed := c.from.printfFormat(atom.Literal())
		if !parsed.valid || parsed.unprintable {
			return types.Type{}, false
		}
		formats = append(formats, parsed)
	}
	call := c.printfValues()
	var prefix [foldBuffer]byte
	return c.Arena.Prefixed(call.printed(format, formats), packed.Text(call.appendPrefix(prefix[:0], format, formats))), true
}

func (p printfCall) appendPrefix(out []byte, format types.Type, formats []printfFormat) []byte {
	if format.Kind() != types.KindStringLit {
		text, _ := format.Prefix()
		if at := strings.IndexByte(text, token.CharPercent); at >= 0 {
			text = text[:at]
		}
		return append(out, text...)
	}
	f := formats[0]
	for i, at := range f.placeholders {
		text, whole := p.leading(at)
		out = append(append(out, f.pieces[i]...), text...)
		if !whole {
			return out
		}
	}
	return append(out, f.pieces[len(f.pieces)-1]...)
}

func (p printfCall) leading(at placeholder) (string, bool) {
	if !p.known || at.arg >= p.count {
		return token.TextNone, false
	}
	value, ok := p.value(at.arg)
	if !ok {
		return token.TextNone, false
	}
	if v, ok := scalarOf(value); ok {
		return at.print(v)
	}
	if at.specifier != printfString || at.width > 0 || at.precise {
		return token.TextNone, false
	}
	text, _ := value.Prefix()
	return text, false
}

func (p printfCall) printed(format types.Type, formats []printfFormat) types.Type {
	literal := len(formats) == format.NumAtoms()
	ar := p.c.Arena
	if literal {
		if t, ok := p.constant(formats); ok {
			return t
		}
	}
	flags := types.StringFlags(0)
	if lowercaseString(format) && !slices.ContainsFunc(formats, printsAnyByte) && p.all(printsLowercase) {
		flags |= types.Lowercase
	}
	if literal {
		if t, ok := p.single(formats, flags); ok {
			return t
		}
	}
	nonEmpty, nonFalsy := literal, literal
	var constantBuf [foldBuffer]byte
	for _, f := range formats {
		constant, ok := f.appendConstantParts(constantBuf[:0], p)
		switch {
		case !ok, len(constant) == 0:
			nonEmpty, nonFalsy = false, false
		case string(constant) == printfZero || len(constant) == 1 && printsAnyByte(f):
			nonFalsy = false
		}
	}
	switch {
	case nonFalsy:
		return ar.String(flags | types.NonFalsy)
	case nonEmpty:
		return ar.String(flags | types.NonEmpty)
	case p.c.from.allOf(format, nonEmptyString) && !slices.ContainsFunc(formats, printfFormat.truncatesEveryValue) && p.all(printsNonEmpty):
		return ar.String(flags | types.NonEmpty)
	}
	return ar.String(flags)
}

func printsAnyByte(f printfFormat) bool { return f.uses(printfChar) }

func (f printfFormat) appendConstantParts(out []byte, call printfCall) ([]byte, bool) {
	if !call.known || call.count == 0 {
		return out, false
	}
	var buf [printfBuffer]scalar
	return f.appendTo(out, append(buf[:0], make([]scalar, call.count)...), math.MaxInt)
}

func (p printfCall) constant(formats []printfFormat) (types.Type, bool) {
	if !p.known {
		return types.Type{}, false
	}
	var scalarBuf, valueBuf [printfBuffer]scalar
	var endBuf [printfBuffer]int
	scalars, ends := scalarBuf[:0], endBuf[:0]
	combinations := 1
	for i := range p.count {
		value, ok := p.value(i)
		if !ok || isUnknown(value) {
			return types.Type{}, false
		}
		start := len(scalars)
		for atom := range value.Atoms() {
			v, ok := scalarOf(atom)
			if !ok {
				return types.Type{}, false
			}
			scalars = append(scalars, v)
		}
		ends = append(ends, len(scalars))
		combinations *= len(scalars) - start
		if len(formats)*combinations > printfScalarsLimit {
			return types.Type{}, false
		}
	}
	a := p.c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	values := append(valueBuf[:0], make([]scalar, p.count)...)
	var textBuf [foldBuffer]byte
	for combination := range combinations {
		for i := p.count - 1; i >= 0; i-- {
			start := 0
			if i > 0 {
				start = ends[i-1]
			}
			choices := scalars[start:ends[i]]
			values[i] = choices[combination%len(choices)]
			combination /= len(choices)
		}
		for _, f := range formats {
			text, ok := f.appendTo(textBuf[:0], values, types.TextLimit)
			if !ok {
				return types.Type{}, false
			}
			a.typeBuf = append(a.typeBuf, a.arena.StringLit(packed.Text(text)))
		}
	}
	return a.arena.Union(a.typeBuf[mark:]...), true
}

func (p printfCall) single(formats []printfFormat, flags types.StringFlags) (types.Type, bool) {
	parts := make([]types.Type, 0, len(formats))
	for _, f := range formats {
		t, ok := p.placeholderOnly(f, flags)
		if !ok {
			return types.Type{}, false
		}
		parts = append(parts, t)
	}
	return p.c.Arena.Union(parts...), len(parts) > 0
}

func (p printfCall) placeholderOnly(f printfFormat, flags types.StringFlags) (types.Type, bool) {
	if len(f.placeholders) != 1 || f.pieces[0] != token.TextNone || f.pieces[1] != token.TextNone {
		return types.Type{}, false
	}
	at := f.placeholders[0]
	if at.flagged || at.specifier == printfChar {
		return types.Type{}, false
	}
	value, ok := p.value(at.arg)
	if !ok || isUnknown(value) {
		return types.Type{}, false
	}
	ar := p.c.Arena
	if at.specifier != printfString {
		return ar.String(flags | types.Numeric), true
	}
	if !p.c.from.allOf(value, func(t types.Type) bool { return isString(t) || isClassString(t) || isInt(t) }) {
		return types.Type{}, false
	}
	if texts, ok := p.printedEach(f, at.arg, value); ok {
		return texts, true
	}
	if at.precise {
		return types.Type{}, false
	}
	return p.c.from.stringified(value), true
}

func (p printfCall) printedEach(f printfFormat, arg int, value types.Type) (types.Type, bool) {
	var valueBuf [printfBuffer]scalar
	var textBuf [foldBuffer]byte
	values := append(valueBuf[:0], make([]scalar, max(arg+1, p.count))...)
	a := p.c.from
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range value.Atoms() {
		if atom.Kind() != types.KindStringLit && atom.Kind() != types.KindIntLit {
			return types.Type{}, false
		}
		values[arg], _ = scalarOf(atom)
		text, ok := f.appendTo(textBuf[:0], values, types.TextLimit)
		if !ok {
			return types.Type{}, false
		}
		a.typeBuf = append(a.typeBuf, a.arena.StringLit(packed.Text(text)))
	}
	return a.arena.Union(a.typeBuf[mark:]...), true
}

func (a *Analyzer) stringified(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case atom.Kind() == types.KindIntLit:
			return a.arena.StringLit(strconv.FormatInt(atom.IntValue(), decimalBase)), true
		case isInt(atom):
			return a.arena.String(types.Numeric), true
		}
		return types.Type{}, false
	})
}

func lowercase(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return unicode.ToLower(r) != r })
}

func lowercaseString(t types.Type) bool {
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindStringLit:
			if !lowercase(atom.Literal()) {
				return false
			}
		case types.KindString:
			if atom.StringFlags()&types.Lowercase == 0 {
				return false
			}
		default:
			return false
		}
	}
	return t.NumAtoms() > 0
}

func printsLowercase(t types.Type) bool {
	switch t.Kind() {
	case types.KindInt, types.KindIntLit, types.KindBool, types.KindTrue, types.KindFalse, types.KindNull:
		return true
	}
	return lowercaseString(t)
}

func printsNonEmpty(t types.Type) bool {
	switch t.Kind() {
	case types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit, types.KindTrue:
		return true
	}
	return nonEmptyString(t)
}
