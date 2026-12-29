package analyzer

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	versionNumberForm  = "#"
	versionDev         = "dev"
	versionAlpha       = "alpha"
	versionA           = "a"
	versionBeta        = "beta"
	versionB           = "b"
	versionCandidate   = "RC"
	versionCandidateLC = "rc"
	versionPatchLevel  = "pl"
	versionP           = "p"
	unknownVersionForm = -1
)

var versionForms = [...]struct {
	name  string
	order int
}{
	{versionDev, 0},
	{versionAlpha, 1},
	{versionA, 1},
	{versionBeta, 2},
	{versionB, 2},
	{versionCandidate, 3},
	{versionCandidateLC, 3},
	{versionNumberForm, 4},
	{versionPatchLevel, 5},
	{versionP, 5},
}

func versionFormOrder(form string) int {
	for _, known := range versionForms {
		if strings.HasPrefix(form, known.name) {
			return known.order
		}
	}
	return unknownVersionForm
}

func separatesVersion(c byte) bool {
	return c == token.CharMinus || c == token.CharUnderscore || c == token.CharPlus
}

func canonicalVersion(version string) string {
	if version == token.TextNone || version[0] == token.CharHash {
		return version
	}
	out := make([]byte, 1, 2*len(version))
	out[0] = version[0]
	separate := func() {
		if out[len(out)-1] != token.CharDot {
			out = append(out, token.CharDot)
		}
	}
	for i := 1; i < len(version); i++ {
		before, c := version[i-1], version[i]
		words := !token.IsDigit(before) && before != token.CharDot && token.IsDigit(c) ||
			token.IsDigit(before) && !token.IsDigit(c) && c != token.CharDot
		switch {
		case separatesVersion(c):
			separate()
		case words:
			separate()
			out = append(out, c)
		case !token.IsDigit(c) && !token.IsLetterASCII(c):
			separate()
		default:
			out = append(out, c)
		}
	}
	return strings.TrimSuffix(string(out), token.VersionSeparator)
}

func startsWithDigit(part string) bool { return part != token.TextNone && token.IsDigit(part[0]) }

func versionNumber(part string) int64 {
	end := 0
	for end < len(part) && token.IsDigit(part[end]) {
		end++
	}
	n, err := strconv.ParseInt(part[:end], 10, 64)
	if err != nil {
		return math.MaxInt64
	}
	return n
}

func compareVersionParts(x, y string) int {
	numberX, numberY := startsWithDigit(x), startsWithDigit(y)
	switch {
	case numberX && numberY:
		return cmp.Compare(versionNumber(x), versionNumber(y))
	case numberX:
		x = versionNumberForm
	case numberY:
		y = versionNumberForm
	}
	return cmp.Compare(versionFormOrder(x), versionFormOrder(y))
}

func compareVersions(x, y string) int {
	if x == token.TextNone || y == token.TextNone {
		return cmp.Compare(min(len(x), 1), min(len(y), 1))
	}
	x, y = canonicalVersion(x), canonicalVersion(y)
	for {
		partX, restX, moreX := strings.Cut(x, token.VersionSeparator)
		partY, restY, moreY := strings.Cut(y, token.VersionSeparator)
		if order := compareVersionParts(partX, partY); order != 0 {
			return order
		}
		switch {
		case moreX && moreY && restX != token.TextNone && restY != token.TextNone:
			x, y = restX, restY
		case moreX:
			return leftoverVersion(restX)
		case moreY:
			return -leftoverVersion(restY)
		default:
			return 0
		}
	}
}

func leftoverVersion(rest string) int {
	if startsWithDigit(rest) {
		return 1
	}
	return compareVersions(rest, versionNumberForm)
}

func versionOrdered(order int, operator string) (holds, valid bool) {
	switch operator {
	case operatorLowerThan, operatorLt:
		return order < 0, true
	case token.TextIsSmallerOrEqual, operatorLe:
		return order <= 0, true
	case operatorGreaterThan, operatorGt:
		return order > 0, true
	case token.TextIsGreaterOrEqual, operatorGe:
		return order >= 0, true
	case token.TextIsEqual, operatorAssign, operatorEq:
		return order == 0, true
	case token.TextIsNotEqual, operatorDiamond, operatorNe:
		return order != 0, true
	}
	return false, false
}

func versionCompare(c Call) (types.Type, bool) {
	ar := c.Arena
	if t, ok := c.comparedVersions(); ok {
		return t, true
	}
	if len(c.Args) < 3 {
		return ar.IntRange(types.Range{Min: -versionCompareResult, Max: versionCompareResult, HasMin: true, HasMax: true}), true
	}
	if _, ok := c.arg(2); !ok || c.from.anyOf(c.Args[2], func(t types.Type) bool { return t.Kind() == types.KindNull }) {
		return types.Type{}, false
	}
	return ar.Bool(), true
}

func isVersionLiteral(atom types.Type) bool {
	return isTextLiteral(atom) && !strings.HasPrefix(atom.Literal(), token.VersionSeparator) && !strings.Contains(atom.Literal(), nulByte)
}

func (c Call) comparedVersions() (types.Type, bool) {
	manifold := 0
	for i := range c.Args {
		t, ok := c.arg(i)
		if !ok || !c.from.allOf(t, isVersionLiteral) {
			return types.Type{}, false
		}
		if t.NumAtoms() > 1 {
			manifold++
		}
	}
	if len(c.Args) < 2 || manifold > 1 {
		return types.Type{}, false
	}
	mark := len(c.from.typeBuf)
	defer func() { c.from.typeBuf = c.from.typeBuf[:mark] }()
	for x := range c.Args[0].Atoms() {
		for y := range c.Args[1].Atoms() {
			order := compareVersions(x.Literal(), y.Literal())
			if len(c.Args) == 2 {
				c.from.typeBuf = append(c.from.typeBuf, c.Arena.IntLit(int64(order)))
				continue
			}
			for operator := range c.Args[2].Atoms() {
				holds, valid := versionOrdered(order, operator.Literal())
				if !valid {
					return types.Type{}, false
				}
				c.from.typeBuf = append(c.from.typeBuf, c.Arena.BoolLit(holds))
			}
		}
	}
	return c.Arena.Union(c.from.typeBuf[mark:]...), true
}

// comparesCertainVersions tells whether what version_compare() gives rests on nothing that a tag
// says. Its stub leaves the type to its arguments.
func (a *Analyzer) comparesCertainVersions(c callee, args []argument) bool {
	return c.member.Name() == functionVersionCompare && a.builtin(c) && !slices.ContainsFunc(args, func(arg argument) bool { return !arg.certain() })
}
