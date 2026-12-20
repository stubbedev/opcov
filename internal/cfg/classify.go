package cfg

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

type Successor uint64

const (
	successorShift = 32
	successorMask  = 1<<successorShift - 1
)

const (
	roleTarget Successor = iota
	roleFallthrough
	roleArm
	roleDefault
)

const (
	SuccessorTarget      = roleTarget << successorShift
	SuccessorFallthrough = roleFallthrough << successorShift
	SuccessorDefault     = roleDefault << successorShift
	successorNameList    = "Target Fallthrough Arm Default"
)

var successorNames = strings.Fields(successorNameList)

func SuccessorArm(arm uint32) Successor {
	return roleArm<<successorShift | Successor(arm)
}

func (s Successor) role() Successor {
	return s >> successorShift
}

func (s Successor) Arm() (uint32, bool) {
	return uint32(s & successorMask), s.role() == roleArm
}

func (s Successor) String() string {
	name := successorNames[s.role()]
	if arm, isArm := s.Arm(); isArm {
		return name + argumentOpen + strconv.FormatUint(uint64(arm), decimalBase) + argumentClose
	}
	return name
}

type Diagnostic interface {
	encodeJSON(e *strictjson.Encoder)
}

type UnknownOpcode struct {
	Block BlockID
	Op    OpIndex
	Raw   uint8
}

type UnexpectedSuccessorCount struct {
	Block  BlockID
	Opcode Opcode
	Count  int
}

type UnstructuredLoop struct {
	Header BlockID
}

type UnrecognizedArmChain struct {
	Block BlockID
}

func isExit(opcode Opcode) bool {
	switch opcode {
	case OpcodeReturn, OpcodeReturnByRef, OpcodeGeneratorReturn, OpcodeThrow, OpcodeMatchError, OpcodeVerifyNeverType, OpcodeFastRet:
		return true
	}
	return false
}

func isTwoWay(opcode Opcode) bool {
	switch opcode {
	case OpcodeJmpz, OpcodeJmpnz, OpcodeJmpzEx, OpcodeJmpnzEx, OpcodeJmpSet, OpcodeCoalesce, OpcodeAssertCheck,
		OpcodeJmpNull, OpcodeBindInitStaticOrJmp, OpcodeJmpFrameless, OpcodeFeResetR, OpcodeFeResetRw,
		OpcodeFeFetchR, OpcodeFeFetchRw, OpcodeFastCall:
		return true
	}
	return false
}

func controlsFlow(opcode Opcode) bool {
	switch opcode {
	case OpcodeJmp, OpcodeCatch, OpcodeSwitchLong, OpcodeSwitchString, OpcodeMatch:
		return true
	}
	return isExit(opcode) || isTwoWay(opcode)
}

type branchKinds struct {
	target          kind.EdgeKind
	fallthroughKind kind.EdgeKind
}

var twoWayKinds = map[Opcode]branchKinds{
	OpcodeJmpz:                {target: kind.IfFalse, fallthroughKind: kind.IfTrue},
	OpcodeJmpnz:               {target: kind.IfTrue, fallthroughKind: kind.IfFalse},
	OpcodeJmpzEx:              {target: kind.ShortCircuit, fallthroughKind: kind.Evaluate},
	OpcodeJmpnzEx:             {target: kind.ShortCircuit, fallthroughKind: kind.Evaluate},
	OpcodeCoalesce:            {target: kind.CoalesceValue, fallthroughKind: kind.CoalesceFallback},
	OpcodeJmpSet:              {target: kind.TernaryValue, fallthroughKind: kind.TernaryFallback},
	OpcodeJmpNull:             {target: kind.NullsafeNull, fallthroughKind: kind.NullsafeValue},
	OpcodeFeResetR:            {target: kind.LoopSkip, fallthroughKind: kind.LoopEnter},
	OpcodeFeResetRw:           {target: kind.LoopSkip, fallthroughKind: kind.LoopEnter},
	OpcodeFeFetchR:            {target: kind.LoopExit, fallthroughKind: kind.LoopBack},
	OpcodeFeFetchRw:           {target: kind.LoopExit, fallthroughKind: kind.LoopBack},
	OpcodeCatch:               {target: kind.Flow, fallthroughKind: kind.Catch},
	OpcodeFastCall:            {target: kind.Finally, fallthroughKind: kind.Flow},
	OpcodeAssertCheck:         {target: kind.Engine, fallthroughKind: kind.Engine},
	OpcodeBindInitStaticOrJmp: {target: kind.Engine, fallthroughKind: kind.Engine},
	OpcodeJmpFrameless:        {target: kind.Engine, fallthroughKind: kind.Engine},
}

func OpcodeEdgeKind(opcode Opcode, successor Successor) (kind.EdgeKind, bool) {
	if branches, twoWay := twoWayKinds[opcode]; twoWay {
		switch successor {
		case SuccessorTarget:
			return branches.target, true
		case SuccessorFallthrough:
			return branches.fallthroughKind, true
		}
		return 0, false
	}
	arm, isArm := successor.Arm()
	switch opcode {
	case OpcodeMatch:
		if isArm {
			return kind.MatchArm(arm), true
		}
		return kind.MatchNoArm, successor == SuccessorDefault
	case OpcodeSwitchLong, OpcodeSwitchString:
		switch {
		case isArm:
			return kind.SwitchCase(arm), true
		case successor == SuccessorDefault:
			return kind.SwitchDefault, true
		}
		return kind.Engine, successor == SuccessorFallthrough
	case OpcodeJmp:
		return kind.Flow, successor == SuccessorTarget
	}
	return kind.Flow, successor == SuccessorFallthrough && !controlsFlow(opcode)
}

type node struct {
	block      *Block
	successors []BlockID
}

type classified struct {
	edges       []Edge
	loops       []Loop
	diagnostics []Diagnostic
}

type chainRole struct {
	kind        kind.EdgeKind
	defaultJump bool
	recognized  bool
}

type (
	loopTests  map[BlockID][]BlockID
	chainRoles map[BlockID]chainRole
)

func nodeOf(nodes []node, id BlockID) (*node, bool) {
	if uint64(id) >= uint64(len(nodes)) {
		return nil, false
	}
	return &nodes[id], true
}

func terminatorOf(nodes []node, id BlockID) (Opcode, bool) {
	found, exists := nodeOf(nodes, id)
	if !exists {
		return 0, false
	}
	return found.block.Terminator()
}

func terminatesWith(nodes []node, id BlockID, opcode Opcode) bool {
	terminator, found := terminatorOf(nodes, id)
	return found && terminator == opcode
}

func checkSuccessors(nodes []node) CfgError {
	for _, current := range nodes {
		for _, to := range current.successors {
			if _, exists := nodeOf(nodes, to); !exists {
				return EdgeEndpointMissingError{From: current.block.id, To: to}
			}
		}
	}
	return nil
}

func unknownOpcodes(nodes []node) []Diagnostic {
	var diagnostics []Diagnostic
	for _, current := range nodes {
		for offset, op := range current.block.ops {
			if raw, unknown := op.Opcode.Unknown(); unknown {
				diagnostics = append(diagnostics, UnknownOpcode{Block: current.block.id, Op: current.block.opStart + OpIndex(offset), Raw: raw})
			}
		}
	}
	return diagnostics
}

func loopShape(nodes []node, header BlockID, members []BlockID) (LoopShape, BlockID, bool) {
	terminator, found := terminatorOf(nodes, header)
	if found && (terminator == OpcodeFeFetchR || terminator == OpcodeFeFetchRw) {
		return Foreach, 0, false
	}
	test, exists := nodeOf(nodes, members[len(members)-1])
	if !exists || !test.block.endsWith(OpcodeJmpz, OpcodeJmpnz) || len(test.successors) != 2 {
		return Unstructured, 0, false
	}
	var inside []BlockID
	for _, to := range test.successors {
		if _, member := slices.BinarySearch(members, to); member {
			inside = append(inside, to)
		}
	}
	if len(inside) != 1 {
		return Unstructured, 0, false
	}
	if inside[0] == header {
		return PostTest, test.block.id, true
	}
	return PreTest, test.block.id, true
}

func classifyLoops(nodes []node, natural []naturalLoop, diagnostics *[]Diagnostic) ([]Loop, loopTests, CfgError) {
	loops := make([]Loop, 0, len(natural))
	tests := loopTests{}
	for _, found := range natural {
		members := append([]BlockID{found.header}, found.body...)
		slices.Sort(members)
		members = slices.Compact(members)
		shape, test, tested := loopShape(nodes, found.header, members)
		if shape == Unstructured {
			*diagnostics = append(*diagnostics, UnstructuredLoop{Header: found.header})
		}
		classifiedLoop, err := newLoop(found.header, found.body, shape)
		if err != nil {
			return nil, nil, err
		}
		loops = append(loops, classifiedLoop)
		if tested {
			tests[test] = members
		}
	}
	return loops, tests, nil
}

func forwardJmpnzTarget(candidate *node, tests loopTests) (BlockID, bool) {
	id := candidate.block.id
	if _, isTest := tests[id]; !candidate.block.IsReachable() || isTest {
		return 0, false
	}
	if !candidate.block.endsWith(OpcodeJmpnz) || len(candidate.successors) != 2 {
		return 0, false
	}
	target := candidate.successors[0]
	return target, target > id
}

func loneJumpTarget(candidate *node) (BlockID, bool) {
	ops := candidate.block.ops
	isLoneJump := len(ops) == 1 && ops[0].Opcode == OpcodeJmp
	if !isLoneJump || len(candidate.successors) != 1 || !candidate.block.IsReachable() {
		return 0, false
	}
	return candidate.successors[0], true
}

type bodies []BlockID

func bodiesOf(blocks []BlockID) bodies {
	sorted := slices.Clone(blocks)
	slices.Sort(sorted)
	return slices.Compact(sorted)
}

func (b bodies) armRole(target BlockID) (Successor, bool) {
	position, found := slices.BinarySearch(b, target)
	return SuccessorArm(uint32(position)), found
}

func matchDefaultRole(nodes []node, b bodies, target BlockID) (Successor, bool) {
	if terminatesWith(nodes, target, OpcodeMatchError) {
		return SuccessorDefault, true
	}
	return b.armRole(target)
}

func matchBodies(nodes []node, arms []BlockID, fallback BlockID) bodies {
	if terminatesWith(nodes, fallback, OpcodeMatchError) {
		return bodiesOf(arms)
	}
	return bodiesOf(append(slices.Clone(arms), fallback))
}

func matchRoles(nodes []node, successors []BlockID) ([]Successor, bool) {
	if len(successors) == 0 {
		return nil, false
	}
	arms, fallback := successors[:len(successors)-1], successors[len(successors)-1]
	armBodies := matchBodies(nodes, arms, fallback)
	roles := make([]Successor, 0, len(successors))
	for _, arm := range arms {
		role, found := armBodies.armRole(arm)
		if !found {
			return nil, false
		}
		roles = append(roles, role)
	}
	role, found := matchDefaultRole(nodes, armBodies, fallback)
	return append(roles, role), found
}

func switchRoles(successors []BlockID) ([]Successor, bool) {
	const engineAndDefault = 2
	if len(successors) < engineAndDefault {
		return nil, false
	}
	cases := successors[:len(successors)-engineAndDefault]
	caseBodies := bodiesOf(cases)
	roles := make([]Successor, 0, len(successors))
	for _, target := range cases {
		role, found := caseBodies.armRole(target)
		if !found {
			return nil, false
		}
		roles = append(roles, role)
	}
	return append(roles, SuccessorDefault, SuccessorFallthrough), true
}

func successorRoles(nodes []node, opcode Opcode, successors []BlockID) ([]Successor, bool) {
	count := len(successors)
	switch {
	case isExit(opcode):
		return nil, count == 0
	case opcode == OpcodeJmp:
		return []Successor{SuccessorTarget}, count == 1
	case isTwoWay(opcode):
		return []Successor{SuccessorTarget, SuccessorFallthrough}, count == 2
	case opcode == OpcodeCatch && count == 1:
		return []Successor{SuccessorFallthrough}, true
	case opcode == OpcodeCatch:
		return []Successor{SuccessorTarget, SuccessorFallthrough}, count == 2
	case opcode == OpcodeSwitchLong || opcode == OpcodeSwitchString:
		return switchRoles(successors)
	case opcode == OpcodeMatch:
		return matchRoles(nodes, successors)
	}
	return []Successor{SuccessorFallthrough}, count == 1
}

func isMatchTest(member *node) bool {
	ops := member.block.ops
	if len(ops) < 2 {
		return false
	}
	test := ops[len(ops)-2].Opcode
	return test == OpcodeCaseStrict || test == OpcodeIsIdentical
}

type chainMember struct {
	node   *node
	target BlockID
}

func findChainRoles(nodes []node, members []chainMember, fallback chainMember) (chainRoles, bool) {
	fallbackID := fallback.node.block.id
	if fallback.target <= fallbackID {
		return nil, false
	}
	targets := make([]BlockID, len(members))
	isMatch := true
	for index, member := range members {
		if member.target <= fallbackID {
			return nil, false
		}
		targets[index] = member.target
		isMatch = isMatch && isMatchTest(member.node)
	}
	construct, chainBodies, defaultRole := OpcodeSwitchLong, bodiesOf(targets), SuccessorDefault
	if isMatch {
		construct = OpcodeMatch
		chainBodies = matchBodies(nodes, targets, fallback.target)
		role, found := matchDefaultRole(nodes, chainBodies, fallback.target)
		if !found {
			return nil, false
		}
		defaultRole = role
	}
	roles := chainRoles{}
	for _, member := range members {
		role, found := chainBodies.armRole(member.target)
		if !found {
			return nil, false
		}
		edgeKind, known := OpcodeEdgeKind(construct, role)
		if !known {
			return nil, false
		}
		roles[member.node.block.id] = chainRole{kind: edgeKind, recognized: true}
	}
	edgeKind, known := OpcodeEdgeKind(construct, defaultRole)
	if !known {
		return nil, false
	}
	roles[fallbackID] = chainRole{kind: edgeKind, defaultJump: true, recognized: true}
	return roles, true
}

func findChains(nodes []node, tests loopTests, diagnostics *[]Diagnostic) chainRoles {
	roles := chainRoles{}
	for position := range nodes {
		start := &nodes[position]
		startID := start.block.id
		if _, assigned := roles[startID]; assigned {
			continue
		}
		if _, forward := forwardJmpnzTarget(start, tests); !forward {
			continue
		}
		var members []chainMember
		var fallback *chainMember
		for later := position; later < len(nodes); later++ {
			candidate := &nodes[later]
			if target, forward := forwardJmpnzTarget(candidate, tests); forward {
				members = append(members, chainMember{node: candidate, target: target})
				continue
			}
			if target, lone := loneJumpTarget(candidate); lone {
				fallback = &chainMember{node: candidate, target: target}
				break
			}
		}
		if fallback != nil {
			if found, recognized := findChainRoles(nodes, members, *fallback); recognized {
				maps.Copy(roles, found)
				continue
			}
		}
		*diagnostics = append(*diagnostics, UnrecognizedArmChain{Block: startID})
		for _, member := range members {
			roles[member.node.block.id] = chainRole{}
		}
	}
	return roles
}

func genericKinds(nodes []node, current *node, opcode Opcode) ([]kind.EdgeKind, bool) {
	roles, known := successorRoles(nodes, opcode, current.successors)
	if !known {
		return nil, false
	}
	kinds := make([]kind.EdgeKind, len(roles))
	for index, role := range roles {
		edgeKind, found := OpcodeEdgeKind(opcode, role)
		if !found {
			return nil, false
		}
		kinds[index] = edgeKind
	}
	return kinds, true
}

func jumps(count int) []kind.EdgeKind {
	kinds := make([]kind.EdgeKind, count)
	for index := range kinds {
		kinds[index] = kind.Jump
	}
	return kinds
}

func successorKinds(nodes []node, current *node, tests loopTests, chains chainRoles, diagnostics *[]Diagnostic) []kind.EdgeKind {
	id := current.block.id
	opcode, _ := current.block.Terminator()
	if members, isTest := tests[id]; isTest {
		kinds := make([]kind.EdgeKind, len(current.successors))
		for index, to := range current.successors {
			kinds[index] = kind.LoopExit
			if _, member := slices.BinarySearch(members, to); member {
				kinds[index] = kind.LoopBack
			}
		}
		return kinds
	}
	if role, inChain := chains[id]; inChain {
		switch {
		case !role.recognized:
			return jumps(len(current.successors))
		case role.defaultJump:
			return []kind.EdgeKind{role.kind}
		}
		return []kind.EdgeKind{role.kind, kind.Flow}
	}
	if kinds, known := genericKinds(nodes, current, opcode); known {
		return kinds
	}
	*diagnostics = append(*diagnostics, UnexpectedSuccessorCount{Block: id, Opcode: opcode, Count: len(current.successors)})
	return jumps(len(current.successors))
}

func classify(nodes []node, handlers []HandlerInput) (classified, CfgError) {
	if err := checkSuccessors(nodes); err != nil {
		return classified{}, err
	}
	diagnostics := unknownOpcodes(nodes)
	natural, err := naturalLoops(nodes, handlers)
	if err != nil {
		return classified{}, err
	}
	loops, tests, err := classifyLoops(nodes, natural, &diagnostics)
	if err != nil {
		return classified{}, err
	}
	chains := findChains(nodes, tests, &diagnostics)
	var edges []Edge
	for index := range nodes {
		current := &nodes[index]
		if !current.block.IsReachable() {
			continue
		}
		kinds := successorKinds(nodes, current, tests, chains, &diagnostics)
		for position, to := range current.successors[:min(len(current.successors), len(kinds))] {
			edges = append(edges, Edge{From: current.block.id, To: to, Kind: kinds[position]})
		}
	}
	slices.SortFunc(edges, CompareEdges)
	edges = slices.CompactFunc(edges, func(a, b Edge) bool { return a == b })
	return classified{edges: edges, loops: loops, diagnostics: diagnostics}, nil
}
