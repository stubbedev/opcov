package codex

import (
	"fmt"
	"iter"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type MisfitKind uint8

const (
	LessVisible MisfitKind = iota
	MadeStatic
	NoLongerStatic
	MadeAbstract
	ReturnsByValue
	MissesParameter
	TakesByReference
	TakesByValue
	RequiresParameter
	MakesVariadic
	NoLongerVariadic
	RefusesArgument
	ReturnsOther
	RenamesParameter
)

const (
	undeclaredReturn = "an undeclared type"

	textLessVisible       = "is %s, not %s"
	textMadeStatic        = "is static"
	textNoLongerStatic    = "is not static"
	textMadeAbstract      = "is abstract"
	textReturnsByValue    = "returns by value, not by reference"
	textMissesParameter   = "misses parameter #%d $%s"
	textTakesByReference  = "takes parameter #%d $%s by reference"
	textTakesByValue      = "takes parameter #%d $%s by value, not by reference"
	textRequiresParameter = "requires parameter #%d $%s"
	textMakesVariadic     = "makes parameter #%d $%s variadic"
	textNoLongerVariadic  = "makes parameter #%d $%s not variadic"
	textRefusesArgument   = "takes %s as parameter #%d $%s, which does not cover %s"
	textReturnsOther      = "returns %s, which %s does not cover"
	textRenamesParameter  = "names parameter #%d $%s, not $%s"
)

var misfitTexts = [...]string{
	LessVisible:       textLessVisible,
	MadeStatic:        textMadeStatic,
	NoLongerStatic:    textNoLongerStatic,
	MadeAbstract:      textMadeAbstract,
	ReturnsByValue:    textReturnsByValue,
	MissesParameter:   textMissesParameter,
	TakesByReference:  textTakesByReference,
	TakesByValue:      textTakesByValue,
	RequiresParameter: textRequiresParameter,
	MakesVariadic:     textMakesVariadic,
	NoLongerVariadic:  textNoLongerVariadic,
	RefusesArgument:   textRefusesArgument,
	ReturnsOther:      textReturnsOther,
	RenamesParameter:  textRenamesParameter,
}

// Signature is a function or method as those see it who call it or override it.
type Signature struct {
	Member     Member
	Visibility symbols.Visibility
	Abstract   bool
	// Seen is nil for a function.
	Seen SeenInClass
}

// SeenInClass gives a type written at a member as the class has it that is looked at, with self and
// static replaced, as a Lookup does.
type SeenInClass interface {
	InClass(dst *types.Arena, declared types.Type) types.Type
}

// Misfit is one way in which a function or method cannot stand where another is expected. Param is
// the parameter it is about, whose number At counts from 1, and Given and Wanted are the types that
// do not fit. Given is no type where none is declared.
type Misfit struct {
	Kind  MisfitKind
	At    int
	Param Param
	// Instead is the parameter that Param stands for under another name.
	Instead       Param
	Given, Wanted types.Type
	given, wanted symbols.Visibility
}

// String says what is wrong with the one that is given, as in "requires parameter #2 $x".
func (m Misfit) String() string {
	text := misfitTexts[m.Kind]
	switch m.Kind {
	case LessVisible:
		return fmt.Sprintf(text, m.given, m.wanted)
	case MadeStatic, NoLongerStatic, MadeAbstract, ReturnsByValue:
		return text
	case RefusesArgument:
		return fmt.Sprintf(text, m.Given.Describe(), m.At, m.Param.Name(), m.Wanted.Describe())
	case RenamesParameter:
		return fmt.Sprintf(text, m.At, m.Param.Name(), m.Instead.Name())
	case ReturnsOther:
		return fmt.Sprintf(text, m.ReturnedText(), m.Wanted.Describe())
	}
	return fmt.Sprintf(text, m.At, m.Param.Name())
}

// ReturnedText describes the type that is returned, also where none is declared.
func (m Misfit) ReturnedText() string {
	if m.Given.IsNil() {
		return undeclaredReturn
	}
	return m.Given.Describe()
}

// Fitting compares functions and methods by the rules by which PHP compares a method with the one it
// overrides. They also tell whether a new version of a function takes the place of the old one for
// its callers.
type Fitting struct {
	Arena   *types.Arena
	Version token.Version
	Types   Refuser
}

// Refuser tells whether not all values of the type given belong to the wanted one.
type Refuser interface {
	Refuses(wanted, given types.Type) bool
}

type checked struct{ *types.Checker }

func (c checked) Refuses(wanted, given types.Type) bool { return !c.Contains(wanted, given) }

// NewFitting compares types by the classes that the checker knows.
func NewFitting(check *types.Checker, version token.Version) Fitting {
	return Fitting{Arena: types.NewArena(), Version: version, Types: checked{check}}
}

// Misfits gives all that keeps a function or method from standing where another is wanted.
func (f Fitting) Misfits(given, wanted Signature) iter.Seq[Misfit] {
	return func(yield func(Misfit) bool) {
		for _, some := range [...]iter.Seq[Misfit]{f.Modifiers(given, wanted), f.Parameters(given, wanted), f.Returns(given, wanted)} {
			for m := range some {
				if !yield(m) {
					return
				}
			}
		}
	}
}

// Modifiers compares the visibility and what else is written before the name.
func (f Fitting) Modifiers(given, wanted Signature) iter.Seq[Misfit] {
	return func(yield func(Misfit) bool) { f.modifiers(given, wanted, yield) }
}

func (f Fitting) modifiers(given, wanted Signature, yield func(Misfit) bool) {
	if given.Visibility > wanted.Visibility && !yield(Misfit{Kind: LessVisible, given: given.Visibility, wanted: wanted.Visibility}) {
		return
	}
	added, removed := given.Member.Flags()&^wanted.Member.Flags(), wanted.Member.Flags()&^given.Member.Flags()
	if added&symbols.Static != 0 && !yield(Misfit{Kind: MadeStatic}) {
		return
	}
	if removed&symbols.Static != 0 && !yield(Misfit{Kind: NoLongerStatic}) {
		return
	}
	if given.Abstract && !wanted.Abstract && !yield(Misfit{Kind: MadeAbstract}) {
		return
	}
	if removed&symbols.ByRef != 0 {
		yield(Misfit{Kind: ReturnsByValue})
	}
}

// Parameters compares what the two can be called with.
func (f Fitting) Parameters(given, wanted Signature) iter.Seq[Misfit] {
	return func(yield func(Misfit) bool) { f.parameters(given, wanted, yield) }
}

func (f Fitting) parameters(given, wanted Signature, yield func(Misfit) bool) {
	own, other := given.Member, wanted.Member
	variadic := false
	for i := range other.NumParams() {
		if i >= own.NumParams() {
			if !yield(Misfit{Kind: MissesParameter, At: i + 1, Param: other.Param(i)}) {
				return
			}
			continue
		}
		spreads := other.Param(i).Flags()&symbols.Variadic != 0
		variadic = variadic || spreads
		if !f.parameter(given, wanted, i, yield) {
			return
		}
		if !spreads && own.Param(i).Flags()&symbols.Variadic != 0 && f.Version >= token.PHP80 {
			break
		}
	}
	for i := other.NumParams(); i < own.NumParams(); i++ {
		m := Misfit{Kind: RequiresParameter, At: i + 1, Param: own.Param(i)}
		switch {
		case i == own.NumParams()-1 && variadic && m.Param.Flags()&symbols.Variadic == 0:
			m.Kind = NoLongerVariadic
		case own.optionalFrom(i):
			continue
		}
		if !yield(m) {
			return
		}
	}
}

// parameter compares the parameters at a place that both have.
func (f Fitting) parameter(given, wanted Signature, i int, yield func(Misfit) bool) (more bool) {
	own, other := given.Member, wanted.Member
	c, p := own.Param(i), other.Param(i)
	misfit := func(kind MisfitKind) bool { return yield(Misfit{Kind: kind, At: i + 1, Param: c}) }
	added, removed := c.Flags()&^p.Flags(), p.Flags()&^c.Flags()
	if added&symbols.ByRef != 0 && !misfit(TakesByReference) || removed&symbols.ByRef != 0 && !misfit(TakesByValue) {
		return false
	}
	optional := own.optionalFrom(i)
	switch last := own.NumParams() == i+1; {
	case removed&symbols.Variadic != 0 && last:
		if more := misfit(NoLongerVariadic); !more || !optional {
			return more
		}
	case removed&symbols.Variadic != 0 && !optional:
		return misfit(RequiresParameter)
	case added&symbols.Variadic != 0 && f.Version < token.PHP80:
		return misfit(MakesVariadic)
	case added&symbols.Variadic != 0:
		for j := i; j < other.NumParams(); j++ {
			if !f.argument(given, wanted, i, j, yield) {
				return false
			}
		}
		return true
	}
	if other.optionalFrom(i) && !optional && !misfit(RequiresParameter) {
		return false
	}
	return f.argument(given, wanted, i, i, yield)
}

// argument compares the type of parameter i with that of the wanted parameter j.
func (f Fitting) argument(given, wanted Signature, i, j int, yield func(Misfit) bool) (more bool) {
	c := given.Member.Param(i)
	if c.Native().IsNil() || c.Native().Kind() == types.KindMixed {
		return true
	}
	own, other := f.seen(given, c.Native()), f.Arena.Mixed(types.MixedAny)
	if native := wanted.Member.Param(j).Native(); !native.IsNil() {
		other = f.seen(wanted, native)
	}
	return !f.Types.Refuses(own, other) || yield(Misfit{Kind: RefusesArgument, At: i + 1, Param: c, Given: own, Wanted: other})
}

// Renames gives the parameters that a call by the names of the wanted one does not find. PHP lets a
// method rename those of the one it overrides, so Misfits leaves them out.
func (f Fitting) Renames(given, wanted Signature) iter.Seq[Misfit] {
	return func(yield func(Misfit) bool) { f.renames(given, wanted, yield) }
}

func (f Fitting) renames(given, wanted Signature, yield func(Misfit) bool) {
	if wanted.Member.Flags()&symbols.Positional != 0 {
		return
	}
	for i := range min(given.Member.NumParams(), wanted.Member.NumParams()) {
		c, p := given.Member.Param(i), wanted.Member.Param(i)
		if c.Name() != p.Name() && c.Flags()&symbols.Variadic == 0 && !yield(Misfit{Kind: RenamesParameter, At: i + 1, Param: c, Instead: p}) {
			return
		}
	}
}

// Returns compares the types that the two return, of which there is one misfit at most.
func (f Fitting) Returns(given, wanted Signature) iter.Seq[Misfit] {
	return func(yield func(Misfit) bool) { f.returns(given, wanted, yield) }
}

func (f Fitting) returns(given, wanted Signature, yield func(Misfit) bool) {
	if wanted.Member.Native().IsNil() {
		return
	}
	own, other := types.Type{}, f.seen(wanted, wanted.Member.Native())
	returned := f.Arena.Mixed(types.MixedAny)
	if native := given.Member.Native(); !native.IsNil() {
		own = f.seen(given, native)
		returned = own
	}
	if other.Kind() == types.KindMixed {
		if !own.IsNil() && own.Kind() != types.KindVoid {
			return
		}
	} else if !f.Types.Refuses(other, returned) {
		return
	}
	yield(Misfit{Kind: ReturnsOther, Given: own, Wanted: other})
}

func (f Fitting) seen(s Signature, declared types.Type) types.Type {
	if s.Seen == nil {
		return declared
	}
	return s.Seen.InClass(f.Arena, declared)
}

// Signature gives a function as its callers see it.
func (m Member) Signature() Signature { return Signature{Member: m, Visibility: m.Visibility()} }

// Signature gives a method as the class sees it on which it was looked up.
func (l *Lookup) Signature() Signature {
	return Signature{Member: l.Member(), Visibility: l.Visibility(), Abstract: l.Abstract(), Seen: l}
}

// Abstract tells whether a class has to declare the method.
func (l Lookup) Abstract() bool {
	return l.Member().Flags()&symbols.Abstract != 0 || l.Declaring().Kind() == symbols.Interface
}

func (m Member) optionalFrom(i int) bool {
	for ; i < m.NumParams(); i++ {
		if m.Param(i).Flags()&symbols.Optional == 0 {
			return false
		}
	}
	return true
}
