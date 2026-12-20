package cfgtest

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	errRead                = "read %s: %v"
	errParse               = "parse %s: %v"
	errDecodeAnalysis      = "decode analysis %s: %v"
	errDecodeFunctionInput = "decode function input %s: %v"
)

const (
	goldenRelative  = "../../../crates/opcov-core/tests/golden/cfg"
	goldenExtension = ".json"
	ExpectedMember  = "expected"
)

func GoldenDirectory() string {
	_, source, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(source), goldenRelative)
}

func GoldenPath(name string) string {
	return filepath.Join(GoldenDirectory(), name+goldenExtension)
}

func ExpectedAnalysis(tb testing.TB, name string) cfg.Analysis {
	tb.Helper()
	path := GoldenPath(name)
	data, err := fs.ReadFile(os.DirFS(GoldenDirectory()), name+goldenExtension)
	if err != nil {
		tb.Fatalf(errRead, path, err)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		tb.Fatalf(errParse, path, err)
	}
	return DecodeAnalysis(tb, members[ExpectedMember])
}

func DecodeAnalysis(tb testing.TB, data []byte) cfg.Analysis {
	tb.Helper()
	var analysis cfg.Analysis
	err := strictjson.Decode(data, func(d *strictjson.Decoder) (err error) {
		analysis, err = cfg.DecodeAnalysis(d)
		return err
	})
	if err != nil {
		tb.Fatalf(errDecodeAnalysis, data, err)
	}
	return analysis
}

func DecodeFunctionInput(tb testing.TB, data []byte) cfg.FunctionInput {
	tb.Helper()
	var input cfg.FunctionInput
	err := strictjson.Decode(data, func(d *strictjson.Decoder) (err error) {
		input, err = cfg.DecodeFunctionInput(d)
		return err
	})
	if err != nil {
		tb.Fatalf(errDecodeFunctionInput, data, err)
	}
	return input
}
