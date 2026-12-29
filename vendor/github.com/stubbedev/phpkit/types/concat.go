package types

import (
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	ScalarsLimit = 128
	TextLimit    = 16384
)

const (
	castTrue    = "1"
	minusInf    = string(rune(token.CharMinus)) + token.TextInf
	exponents   = "eE"
	expSigns    = "+-"
	fractionDot = string(rune(token.CharDot))
)

type constantSet struct {
	first string
	rest  []string
	count int
}

func (c *constantSet) add(v string) {
	switch {
	case c.count == 0:
		c.first = v
	case v == c.first || slices.Contains(c.rest, v):
		return
	default:
		c.rest = append(c.rest, v)
	}
	c.count++
}

func (c constantSet) longest() int {
	n := 0
	for v := range c.all() {
		n = max(n, len(v))
	}
	return n
}

func (c constantSet) all() iter.Seq[string] {
	return func(yield func(string) bool) {
		if c.count == 0 || !yield(c.first) {
			return
		}
		for _, v := range c.rest {
			if !yield(v) {
				return
			}
		}
	}
}

type stringSet struct {
	constants      constantSet
	typed          bool
	typedPrefix    string
	flags          StringFlags
	digits         bool
	whitespaceFree bool
}

// Concat gives the type of l . r.
func (a *Arena) Concat(l, r Type) Type {
	left, right := operandStrings(a.constants[0][:0], l), operandStrings(a.constants[1][:0], r)
	a.constants[0], a.constants[1] = left.constants.rest, right.constants.rest
	switch {
	case left.emptyString():
		return a.stringsOf(right)
	case right.emptyString():
		return a.stringsOf(left)
	case !left.typed && !right.typed && left.constants.count*right.constants.count <= ScalarsLimit && left.constants.longest()+right.constants.longest() <= TextLimit:
		mark := len(a.parts)
		defer a.drop(mark)
		for x := range left.constants.all() {
			for y := range right.constants.all() {
				a.parts = append(a.parts, a.StringLit(x, y))
			}
		}
		return a.Union(a.parts[mark:]...)
	}
	if whole, ok := left.single(); ok {
		return a.prefixedString(concatFlags(left, right), whole, right.prefix())
	}
	return a.prefixedString(concatFlags(left, right), left.prefix(), token.TextNone)
}

func operandStrings(buf []string, t Type) stringSet {
	s, ok := stringSetOf(buf, t)
	if ok {
		return s
	}
	if t.Kind() == KindMixed && Truthiness(t) == AlwaysTruthy {
		s.flags = NonFalsy
	}
	return s
}

// ToString gives the type of (string) $value.
func (a *Arena) ToString(t Type) Type {
	if !t.IsNil() && onlyKinds(t, stringKinds) {
		return t
	}
	s, ok := stringSetOf(a.constants[0][:0], t)
	a.constants[0] = s.constants.rest
	if !ok {
		return a.String(0)
	}
	return a.stringsOf(s)
}

func onlyKinds(t Type, ks kindSet) bool {
	for atom := range t.Atoms() {
		if !ks.has(atom.Kind()) {
			return false
		}
	}
	return true
}

func concatFlags(left, right stringSet) StringFlags {
	var f StringFlags
	switch {
	case left.has(NonEmpty) && right.has(NonEmpty), left.has(NonFalsy), right.has(NonFalsy):
		f |= NonFalsy
	case left.has(NonEmpty), right.has(NonEmpty):
		f |= NonEmpty
	}
	for _, both := range [...]StringFlags{Literal, Lowercase, Uppercase} {
		if left.has(both) && right.has(both) {
			f |= both
		}
	}
	if left.numericOrEmpty() && (left.has(NonEmpty) || right.has(NonEmpty)) && !left.canEndInWhitespace() && right.numberSuffix(left.has(DecimalInt)) {
		f |= Numeric
	}
	return f
}

func stringSetOf(buf []string, t Type) (stringSet, bool) {
	unknown := stringSet{typed: true, constants: constantSet{rest: buf}}
	if t.IsNil() {
		return unknown, false
	}
	s := stringSet{constants: unknown.constants}
	for i := range t.NumAtoms() {
		switch atom := t.Atom(i); atom.Kind() {
		case KindStringLit, KindClassStringLit:
			v, _ := atom.StringValue()
			s.constants.add(v)
		case KindIntLit:
			s.constants.add(strconv.FormatInt(atom.IntValue(), decimal))
		case KindFloatLit:
			text, _ := consteval.FloatValue(atom.FloatValue()).StringCast()
			s.constants.add(text)
			if atom.FloatValue() == 0 {
				opposite, _ := consteval.FloatValue(-atom.FloatValue()).StringCast()
				s.constants.add(opposite)
			}
		case KindTrue:
			s.constants.add(castTrue)
		case KindFalse, KindNull:
			s.constants.add(token.TextNone)
		case KindBool:
			s.constants.add(token.TextNone)
			s.constants.add(castTrue)
		case KindInt:
			s.addInts(atom.Range())
		case KindFloat:
			s.constants.add(token.TextInf)
			s.constants.add(minusInf)
			s.constants.add(token.TextNan)
			s.addTyped(Numeric|Uppercase, false, true, token.TextNone)
		case KindString:
			f := atom.StringFlags()
			s.addTyped(f, false, f&DecimalInt != 0, atom.typedPrefix())
		case KindClassString:
			s.addTyped(NonFalsy, false, false, atom.typedPrefix())
		default:
			return unknown, false
		}
	}
	return s, true
}

func (s *stringSet) addInts(r Range) {
	if r.HasMin && r.HasMax && uint64(r.Max-r.Min) <= ScalarsLimit {
		for v := r.Min; ; v++ {
			s.constants.add(strconv.FormatInt(v, decimal))
			if v == r.Max {
				return
			}
		}
	}
	f := DecimalInt
	if r.HasMin && r.Min > 0 || r.HasMax && r.Max < 0 {
		f |= NonFalsy
	}
	s.addTyped(f, r.HasMin && r.Min >= 0, true, token.TextNone)
}

func (s *stringSet) addTyped(f StringFlags, digits, whitespaceFree bool, prefix string) {
	f = normalFlags(f)
	if !s.typed {
		s.typed, s.flags, s.digits, s.whitespaceFree, s.typedPrefix = true, f, digits, whitespaceFree, prefix
		return
	}
	s.flags &= f
	s.digits = s.digits && digits
	s.whitespaceFree = s.whitespaceFree && whitespaceFree
	s.typedPrefix = commonPrefix(s.typedPrefix, prefix)
}

func (a *Arena) stringsOf(s stringSet) Type {
	mark := len(a.parts)
	defer a.drop(mark)
	for c := range s.constants.all() {
		a.parts = append(a.parts, a.StringLit(c))
	}
	if s.typed {
		a.parts = append(a.parts, a.prefixedString(s.flags, s.typedPrefix, token.TextNone))
	}
	return a.Union(a.parts[mark:]...)
}

func (s stringSet) single() (string, bool) {
	if s.typed || s.constants.count != 1 {
		return token.TextNone, false
	}
	return s.constants.first, true
}

func (s stringSet) emptyString() bool {
	text, ok := s.single()
	return ok && text == token.TextNone
}

func (s stringSet) prefix() string {
	common := s.typedPrefix
	if !s.typed && s.constants.count > 0 {
		common = s.constants.first
	}
	for c := range s.constants.all() {
		common = commonPrefix(common, c)
	}
	return common
}

func (s stringSet) has(f StringFlags) bool {
	for c := range s.constants.all() {
		if !hasFlags(c, f) {
			return false
		}
	}
	return !s.typed || s.flags&f == f
}

func (s stringSet) numericOrEmpty() bool {
	for c := range s.constants.all() {
		if c != token.TextNone && !lexer.IsNumeric(c) {
			return false
		}
	}
	return !s.typed || s.flags&Numeric != 0
}

func (s stringSet) canEndInWhitespace() bool {
	for c := range s.constants.all() {
		if c != token.TextNone && lexer.IsNumericSpace(c[len(c)-1]) {
			return true
		}
	}
	return s.typed && !s.whitespaceFree
}

func (s stringSet) numberSuffix(afterInteger bool) bool {
	for c := range s.constants.all() {
		if c != token.TextNone && !numberSuffix(c, afterInteger) {
			return false
		}
	}
	return !s.typed || s.digits
}

func numberSuffix(v string, afterInteger bool) bool {
	rest := strings.TrimLeft(v, DecimalDigits)
	if len(rest) == len(v) {
		return false
	}
	if !afterInteger || rest == token.TextNone {
		return rest == token.TextNone
	}
	if after, ok := strings.CutPrefix(rest, fractionDot); ok {
		rest = strings.TrimLeft(after, DecimalDigits)
	}
	if rest == token.TextNone {
		return true
	}
	if !strings.ContainsRune(exponents, rune(rest[0])) {
		return false
	}
	exponent := strings.TrimLeft(rest[1:], expSigns)
	if len(rest[1:])-len(exponent) > 1 {
		return false
	}
	return exponent != token.TextNone && strings.TrimLeft(exponent, DecimalDigits) == token.TextNone
}
