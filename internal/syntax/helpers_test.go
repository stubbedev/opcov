package syntax_test

import (
	stdjson "encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/strictjson"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	errRead       = "read %s: %v"
	errParse      = "parse %s: %v"
	errKey        = "parse key %s: %v"
	errLookup     = "look up %s: %v"
	errNoSource   = "no source named %s in %v"
	errEncode     = "encode %s: %v"
	errUnmarshal  = "unmarshal %s: %v"
	errGoldenJSON = "%s: functions differ from the golden\n got %s\nwant %s"

	testdata      = "testdata"
	rustFixtures  = "../../crates/opcov-syntax/tests/fixtures"
	engineKeys    = "../../tests/phpt/keys/fixtures"
	phpExtension  = ".php"
	jsonExtension = ".json"
)

var sourceDirectories = []string{testdata, rustFixtures, engineKeys}

func sourcePath(t *testing.T, name string) string {
	t.Helper()
	for _, directory := range sourceDirectories {
		path := filepath.Join(directory, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	t.Fatalf(errNoSource, name, sourceDirectories)
	return ""
}

func readSource(t *testing.T, name string) string {
	t.Helper()
	path := sourcePath(t, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf(errRead, path, err)
	}
	return string(data)
}

func filePath(t *testing.T, name string) cfg.FilePath {
	t.Helper()
	path, err := cfg.FilePathFromBytes(name)
	if err != nil {
		t.Fatalf(errKey, name, err)
	}
	return path
}

func parseSource(t *testing.T, name, src string) *syntax.SourceFile {
	t.Helper()
	file, err := syntax.Parse(filePath(t, name), src)
	if err != nil {
		t.Fatalf(errParse, name, err)
	}
	return file
}

func parseNamed(t *testing.T, name string) *syntax.SourceFile {
	t.Helper()
	return parseSource(t, name, readSource(t, name))
}

func functionKey(t *testing.T, text string) cfg.FunctionKey {
	t.Helper()
	key, err := cfg.ParseFunctionKey(text)
	if err != nil {
		t.Fatalf(errKey, text, err)
	}
	return key
}

func function(t *testing.T, file *syntax.SourceFile, key string) *syntax.FunctionSource {
	t.Helper()
	found, err := file.Function(functionKey(t, key))
	if err != nil {
		t.Fatalf(errLookup, key, err)
	}
	return found
}

func encodeFunctions(t *testing.T, name string, functions []syntax.FunctionSource) any {
	t.Helper()
	var e strictjson.Encoder
	strictjson.EncodeSlice(&e, functions, func(e *strictjson.Encoder, function syntax.FunctionSource) { function.EncodeJSON(e) })
	data, err := e.Bytes()
	if err != nil {
		t.Fatalf(errEncode, name, err)
	}
	return unmarshal(t, name, data)
}

func unmarshal(t *testing.T, name string, data []byte) any {
	t.Helper()
	var value any
	if err := stdjson.Unmarshal(data, &value); err != nil {
		t.Fatalf(errUnmarshal, name, err)
	}
	return value
}

func sameJSON(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

func asError[T error](err error) (T, bool) {
	var target T
	found := errors.As(err, &target)
	return target, found
}

func marshalIndent(value any) string {
	data, _ := stdjson.MarshalIndent(value, "", "  ")
	return string(data)
}
