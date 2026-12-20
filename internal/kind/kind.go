package kind

import (
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/strictjson"
)

type EdgeKind uint64

const (
	tagShift   = 32
	numberMask = 1<<tagShift - 1
)

const (
	tagFlow EdgeKind = iota
	tagIfTrue
	tagIfFalse
	tagShortCircuit
	tagEvaluate
	tagCoalesceValue
	tagCoalesceFallback
	tagTernaryValue
	tagTernaryFallback
	tagNullsafeNull
	tagNullsafeValue
	tagMatchArm
	tagMatchNoArm
	tagSwitchCase
	tagSwitchDefault
	tagLoopEnter
	tagLoopSkip
	tagLoopBack
	tagLoopExit
	tagCatch
	tagFinally
	tagFinallyException
	tagEngine
	tagJump
	tagCount
)

const (
	Flow             = tagFlow << tagShift
	IfTrue           = tagIfTrue << tagShift
	IfFalse          = tagIfFalse << tagShift
	ShortCircuit     = tagShortCircuit << tagShift
	Evaluate         = tagEvaluate << tagShift
	CoalesceValue    = tagCoalesceValue << tagShift
	CoalesceFallback = tagCoalesceFallback << tagShift
	TernaryValue     = tagTernaryValue << tagShift
	TernaryFallback  = tagTernaryFallback << tagShift
	NullsafeNull     = tagNullsafeNull << tagShift
	NullsafeValue    = tagNullsafeValue << tagShift
	MatchNoArm       = tagMatchNoArm << tagShift
	SwitchDefault    = tagSwitchDefault << tagShift
	LoopEnter        = tagLoopEnter << tagShift
	LoopSkip         = tagLoopSkip << tagShift
	LoopBack         = tagLoopBack << tagShift
	LoopExit         = tagLoopExit << tagShift
	Catch            = tagCatch << tagShift
	Finally          = tagFinally << tagShift
	FinallyException = tagFinallyException << tagShift
	Engine           = tagEngine << tagShift
	Jump             = tagJump << tagShift
)

const (
	edgeKindNames = "Flow IfTrue IfFalse ShortCircuit Evaluate CoalesceValue CoalesceFallback TernaryValue TernaryFallback NullsafeNull NullsafeValue MatchArm MatchNoArm SwitchCase SwitchDefault LoopEnter LoopSkip LoopBack LoopExit Catch Finally FinallyException Engine Jump"
	loopKindNames = "Foreach For While DoWhile"
	edgeKindEnum  = "EdgeKind"
	loopKindEnum  = "LoopKind"
	argumentOpen  = "("
	argumentClose = ")"
	decimalBase   = 10
	numberBits    = 32
)

var (
	edgeTagNames  = strings.Fields(edgeKindNames)
	loopKindNamed = strings.Fields(loopKindNames)
)

func MatchArm(arm uint32) EdgeKind {
	return tagMatchArm<<tagShift | EdgeKind(arm)
}

func SwitchCase(arm uint32) EdgeKind {
	return tagSwitchCase<<tagShift | EdgeKind(arm)
}

func (k EdgeKind) tag() EdgeKind {
	return k >> tagShift
}

func (k EdgeKind) numbered() bool {
	return k.tag() == tagMatchArm || k.tag() == tagSwitchCase
}

func (k EdgeKind) Arm() (uint32, bool) {
	return uint32(k & numberMask), k.numbered()
}

func (k EdgeKind) IsOutcome() bool {
	return k != Flow
}

func (k EdgeKind) CountsTowardVerdict() bool {
	return k != Flow && k != Engine && k != LoopEnter && k != LoopSkip
}

func (k EdgeKind) IsLoop() bool {
	return k == LoopEnter || k == LoopSkip || k == LoopBack || k == LoopExit
}

func (k EdgeKind) Name() string {
	return edgeTagNames[k.tag()]
}

func (k EdgeKind) String() string {
	if !k.numbered() {
		return k.Name()
	}
	arm, _ := k.Arm()
	return k.Name() + argumentOpen + strconv.FormatUint(uint64(arm), decimalBase) + argumentClose
}

func Named(name string) (EdgeKind, bool) {
	tagName, rest, numbered := strings.Cut(name, argumentOpen)
	tag, found := tagNamed(tagName)
	if !found {
		return 0, false
	}
	kind := tag << tagShift
	if !numbered {
		return kind, !kind.numbered()
	}
	digits, closed := strings.CutSuffix(rest, argumentClose)
	if !closed || !kind.numbered() || !allDigits(digits) {
		return 0, false
	}
	arm, err := strconv.ParseUint(digits, decimalBase, numberBits)
	if err != nil {
		return 0, false
	}
	return kind | EdgeKind(arm), true
}

func tagNamed(name string) (EdgeKind, bool) {
	for tag, candidate := range edgeTagNames {
		if candidate == name {
			return EdgeKind(tag), true
		}
	}
	return 0, false
}

func allDigits(text string) bool {
	if len(text) == 0 {
		return false
	}
	for i := range len(text) {
		if text[i] < digitZero || text[i] > digitNine {
			return false
		}
	}
	return true
}

const (
	digitZero = '0'
	digitNine = '9'
)

func (k EdgeKind) EncodeJSON(e *strictjson.Encoder) {
	if !k.numbered() {
		e.String(k.Name())
		return
	}
	arm, _ := k.Arm()
	e.BeginObject()
	e.Key(k.Name())
	e.Uint(uint64(arm))
	e.EndObject()
}

func DecodeEdgeKind(d *strictjson.Decoder) (EdgeKind, error) {
	var kind EdgeKind
	err := d.Tagged(edgeKindEnum, func(name string) error {
		tag, found := tagNamed(name)
		if !found || (tag << tagShift).numbered() {
			return d.UnknownVariant(name, edgeTagNames)
		}
		kind = tag << tagShift
		return nil
	}, func(name string) error {
		tag, found := tagNamed(name)
		if !found || !(tag << tagShift).numbered() {
			return d.UnknownVariant(name, edgeTagNames)
		}
		arm, err := d.Uint32()
		kind = tag<<tagShift | EdgeKind(arm)
		return err
	})
	return kind, err
}

type LoopKind uint8

const (
	Foreach LoopKind = iota
	For
	While
	DoWhile
)

func (k LoopKind) String() string {
	return loopKindNamed[k]
}

func (k LoopKind) EncodeJSON(e *strictjson.Encoder) {
	e.String(k.String())
}

func DecodeLoopKind(d *strictjson.Decoder) (LoopKind, error) {
	index, err := d.Variant(loopKindEnum, loopKindNamed)
	return LoopKind(index), err
}
