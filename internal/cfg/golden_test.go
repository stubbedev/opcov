package cfg_test

import (
	"bytes"
	stdjson "encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/cfg/cfgtest"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	errList                           = "list %s: %v"
	errRead                           = "read %s: %v"
	errParseAsJson                    = "parse %s as JSON: %v"
	errParse                          = "parse %s: %v"
	errNormalize                      = "normalize %s: %v"
	errEncode                         = "encode %s: %v"
	errExpectedAtLeastFixtures        = "expected at least %d fixtures, found %d"
	errCoversPhpVersionsWant          = "%s: covers PHP versions %v, want each of %v exactly once"
	errNamesNoPhpVersion              = "names no PHP version it was dumped from"
	errSourceIsNotThe                 = "source is not the PHP that was compiled"
	errSnapshotRejected               = "snapshot rejected: %v"
	errEdgeKindsDrifted               = "edge kinds drifted:\n%s"
	errCanonicalShapesClassifyWithout = "canonical shapes classify without diagnostics, got %v"
	errCanonicalShapesNeverFall       = "canonical shapes never fall back to Jump: %s"
	errSerializationDiffersFromThe    = "serialization differs from the golden JSON:\n got %s\nwant %s"
	errTheGoldenDoesNot               = "the golden does not round-trip:\n got %s\nwant %s"
	errRoundTripIsLossy               = "round trip is lossy:\n got %s\nwant %s"
	err2                              = "%s: %v"
	errTwoAnalysesOfThe               = "%s: two analyses of the same input serialize differently"
)

const (
	goldenPattern      = "*.json"
	goldenStruct       = "Golden"
	goldenPHP          = "php"
	goldenSource       = "source"
	goldenInput        = "input"
	phpOpenTag         = "<?php"
	versionSeparator   = "."
	minimumFixtures    = 30
	supportedVersions  = "8.4 8.5 8.6"
	noTerminator       = "<no terminator>"
	missingEdgeFormat  = "  missing %v from a block ending in %s"
	surplusEdgeFormat  = "  unexpected %v from a block ending in %s"
	edgeFormat         = "Edge { from: %s, to: %s, kind: %s }"
	driftLineSeparator = "\n"
)

type golden struct {
	php      []string
	source   string
	input    cfg.FunctionInput
	expected cfg.Analysis
	raw      []byte
}

var goldenSpec = strictjson.Struct{
	Name:        goldenStruct,
	Fields:      []strictjson.Field{{Name: goldenPHP}, {Name: goldenSource}, {Name: goldenInput}, {Name: cfgtest.ExpectedMember}},
	DenyUnknown: true,
}

func fixturePaths(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(cfgtest.GoldenDirectory(), goldenPattern))
	if err != nil {
		t.Fatalf(errList, cfgtest.GoldenDirectory(), err)
	}
	slices.Sort(paths)
	return paths
}

func load(t *testing.T, path string) golden {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf(errRead, path, err)
	}
	var fixture golden
	err = strictjson.Decode(data, func(d *strictjson.Decoder) error {
		return d.Struct(goldenSpec, func(index int) (err error) {
			switch index {
			case 0:
				fixture.php, err = strictjson.Slice(d, (*strictjson.Decoder).String)
			case 1:
				fixture.source, err = d.String()
			case 2:
				fixture.input, err = cfg.DecodeFunctionInput(d)
			default:
				fixture.expected, err = cfg.DecodeAnalysis(d)
			}
			return err
		})
	})
	if err != nil {
		t.Fatalf(errParse, path, err)
	}
	var members map[string]stdjson.RawMessage
	if err := stdjson.Unmarshal(data, &members); err != nil {
		t.Fatalf(errParseAsJson, path, err)
	}
	fixture.raw = canonical(t, members[cfgtest.ExpectedMember])
	return fixture
}

func canonical(t *testing.T, data []byte) []byte {
	t.Helper()
	var value any
	if err := stdjson.Unmarshal(data, &value); err != nil {
		t.Fatalf(errParse, data, err)
	}
	normalized, err := stdjson.Marshal(value)
	if err != nil {
		t.Fatalf(errNormalize, data, err)
	}
	return normalized
}

func fixtureName(path string) string {
	name, _, _ := strings.Cut(filepath.Base(path), versionSeparator)
	return name
}

func minor(version string) string {
	parts := strings.SplitN(version, versionSeparator, 3)
	return strings.Join(parts[:min(len(parts), 2)], versionSeparator)
}

func encode(t *testing.T, analysis *cfg.Analysis) []byte {
	t.Helper()
	var e strictjson.Encoder
	analysis.EncodeJSON(&e)
	data, err := e.Bytes()
	if err != nil {
		t.Fatalf(errEncode, analysis.Function.Key(), err)
	}
	return data
}

func describeEdge(edge cfg.Edge) string {
	return fmt.Sprintf(edgeFormat, edge.From, edge.To, edge.Kind)
}

func terminatorName(function *cfg.Function, edge cfg.Edge) string {
	block, found := function.Block(edge.From)
	if !found {
		return noTerminator
	}
	opcode, found := block.Terminator()
	if !found {
		return noTerminator
	}
	return opcode.String()
}

func edgeDrift(expected, actual *cfg.Function) string {
	var lines []string
	for _, edge := range expected.Edges() {
		if !slices.Contains(actual.Edges(), edge) {
			lines = append(lines, fmt.Sprintf(missingEdgeFormat, describeEdge(edge), terminatorName(expected, edge)))
		}
	}
	for _, edge := range actual.Edges() {
		if !slices.Contains(expected.Edges(), edge) {
			lines = append(lines, fmt.Sprintf(surplusEdgeFormat, describeEdge(edge), terminatorName(actual, edge)))
		}
	}
	return strings.Join(lines, driftLineSeparator)
}

func TestEveryFixtureHasExactlyOneGoldenPerSupportedPHPVersion(t *testing.T) {
	versions := map[string][]string{}
	for _, path := range fixturePaths(t) {
		fixture := load(t, path)
		for _, version := range fixture.php {
			versions[fixtureName(path)] = append(versions[fixtureName(path)], minor(version))
		}
	}
	if len(versions) < minimumFixtures {
		t.Fatalf(errExpectedAtLeastFixtures, minimumFixtures, len(versions))
	}
	supported := strings.Fields(supportedVersions)
	for name, found := range versions {
		slices.Sort(found)
		if !slices.Equal(found, supported) {
			t.Errorf(errCoversPhpVersionsWant, name, found, supported)
		}
	}
}

func TestGoldenSnapshotsClassifyAndRoundTrip(t *testing.T) {
	for _, path := range fixturePaths(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			fixture := load(t, path)
			if len(fixture.php) == 0 {
				t.Fatal(errNamesNoPhpVersion)
			}
			if !strings.HasPrefix(fixture.source, phpOpenTag) {
				t.Fatal(errSourceIsNotThe)
			}
			actual, err := cfg.Analyze(fixture.input)
			if err != nil {
				t.Fatalf(errSnapshotRejected, err)
			}
			if drift := edgeDrift(&fixture.expected.Function, &actual.Function); len(drift) != 0 {
				t.Fatalf(errEdgeKindsDrifted, drift)
			}
			if len(actual.Diagnostics) != 0 {
				t.Errorf(errCanonicalShapesClassifyWithout, actual.Diagnostics)
			}
			for _, edge := range actual.Function.Edges() {
				if edge.Kind == kind.Jump {
					t.Errorf(errCanonicalShapesNeverFall, describeEdge(edge))
				}
			}
			serialized := encode(t, &actual)
			if !bytes.Equal(canonical(t, serialized), fixture.raw) {
				t.Fatalf(errSerializationDiffersFromThe, serialized, fixture.raw)
			}
			if expected := encode(t, &fixture.expected); !bytes.Equal(expected, serialized) {
				t.Fatalf(errTheGoldenDoesNot, expected, fixture.raw)
			}
			reparsed := cfgtest.DecodeAnalysis(t, serialized)
			if again := encode(t, &reparsed); !bytes.Equal(again, serialized) {
				t.Fatalf(errRoundTripIsLossy, again, serialized)
			}
		})
	}
}

func TestSerializationIsDeterministic(t *testing.T) {
	for _, path := range fixturePaths(t) {
		fixture := load(t, path)
		first, err := cfg.Analyze(fixture.input)
		if err != nil {
			t.Fatalf(err2, path, err)
		}
		second, err := cfg.Analyze(fixture.input)
		if err != nil {
			t.Fatalf(err2, path, err)
		}
		if !bytes.Equal(encode(t, &first), encode(t, &second)) {
			t.Errorf(errTwoAnalysesOfThe, path)
		}
	}
}
