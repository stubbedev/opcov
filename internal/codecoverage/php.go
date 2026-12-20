package codecoverage

import (
	"math"
	"strconv"
	"strings"
)

const (
	stringPrecision   = 14
	exactPowersOfTen  = 22
	decimalBase       = 10
	half              = 0.5
	beyondPrecision   = 1e16
	exponentMarker    = "E"
	exponentPositive  = "+"
	exponentNegative  = "-"
	scientificDigits  = 'e'
	fixedDigits       = 'f'
	decimalSeparator  = "."
	zeroDigit         = "0"
	minusSign         = "-"
	smallestPlainExp  = -4
	fixedFractionSize = 2
	bitSize           = 64
)

type roundingMode uint8

const (
	halfAwayFromZero roundingMode = iota
	towardZero
)

func powerOfTen(power int) float64 {
	if power > exactPowersOfTen {
		return math.Pow(decimalBase, float64(power))
	}
	return math.Pow10(power)
}

func roundHelper(integral, value, exponent float64, mode roundingMode) float64 {
	if mode == towardZero {
		return integral
	}
	edge := math.Abs((integral + math.Copysign(half, integral)) / exponent)
	if math.Abs(value) >= edge {
		return integral + math.Copysign(1, integral)
	}
	return integral
}

func phpRound(value float64, places int, mode roundingMode) float64 {
	if math.IsInf(value, 0) || math.IsNaN(value) || value == 0 {
		return value
	}
	if places == 0 && value == math.Trunc(value) {
		return value
	}
	exponent := powerOfTen(places)
	var integral, next float64
	if value >= 0 {
		integral = math.Floor(value * exponent)
		next = integral + 1
	} else {
		integral = math.Ceil(value * exponent)
		next = integral - 1
	}
	if next/exponent == value {
		integral = next
	}
	if math.Abs(integral) >= beyondPrecision {
		return value
	}
	return roundHelper(integral, value, exponent, mode) / exponent
}

func phpFloatString(value float64) string {
	if value == 0 {
		if math.Signbit(value) {
			return minusSign + zeroDigit
		}
		return zeroDigit
	}
	scientific := strconv.FormatFloat(math.Abs(value), scientificDigits, stringPrecision-1, bitSize)
	mantissa, exponentText, _ := strings.Cut(scientific, string(scientificDigits))
	digits := strings.TrimRight(strings.Replace(mantissa, decimalSeparator, "", 1), zeroDigit)
	exponent, _ := strconv.Atoi(exponentText)
	point := exponent + 1
	var out strings.Builder
	if value < 0 {
		out.WriteString(minusSign)
	}
	switch {
	case point > stringPrecision || exponent < smallestPlainExp:
		out.WriteString(digits[:1] + decimalSeparator)
		if len(digits) == 1 {
			out.WriteString(zeroDigit)
		}
		out.WriteString(digits[1:] + exponentMarker)
		if exponent < 0 {
			out.WriteString(exponentNegative + strconv.Itoa(-exponent))
		} else {
			out.WriteString(exponentPositive + strconv.Itoa(exponent))
		}
	case point <= 0:
		out.WriteString(zeroDigit + decimalSeparator + strings.Repeat(zeroDigit, -point) + digits)
	case point >= len(digits):
		out.WriteString(digits + strings.Repeat(zeroDigit, point-len(digits)))
	default:
		out.WriteString(digits[:point] + decimalSeparator + digits[point:])
	}
	return out.String()
}

func fixed(value float64) string {
	return strconv.FormatFloat(value, fixedDigits, fixedFractionSize, bitSize)
}
