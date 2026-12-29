package consteval

import (
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

type opKind uint8

const (
	opConst opKind = iota
	opVariable
	opFile
	opDir
	opConstant
	opInterpolated
	opArray
	opLayout
	opDim
	opAssign
	opTaint
	opBinary
	opLogic
	opCoalesce
	opConcat
	opUnary
	opCast
	opTernary
	opMatch
	opCall
	opMember
	opDiscard
)

const noOp int32 = -1

type op struct {
	kind       opKind
	logic      logicOp
	whole      bool
	apply      token.Kind
	a, b, c, d int32
}

type entry struct {
	key, value, slot int32
	unpack           bool
}

type pendingEntry struct {
	entry
	constKey Value
	keyed    bool
}

type code struct {
	ops       []op
	kids      []int32
	entries   []entry
	values    []Value
	constants []names.Resolved
	variables []string
	members   []Member
	keys      []byte
	stack     []int32
	pending   []pendingEntry
}

func (c *code) reset() {
	clear(c.values)
	clear(c.constants)
	clear(c.variables)
	clear(c.members)
	c.ops, c.kids, c.entries, c.keys = c.ops[:0], c.kids[:0], c.entries[:0], c.keys[:0]
	c.stack = c.stack[:0]
	c.values, c.constants, c.variables, c.members = c.values[:0], c.constants[:0], c.variables[:0], c.members[:0]
}

func (c *code) clone() code {
	return code{
		ops:       slices.Clone(c.ops),
		kids:      slices.Clone(c.kids),
		entries:   slices.Clone(c.entries),
		values:    slices.Clone(c.values),
		constants: slices.Clone(c.constants),
		variables: slices.Clone(c.variables),
		members:   slices.Clone(c.members),
		keys:      slices.Clone(c.keys),
	}
}

var scratchCode = sync.Pool{New: func() any { return new(code) }}
