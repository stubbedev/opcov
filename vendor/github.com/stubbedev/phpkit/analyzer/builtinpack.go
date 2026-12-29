package analyzer

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	packTexts    = "aAZ"
	packHexes    = "hH"
	packBytes    = "cC"
	packShorts   = "sSnv"
	packLongs    = "lLNViI"
	packQuads    = "qQJP"
	packFloats   = "fgG"
	packDoubles  = "deE"
	packFill     = "x"
	packBack     = "X"
	packSeek     = "@"
	packMoves    = packFill + packBack + packSeek
	packIntegers = packBytes + packShorts + packLongs + packQuads
	packCodes    = packTexts + packHexes + packIntegers + packFloats + packDoubles + packMoves

	packRest      = "*"
	decimalDigits = "0123456789"
	bytesOfShort  = 2
	bytesOfLong   = 4
	bytesOfQuad   = 8
	digitsOfByte  = 2
	hexDigits     = "0123456789abcdefABCDEF"
	digitsOfMd5   = 32
	digitsOfSha1  = 40
	digitsOfCRC32 = 8

	functionBin2hex = "bin2hex"
)

var packWidths = [...]struct {
	codes string
	bytes int
}{
	{packBytes, 1}, {packShorts, bytesOfShort}, {packLongs + packFloats, bytesOfLong}, {packQuads + packDoubles, bytesOfQuad},
}

var fewestHexDigits = map[string]int{functionBin2hex: 0, functionMD5: digitsOfMd5, functionSHA1: digitsOfSha1, functionHash: digitsOfCRC32}

type packing struct {
	call           thrownCall
	format         string
	next, position int
}

type repetition struct {
	count int
	rest  bool
}

func packThrows(c thrownCall) types.Type {
	if c.spread() || !c.holds(firstArg, isTextLiteral) {
		return c.from.arena.Union(c.class(token.TextValueError), c.class(token.TextErrorException))
	}
	mark := len(c.from.typeBuf)
	defer func() { c.from.typeBuf = c.from.typeBuf[:mark] }()
	for format := range c.from.expand(c.args[firstArg].typ).Atoms() {
		p := packing{call: c, format: format.Literal(), next: secondArg}
		if !p.pack() {
			c.from.typeBuf = append(c.from.typeBuf, c.class(token.TextValueError))
		} else if p.next < len(c.args) {
			p.warns()
		}
	}
	return c.from.arena.Union(c.from.typeBuf[mark:]...)
}

func (p *packing) warns() {
	p.call.from.typeBuf = append(p.call.from.typeBuf, p.call.class(token.TextErrorException))
}

func (p *packing) pack() bool {
	for p.format != token.TextNone {
		code := p.format[:1]
		p.format = p.format[1:]
		if !strings.Contains(packCodes, code) {
			return false
		}
		repeated := p.repetition()
		if strings.Contains(packMoves, code) {
			p.move(code, repeated)
			continue
		}
		if strings.Contains(packTexts+packHexes, code) {
			if p.next >= len(p.call.args) {
				return false
			}
			p.text(code, repeated)
			continue
		}
		if repeated.rest {
			repeated.count = len(p.call.args) - p.next
		}
		if repeated.count > len(p.call.args)-p.next {
			return false
		}
		p.numbers(code, repeated.count)
	}
	return true
}

func (p *packing) repetition() repetition {
	if strings.HasPrefix(p.format, packRest) {
		p.format = p.format[len(packRest):]
		return repetition{rest: true}
	}
	digits := len(p.format) - len(strings.TrimLeft(p.format, decimalDigits))
	if digits == 0 {
		return repetition{count: 1}
	}
	count, err := strconv.Atoi(p.format[:digits])
	p.format = p.format[digits:]
	if err != nil {
		count = math.MaxInt32
	}
	return repetition{count: count}
}

func (p *packing) move(code string, by repetition) {
	switch {
	case by.rest:
		p.warns()
	case code == packFill:
		p.position += by.count
	case code == packSeek:
		p.position = by.count
	case p.position < by.count:
		p.warns()
		p.position = 0
	default:
		p.position -= by.count
	}
}

func (p *packing) text(code string, length repetition) {
	a, given := p.call.from, p.next
	p.next++
	switch {
	case !p.call.holds(given, func(atom types.Type) bool { return !isUnknown(atom) && a.stringable(atom) }):
		if a.anyOf(a.expand(p.call.args[given].typ), a.unstringableObject) {
			a.typeBuf = append(a.typeBuf, p.call.class(token.TextError))
		} else {
			p.warns()
		}
	case strings.Contains(packHexes, code):
		if !p.hexadecimal(given, length.count) {
			p.warns()
		}
		length.count = (length.count + 1) / digitsOfByte
	case a.cb.Version() >= token.PHP85 && !p.call.holds(given, neverNaN):
		p.warns()
	}
	p.position += length.count
}

func (p *packing) hexadecimal(given, digits int) bool {
	arg := p.call.args[given]
	if name, args, ok := p.call.from.calledFunction(arg.value); ok {
		fewest, returned := fewestHexDigits[name]
		if returned && digits <= fewest && (name != functionHash || args.Args().Len() == thirdArg) {
			return true
		}
	}
	return p.call.holds(given, func(atom types.Type) bool {
		if isTextLiteral(atom) {
			return digits <= len(atom.Literal()) && strings.Trim(atom.Literal(), hexDigits) == token.TextNone
		}
		return digits <= 1 && naturalInt(atom)
	})
}

func (p *packing) numbers(code string, count int) {
	a, whole := p.call.from, strings.Contains(packIntegers, code)
	for range count {
		if !p.call.holds(p.next, func(atom types.Type) bool {
			return isArray(atom) || !isUnknown(atom) && a.floatable(atom) && (!whole || fitsInteger(atom))
		}) {
			p.warns()
		}
		p.next++
	}
	for _, width := range packWidths {
		if strings.Contains(width.codes, code) {
			p.position += count * width.bytes
		}
	}
}
