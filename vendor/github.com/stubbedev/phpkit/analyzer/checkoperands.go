package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionBinDec = "bindec"
	functionHexDec = "hexdec"
	functionOctDec = "octdec"

	msgAbsentJoined   = "%s is joined to a string, and %s becomes an empty string"
	msgNumbersMixed   = "%s converts %s and %s to one type of number"
	msgNumberAsString = "%s converts %s to a string"
)

var (
	absentJoinedCodes     = codes(PossiblyNullConcatenation, PossiblyFalseConcatenation)
	convertedOperandCodes = absentJoinedCodes.union(codes(ImplicitNumberConversion))
)

type valuedOperand struct {
	typ  types.Type
	expr ast.Expr
}

func (a *Analyzer) convertedOperands(op token.Kind, l, r valuedOperand, at ast.Span) {
	if a.quiet > 0 || op != token.Dot && !numericOperators[op] || l.typ.IsNil() || r.typ.IsNil() || !a.reports(convertedOperandCodes) {
		return
	}
	if op == token.Dot {
		a.absentJoined(l)
		a.absentJoined(r)
	}
	if !a.insideKnownClass() {
		return
	}
	switch {
	case op == token.Dot:
		a.numberAsString(op, l)
		a.numberAsString(op, r)
	case op != token.Pow && a.mixesNumbers(l, r) && !a.convertedFrom(at.Start):
		a.breach(ImplicitNumberConversion, at, msgNumbersMixed, op.Text(), l.typ.Describe(), r.typ.Describe())
	}
}

func (a *Analyzer) convertedFrom(start uint32) bool {
	for i := len(a.issues) - 1; i >= 0 && a.issues[i].Span.Start >= start; i-- {
		if a.issues[i].Code == ImplicitNumberConversion && a.issues[i].Span.Start == start {
			return true
		}
	}
	return false
}

func (a *Analyzer) numberAsString(op token.Kind, o valuedOperand) {
	if !o.typ.Benevolent() && a.anyOf(o.typ, lossyAsString) {
		a.breach(ImplicitNumberConversion, o.expr.Span(), msgNumberAsString, op.Text(), o.typ.Describe())
	}
}

func lossyAsString(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindBool, types.KindTrue, types.KindNumeric:
		return true
	}
	return isFloat(atom)
}

func (a *Analyzer) mixesNumbers(l, r valuedOperand) bool {
	if l.typ.Benevolent() || r.typ.Benevolent() || a.assignedFrom(l.expr, a.parsesInteger) || a.assignedFrom(r.expr, a.parsesInteger) {
		return false
	}
	for left := range l.typ.Atoms() {
		for right := range r.typ.Atoms() {
			if x, y := numberSort(left), numberSort(right); x != noNumber && y != noNumber && (x != y || x == anyNumber) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) parsesInteger(e ast.Expr) bool {
	name, _, ok := a.calledFunction(e)
	return ok && (name == functionBinDec || name == functionHexDec || name == functionOctDec)
}

type numericSort uint8

const (
	noNumber numericSort = iota
	intNumber
	floatNumber
	anyNumber
)

func numberSort(atom types.Type) numericSort {
	switch {
	case isInt(atom):
		return intNumber
	case isFloat(atom):
		return floatNumber
	case numericString(atom), atom.Kind() == types.KindNumeric:
		return anyNumber
	}
	return noNumber
}

func (a *Analyzer) absentJoined(o valuedOperand) {
	if o.typ.Benevolent() {
		return
	}
	null, no := a.anyOf(o.typ, isNull), a.anyOf(o.typ, isFalseAtom)
	if !null && !no || a.provenElsewhere(o.expr) {
		return
	}
	if null {
		a.breach(PossiblyNullConcatenation, o.expr.Span(), msgAbsentJoined, o.typ.Describe(), token.TextNull)
	}
	if no {
		a.breach(PossiblyFalseConcatenation, o.expr.Span(), msgAbsentJoined, o.typ.Describe(), token.TextFalse)
	}
}

func (a *Analyzer) provenElsewhere(operand ast.Expr) bool {
	v, ok := ast.As[ast.Variable](operand)
	if !ok {
		name, _, called := a.calledFunction(operand)
		return called && name == functionArrayReduce
	}
	if a.fn.lambda && (a.fn.head.closure == (ast.Span{}) || !a.infersFromValidParts()) {
		return true
	}
	proven := false
	proves := func(e ast.Expr) {
		w, ok := ast.As[ast.Variable](e)
		proven = proven || ok && ast.VariableName(a.src.Text, w) == ast.VariableName(a.src.Text, v)
	}
	ast.Walk(a.fn.body, func(n ast.Node) bool {
		if proven || n.Span().Start >= operand.Span().Start {
			return false
		}
		switch n.Kind() {
		case ast.KindArg:
			proves(ast.Narrow[ast.Arg](n).Value())
		case ast.KindBinary:
			if b := ast.Narrow[ast.Binary](n); b.Op() == token.IsEqual || b.Op() == token.IsNotEqual {
				proves(b.Left())
				proves(b.Right())
			}
		}
		return true
	})
	return proven
}

var formattedFrom = map[string]int{token.TextSprintf: 1, functionPrintf: 1, functionFprintf: 2}

type formattedChecking struct{}

func (formattedChecking) Callees() []Callee { return calleesOf(formattedFrom) }

func (formattedChecking) CheckCall(c Call) {
	if !c.from.reports(absentJoinedCodes) {
		return
	}
	for i := formattedFrom[c.Callee.Name]; i < len(c.args); i++ {
		if arg := c.args[i]; !arg.unpack {
			c.from.absentJoined(valuedOperand{arg.typ, arg.value})
		}
	}
}
