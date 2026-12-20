package report

import (
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	outcomePrefix = "o"
	loopPrefix    = "l"
	decimalBase   = 10
	u32Bits       = 32
)

type OutcomeID uint32

type LoopID uint32

func (id OutcomeID) String() string {
	return outcomePrefix + strconv.FormatUint(uint64(id), decimalBase)
}

func (id LoopID) String() string {
	return loopPrefix + strconv.FormatUint(uint64(id), decimalBase)
}

func ParseOutcomeID(raw string) (OutcomeID, error) {
	number, err := parseID(raw, outcomePrefix)
	return OutcomeID(number), err
}

func ParseLoopID(raw string) (LoopID, error) {
	number, err := parseID(raw, loopPrefix)
	return LoopID(number), err
}

func parseID(raw, prefix string) (uint32, error) {
	digits, found := strings.CutPrefix(raw, prefix)
	if !found {
		return 0, &InvalidIDError{Value: raw, Prefix: prefix}
	}
	number, canonical := parseCanonicalU32(digits)
	if !canonical {
		return 0, &InvalidIDError{Value: raw, Prefix: prefix}
	}
	return number, nil
}

func parseCanonicalU32(raw string) (uint32, bool) {
	if len(raw) == 0 || (len(raw) > 1 && raw[0] == digitZero) {
		return 0, false
	}
	for index := range len(raw) {
		if raw[index] < digitZero || raw[index] > digitNine {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(raw, decimalBase, u32Bits)
	return uint32(number), err == nil
}

func (id OutcomeID) EncodeJSON(e *strictjson.Encoder) {
	e.String(id.String())
}

func (id LoopID) EncodeJSON(e *strictjson.Encoder) {
	e.String(id.String())
}

func decodeOutcomeID(d *strictjson.Decoder) (OutcomeID, error) {
	return decodeParsed(d, ParseOutcomeID)
}

func decodeLoopID(d *strictjson.Decoder) (LoopID, error) {
	return decodeParsed(d, ParseLoopID)
}

func decodeParsed[T any](d *strictjson.Decoder, parse func(string) (T, error)) (T, error) {
	raw, err := d.String()
	if err != nil {
		var zero T
		return zero, err
	}
	value, err := parse(raw)
	if err != nil {
		return value, d.Custom(err)
	}
	return value, nil
}
