package codecoverage

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	numberCases      = "php_numbers.txt"
	numberFields     = 5
	twoPlaces        = 2
	errNumberBits    = "%s: %v"
	errNumberDiffers = "%s (%v): %s = %q, PHP %q"
	roundTwo         = "round(v, 2)"
	towardZeroTwo    = "sprintf('%01.2F', round(v, 2, TowardsZero))"
	asString         = "(string) v"
	roundWhole       = "round(v)"
)

func TestNumbersFormatAsPHPFormatsThem(t *testing.T) {
	for _, fields := range casefile.Read(t, numberCases) {
		if len(fields) != numberFields {
			t.Fatalf(errNumberBits, fields, len(fields))
		}
		raw, err := hex.DecodeString(fields[0])
		if err != nil {
			t.Fatalf(errNumberBits, fields[0], err)
		}
		value := math.Float64frombits(binary.BigEndian.Uint64(raw))
		got := []string{
			phpFloatString(phpRound(value, twoPlaces, halfAwayFromZero)),
			fixed(phpRound(value, twoPlaces, towardZero)),
			phpFloatString(value),
			phpFloatString(phpRound(value, 0, halfAwayFromZero)),
		}
		for index, what := range []string{roundTwo, towardZeroTwo, asString, roundWhole} {
			if got[index] != fields[index+1] {
				t.Errorf(errNumberDiffers, fields[0], value, what, got[index], fields[index+1])
			}
		}
	}
}
