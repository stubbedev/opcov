package strictjson

import (
	"bytes"
	"math"
	"strconv"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	uint32Cases  = "uint32.cases"
	escapeCases  = "escape.cases"
	takeKey      = "a"
	takeOther    = "b"
	takeValue    = "x"
	takeWhole    = `{"a":"x","b":[1,2]}`
	errDecoded   = "%s: got %d, %v; want %s"
	errEncoded   = "%q: got %s, want %s"
	errTaken     = "taken pieces: got %s, want %s"
	errFieldSpec = "Fields: got %v"
)

func TestUint32MatchesSerde(t *testing.T) {
	for _, c := range casefile.Fixed(t, uint32Cases, 2) {
		var got uint32
		err := Decode([]byte(c[0]), func(d *Decoder) (err error) {
			got, err = d.Uint32()
			return err
		})
		if err != nil {
			if err.Error() != c[1] {
				t.Errorf(errDecoded, c[0], got, err, c[1])
			}
			continue
		}
		if strconv.FormatUint(uint64(got), decimalBase) != c[1] {
			t.Errorf(errDecoded, c[0], got, err, c[1])
		}
	}
}

func TestUsizeRefusesACountNoIntHolds(t *testing.T) {
	for text, want := range map[string]string{
		strconv.Itoa(math.MaxInt): "",
		"9223372036854775808":     "invalid value: integer `9223372036854775808`, expected usize at line 1 column 19",
		"18446744073709551616":    "invalid type: floating point `18446744073709552000.0`, expected usize at line 1 column 20",
	} {
		var got int
		err := Decode([]byte(text), func(d *Decoder) (err error) {
			got, err = d.Usize()
			return err
		})
		if want == "" && (err != nil || strconv.Itoa(got) != text) || want != "" && (err == nil || err.Error() != want) {
			t.Errorf(errDecoded, text, got, err, want)
		}
	}
}

func TestStringsAreEscapedLikeSerde(t *testing.T) {
	for _, c := range casefile.Fixed(t, escapeCases, 2) {
		var e Encoder
		e.String(c[0])
		got, err := e.Bytes()
		if err != nil || string(got) != c[1] {
			t.Errorf(errEncoded, c[0], got, c[1])
		}
	}
}

func TestTakenPiecesFormTheWholeDocument(t *testing.T) {
	var e Encoder
	var whole []byte
	take := func() {
		piece, err := e.Take()
		if err != nil {
			t.Fatal(err)
		}
		whole = append(whole, piece...)
	}
	e.BeginObject()
	e.Key(takeKey)
	take()
	e.String(takeValue)
	e.Key(takeOther)
	take()
	EncodeSlice(&e, []uint64{1, 2}, (*Encoder).Uint)
	e.EndObject()
	take()
	if !bytes.Equal(whole, []byte(takeWhole)) {
		t.Errorf(errTaken, whole, takeWhole)
	}
}

func TestFieldsAreRequired(t *testing.T) {
	fields := Fields(takeKey, takeOther)
	if len(fields) != 2 || fields[0] != (Field{Name: takeKey}) || fields[1] != (Field{Name: takeOther}) {
		t.Errorf(errFieldSpec, fields)
	}
}
