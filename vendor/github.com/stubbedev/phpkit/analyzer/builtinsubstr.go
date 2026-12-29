package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionSubstr     = "substr"
	functionMbSubstr   = "mb_substr"
	substringOffsetArg = 1
	substringLengthArg = 2
)

func byteSubstring(text string, offset int64, length types.Type) (string, bool) {
	from, to, ok := substringBounds(int64(len(text)), offset, length)
	if !ok {
		return token.TextNone, false
	}
	return text[from:to], true
}

func runeSubstring(text string, offset int64, length types.Type) (string, bool) {
	runes := []rune(text)
	from, to, ok := substringBounds(int64(len(runes)), offset, length)
	if !ok {
		return token.TextNone, true
	}
	return string(runes[from:to]), true
}

func substringBounds(size, offset int64, length types.Type) (from, to int64, ok bool) {
	from, to = offset, size
	if from < 0 {
		from = max(size+from, 0)
	}
	if from > size {
		return 0, 0, false
	}
	switch {
	case length.IsNil():
	case length.IntValue() < 0:
		to = size + length.IntValue()
	default:
		to = from + min(length.IntValue(), size-from)
	}
	return from, to, from <= to
}

func substring(cut func(text string, offset int64, length types.Type) (string, bool)) builtinReturn {
	return func(c Call) (types.Type, bool) {
		text, ok := c.arg(0)
		offset, okOffset := c.arg(substringOffsetArg)
		if !ok || !okOffset {
			return types.Type{}, false
		}
		length, limited := c.arg(substringLengthArg)
		if len(c.Args) > substringLengthArg && !limited {
			return types.Type{}, false
		}
		if offset.Kind() == types.KindIntLit && (!limited || length.Kind() == types.KindIntLit) {
			within := true
			folded, ok := foldLiterals(c.Arena, text, func(literal string) string {
				part, cuts := cut(literal, offset.IntValue(), length)
				within = within && cuts
				return part
			})
			if ok && (within || c.from.cb.Version() >= token.PHP80) {
				return folded, true
			}
		}
		flags, ok := types.StringFlagsOf(text)
		if !ok {
			return types.Type{}, false
		}
		kept := flags & (types.Lowercase | types.Uppercase)
		if flags&(types.NonEmpty|types.NonFalsy|types.Numeric) != 0 && c.keepsText(offset, length) {
			kept |= types.NonEmpty
			if within, known := intBounds(offset); flags&types.NonFalsy != 0 && known && (within.HasMin && within.Min == 0 || within.HasMax && within.Max < -1) && (!limited || !c.from.check.Contains(length, c.Arena.IntLit(1))) {
				kept |= types.NonFalsy
			}
		}
		if kept == 0 {
			return types.Type{}, false
		}
		return c.Arena.String(kept), true
	}
}

func (c Call) keepsText(offset, length types.Type) bool {
	within, ok := intBounds(offset)
	limit, bounded := intBounds(length)
	if ok && within.HasMax && within.Max < 0 {
		return length.IsNil() || length.Kind() == types.KindNull || bounded && limit.HasMin && limit.Min > 0
	}
	return offset.Kind() == types.KindIntLit && offset.IntValue() == 0 && bounded && limit.HasMin && limit.Min > 0
}
