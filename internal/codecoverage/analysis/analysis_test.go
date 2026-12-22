package analysis_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
)

const (
	sourcePattern        = "*.php"
	expectedSuffix       = ".json"
	testdataDir          = "testdata"
	invalidDir           = "invalid"
	release12Dir         = "release12"
	minimumSources       = 20
	errList              = "list %s: %v"
	errRead              = "read %s: %v"
	errDecode            = "decode %s: %v"
	errFewSources        = "expected at least %d sources in %s, found %d"
	errModes             = "%s covers modes %v, want %v"
	errAnalyse           = "analyse: %v"
	errResult            = "result differs from php-code-coverage:\n got %+v\nwant %+v"
	errAccepted          = "accepted a source php-parser rejects: %+v"
	errIgnoredLines      = "ignored lines %v, want %v"
	honourMode           = "honour"
	ignoreDeprecatedMode = "ignoreDeprecated"
	disregardMode        = "disregard"
)

const version = token.PHP85

var modes = map[string]analysis.Options{
	honourMode:           {Annotations: analysis.HonourAnnotations, Deprecated: analysis.KeepDeprecated},
	ignoreDeprecatedMode: {Annotations: analysis.HonourAnnotations, Deprecated: analysis.IgnoreDeprecated},
	disregardMode:        {Annotations: analysis.DisregardAnnotations, Deprecated: analysis.KeepDeprecated},
}

func sources(t *testing.T, dir string) []string {
	t.Helper()
	pattern := filepath.Join(dir, sourcePattern)
	paths, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf(errList, pattern, err)
	}
	return paths
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf(errRead, path, err)
	}
	return data
}

func expected[T any](t *testing.T, path string) map[string]T {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(read(t, path)))
	decoder.DisallowUnknownFields()
	var want map[string]T
	if err := decoder.Decode(&want); err != nil {
		t.Fatalf(errDecode, path, err)
	}
	if len(want) != len(modes) {
		t.Fatalf(errModes, path, want, modes)
	}
	return want
}

func TestAnalyseMatchesPHPCodeCoverage(t *testing.T) {
	paths := sources(t, testdataDir)
	if len(paths) < minimumSources {
		t.Fatalf(errFewSources, minimumSources, testdataDir, len(paths))
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			source := string(read(t, path))
			want := expected[analysis.Result](t, strings.TrimSuffix(path, filepath.Ext(path))+expectedSuffix)
			for mode, options := range modes {
				t.Run(mode, func(t *testing.T) {
					got, err := analysis.Analyse(source, version, options)
					if err != nil {
						t.Fatalf(errAnalyse, err)
					}
					if !reflect.DeepEqual(got, want[mode]) {
						t.Errorf(errResult, got, want[mode])
					}
				})
			}
		})
	}
}

func TestAnalyseMatchesTheLinesOfPHPCodeCoverage12(t *testing.T) {
	type lines struct {
		ExecutableLines []analysis.ExecutableLine
		Ignored         []int
	}
	for _, path := range sources(t, testdataDir) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			source := string(read(t, path))
			want := expected[lines](t, filepath.Join(testdataDir, release12Dir, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+expectedSuffix))
			for mode, options := range modes {
				t.Run(mode, func(t *testing.T) {
					options.Release = analysis.Release12
					result, err := analysis.Analyse(source, version, options)
					if err != nil {
						t.Fatalf(errAnalyse, err)
					}
					if got := (lines{ExecutableLines: result.ExecutableLines, Ignored: result.Ignored}); !reflect.DeepEqual(got, want[mode]) {
						t.Errorf(errResult, got, want[mode])
					}
				})
			}
		})
	}
}

func TestAnalyseRejectsWhatPHPParserRejects(t *testing.T) {
	dir := filepath.Join(testdataDir, invalidDir)
	for _, path := range sources(t, dir) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if got, err := analysis.Analyse(string(read(t, path)), version, modes[honourMode]); err == nil {
				t.Errorf(errAccepted, got)
			}
		})
	}
}

func TestIgnoredByAnnotationsLeavesOutTheLinesIgnoredWithoutAnnotations(t *testing.T) {
	for _, each := range []struct {
		name   string
		source string
		want   []int
	}{
		{"declarations", "<?php\ninterface I\n{\n}\n#[Attribute]\nclass C\n{\n    public function f()\n    {\n        return 1;\n    }\n}\n", nil},
		{"docblock", "<?php\nclass C\n{\n    /** @codeCoverageIgnore */\n    public function f()\n    {\n        return 1;\n    }\n}\n", []int{5, 6, 7, 8}},
		{"markers", "<?php\n$a = 1; // @codeCoverageIgnore\n// @codeCoverageIgnoreStart\n$b = 2;\n// @codeCoverageIgnoreEnd\n$c = 3;\n", []int{2, 3, 4, 5}},
		{"attribute", "<?php\nuse PHPUnit\\Framework\\Attributes\\CodeCoverageIgnore;\n#[CodeCoverageIgnore]\nfunction f()\n{\n    return 1;\n}\n", []int{3, 4, 5, 6, 7}},
	} {
		t.Run(each.name, func(t *testing.T) {
			got, err := analysis.IgnoredByAnnotations(each.source, version)
			if err != nil {
				t.Fatalf(errAnalyse, err)
			}
			if !slices.Equal(got, each.want) {
				t.Errorf(errIgnoredLines, got, each.want)
			}
		})
	}
}

func TestIgnoredByAnnotationsAreWhatHonouringAnnotationsAddsToTheIgnoredLines(t *testing.T) {
	for _, path := range sources(t, testdataDir) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			want := expected[analysis.Result](t, strings.TrimSuffix(path, filepath.Ext(path))+expectedSuffix)
			got, err := analysis.IgnoredByAnnotations(string(read(t, path)), version)
			if err != nil {
				t.Fatalf(errAnalyse, err)
			}
			union := slices.Compact(slices.Sorted(slices.Values(slices.Concat(want[disregardMode].Ignored, got))))
			if !slices.Equal(union, want[honourMode].Ignored) {
				t.Errorf(errIgnoredLines, union, want[honourMode].Ignored)
			}
		})
	}
}
