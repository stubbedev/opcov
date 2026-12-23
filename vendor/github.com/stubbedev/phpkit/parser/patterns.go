package parser

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// pattern checks what an array on the left of an assignment, or the target of
// a foreach, is made of.
func (p *parser) pattern(list ast.List) {
	keyed, settled, found := false, false, false
	for _, item := range list.Items().All() {
		if !item.IsNil() {
			keyed = !item.Key().IsNil()
			break
		}
	}
	for _, item := range list.Items().All() {
		switch {
		case item.IsNil():
			if keyed && !settled {
				p.errorAt(list.Span(), msgKeyedPatternGap)
				settled = true
			}
			continue
		case item.Unpack():
			p.errorAt(item.Span(), msgPatternUnpack)
		case keyed == item.Key().IsNil() && !settled:
			p.errorAt(item.Span(), msgPatternKeys)
			settled = true
		}
		found = true
		p.nestedPattern(list, item.Value())
	}
	if !found {
		p.errorAt(list.Span(), msgEmptyPattern)
	}
}

func (p *parser) nestedPattern(outer ast.List, value ast.Expr) {
	switch value.Kind() {
	case ast.KindArray:
		p.errorAt(value.Span(), msgArrayPattern)
	case ast.KindList:
		inner := ast.Narrow[ast.List](value)
		if inner.Short() != outer.Short() {
			p.errorAt(value.Span(), msgPatternStyles)
		}
		p.pattern(inner)
	}
}

func references(list ast.List) bool {
	for _, item := range list.Items().All() {
		if item.IsNil() {
			continue
		}
		if inner, ok := ast.As[ast.List](item.Value()); item.ByRef() || ok && references(inner) {
			return true
		}
	}
	return false
}

// referencedBy checks the value of a pattern that takes references.
func (p *parser) referencedBy(target, value ast.Expr) {
	list, ok := ast.As[ast.List](target)
	switch {
	case !ok || !references(list) || value.Kind() == ast.KindBadExpr:
	case !isVariable(value):
		p.errorAt(value.Span(), msgReferenceToValue)
	default:
		p.referTo(value)
	}
}

func (p *parser) referTo(value ast.Expr) {
	switch {
	case nullsafe(value):
		p.errorAt(value.Span(), msgNullsafeReference)
	case p.isGlobals(value):
		p.errorAt(value.Span(), msgGlobalsReference)
	default:
		p.writeWithin(value)
	}
}

func (p *parser) writeTo(e ast.Expr) {
	if list, ok := ast.As[ast.List](e); ok {
		for _, item := range list.Items().All() {
			if !item.IsNil() {
				p.writeTo(item.Value())
			}
		}
		return
	}
	switch {
	case isCall(e):
		p.errorAt(e.Span(), msgCallWrite)
	case nullsafe(e):
		p.errorAt(e.Span(), msgNullsafeWrite)
	case p.isGlobals(e):
		p.errorAt(e.Span(), msgGlobalsWrite)
	default:
		p.writeWithin(e)
	}
}

func isConstant(e ast.Expr) bool {
	return e.Kind() == ast.KindConstFetch || e.Kind() == ast.KindClassConstFetch
}

// writeWithin checks what the offsets and properties of a written place are
// taken of.
func (p *parser) writeWithin(e ast.Expr) {
	outermost, ofObject := true, false
	for ; ; outermost = false {
		switch e.Kind() {
		case ast.KindArrayDimFetch:
			dim := ast.Narrow[ast.ArrayDimFetch](e)
			e = dim.Array()
			if dim.Dim().IsNil() && p.isGlobals(e) {
				p.errorAt(dim.Span(), msgGlobalsAppend)
			}
		case ast.KindPropertyFetch:
			e, ofObject = ast.Narrow[ast.PropertyFetch](e).Object(), true
		default:
			if !outermost && !isVariable(e) && (!ofObject || p.version < token.PHP86 || !isConstant(e)) && e.Kind() != ast.KindBadExpr {
				p.errorAt(e.Span(), msgTemporaryWrite)
			}
			return
		}
	}
}

// readOffsets checks a place that is read without creating it.
func (p *parser) readOffsets(e ast.Expr, message string) {
	for {
		switch e.Kind() {
		case ast.KindArrayDimFetch:
			dim := ast.Narrow[ast.ArrayDimFetch](e)
			if dim.Dim().IsNil() {
				p.errorAt(dim.Span(), message)
				return
			}
			e = dim.Array()
		case ast.KindPropertyFetch:
			e = ast.Narrow[ast.PropertyFetch](e).Object()
		default:
			return
		}
	}
}

func (p *parser) isGlobals(e ast.Expr) bool {
	return p.version >= token.PHP81 && e.Kind() == ast.KindVariable && e.Span().Text(p.src) == token.TextVariablePrefix+token.TextGlobals
}

func (p *parser) issetOperand(e ast.Expr) {
	if isVariable(e) && !isCall(e) {
		p.readOffsets(e, msgAppendRead)
	} else if e.Kind() != ast.KindBadExpr {
		p.errorAt(e.Span(), msgIssetExpression)
	}
}
