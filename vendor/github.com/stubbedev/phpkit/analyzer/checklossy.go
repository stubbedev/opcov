package analyzer

import (
	"fmt"
	"math"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgImplicitStringCast = "%s is converted to a string by its __toString() method"
	msgArrayToNumber      = "%s of %s gives 0 or 1, depending on whether the array is empty"
	msgFractionDropped    = "%s converts %s to an int, which loses part of its value"
	syntaxLossyOperand    = "%s converting %s to an int, which loses part of its value,"
)

func (a *Analyzer) arrayToNumber(t types.Type, conversion string, at ast.Span) {
	if t.IsNil() || !a.enabled.has(RiskyCast) || !a.anyOf(t, isArray) || !a.allOf(t, a.countable) {
		return
	}
	a.breach(RiskyCast, at, msgArrayToNumber, conversion, t.Describe())
}

func (a *Analyzer) countable(atom types.Type) bool { return !isObject(atom) && !isUnknown(atom) }

var integerOperators = [token.NumKinds]bool{
	token.Percent: true, token.Ampersand: true, token.BitwiseOr: true, token.BitwiseXor: true, token.ShiftLeft: true, token.ShiftRight: true,
}

func (a *Analyzer) fractionDropped(op token.Kind, t types.Type, at ast.Span) {
	a.provenInteger(op.Text(), t, at)
	loses := func(atom types.Type) bool { return losesAsInt(atom) || op != token.Tilde && fractional(atom) }
	switch {
	case t.IsNil():
	case a.enabled.has(ImplicitFloatToIntCast) && a.anyOf(t, losesAsInt):
		a.breach(ImplicitFloatToIntCast, at, msgFractionDropped, op.Text(), t.Describe())
	case a.reports(codes(DeprecatedSyntax)) && a.allOf(t, loses):
		a.deprecatedSyntax(at, fmt.Sprintf(syntaxLossyOperand, op.Text(), t.Describe()), token.PHP81)
	}
}

func losesAsInt(atom types.Type) bool {
	if atom.Kind() != types.KindFloatLit {
		return false
	}
	f := atom.FloatValue()
	return math.Trunc(f) != f || f < math.MinInt64 || f >= -math.MinInt64
}

func (a *Analyzer) coercedToString(declared, given types.Type, at ast.Span) {
	if !a.strictTypes && a.enabled.has(ImplicitStringCast) && a.anyOf(declared, isPlainString) {
		a.objectToString(declared, given, at)
	}
}

func (a *Analyzer) objectToString(accepted, given types.Type, at ast.Span) {
	if !a.enabled.has(ImplicitStringCast) || a.inAnonymousClass() {
		return
	}
	if object, ok := a.convertedObject(accepted, given); ok {
		a.breach(ImplicitStringCast, at, msgImplicitStringCast, object)
	}
}

func (a *Analyzer) convertedObject(accepted, given types.Type) (types.Type, bool) {
	for atom := range given.Atoms() {
		if atom.Kind() == types.KindNamed && !a.check.Contains(accepted, atom) && a.convertible(atom) {
			return atom, true
		}
	}
	return types.Type{}, false
}
