package cli

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	decimal         = 10
	numberBits      = 64
	positiveSign    = "+"
	problemEmpty    = "cannot parse integer from empty string"
	problemDigit    = "invalid digit found in string"
	problemTooLarge = "number too large to fit in target type"
	problemOutside  = "%d is not in 0..=%d"
)

func numberProblem(text string, err error) string {
	switch {
	case text == "":
		return problemEmpty
	case errors.Is(err, strconv.ErrRange):
		return problemTooLarge
	case err != nil:
		return problemDigit
	}
	return ""
}

func parseUint32(text string) (uint64, string) {
	number, err := strconv.ParseInt(text, decimal, numberBits)
	problem := numberProblem(text, err)
	if problem == "" && (number < 0 || number > math.MaxUint32) {
		problem = fmt.Sprintf(problemOutside, number, uint32(math.MaxUint32))
	}
	return uint64(number), problem
}

func parseUint64(text string) (uint64, string) {
	number, err := strconv.ParseUint(strings.TrimPrefix(text, positiveSign), decimal, numberBits)
	return number, numberProblem(text, err)
}
