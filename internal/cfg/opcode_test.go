package cfg_test

import (
	"math"
	"slices"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
)

const (
	branchingOpcodeCases = "branching_opcodes.txt"
	versionOpcodeCases   = "version_opcodes.txt"
	knownCountCases      = "known_opcode_counts.txt"
	opcodeJSONCases      = "opcode_json.txt"
	phpVersionCases      = "php_versions.txt"
	unknownOpcodeField   = "unknown"
	php83ModuleAPI       = 20_230_831
	errVersion           = "parse version %s: %v"
	errDecodedOpcode     = "%s opcode %d is %s, want %s"
	errKnownCount        = "%s knows %d opcodes, want %d"
	errOpcodeName        = "no %s opcode is named %s"
	errOpcodeJSON        = "%s serializes as %s, want %s"
	errOpcodeDecode      = "decode of %s: %v"
	errOpcodeDecoded     = "%s deserializes as %s, want %s"
	errVersionOrder      = "versions %v are not in order"
	errVersionNames      = "versions are %q, want %q"
	errVersionJSON       = "%s serializes as %s, want %s"
	errModuleAPI         = "module API %d finds %s (found %t), want %s"
	errOldModuleAPI      = "module API %d of PHP 8.3 finds %s"
	errVersionID         = "version id %d finds %s (found %t), want %s"
)

func versionField(t *testing.T, field string) cfg.PHPVersion {
	t.Helper()
	version, err := cfg.ParsePHPVersion(field)
	if err != nil {
		t.Fatalf(errVersion, field, err)
	}
	return version
}

func rawOpcodes() []uint8 {
	raws := make([]uint8, 0, math.MaxUint8+1)
	for raw := range math.MaxUint8 + 1 {
		raws = append(raws, uint8(raw))
	}
	return raws
}

func TestBranchingOpcodeNumbersAreStableAcrossVersions(t *testing.T) {
	for _, row := range casefile.Fixed(t, branchingOpcodeCases, 2) {
		raw, want := uint8(number(t, row[0])), opcodeField(t, row[1])
		for _, version := range cfg.PHPVersions() {
			if got := cfg.DecodeOpcode(version, raw); got != want {
				t.Errorf(errDecodedOpcode, version, raw, got, want)
			}
		}
	}
}

func TestVersionSpecificOpcodeNumbers(t *testing.T) {
	for _, row := range casefile.Fixed(t, versionOpcodeCases, 3) {
		version, raw := versionField(t, row[0]), uint8(number(t, row[1]))
		want := cfg.OpcodeUnknown(raw)
		if row[2] != unknownOpcodeField {
			want = opcodeField(t, row[2])
		}
		if got := cfg.DecodeOpcode(version, raw); got != want {
			t.Errorf(errDecodedOpcode, version, raw, got, want)
		}
	}
}

func TestEveryVersionKnowsItsOpcodeCount(t *testing.T) {
	for _, row := range casefile.Fixed(t, knownCountCases, 2) {
		version, want := versionField(t, row[0]), casefile.Int(t, row[1])
		known := 0
		for _, raw := range rawOpcodes() {
			if _, unknown := cfg.DecodeOpcode(version, raw).Unknown(); !unknown {
				known++
			}
		}
		if known != want {
			t.Errorf(errKnownCount, version, known, want)
		}
	}
}

func opcodeNamed(t *testing.T, name string) cfg.Opcode {
	t.Helper()
	for _, raw := range rawOpcodes() {
		if opcode := cfg.DecodeOpcode(cfg.NewestPHPVersion, raw); opcode.String() == name {
			return opcode
		}
	}
	t.Fatalf(errOpcodeName, cfg.NewestPHPVersion, name)
	return 0
}

func TestOpcodesSerializeUnderTheirEngineNames(t *testing.T) {
	for _, row := range casefile.Fixed(t, opcodeJSONCases, 2) {
		opcode, want := opcodeNamed(t, row[0]), row[1]
		if got := string(encodeWith(t, opcode.EncodeJSON)); got != want {
			t.Errorf(errOpcodeJSON, opcode, got, want)
		}
		decoded, err := decode(t, []byte(want), cfg.DecodeOpcodeJSON)
		if err != nil {
			t.Errorf(errOpcodeDecode, want, err)
			continue
		}
		if decoded != opcode {
			t.Errorf(errOpcodeDecoded, want, decoded, opcode)
		}
	}
}

func TestEveryOpcodeRoundTripsThroughJSON(t *testing.T) {
	for _, raw := range rawOpcodes() {
		opcode := cfg.DecodeOpcode(cfg.NewestPHPVersion, raw)
		data := encodeWith(t, opcode.EncodeJSON)
		decoded, err := decode(t, data, cfg.DecodeOpcodeJSON)
		if err != nil {
			t.Errorf(errOpcodeDecode, data, err)
			continue
		}
		if decoded != opcode {
			t.Errorf(errOpcodeDecoded, data, decoded, opcode)
		}
	}
}

func TestVersionsAreOrderedAndNamed(t *testing.T) {
	versions := cfg.PHPVersions()
	if !slices.IsSorted(versions) {
		t.Errorf(errVersionOrder, versions)
	}
	rows := casefile.Fixed(t, phpVersionCases, 2)
	names := make([]string, len(versions))
	for index, version := range versions {
		names[index] = version.String()
	}
	var want []string
	for _, row := range rows {
		want = append(want, row[0])
	}
	if !slices.Equal(names, want) {
		t.Errorf(errVersionNames, names, want)
	}
	for _, row := range rows {
		version := versionField(t, row[0])
		if got := string(encodeWith(t, version.EncodeJSON)); got != row[1] {
			t.Errorf(errVersionJSON, version, got, row[1])
		}
	}
}

func TestEveryVersionIsFoundByItsModuleAPIAndNoOther(t *testing.T) {
	for _, version := range cfg.PHPVersions() {
		if found, ok := cfg.PHPVersionFromModuleAPI(version.ModuleAPI()); !ok || found != version {
			t.Errorf(errModuleAPI, version.ModuleAPI(), found, ok, version)
		}
		if found, ok := cfg.PHPVersionFromVersionID(version.VersionID()); !ok || found != version {
			t.Errorf(errVersionID, version.VersionID(), found, ok, version)
		}
	}
	if found, ok := cfg.PHPVersionFromModuleAPI(php83ModuleAPI); ok {
		t.Errorf(errOldModuleAPI, php83ModuleAPI, found)
	}
}
