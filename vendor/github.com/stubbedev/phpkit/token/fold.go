package token

import (
	"cmp"
	"strings"
)

func IsDigit(c byte) bool { return c >= CharDigitZero && c <= CharDigitNine }

// AppendLowerASCII is ToLowerASCII into a buffer, which it gives back.
func AppendLowerASCII[S ~string | ~[]byte](dst []byte, s S) []byte {
	start := len(dst)
	dst = append(dst, s...)
	for i, c := range dst[start:] {
		dst[start+i] = LowerASCII(c)
	}
	return dst
}

// ToLowerASCII leaves every byte above 127 as it is, as PHP does for names. It allocates
// only when something changes.
func ToLowerASCII(s string) string { return mapASCII(s, IsUpperASCII, LowerASCII) }

func ToUpperASCII(s string) string { return mapASCII(s, IsLowerASCII, UpperASCII) }

func mapASCII(s string, changes func(byte) bool, to func(byte) byte) string {
	for first := range len(s) {
		if !changes(s[first]) {
			continue
		}
		var b strings.Builder
		b.Grow(len(s))
		b.WriteString(s[:first])
		for i := first; i < len(s); i++ {
			b.WriteByte(to(s[i]))
		}
		return b.String()
	}
	return s
}

// CompareFoldASCII orders as strings.Compare does after ToLowerASCII, without allocating.
func CompareFoldASCII[A, B ~string | ~[]byte](a A, b B) int {
	for i := range min(len(a), len(b)) {
		if x, y := LowerASCII(a[i]), LowerASCII(b[i]); x != y {
			return cmp.Compare(x, y)
		}
	}
	return cmp.Compare(len(a), len(b))
}

func HasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && EqualFoldASCII(s[:len(prefix)], prefix)
}

func EqualFoldASCII[A, B ~string | ~[]byte](a A, b B) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if LowerASCII(a[i]) != LowerASCII(b[i]) {
			return false
		}
	}
	return true
}
