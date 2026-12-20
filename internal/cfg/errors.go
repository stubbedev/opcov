package cfg

import (
	"fmt"

	"github.com/stubbedev/opcov/internal/kind"
)

const (
	errNoBlocks             = "the function has no basic blocks"
	errTooManyBlocks        = "%d basic blocks exceed the u32 block id range"
	errEmptyBlock           = "block %s has no opcodes"
	errOpIndexOverflow      = "the opcode indexes of block %s exceed the u32 range"
	errBlockIDOutOfOrder    = "block %s is listed where block %s belongs"
	errOpRangeGap           = "block %s starts at opcode %s instead of %s"
	errOpRangeMismatch      = "block %s spans opcodes %s..=%s but lists %d opcodes"
	errLineRangeMismatch    = "block %s declares lines %s-%s, which differ from its opcodes' lines"
	errStartFlagMissing     = "the entry block BB0 lacks the Start flag"
	errStartFlagMisplaced   = "block %s has the Start flag but is not BB0"
	errInvertedLines        = "the function ends on line %s before it starts on line %s"
	errEdgeEndpointMissing  = "edge %s -> %s references a missing block"
	errEdgeFromUnreachable  = "edge %s -> %s leaves a block the engine marked unreachable"
	errDuplicateEdge        = "edge %s -> %s (%s) is listed twice"
	errEdgeOutOfOrder       = "edge %s -> %s (%s) is out of (from, to, kind) order"
	errLoopBlockMissing     = "the loop headed by %s references missing block %s"
	errLoopHeaderInBody     = "the loop header %s is listed in its own body"
	errDuplicateLoopHeader  = "two loops share the header %s"
	errLoopOutOfOrder       = "the loop headed by %s is out of header order"
	errHandlerBlockMissing  = "the exception handler %s is a missing block"
	errHandlerBeforeProtect = "the exception handler %s precedes the first block it protects, %s"
	errSnapshot             = "cannot build the CFG snapshot of %s: %s"
)

type CfgError interface {
	error
	cfgError()
}

type NoBlocksError struct{}

type TooManyBlocksError struct {
	Count int
}

type EmptyBlockError struct {
	Block BlockID
}

type OpIndexOverflowError struct {
	Block BlockID
}

type BlockIDOutOfOrderError struct {
	Expected BlockID
	Found    BlockID
}

type OpRangeGapError struct {
	Block    BlockID
	Expected OpIndex
	Found    OpIndex
}

type OpRangeMismatchError struct {
	Block   BlockID
	OpStart OpIndex
	OpEnd   OpIndex
	OpCount int
}

type LineRangeMismatchError struct {
	Block     BlockID
	LineStart Line
	LineEnd   Line
}

type StartFlagMissingError struct{}

type StartFlagMisplacedError struct {
	Block BlockID
}

type InvertedFunctionLinesError struct {
	LineStart Line
	LineEnd   Line
}

type EdgeEndpointMissingError struct {
	From BlockID
	To   BlockID
}

type EdgeFromUnreachableError struct {
	From BlockID
	To   BlockID
}

type DuplicateEdgeError struct {
	From BlockID
	To   BlockID
	Kind kind.EdgeKind
}

type EdgeOutOfOrderError struct {
	From BlockID
	To   BlockID
	Kind kind.EdgeKind
}

type LoopBlockMissingError struct {
	Header BlockID
	Block  BlockID
}

type LoopHeaderInBodyError struct {
	Header BlockID
}

type DuplicateLoopHeaderError struct {
	Header BlockID
}

type LoopOutOfOrderError struct {
	Header BlockID
}

type HandlerBlockMissingError struct {
	Handler BlockID
}

type HandlerBeforeProtectedError struct {
	FirstProtected BlockID
	Handler        BlockID
}

func (NoBlocksError) cfgError()               {}
func (TooManyBlocksError) cfgError()          {}
func (EmptyBlockError) cfgError()             {}
func (OpIndexOverflowError) cfgError()        {}
func (BlockIDOutOfOrderError) cfgError()      {}
func (OpRangeGapError) cfgError()             {}
func (OpRangeMismatchError) cfgError()        {}
func (LineRangeMismatchError) cfgError()      {}
func (StartFlagMissingError) cfgError()       {}
func (StartFlagMisplacedError) cfgError()     {}
func (InvertedFunctionLinesError) cfgError()  {}
func (EdgeEndpointMissingError) cfgError()    {}
func (EdgeFromUnreachableError) cfgError()    {}
func (DuplicateEdgeError) cfgError()          {}
func (EdgeOutOfOrderError) cfgError()         {}
func (LoopBlockMissingError) cfgError()       {}
func (LoopHeaderInBodyError) cfgError()       {}
func (DuplicateLoopHeaderError) cfgError()    {}
func (LoopOutOfOrderError) cfgError()         {}
func (HandlerBlockMissingError) cfgError()    {}
func (HandlerBeforeProtectedError) cfgError() {}

func (NoBlocksError) Error() string {
	return errNoBlocks
}

func (e TooManyBlocksError) Error() string {
	return fmt.Sprintf(errTooManyBlocks, e.Count)
}

func (e EmptyBlockError) Error() string {
	return fmt.Sprintf(errEmptyBlock, e.Block)
}

func (e OpIndexOverflowError) Error() string {
	return fmt.Sprintf(errOpIndexOverflow, e.Block)
}

func (e BlockIDOutOfOrderError) Error() string {
	return fmt.Sprintf(errBlockIDOutOfOrder, e.Found, e.Expected)
}

func (e OpRangeGapError) Error() string {
	return fmt.Sprintf(errOpRangeGap, e.Block, e.Found, e.Expected)
}

func (e OpRangeMismatchError) Error() string {
	return fmt.Sprintf(errOpRangeMismatch, e.Block, e.OpStart, e.OpEnd, e.OpCount)
}

func (e LineRangeMismatchError) Error() string {
	return fmt.Sprintf(errLineRangeMismatch, e.Block, e.LineStart, e.LineEnd)
}

func (StartFlagMissingError) Error() string {
	return errStartFlagMissing
}

func (e StartFlagMisplacedError) Error() string {
	return fmt.Sprintf(errStartFlagMisplaced, e.Block)
}

func (e InvertedFunctionLinesError) Error() string {
	return fmt.Sprintf(errInvertedLines, e.LineEnd, e.LineStart)
}

func (e EdgeEndpointMissingError) Error() string {
	return fmt.Sprintf(errEdgeEndpointMissing, e.From, e.To)
}

func (e EdgeFromUnreachableError) Error() string {
	return fmt.Sprintf(errEdgeFromUnreachable, e.From, e.To)
}

func (e DuplicateEdgeError) Error() string {
	return fmt.Sprintf(errDuplicateEdge, e.From, e.To, e.Kind)
}

func (e EdgeOutOfOrderError) Error() string {
	return fmt.Sprintf(errEdgeOutOfOrder, e.From, e.To, e.Kind)
}

func (e LoopBlockMissingError) Error() string {
	return fmt.Sprintf(errLoopBlockMissing, e.Header, e.Block)
}

func (e LoopHeaderInBodyError) Error() string {
	return fmt.Sprintf(errLoopHeaderInBody, e.Header)
}

func (e DuplicateLoopHeaderError) Error() string {
	return fmt.Sprintf(errDuplicateLoopHeader, e.Header)
}

func (e LoopOutOfOrderError) Error() string {
	return fmt.Sprintf(errLoopOutOfOrder, e.Header)
}

func (e HandlerBlockMissingError) Error() string {
	return fmt.Sprintf(errHandlerBlockMissing, e.Handler)
}

func (e HandlerBeforeProtectedError) Error() string {
	return fmt.Sprintf(errHandlerBeforeProtect, e.Handler, e.FirstProtected)
}

type SnapshotError struct {
	Key FunctionKey
	Err CfgError
}

func (e *SnapshotError) Error() string {
	return fmt.Sprintf(errSnapshot, e.Key, e.Err)
}

func (e *SnapshotError) Unwrap() error {
	return e.Err
}
