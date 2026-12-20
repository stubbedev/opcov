package cfg

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	blockIDPrefix        = "BB"
	opIndexFormat        = "%04d"
	listOpen             = "["
	listClose            = "]"
	listSeparator        = ", "
	blockFlagNameList    = "Start Catch Finally Reachable"
	functionFlagNameList = "Generator Abstract StaticClosure ReturnsReference"
	loopShapeNameList    = "Foreach PreTest PostTest Unstructured"
	blockFlagEnum        = "BlockFlag"
	functionFlagEnum     = "FunctionFlag"
	loopShapeEnum        = "LoopShape"
	errFlagOrder         = "flags %s must be unique and listed in the order %s"
	zendBBStart          = 1
	zendBBCatch          = 1 << 6
	zendBBFinally        = 1 << 7
	zendBBReachable      = 1 << 31
	zendAccStatic        = 1 << 4
	zendAccAbstract      = 1 << 6
	zendAccReturnRef     = 1 << 12
	zendAccClosure       = 1 << 22
	zendAccGenerator     = 1 << 24
)

type BlockID uint32

func (id BlockID) String() string {
	return blockIDPrefix + strconv.FormatUint(uint64(id), decimalBase)
}

type OpIndex uint32

func (op OpIndex) String() string {
	return fmt.Sprintf(opIndexFormat, uint32(op))
}

func DecodeOpIndex(d *strictjson.Decoder) (OpIndex, error) {
	index, err := d.Uint32()
	return OpIndex(index), err
}

func (op OpIndex) EncodeJSON(e *strictjson.Encoder) {
	e.Uint(uint64(op))
}

type Line struct {
	number uint32
}

func NewLine(number uint32) (Line, bool) {
	return Line{number: number}, number != 0
}

func (l Line) Get() uint32 {
	return l.number
}

func (l Line) String() string {
	return strconv.FormatUint(uint64(l.number), decimalBase)
}

func CompareLines(a, b Line) int {
	return cmp.Compare(a.number, b.number)
}

func DecodeLine(d *strictjson.Decoder) (Line, error) {
	number, err := d.NonZeroUint32()
	return Line{number: number}, err
}

func (l Line) EncodeJSON(e *strictjson.Encoder) {
	e.Uint(uint64(l.number))
}

type flag interface {
	~uint8
	names() []string
}

type FlagSet[F flag] struct {
	bits uint8
}

func (s FlagSet[F]) With(f F) FlagSet[F] {
	return FlagSet[F]{bits: s.bits | 1<<f}
}

func (s FlagSet[F]) Contains(f F) bool {
	return s.bits&(1<<f) != 0
}

func (s FlagSet[F]) Flags() []F {
	var zero F
	var flags []F
	for f := range F(len(zero.names())) {
		if s.Contains(f) {
			flags = append(flags, f)
		}
	}
	return flags
}

type flagMask[F flag] struct {
	mask uint32
	flag F
}

func flagsFromMasks[F flag](raw uint32, masks []flagMask[F]) FlagSet[F] {
	var set FlagSet[F]
	for _, entry := range masks {
		if raw&entry.mask == entry.mask {
			set = set.With(entry.flag)
		}
	}
	return set
}

func (s FlagSet[F]) EncodeJSON(e *strictjson.Encoder) {
	e.BeginArray()
	for _, f := range s.Flags() {
		e.String(f.names()[f])
	}
	e.EndArray()
}

func decodeFlags[F flag](d *strictjson.Decoder, enum string) (FlagSet[F], error) {
	var zero F
	names := zero.names()
	flags, err := strictjson.Slice(d, func(d *strictjson.Decoder) (F, error) {
		index, err := d.Variant(enum, names)
		return F(index), err
	})
	if err != nil {
		return FlagSet[F]{}, err
	}
	var set FlagSet[F]
	for _, f := range flags {
		set = set.With(f)
	}
	if !slices.Equal(set.Flags(), flags) {
		return FlagSet[F]{}, d.Custom(&FlagOrderError{Listed: flagNames(flags), Order: names})
	}
	return set, nil
}

func flagNames[F flag](flags []F) []string {
	listed := make([]string, len(flags))
	for i, f := range flags {
		listed[i] = f.names()[f]
	}
	return listed
}

type FlagOrderError struct {
	Listed []string
	Order  []string
}

func (e *FlagOrderError) Error() string {
	return fmt.Sprintf(errFlagOrder, debugList(e.Listed), debugList(e.Order))
}

func debugList(items []string) string {
	return listOpen + strings.Join(items, listSeparator) + listClose
}

type BlockFlag uint8

const (
	BlockStart BlockFlag = iota
	BlockCatch
	BlockFinally
	BlockReachable
)

var blockFlagNames = strings.Fields(blockFlagNameList)

func (BlockFlag) names() []string {
	return blockFlagNames
}

func (f BlockFlag) String() string {
	return blockFlagNames[f]
}

type BlockFlags = FlagSet[BlockFlag]

func BlockFlagsFromZend(raw uint32) BlockFlags {
	return flagsFromMasks(raw, []flagMask[BlockFlag]{
		{zendBBStart, BlockStart},
		{zendBBCatch, BlockCatch},
		{zendBBFinally, BlockFinally},
		{zendBBReachable, BlockReachable},
	})
}

type FunctionFlag uint8

const (
	FunctionGenerator FunctionFlag = iota
	FunctionAbstract
	FunctionStaticClosure
	FunctionReturnsReference
)

var functionFlagNames = strings.Fields(functionFlagNameList)

func (FunctionFlag) names() []string {
	return functionFlagNames
}

func (f FunctionFlag) String() string {
	return functionFlagNames[f]
}

type FunctionFlags = FlagSet[FunctionFlag]

func FunctionFlagsFromZend(raw uint32) FunctionFlags {
	return flagsFromMasks(raw, []flagMask[FunctionFlag]{
		{zendAccGenerator, FunctionGenerator},
		{zendAccAbstract, FunctionAbstract},
		{zendAccStatic | zendAccClosure, FunctionStaticClosure},
		{zendAccReturnRef, FunctionReturnsReference},
	})
}

type Op struct {
	Opcode Opcode
	Line   Line
}

type BlockInput struct {
	Flags      BlockFlags
	Ops        []Op
	Successors []BlockID
}

type HandlerInput struct {
	FirstProtected BlockID
	Handler        BlockID
}

type FunctionInput struct {
	Key       FunctionKey
	File      FilePath
	LineStart Line
	LineEnd   Line
	Flags     FunctionFlags
	Blocks    []BlockInput
	Handlers  []HandlerInput
}

type Block struct {
	id        BlockID
	opStart   OpIndex
	opEnd     OpIndex
	lineStart Line
	lineEnd   Line
	flags     BlockFlags
	ops       []Op
}

func newBlock(id BlockID, opStart OpIndex, flags BlockFlags, ops []Op) (Block, CfgError) {
	if len(ops) == 0 {
		return Block{}, EmptyBlockError{Block: id}
	}
	low, high := ops[0].Line, ops[0].Line
	for _, op := range ops[1:] {
		if op.Line.number < low.number {
			low = op.Line
		}
		if op.Line.number > high.number {
			high = op.Line
		}
	}
	extra := uint64(len(ops) - 1)
	if uint64(opStart)+extra > math.MaxUint32 {
		return Block{}, OpIndexOverflowError{Block: id}
	}
	return Block{
		id:        id,
		opStart:   opStart,
		opEnd:     opStart + OpIndex(extra),
		lineStart: low,
		lineEnd:   high,
		flags:     flags,
		ops:       ops,
	}, nil
}

func (b *Block) ID() BlockID {
	return b.id
}

func (b *Block) OpStart() OpIndex {
	return b.opStart
}

func (b *Block) OpEnd() OpIndex {
	return b.opEnd
}

func (b *Block) LineStart() Line {
	return b.lineStart
}

func (b *Block) LineEnd() Line {
	return b.lineEnd
}

func (b *Block) Flags() BlockFlags {
	return b.flags
}

func (b *Block) Ops() []Op {
	return b.ops
}

func (b *Block) Terminator() (Opcode, bool) {
	if len(b.ops) == 0 {
		return 0, false
	}
	return b.ops[len(b.ops)-1].Opcode, true
}

func (b *Block) endsWith(opcodes ...Opcode) bool {
	terminator, found := b.Terminator()
	return found && slices.Contains(opcodes, terminator)
}

func (b *Block) IsReachable() bool {
	return b.flags.Contains(BlockReachable)
}

func (b *Block) nextOp() (OpIndex, CfgError) {
	if b.opEnd == math.MaxUint32 {
		return 0, OpIndexOverflowError{Block: b.id}
	}
	return b.opEnd + 1, nil
}

type Edge struct {
	From BlockID
	To   BlockID
	Kind kind.EdgeKind
}

func CompareEdges(a, b Edge) int {
	return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind))
}

type LoopShape uint8

const (
	Foreach LoopShape = iota
	PreTest
	PostTest
	Unstructured
)

var loopShapeNames = strings.Fields(loopShapeNameList)

func (s LoopShape) String() string {
	return loopShapeNames[s]
}

func (s LoopShape) EncodeJSON(e *strictjson.Encoder) {
	e.String(s.String())
}

func DecodeLoopShape(d *strictjson.Decoder) (LoopShape, error) {
	index, err := d.Variant(loopShapeEnum, loopShapeNames)
	return LoopShape(index), err
}

type Loop struct {
	header     BlockID
	bodyBlocks []BlockID
	kind       LoopShape
}

func newLoop(header BlockID, body []BlockID, shape LoopShape) (Loop, CfgError) {
	body = slices.Clone(body)
	slices.Sort(body)
	body = slices.Compact(body)
	if _, found := slices.BinarySearch(body, header); found {
		return Loop{}, LoopHeaderInBodyError{Header: header}
	}
	return Loop{header: header, bodyBlocks: body, kind: shape}, nil
}

func (l *Loop) Header() BlockID {
	return l.header
}

func (l *Loop) BodyBlocks() []BlockID {
	return l.bodyBlocks
}

func (l *Loop) Kind() LoopShape {
	return l.kind
}

func (l *Loop) Members() []BlockID {
	return append([]BlockID{l.header}, l.bodyBlocks...)
}

type Function struct {
	key       FunctionKey
	file      FilePath
	lineStart Line
	lineEnd   Line
	flags     FunctionFlags
	blocks    []Block
	edges     []Edge
	loops     []Loop
}

func (f *Function) Key() FunctionKey {
	return f.key
}

func (f *Function) File() FilePath {
	return f.file
}

func (f *Function) LineStart() Line {
	return f.lineStart
}

func (f *Function) LineEnd() Line {
	return f.lineEnd
}

func (f *Function) Flags() FunctionFlags {
	return f.flags
}

func (f *Function) Blocks() []Block {
	return f.blocks
}

func (f *Function) Edges() []Edge {
	return f.edges
}

func (f *Function) Loops() []Loop {
	return f.loops
}

func (f *Function) Block(id BlockID) (*Block, bool) {
	if uint64(id) >= uint64(len(f.blocks)) {
		return nil, false
	}
	return &f.blocks[id], true
}

func (f *Function) EdgesBetween(from, to BlockID) []Edge {
	return edgeRun(f.edges, func(edge Edge) int {
		return cmp.Or(cmp.Compare(edge.From, from), cmp.Compare(edge.To, to))
	})
}

func (f *Function) EdgesFrom(from BlockID) []Edge {
	return edgeRun(f.edges, func(edge Edge) int {
		return cmp.Compare(edge.From, from)
	})
}

func edgeRun(edges []Edge, order func(Edge) int) []Edge {
	first, _ := slices.BinarySearchFunc(edges, 0, func(edge Edge, _ int) int { return order(edge) })
	last := first
	for last < len(edges) && order(edges[last]) == 0 {
		last++
	}
	return edges[first:last]
}

func validateBlocks(blocks []Block) CfgError {
	if len(blocks) == 0 {
		return NoBlocksError{}
	}
	if uint64(len(blocks)) > math.MaxUint32+1 {
		return TooManyBlocksError{Count: len(blocks)}
	}
	var next OpIndex
	for index := range blocks {
		block := &blocks[index]
		expected := BlockID(index)
		if block.id != expected {
			return BlockIDOutOfOrderError{Expected: expected, Found: block.id}
		}
		if block.opStart != next {
			return OpRangeGapError{Block: block.id, Expected: next, Found: block.opStart}
		}
		isStart := block.flags.Contains(BlockStart)
		if index == 0 && !isStart {
			return StartFlagMissingError{}
		}
		if index != 0 && isStart {
			return StartFlagMisplacedError{Block: block.id}
		}
		var err CfgError
		if next, err = block.nextOp(); err != nil {
			return err
		}
	}
	return nil
}

func validateEdges(blocks []Block, edges []Edge) CfgError {
	for index, edge := range edges {
		if uint64(edge.From) >= uint64(len(blocks)) || uint64(edge.To) >= uint64(len(blocks)) {
			return EdgeEndpointMissingError{From: edge.From, To: edge.To}
		}
		if !blocks[edge.From].IsReachable() {
			return EdgeFromUnreachableError{From: edge.From, To: edge.To}
		}
		if index == 0 {
			continue
		}
		switch CompareEdges(edges[index-1], edge) {
		case 0:
			return DuplicateEdgeError(edge)
		case 1:
			return EdgeOutOfOrderError(edge)
		}
	}
	return nil
}

func validateLoops(blockCount int, loops []Loop) CfgError {
	for index := range loops {
		current := &loops[index]
		for _, member := range current.Members() {
			if uint64(member) >= uint64(blockCount) {
				return LoopBlockMissingError{Header: current.header, Block: member}
			}
		}
		if index == 0 {
			continue
		}
		switch cmp.Compare(loops[index-1].header, current.header) {
		case 0:
			return DuplicateLoopHeaderError{Header: current.header}
		case 1:
			return LoopOutOfOrderError{Header: current.header}
		}
	}
	return nil
}

func newFunction(repr Function) (Function, CfgError) {
	if repr.lineStart.number > repr.lineEnd.number {
		return Function{}, InvertedFunctionLinesError{LineStart: repr.lineStart, LineEnd: repr.lineEnd}
	}
	if err := validateBlocks(repr.blocks); err != nil {
		return Function{}, err
	}
	if err := validateEdges(repr.blocks, repr.edges); err != nil {
		return Function{}, err
	}
	if err := validateLoops(len(repr.blocks), repr.loops); err != nil {
		return Function{}, err
	}
	return repr, nil
}

type Analysis struct {
	Function    Function
	Diagnostics []Diagnostic
}

func buildBlocks(inputs []BlockInput) ([]Block, [][]BlockID, CfgError) {
	if uint64(len(inputs)) > math.MaxUint32 {
		return nil, nil, TooManyBlocksError{Count: len(inputs)}
	}
	blocks := make([]Block, 0, len(inputs))
	successors := make([][]BlockID, 0, len(inputs))
	var next OpIndex
	for index, input := range inputs {
		block, err := newBlock(BlockID(index), next, input.Flags, input.Ops)
		if err != nil {
			return nil, nil, err
		}
		if next, err = block.nextOp(); err != nil {
			return nil, nil, err
		}
		blocks = append(blocks, block)
		successors = append(successors, input.Successors)
	}
	return blocks, successors, nil
}

func analyze(input FunctionInput) (Analysis, CfgError) {
	blocks, successors, err := buildBlocks(input.Blocks)
	if err != nil {
		return Analysis{}, err
	}
	nodes := make([]node, len(blocks))
	for index := range blocks {
		nodes[index] = node{block: &blocks[index], successors: successors[index]}
	}
	found, err := classify(nodes, input.Handlers)
	if err != nil {
		return Analysis{}, err
	}
	function, err := newFunction(Function{
		key:       input.Key,
		file:      input.File,
		lineStart: input.LineStart,
		lineEnd:   input.LineEnd,
		flags:     input.Flags,
		blocks:    blocks,
		edges:     found.edges,
		loops:     found.loops,
	})
	if err != nil {
		return Analysis{}, err
	}
	return Analysis{Function: function, Diagnostics: found.diagnostics}, nil
}

func Analyze(input FunctionInput) (Analysis, error) {
	analysis, err := analyze(input)
	if err != nil {
		return Analysis{}, &SnapshotError{Key: input.Key, Err: err}
	}
	return analysis, nil
}
