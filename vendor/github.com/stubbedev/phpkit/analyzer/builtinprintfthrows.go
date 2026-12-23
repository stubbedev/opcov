package analyzer

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	printfIntMax             = math.MaxInt32
	printfNumberDigits       = 10
	printfLongModifier       = 'l'
	printfCheckedSpecifiers  = "sdueEfFgGcoxXb%hH"
	printfNegativePrecisions = "gGhH"
	printfFormatAt           = 0
	printfStreamFormatAt     = 1
)

type printfUseKind uint8

const (
	printfValueUse printfUseKind = iota
	printfWidthUse
	printfPrecisionUse
)

type printfUse struct {
	index     int
	kind      printfUseKind
	specifier byte
}

func (u printfUse) accepts(t types.Type) bool {
	low := int64(0)
	if u.kind == printfPrecisionUse && strings.IndexByte(printfNegativePrecisions, u.specifier) >= 0 {
		low = -1
	}
	r := t.Range()
	return t.Kind() == types.KindIntLit && r.Min >= low && r.Max <= printfIntMax
}

type printfScan struct {
	format string
	at     int
	next   int
	uses   []printfUse
}

func (s *printfScan) placeholders() bool {
	for s.at < len(s.format) {
		percent := strings.IndexByte(s.format[s.at:], token.CharPercent)
		if percent < 0 {
			return true
		}
		s.at += percent + 1
		if s.peek(token.CharPercent) {
			s.at++
			continue
		}
		if !s.placeholder() {
			return false
		}
	}
	return true
}

func (s *printfScan) placeholder() bool {
	pending := len(s.uses)
	argument, explicit := 0, false
	if s.at >= len(s.format) || !token.IsLetterASCII(s.format[s.at]) {
		var ok bool
		if argument, explicit, ok = s.argument(); !ok || !s.flags() || !s.bound(printfWidthUse) {
			return false
		}
		if s.peek(token.CharDot) {
			s.at++
			if !s.bound(printfPrecisionUse) {
				return false
			}
		}
	}
	if s.peek(printfLongModifier) {
		s.at++
	}
	if !explicit {
		argument = s.following()
	}
	if s.at >= len(s.format) || strings.IndexByte(printfCheckedSpecifiers, s.format[s.at]) < 0 {
		return false
	}
	specifier := s.format[s.at]
	for i := pending; i < len(s.uses); i++ {
		s.uses[i].specifier = specifier
	}
	s.uses = append(s.uses, printfUse{index: argument, kind: printfValueUse, specifier: specifier})
	s.at++
	return true
}

func (s *printfScan) peek(c byte) bool { return s.at < len(s.format) && s.format[s.at] == c }

func (s *printfScan) following() int {
	s.next++
	return s.next - 1
}

func (s *printfScan) flags() bool {
	for s.at < len(s.format) {
		switch s.format[s.at] {
		case token.CharSpace, token.CharDigitZero, token.CharMinus, token.CharPlus:
			s.at++
		case token.CharSingleQuote:
			if len(s.format)-s.at <= 1 {
				return false
			}
			s.at += 2
		default:
			return true
		}
	}
	return true
}

func (s *printfScan) bound(kind printfUseKind) bool {
	switch {
	case s.peek(token.CharAsterisk):
		s.at++
		argument, explicit, ok := s.argument()
		if !ok {
			return false
		}
		if !explicit {
			argument = s.following()
		}
		s.uses = append(s.uses, printfUse{index: argument, kind: kind})
	case s.at < len(s.format) && token.IsDigit(s.format[s.at]):
		return s.number() < printfIntMax
	}
	return true
}

func (s *printfScan) argument() (int, bool, bool) {
	end := s.at
	for end < len(s.format) && token.IsDigit(s.format[end]) {
		end++
	}
	if end >= len(s.format) || s.format[end] != token.CharDollar {
		return 0, false, true
	}
	n := s.number()
	s.at++
	return int(n) - 1, true, n > 0 && n < printfIntMax
}

func (s *printfScan) number() int64 {
	start := s.at
	for s.at < len(s.format) && token.IsDigit(s.format[s.at]) {
		s.at++
	}
	digits := strings.TrimLeft(s.format[start:s.at], printfZero)
	if len(digits) > printfNumberDigits {
		return printfIntMax
	}
	n, _ := strconv.ParseInt(digits, decimalBase, 64)
	return n
}

func printfThrows(formatAt int) builtinThrow {
	return func(c thrownCall) types.Type {
		if !c.since(token.PHP80) {
			return types.Type{}
		}
		uses, required, ok := c.printfFormat(formatAt, c.from.printfUses[:0])
		if !ok {
			return c.declared
		}
		return c.valuesThrow(formatAt+1, required, uses)
	}
}

func vprintfThrows(formatAt int) builtinThrow {
	return func(c thrownCall) types.Type {
		if !c.since(token.PHP80) {
			return types.Type{}
		}
		uses, required, ok := c.printfFormat(formatAt, c.from.printfUses[:0])
		if !ok {
			return c.declared
		}
		return c.arrayValuesThrow(formatAt+1, required, uses)
	}
}

func (c thrownCall) printfFormat(formatAt int, uses []printfUse) ([]printfUse, int, bool) {
	for i, arg := range c.args {
		if arg.name != token.TextNone || i <= formatAt && arg.unpack {
			return nil, 0, false
		}
	}
	if len(c.args) <= formatAt {
		return nil, 0, false
	}
	formats, ok := c.nativeLiteral(formatAt)
	if !ok || !c.from.allOf(formats, isTextLiteral) {
		return nil, 0, false
	}
	required := 0
	for format := range formats.Atoms() {
		s := printfScan{format: format.Literal(), uses: uses}
		if !s.placeholders() {
			return nil, 0, false
		}
		for _, u := range s.uses[len(uses):] {
			required = max(required, u.index+1)
		}
		uses = s.uses
	}
	c.from.printfUses = uses
	return uses, required, true
}

func (c thrownCall) arrayValuesThrow(from, required int, uses []printfUse) types.Type {
	if len(c.args) != from+1 || c.args[from].unpack {
		return c.class(token.TextValueError)
	}
	values := c.args[from]
	shape := values.typ
	known := values.value.Kind() == ast.KindArray && shape.Kind() == types.KindShape && !shape.Unsealed() && requiredItems(shape) == shape.Len()
	if required > 0 && (!known || shape.Len() < required) {
		return c.class(token.TextValueError)
	}
	for _, u := range uses {
		if u.kind != printfValueUse && (!known || u.index >= shape.Len() || !u.accepts(shape.At(u.index).Value())) {
			return c.class(token.TextValueError)
		}
	}
	return types.Type{}
}

func (c thrownCall) valuesThrow(from, required int, uses []printfUse) types.Type {
	for _, arg := range c.args[from:] {
		if arg.unpack {
			return c.declared
		}
	}
	mark := len(c.from.typeBuf)
	defer func() { c.from.typeBuf = c.from.typeBuf[:mark] }()
	if len(c.args)-from < required {
		c.from.typeBuf = append(c.from.typeBuf, c.class(token.TextArgumentCount))
	}
	for _, u := range uses {
		if u.kind == printfValueUse {
			continue
		}
		if at := from + u.index; at >= len(c.args) || !c.acceptsLiteral(at, u) {
			c.from.typeBuf = append(c.from.typeBuf, c.class(token.TextValueError))
			break
		}
	}
	return c.from.arena.Union(c.from.typeBuf[mark:]...)
}

func (c thrownCall) acceptsLiteral(at int, u printfUse) bool {
	t, ok := c.nativeLiteral(at)
	return ok && c.from.allOf(t, u.accepts)
}
