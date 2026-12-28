package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// fault is what is wrong with a value, in the terms Psalm names its issue types
// by: PossiblyNullArgument and ArgumentTypeCoercion are both arguments that do
// not fit, and a comment that names the one leaves the other reported.
type fault uint8

const (
	faultMixed fault = iota
	faultMixedInside
	faultNull
	faultPossiblyNull
	faultFalse
	faultPossiblyFalse
	faultWider
	faultPossible
	faultCertain
	numFaults
)

type faults uint16

func faultSet(fs ...fault) faults {
	var set faults
	for _, f := range fs {
		set |= 1 << f
	}
	return set
}

func (s faults) has(f fault) bool { return s&(1<<f) != 0 }

const (
	psalmPrefixMixed         = "Mixed"
	psalmPrefixPossiblyNull  = "PossiblyNull"
	psalmPrefixPossiblyFalse = "PossiblyFalse"
	psalmPrefixPossibly      = "Possibly"
	psalmPrefixNullable      = "Nullable"
	psalmPrefixFalsable      = "Falsable"
	psalmPrefixNull          = "Null"
	psalmPrefixFalse         = "False"
	psalmPrefixInvalid       = "Invalid"
	psalmSuffixReturnType    = "ReturnType"
	psalmSubjectArgument     = "Argument"
	psalmSubjectReturn       = "Return"
	psalmSubjectArrayAccess  = "ArrayAccess"
)

var faultPrefixes = [...]struct {
	text   string
	faults faults
}{
	{psalmPrefixMixed, faultSet(faultMixed)},
	{psalmPrefixPossiblyNull, faultSet(faultPossiblyNull)},
	{psalmPrefixPossiblyFalse, faultSet(faultPossiblyFalse)},
	{psalmPrefixPossibly, faultSet(faultPossible)},
	{psalmPrefixNullable, faultSet(faultNull, faultPossiblyNull)},
	{psalmPrefixFalsable, faultSet(faultFalse, faultPossiblyFalse)},
	{psalmPrefixNull, faultSet(faultNull)},
	{psalmPrefixFalse, faultSet(faultFalse)},
	{psalmPrefixInvalid, faultSet(faultNull, faultPossiblyNull, faultFalse, faultPossiblyFalse, faultPossible, faultCertain)},
}

var faultNames = map[string]faults{
	psalmNullReference:               faultSet(faultNull, faultPossiblyNull),
	psalmInvalidReturnStatement:      faultSet(faultPossible, faultCertain),
	psalmLessSpecificReturnStatement: faultSet(faultWider),
	psalmInvalidScalarArgument:       0,
	psalmArgumentTypeCoercion:        faultSet(faultWider),
	psalmPropertyTypeCoercion:        faultSet(faultWider),
	psalmMixedArgumentTypeCoercion:   faultSet(faultMixedInside),
	psalmMixedPropertyTypeCoercion:   faultSet(faultMixedInside),
	psalmMixedReturnTypeCoercion:     faultSet(faultMixedInside),
}

func namedFaults(name string) faults {
	if named, ok := faultNames[name]; ok {
		return named
	}
	for _, prefix := range faultPrefixes {
		if strings.HasPrefix(name, prefix.text) {
			return prefix.faults
		}
	}
	return 0
}

type faultSubject struct {
	codes codeSet
	word  string
}

var (
	returnStatementCodes = codes(psalmReturnStatement...)
	arrayAccessCodes     = codes(InvalidArrayAccess, InvalidDestructuring)
	faultSubjects        = [...]faultSubject{
		{codes(psalmArgument...), psalmSubjectArgument},
		{returnStatementCodes, psalmSubjectReturn},
		{arrayAccessCodes, psalmSubjectArrayAccess},
		{codes(psalmPropertyValue...), token.TextNone},
		{codes(psalmOperand...), token.TextNone},
		{codes(InvalidArrayUnpacking), token.TextNone},
		{codes(psalmIterator...), token.TextNone},
		{codes(psalmFunctionCall...), token.TextNone},
		{codes(InvalidMethodCall, PossiblyInvalidMethodCall), token.TextNone},
		{codes(InvalidPropertyAccess, PossiblyInvalidPropertyAccess), token.TextNone},
	}
	possibleCodes = codes(PossiblyInvalidArgument, PossiblyInvalidReturnStatement, PossiblyInvalidPropertyAssignmentValue, PossiblyInvalidIterator,
		PossiblyInvalidFunctionCall, PossiblyInvalidMethodCall, PossiblyInvalidPropertyAccess)
)

func faultSubjectOf(c Code) (word string, ok bool) {
	for _, s := range faultSubjects {
		if s.codes.has(c) {
			return s.word, true
		}
	}
	return token.TextNone, false
}

func aboutSameSubject(name string, c Code) bool {
	word, ok := faultSubjectOf(c)
	return ok && strings.Contains(name, word) && !strings.HasSuffix(name, psalmSuffixReturnType)
}

func (a *Analyzer) faultsOf(i Issue) faults {
	misfit := faultCertain
	if possibleCodes.has(i.Code) {
		misfit = faultPossible
	}
	var found faults
	if _, ok := faultSubjectOf(i.Code); ok {
		given, declared := i.given()
		for _, t := range given {
			if !t.IsNil() {
				found |= a.valueFaults(t, declared, i.fitsAlone, misfit)
			}
		}
	}
	if found == 0 {
		return faultSet(misfit)
	}
	return found
}

func (a *Analyzer) valueFaults(given, declared types.Type, fitsAlone func(types.Type) bool, misfit fault) faults {
	if a.anyOf(given, isUnknown) {
		return faultSet(faultMixed)
	}
	var found faults
	for _, absent := range [...]struct {
		is              func(types.Type) bool
		typ             types.Type
		only, alongside fault
	}{{isNull, a.arena.Null(), faultNull, faultPossiblyNull}, {isFalseAtom, a.arena.False(), faultFalse, faultPossiblyFalse}} {
		switch {
		case !a.anyOf(given, absent.is) || !declared.IsNil() && a.check.Contains(declared, absent.typ):
		case a.allOf(given, absent.is):
			found |= faultSet(absent.only)
		default:
			found |= faultSet(absent.alongside)
		}
	}
	rest := a.filter(given, isPresent)
	switch {
	case rest.Kind() == types.KindNever || declared.IsNil() && a.allOf(rest, fitsAlone):
	case declared.IsNil():
		found |= faultSet(misfit)
	case a.accepts(declared, rest) == acceptsAll:
	case a.coercionOf(declared, rest) == coerced:
		found |= faultSet(faultMixedInside)
	case a.widerThan(rest, declared):
		found |= faultSet(faultWider)
	default:
		found |= faultSet(misfit)
	}
	return found
}

func (a *Analyzer) widerThan(given, declared types.Type) bool {
	return a.allOf(given, func(atom types.Type) bool {
		return a.accepts(declared, atom) == acceptsAll || a.anyOf(declared, func(d types.Type) bool { return a.check.Contains(atom, d) })
	})
}

func (i Issue) given() ([]types.Type, types.Type) {
	switch {
	case codeTable[i.Code].shape == shapeArgument, codeTable[i.Code].shape == shapeParameter:
		return i.types[1:], i.types[0]
	case returnStatementCodes.has(i.Code):
		return i.types[:1], i.types[1]
	}
	return i.types[:], types.Type{}
}

func (i Issue) fitsAlone(part types.Type) bool {
	switch i.Code {
	case InvalidOperand, NonNumericOperand, InvalidStepOperand:
		return isNumber(part) || i.subject.name == token.Dot.Text() && isScalar(part)
	case InvalidArrayAccess:
		return !isScalar(part) || isString(part)
	}
	return !isScalar(part)
}
