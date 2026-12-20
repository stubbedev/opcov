package cfg_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/cfg/cfgtest"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	testdataDirectory = "testdata"
	inputsDirectory   = "inputs"
	jsonExtension     = ".json"
	jsonObjectStart   = '{'
	fieldSeparator    = " "
	errReadInput      = "read %s: %v"
	errDecodeOpcode   = "decode opcode %s: %v"
	errAnalyze        = "analyze %s: %v"
	errNotRejected    = "%s: analysis accepted an invalid snapshot"
	errNotSnapshot    = "%s: error %v is not a snapshot error"
	errEncodeValue    = "encode: %v"
	errParseNumber    = "parse number %s: %v"
	errLine           = "line %d is not a line"
	errSpan           = "lines %d-%d are not a span"
)

func inputCase(t *testing.T, name string) cfg.FunctionInput {
	t.Helper()
	path := filepath.Join(testdataDirectory, inputsDirectory, name+jsonExtension)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf(errReadInput, path, err)
	}
	return cfgtest.DecodeFunctionInput(t, data)
}

func analyzeCase(t *testing.T, name string) cfg.Analysis {
	t.Helper()
	analysis, err := cfg.Analyze(inputCase(t, name))
	if err != nil {
		t.Fatalf(errAnalyze, name, err)
	}
	return analysis
}

func rejectCase(t *testing.T, name string) *cfg.SnapshotError {
	t.Helper()
	_, err := cfg.Analyze(inputCase(t, name))
	if err == nil {
		t.Fatalf(errNotRejected, name)
	}
	snapshot, isSnapshot := errors.AsType[*cfg.SnapshotError](err)
	if !isSnapshot {
		t.Fatalf(errNotSnapshot, name, err)
	}
	return snapshot
}

func decode[T any](t *testing.T, data []byte, value func(*strictjson.Decoder) (T, error)) (T, error) {
	t.Helper()
	var decoded T
	err := strictjson.Decode(data, func(d *strictjson.Decoder) (err error) {
		decoded, err = value(d)
		return err
	})
	return decoded, err
}

func encodeWith(t *testing.T, value func(*strictjson.Encoder)) []byte {
	t.Helper()
	var e strictjson.Encoder
	value(&e)
	data, err := e.Bytes()
	if err != nil {
		t.Fatalf(errEncodeValue, err)
	}
	return data
}

func opcodeField(t *testing.T, field string) cfg.Opcode {
	t.Helper()
	data := field
	if field[0] != jsonObjectStart {
		data = strconv.Quote(field)
	}
	opcode, err := decode(t, []byte(data), cfg.DecodeOpcodeJSON)
	if err != nil {
		t.Fatalf(errDecodeOpcode, field, err)
	}
	return opcode
}

func number(t *testing.T, field string) uint32 {
	t.Helper()
	value, err := strconv.ParseUint(field, 0, 32)
	if err != nil {
		t.Fatalf(errParseNumber, field, err)
	}
	return uint32(value)
}

func line(t *testing.T, value uint32) cfg.Line {
	t.Helper()
	found, ok := cfg.NewLine(value)
	if !ok {
		t.Fatalf(errLine, value)
	}
	return found
}

func span(t *testing.T, start, end uint32) cfg.LineSpan {
	t.Helper()
	found, ok := cfg.NewLineSpan(line(t, start), line(t, end))
	if !ok {
		t.Fatalf(errSpan, start, end)
	}
	return found
}

func joinFields(fields ...string) string {
	return strings.Join(fields, fieldSeparator)
}
