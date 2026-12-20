package encoding_test

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/encoding"
)

const (
	errEncodeWantItself                  = "Encode(%q) = %q, want itself"
	errDecode                            = "Decode(%q) = %q, %v"
	errDecodeWantNotcanonicalerrorNaming = "Decode(%q) = %v, want a NotCanonicalError naming the input"
	errDecodeWant                        = "Decode(%q) = %q, %v, want %q"
	errDecodeAcceptedWhichIs             = "Decode accepted %q, which is not canonical"
	errDecodeWantAnError                 = "Decode(%q) = %v, want an error naming the input"
	errAndBreakInjectivity               = "%q and %q break injectivity"
	errEncodeWant                        = "Encode(%q) = %q, want %q"
	errBadEscapeIn                       = "bad escape in %q"
)

const (
	selfEncodingCases = "self_encoding.txt"
	escapedCases      = "escaped.txt"
	notCanonicalCases = "not_canonical.txt"
	pieceCases        = "pieces.txt"
	separatorCases    = "separators.txt"
	textAlphabet      = "%0123456789ABCDEFabcdefé/x"
	generatedCases    = 2000
	maxPieces         = 12
	maxTextRunes      = 24
	byteRange         = 256
	seedHigh          = 236
	seedLow           = 0x6f70636f76
	upperHexDigits    = "0123456789ABCDEF"
	hexPairLength     = 2
)

type generator struct {
	random *rand.Rand
	pieces []string
}

func newGenerator(t *testing.T) generator {
	t.Helper()
	return generator{random: rand.New(rand.NewPCG(seedHigh, seedLow)), pieces: casefile.Strings(t, pieceCases)}
}

func (g generator) bytes() string {
	var out strings.Builder
	for range g.random.IntN(maxPieces) {
		if g.random.IntN(2) == 0 {
			out.WriteByte(byte(g.random.IntN(byteRange)))
			continue
		}
		out.WriteString(g.pieces[g.random.IntN(len(g.pieces))])
	}
	return out.String()
}

func (g generator) text() string {
	alphabet := []rune(textAlphabet)
	var out strings.Builder
	for range g.random.IntN(maxTextRunes + 1) {
		out.WriteRune(alphabet[g.random.IntN(len(alphabet))])
	}
	return out.String()
}

func TestValidUTF8WithoutTheEscapeCharacterIsItsOwnEncoding(t *testing.T) {
	for _, text := range casefile.Strings(t, selfEncodingCases) {
		if got := encoding.Encode(text); got != text {
			t.Errorf(errEncodeWantItself, text, got)
		}
		if got, err := encoding.Decode(text); err != nil || got != text {
			t.Errorf(errDecode, text, got, err)
		}
	}
}

func TestInvalidBytesAndTheEscapeCharacterAreEscaped(t *testing.T) {
	for _, row := range casefile.Fixed(t, escapedCases, 2) {
		raw, text := row[0], row[1]
		if got := encoding.Encode(raw); got != text {
			t.Errorf(errEncodeWant, raw, got, text)
		}
		if got, err := encoding.Decode(text); err != nil || got != raw {
			t.Errorf(errDecodeWant, text, got, err, raw)
		}
	}
}

func TestNonCanonicalEscapesAreRejected(t *testing.T) {
	for _, text := range casefile.Strings(t, notCanonicalCases) {
		_, err := encoding.Decode(text)
		var notCanonical *encoding.NotCanonicalError
		if !errors.As(err, &notCanonical) || notCanonical.Text != text {
			t.Errorf(errDecodeWantNotcanonicalerrorNaming, text, err)
		}
	}
}

func TestDecodingInvertsEncoding(t *testing.T) {
	g := newGenerator(t)
	for range generatedCases {
		raw := g.bytes()
		text := encoding.Encode(raw)
		if got, err := encoding.Decode(text); err != nil || got != raw {
			t.Fatalf(errDecodeWant, text, got, err, raw)
		}
	}
}

func TestDecodingAcceptsExactlyTheEncodings(t *testing.T) {
	g := newGenerator(t)
	for range generatedCases {
		text := g.text()
		raw, err := encoding.Decode(text)
		var notCanonical *encoding.NotCanonicalError
		switch {
		case err == nil && encoding.Encode(raw) != text:
			t.Fatalf(errDecodeAcceptedWhichIs, text)
		case err != nil && (!errors.As(err, &notCanonical) || notCanonical.Text != text):
			t.Fatalf(errDecodeWantAnError, text, err)
		}
	}
}

func TestDistinctBytesHaveDistinctEncodings(t *testing.T) {
	g := newGenerator(t)
	for range generatedCases {
		left, right := g.bytes(), g.bytes()
		if (encoding.Encode(left) == encoding.Encode(right)) != (left == right) {
			t.Fatalf(errAndBreakInjectivity, left, right)
		}
	}
}

func TestASCIISeparatorsSurviveEncodingInPlace(t *testing.T) {
	g := newGenerator(t)
	separators := casefile.Strings(t, separatorCases)
	for range generatedCases {
		left, right := g.bytes(), g.bytes()
		separator := separators[g.random.IntN(len(separators))]
		want := encoding.Encode(left) + separator + encoding.Encode(right)
		if got := encoding.Encode(left + separator + right); got != want {
			t.Fatalf(errEncodeWant, left+separator+right, got, want)
		}
	}
}

func TestEncodingsEscapeOnlyWithUppercaseHexPairs(t *testing.T) {
	g := newGenerator(t)
	for range generatedCases {
		text := encoding.Encode(g.bytes())
		for rest := text; ; {
			_, escape, found := strings.Cut(rest, string(encoding.Escape))
			if !found {
				break
			}
			if len(escape) < hexPairLength || len(strings.Trim(escape[:hexPairLength], upperHexDigits)) != 0 {
				t.Fatalf(errBadEscapeIn, text)
			}
			rest = escape[hexPairLength:]
		}
	}
}
