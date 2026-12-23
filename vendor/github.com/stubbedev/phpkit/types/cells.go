package types

import "github.com/stubbedev/phpkit/token"

type stringCells uint32

const (
	cellEmpty stringCells = 1 << iota
	cellZero
	cellDecimal
	cellNumeric
	cellNumericLower
	cellNumericUpper
	cellText
	cellTextLower
	cellTextUpper
	cellTextMixed
	nonLiteralShift = iota
)

const (
	cellValues     stringCells = 1<<nonLiteralShift - 1
	cellsAll                   = cellValues | cellValues<<nonLiteralShift
	cellsDecimal               = cellZero | cellDecimal
	cellsNumeric               = cellsDecimal | cellNumeric | cellNumericLower | cellNumericUpper
	cellsCaseFree              = cellEmpty | cellsDecimal | cellNumeric | cellText
	cellsLowercase             = cellsCaseFree | cellNumericLower | cellTextLower
	cellsUppercase             = cellsCaseFree | cellNumericUpper | cellTextUpper
)

func (c stringCells) anyLiteral() stringCells { return c | c<<nonLiteralShift }

var refinements = [...]struct {
	flag  StringFlags
	cells stringCells
}{
	{NonEmpty, cellsAll &^ cellEmpty.anyLiteral()},
	{NonFalsy, cellsAll &^ (cellEmpty | cellZero).anyLiteral()},
	{Numeric, cellsNumeric.anyLiteral()},
	{DecimalInt, cellsDecimal.anyLiteral()},
	{NonDecimalInt, (cellValues &^ cellsDecimal).anyLiteral()},
	{Lowercase, cellsLowercase.anyLiteral()},
	{Uppercase, cellsUppercase.anyLiteral()},
	{Literal, cellValues},
}

func refinementCells(f StringFlags) (stringCells, bool) {
	if f&CallableString != 0 {
		return 0, false
	}
	c := cellsAll
	for _, r := range refinements {
		if f&r.flag != 0 {
			c &= r.cells
		}
	}
	return c, true
}

func refinementOf(c stringCells) (StringFlags, bool) {
	var f StringFlags
	held := cellsAll
	for _, r := range refinements {
		if c&^r.cells == 0 {
			f |= r.flag
			held &= r.cells
		}
	}
	return f, held == c
}

func singleValueCell(v string) (stringCells, bool) {
	switch v {
	case token.TextNone:
		return cellEmpty, true
	case falsyDigit:
		return cellZero, true
	}
	return 0, false
}

func stringItem(t Type) (cells, widened stringCells, ok bool) {
	if t.Kind() == KindStringLit {
		c, ok := singleValueCell(t.Literal())
		return c, c.anyLiteral(), ok
	}
	c, ok := refinementCells(t.StringFlags())
	return c, c, ok
}

func (a *Arena) mergeStrings(y, x Type) (Type, bool) {
	cy, wy, okY := stringItem(y)
	cx, wx, okX := stringItem(x)
	if !okY || !okX {
		return Type{}, false
	}
	f, ok := refinementOf(cy | cx)
	if !ok {
		f, ok = refinementOf(wy | wx)
	}
	if !ok {
		return Type{}, false
	}
	return a.String(f), true
}
