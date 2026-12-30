package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// writeEffect tells what a write may do to what a property holds.
type writeEffect uint8

const (
	replacesValue writeEffect = iota
	// writesInto writes an item, which leaves an object where it is.
	writesInto
	// fillsNull writes with ??=, which leaves what is not null as it is.
	fillsNull
)

func writeEffectOf(by ast.Node, target ast.Expr) writeEffect {
	if target.Kind() == ast.KindArrayDimFetch {
		return writesInto
	}
	if as, ok := ast.As[ast.Assign](by); ok && as.Op() == token.CoalesceEqual && as.Target().ID() == target.ID() {
		return fillsNull
	}
	return replacesValue
}

// leftByWrite tells whether a value is what a property still holds after a write to it.
func (a *Analyzer) leftByWrite(held valued, write writeEffect) bool {
	if write == replacesValue || held.missable || !a.neverNull(held.typ) || !held.native.IsNil() && !a.neverNull(held.native) {
		return false
	}
	return write == fillsNull || a.allOf(held.typ, isObject) && (held.native.IsNil() || a.allOf(held.native, isObject))
}

// staticLeftByWrite tells whether what is known of a static property, or of something in it, is still
// so after a write to it. Of an object that has an item written nothing else is.
func (a *Analyzer) staticLeftByWrite(owner, member string, write writeEffect, s *scope) bool {
	name, tail := splitLabel(strings.TrimPrefix(member, token.TextVariablePrefix))
	if !namesProperty(member) || write == writesInto && tail != token.TextNone {
		return false
	}
	held, ok := s.get(a.arena.Text(owner, token.TextDoubleColon, token.TextVariablePrefix, name))
	return ok && !held.maybe && a.leftByWrite(held.valued, write)
}

// propertyLeftByWrite tells the same of a path that ends in a property of some object.
func (a *Analyzer) propertyLeftByWrite(path, property string, write writeEffect, s *scope) bool {
	if property == token.TextNone || !strings.HasSuffix(path, property) || !strings.HasSuffix(path[:len(path)-len(property)], pathSeparator) {
		return false
	}
	held, ok := s.get(path)
	return ok && !held.maybe && a.leftByWrite(held.valued, write)
}
