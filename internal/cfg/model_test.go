package cfg_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
)

const (
	edgeCases            = "edges.txt"
	diagnosticCases      = "diagnostics.txt"
	loopCases            = "loops.txt"
	blockRangeCases      = "block_ranges.txt"
	rejectionCases       = "rejections.txt"
	mutationCases        = "function_mutations.txt"
	edgeKindCases        = "edge_kinds.txt"
	zendFlagCases        = "zend_flags.txt"
	sliceAll             = "all"
	slicePrefix          = "prefix"
	sliceRest            = "rest"
	noEdgeKind           = "none"
	flagsOfBlock         = "block"
	unreachableCase      = "unreachable_block"
	unreachableBlock     = 1
	snapshotCase         = "no_blocks"
	snapshotKey          = `App\f`
	snapshotMessage      = `cannot build the CFG snapshot of App\f: the function has no basic blocks`
	validFunctionCase    = "if_without_else"
	pathSeparator        = "."
	maxTestedArm         = 8
	edgeFields           = 3
	edgeRowFormat        = "%d %d %s"
	unknownOpcodeFormat  = "UnknownOpcode %s %s %d"
	successorCountFormat = "UnexpectedSuccessorCount %s %s %d"
	unstructuredFormat   = "UnstructuredLoop %s"
	armChainFormat       = "UnrecognizedArmChain %s"
	loopFormat           = "%d %s"
	bodyFormat           = " %d"
	rangeFormat          = "%d %d %d %d"
	errEdges             = "%s: edges %s\n got %q\nwant %q"
	errEdgeCount         = "%s: %d edges, want %d"
	errSliceMode         = "%s: unknown slice mode %s"
	errDiagnostics       = "%s: diagnostics\n got %q\nwant %q"
	errLoops             = "%s: loops\n got %q\nwant %q"
	errRange             = "%s BB%s: ranges %s, want %s"
	errMissingBlock      = "%s: block BB%s is missing"
	errRejection         = "%s: rejected with %q, want %q"
	errUnreachableEdges  = "no edge leaves unreachable code: %v"
	errReachable         = "the unreachable block is not kept as unreachable"
	errSnapshotKey       = "error key %s, want %s"
	errSnapshotMessage   = "error %q, want %q"
	errValidRejected     = "the serialized form is rejected: %v"
	errMutationAccepted  = "%s: the mutated snapshot is accepted"
	errMutationMessage   = "%s: error %q does not mention %q"
	errMutationJSON      = "%s: %v"
	errMutationPath      = "%s: path %s does not exist"
	errEdgeKind          = "%s via %s: kind %s, want %s"
	errNoEdgeKind        = "%s via %s: kind %s, want none"
	errSuccessor         = "unknown successor %s"
	errFlags             = "%s flags of %#x: %q, want %q"
)

func edgeRows(analysis *cfg.Analysis) []string {
	edges := analysis.Function.Edges()
	rows := make([]string, len(edges))
	for index, edge := range edges {
		rows[index] = fmt.Sprintf(edgeRowFormat, edge.From, edge.To, edge.Kind)
	}
	return rows
}

func TestEdgesAreClassified(t *testing.T) {
	for _, row := range casefile.Read(t, edgeCases) {
		name, start, mode, fields := row[0], casefile.Int(t, row[1]), row[2], row[3:]
		var want []string
		for index := 0; index+edgeFields <= len(fields); index += edgeFields {
			want = append(want, joinFields(fields[index:index+edgeFields]...))
		}
		analysis := analyzeCase(t, name)
		got := edgeRows(&analysis)
		switch mode {
		case sliceAll, sliceRest:
			if len(got) != start+len(want) {
				t.Errorf(errEdgeCount, name, len(got), start+len(want))
				continue
			}
		case slicePrefix:
			if len(got) < start+len(want) {
				t.Errorf(errEdgeCount, name, len(got), start+len(want))
				continue
			}
		default:
			t.Fatalf(errSliceMode, name, mode)
		}
		if found := got[start : start+len(want)]; !slices.Equal(found, want) {
			t.Errorf(errEdges, name, mode, found, want)
		}
	}
}

func describeDiagnostic(diagnostic cfg.Diagnostic) string {
	switch found := diagnostic.(type) {
	case cfg.UnknownOpcode:
		return fmt.Sprintf(unknownOpcodeFormat, found.Block, found.Op, found.Raw)
	case cfg.UnexpectedSuccessorCount:
		return fmt.Sprintf(successorCountFormat, found.Block, found.Opcode, found.Count)
	case cfg.UnstructuredLoop:
		return fmt.Sprintf(unstructuredFormat, found.Header)
	case cfg.UnrecognizedArmChain:
		return fmt.Sprintf(armChainFormat, found.Block)
	}
	panic(diagnostic)
}

func TestDiagnosticsAreReported(t *testing.T) {
	for _, row := range casefile.Read(t, diagnosticCases) {
		name, want := row[0], row[1:]
		analysis := analyzeCase(t, name)
		got := make([]string, len(analysis.Diagnostics))
		for index, diagnostic := range analysis.Diagnostics {
			got[index] = describeDiagnostic(diagnostic)
		}
		if !slices.Equal(got, want) {
			t.Errorf(errDiagnostics, name, got, want)
		}
	}
}

func TestLoopsAreFoundAndShaped(t *testing.T) {
	for _, row := range casefile.Read(t, loopCases) {
		name, want := row[0], row[1:]
		analysis := analyzeCase(t, name)
		loops := analysis.Function.Loops()
		got := make([]string, len(loops))
		for index := range loops {
			found := &loops[index]
			var text strings.Builder
			fmt.Fprintf(&text, loopFormat, found.Header(), found.Kind())
			for _, block := range found.BodyBlocks() {
				fmt.Fprintf(&text, bodyFormat, block)
			}
			got[index] = text.String()
		}
		if !slices.Equal(got, want) {
			t.Errorf(errLoops, name, got, want)
		}
	}
}

func TestBlocksTileTheOpcodesAndTakeTheirLineRange(t *testing.T) {
	for _, row := range casefile.Fixed(t, blockRangeCases, 6) {
		name := row[0]
		analysis := analyzeCase(t, name)
		block, found := analysis.Function.Block(cfg.BlockID(number(t, row[1])))
		if !found {
			t.Fatalf(errMissingBlock, name, row[1])
		}
		got := fmt.Sprintf(rangeFormat, block.OpStart(), block.OpEnd(), block.LineStart().Get(), block.LineEnd().Get())
		if want := joinFields(row[2:]...); got != want {
			t.Errorf(errRange, name, row[1], got, want)
		}
	}
}

func TestUnreachableBlocksHaveNoEdges(t *testing.T) {
	analysis := analyzeCase(t, unreachableCase)
	if edges := analysis.Function.Edges(); len(edges) != 0 {
		t.Errorf(errUnreachableEdges, edges)
	}
	if block, found := analysis.Function.Block(unreachableBlock); !found || block.IsReachable() {
		t.Error(errReachable)
	}
}

func TestMalformedInputsAreRejectedPrecisely(t *testing.T) {
	for _, row := range casefile.Fixed(t, rejectionCases, 2) {
		name, want := row[0], row[1]
		if got := rejectCase(t, name).Err.Error(); got != want {
			t.Errorf(errRejection, name, got, want)
		}
	}
}

func TestSnapshotErrorsNameTheFunction(t *testing.T) {
	err := rejectCase(t, snapshotCase)
	if got := err.Key.String(); got != snapshotKey {
		t.Errorf(errSnapshotKey, got, snapshotKey)
	}
	if got := err.Error(); got != snapshotMessage {
		t.Errorf(errSnapshotMessage, got, snapshotMessage)
	}
}

func setPath(document any, path string, value any) bool {
	segments := strings.Split(path, pathSeparator)
	for _, segment := range segments[:len(segments)-1] {
		switch node := document.(type) {
		case map[string]any:
			document = node[segment]
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index >= len(node) {
				return false
			}
			document = node[index]
		default:
			return false
		}
	}
	last := segments[len(segments)-1]
	switch node := document.(type) {
	case map[string]any:
		node[last] = value
		return true
	case []any:
		index, err := strconv.Atoi(last)
		if err != nil || index >= len(node) {
			return false
		}
		node[index] = value
		return true
	}
	return false
}

func TestDeserializedSnapshotsAreValidated(t *testing.T) {
	analysis := analyzeCase(t, validFunctionCase)
	valid := encodeWith(t, analysis.Function.EncodeJSON)
	if _, err := decode(t, valid, cfg.DecodeFunction); err != nil {
		t.Fatalf(errValidRejected, err)
	}
	for _, row := range casefile.Read(t, mutationCases) {
		name, want, assignments := row[0], row[1], row[2:]
		var document any
		if err := json.Unmarshal(valid, &document); err != nil {
			t.Fatalf(errMutationJSON, name, err)
		}
		for index := 0; index+1 < len(assignments); index += 2 {
			var value any
			if err := json.Unmarshal([]byte(assignments[index+1]), &value); err != nil {
				t.Fatalf(errMutationJSON, name, err)
			}
			if !setPath(document, assignments[index], value) {
				t.Fatalf(errMutationPath, name, assignments[index])
			}
		}
		mutated, err := json.Marshal(document)
		if err != nil {
			t.Fatalf(errMutationJSON, name, err)
		}
		_, err = decode(t, mutated, cfg.DecodeFunction)
		if err == nil {
			t.Errorf(errMutationAccepted, name)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf(errMutationMessage, name, err, want)
		}
	}
}

func successorField(t *testing.T, field string) cfg.Successor {
	t.Helper()
	candidates := []cfg.Successor{cfg.SuccessorTarget, cfg.SuccessorFallthrough, cfg.SuccessorDefault}
	for arm := range uint32(maxTestedArm) {
		candidates = append(candidates, cfg.SuccessorArm(arm))
	}
	for _, candidate := range candidates {
		if candidate.String() == field {
			return candidate
		}
	}
	t.Fatalf(errSuccessor, field)
	return 0
}

func TestOpcodeSuccessorsMapToOutcomeKinds(t *testing.T) {
	for _, row := range casefile.Fixed(t, edgeKindCases, 3) {
		opcode, successor, want := opcodeField(t, row[0]), successorField(t, row[1]), row[2]
		got, found := cfg.OpcodeEdgeKind(opcode, successor)
		switch {
		case want == noEdgeKind && found:
			t.Errorf(errNoEdgeKind, opcode, successor, got)
		case want != noEdgeKind && (!found || got.String() != want):
			t.Errorf(errEdgeKind, opcode, successor, got, want)
		}
	}
}

func flagNames[F fmt.Stringer](flags []F) string {
	names := make([]string, len(flags))
	for index, flag := range flags {
		names[index] = flag.String()
	}
	return joinFields(names...)
}

func TestEngineFlagBitsMapToTypedFlags(t *testing.T) {
	for _, row := range casefile.Fixed(t, zendFlagCases, 3) {
		owner, raw, want := row[0], number(t, row[1]), row[2]
		got := flagNames(cfg.FunctionFlagsFromZend(raw).Flags())
		if owner == flagsOfBlock {
			got = flagNames(cfg.BlockFlagsFromZend(raw).Flags())
		}
		if got != want {
			t.Errorf(errFlags, owner, raw, got, want)
		}
	}
}
