package outcomes

import (
	"fmt"
	"strconv"
)

const (
	errNoMatch  = "cannot type the match at byte %d of %s: the indexed copy of the file has no match expression there"
	errNoBranch = "cannot type the %s at bytes %d..%d of %s: the indexed copy of the file has no such expression there"
	errNoEnd    = "cannot type the closing brace at byte %d of %s: the indexed copy of the file has no block ending there"
	errNoLoop   = "cannot type the loop at byte %d of %s: the indexed copy of the file has no foreach or for loop there"
)

type Test uint8

const (
	If Test = iota
	Ternary
	ShortTernary
	And
	Or
	Coalesce
	Nullsafe
)

var testNames = [...]string{
	If:           "if condition",
	Ternary:      "ternary",
	ShortTernary: "short ternary",
	And:          "`&&`",
	Or:           "`||`",
	Coalesce:     "`??`",
	Nullsafe:     "null-safe access",
}

func (t Test) String() string { return testNames[t] }

func (t Test) asksNull() bool { return t == Coalesce || t == Nullsafe }

type Branch struct {
	Start uint32
	End   uint32
	Test  Test
}

type Sites struct {
	Loops    []uint32
	Matches  []uint32
	Branches []Branch
	Ends     []uint32
}

type Always uint8

const (
	Truthy Always = iota
	Falsy
	NonNull
	Null
)

var alwaysNames = [...]string{Truthy: "truthy", Falsy: "falsy", NonNull: "non_null", Null: "null"}

func (a Always) String() string { return alwaysNames[a] }

type Decided struct {
	Branch Branch
	Always Always
	Type   string
}

type Impossible struct {
	Offset uint32
	Type   string
}

type Comparison uint8

const (
	Less Comparison = iota
	AtMost
	Greater
	AtLeast
	Equal
	NotEqual
	Identical
	NotIdentical
)

var comparisonSymbols = [...]string{
	Less: "<", AtMost: "<=", Greater: ">", AtLeast: ">=", Equal: "==", NotEqual: "!=", Identical: "===", NotIdentical: "!==",
}

func (c Comparison) String() string { return comparisonSymbols[c] }

var flipped = [...]Comparison{
	Less: Greater, AtMost: AtLeast, Greater: Less, AtLeast: AtMost, Equal: Equal, NotEqual: NotEqual, Identical: Identical, NotIdentical: NotIdentical,
}

func (c Comparison) flip() Comparison { return flipped[c] }

type Check struct {
	Left       int64
	Comparison Comparison
	Right      int64
}

func (c Check) String() string {
	return strconv.FormatInt(c.Left, decimalBase) + checkSeparator + c.Comparison.String() + checkSeparator + strconv.FormatInt(c.Right, decimalBase)
}

const (
	decimalBase    = 10
	checkSeparator = " "
)

type Iteration interface {
	iteration()
}

type NonEmpty struct {
	Type string
}

type MaybeEmpty struct {
	Type  string
	Typed bool
}

type Entered struct {
	First Check
}

type MaybeSkipped struct{}

func (NonEmpty) iteration()     {}
func (MaybeEmpty) iteration()   {}
func (Entered) iteration()      {}
func (MaybeSkipped) iteration() {}

type TypedLoop struct {
	Offset    uint32
	Iteration Iteration
}

type Outcomes struct {
	Loops    []TypedLoop
	Matches  []Impossible
	Branches []Decided
	Ends     []Impossible
}

type MissingSiteError struct {
	message string
}

func (e *MissingSiteError) Error() string { return e.message }

func noMatch(path string, offset uint32) error {
	return &MissingSiteError{message: fmt.Sprintf(errNoMatch, offset, path)}
}

func noBranch(path string, branch Branch) error {
	return &MissingSiteError{message: fmt.Sprintf(errNoBranch, branch.Test, branch.Start, branch.End, path)}
}

func noEnd(path string, offset uint32) error {
	return &MissingSiteError{message: fmt.Sprintf(errNoEnd, offset, path)}
}

func noLoop(path string, offset uint32) error {
	return &MissingSiteError{message: fmt.Sprintf(errNoLoop, offset, path)}
}
