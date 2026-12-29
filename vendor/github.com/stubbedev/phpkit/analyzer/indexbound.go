package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	// withinDim stands in place of a key for the arrays of which a variable stays below the
	// count. Followed by that variable, it stands in the array for how far that is, so that a
	// write to either of them, and all else that forgets the items, forgets it.
	withinDim = dimOpen + "\\within\\"

	// atCount is the margin of the count of an array itself, and lastIndex that of the last
	// index of a list.
	atCount   = -1
	lastIndex = 0
)

// indexMargin tells that a number is below the count of an array, or the length of a string, by
// more than the margin.
type indexMargin struct {
	array string
	by    int64
}

func (a *Analyzer) provesIndexes() bool { return a.enabled.has(UnprovenOffset) }

// tellsMargin tells whether a path holds how far an index stays below a count. That is what is
// known of the index and no value of it, so that another margin rules nothing out.
func (a *Analyzer) tellsMargin(v *variable) bool {
	return v.path && a.provesIndexes() && isMarginKey(v.name)
}

func isMarginKey(name string) bool { return strings.Contains(name, withinDim) }

// appendMargins lists the arrays that an expression certainly stays within, or just above.
func (a *Analyzer) appendMargins(margins []indexMargin, e ast.Expr, s *scope) []indexMargin {
	switch e.Kind() {
	case ast.KindVariable:
		return a.appendMarginsOf(margins, ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)), s)
	case ast.KindPropertyFetch:
		if name, ok := a.pathOf(e); ok {
			return a.appendMarginsOf(margins, name, s)
		}
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](e); as.Op() == token.Equals && !as.ByRef() {
			return a.appendMargins(margins, as.Target(), s)
		}
	case ast.KindUnary:
		if operand, _, steps := stepped(e); steps {
			return a.appendMargins(margins, operand, s)
		}
	case ast.KindPostfix:
		return a.appendMarginsBefore(margins, ast.Narrow[ast.Postfix](e), s)
	case ast.KindCall:
		if of, ok := a.measured(e, s); ok {
			return a.appendMarginsOf(append(margins, indexMargin{array: of, by: atCount}), of, s)
		}
		return a.appendLeastMargins(margins, e, s)
	case ast.KindBinary:
		return a.appendSumMargins(margins, ast.Narrow[ast.Binary](e), s)
	}
	return margins
}

// appendLeastMargins lists the arrays of all numbers that min() chooses from.
func (a *Analyzer) appendLeastMargins(margins []indexMargin, call ast.Expr, s *scope) []indexMargin {
	name, args, ok := a.calledFunction(call)
	if !ok || name != functionMin || args.Args().Len() < 2 {
		return margins
	}
	from := len(margins)
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !pure(arg.Value()) || !a.allOf(a.typeHeld(arg.Value(), s), isInt) {
			return margins[:from]
		}
		margins = a.appendMargins(margins, arg.Value(), s)
	}
	return margins
}

// appendMarginsBefore lists the arrays that a variable stayed within before it was counted up or
// down.
func (a *Analyzer) appendMarginsBefore(margins []indexMargin, step ast.Postfix, s *scope) []indexMargin {
	from := len(margins)
	margins = a.appendMargins(margins, step.Operand(), s)
	for i := range margins[from:] {
		if step.Op() == token.Increment {
			margins[from+i].by++
		} else {
			margins[from+i].by--
		}
	}
	return margins
}

func (a *Analyzer) appendSumMargins(margins []indexMargin, sum ast.Binary, s *scope) []indexMargin {
	of, _, most, ok := a.movedBy(sum, s)
	if !ok {
		return margins
	}
	from := len(margins)
	margins = a.appendMargins(margins, of, s)
	for i := range margins[from:] {
		margins[from+i].by -= most
	}
	return margins
}

// movedBy takes a sum apart into an expression and the numbers of which one is added to it.
func (a *Analyzer) movedBy(sum ast.Binary, s *scope) (of ast.Expr, least, most int64, ok bool) {
	of, added := sum.Left(), sum.Right()
	switch sum.Op() {
	case token.Plus:
		if of.Kind() == ast.KindLiteral {
			of, added = added, of
		}
	case token.Minus:
	default:
		return ast.Expr{}, 0, 0, false
	}
	if !pure(added) {
		return ast.Expr{}, 0, 0, false
	}
	number, bounded := intBounds(a.typeHeld(added, s))
	if !bounded || !number.HasMin || !number.HasMax || max(-number.Min, number.Max) > maxCountedItems {
		return ast.Expr{}, 0, 0, false
	}
	if sum.Op() == token.Minus {
		return of, -number.Max, -number.Min, true
	}
	return of, number.Min, number.Max, true
}

// typeHeld gives the type of what was evaluated before. Reading a property may run code, which has
// run already and is not to write to the variables of the scope again.
func (a *Analyzer) typeHeld(e ast.Expr, s *scope) types.Type {
	if e.Kind() == ast.KindVariable || e.Kind() == ast.KindLiteral {
		return a.quietly(e, s).typ
	}
	return a.onBranch(e, s).typ
}

// measured gives the path of the array of which a call counts the items, or of the string of
// which it tells the length.
func (a *Analyzer) measured(call ast.Expr, s *scope) (string, bool) {
	name, args, ok := a.calledFunction(call)
	if !ok || args.Args().Len() != 1 {
		return token.TextNone, false
	}
	of, kind := args.Args().At(0).Value(), isArray
	switch name {
	case functionCount, functionSizeof:
	case functionStrlen:
		kind = isString
	default:
		return token.TextNone, false
	}
	if !a.narrowable(of) || !a.allOf(a.typeHeld(of, s), kind) {
		return token.TextNone, false
	}
	return a.pathKey(of), true
}

func (a *Analyzer) appendMarginsOf(margins []indexMargin, name string, s *scope) []indexMargin {
	arrays := s.findKey(a.arraysAbove(name))
	if arrays < 0 {
		return margins
	}
	for array := range s.vars.at(arrays).typ.Atoms() {
		if by, ok := a.marginOf(array.Literal(), name, s); ok {
			margins = append(margins, indexMargin{array: array.Literal(), by: by})
		}
	}
	return margins
}

// arraysAbove gives the key of the arrays of which a variable stays below the count. It holds
// until the next one is built, as that of the margin does.
func (a *Analyzer) arraysAbove(index string) []byte {
	a.keyBuf = append(append(append(a.keyBuf[:0], index...), withinDim...), token.CharRightBracket)
	return a.keyBuf
}

func (a *Analyzer) marginKey(array, index string) []byte {
	a.keyBuf = append(append(append(a.keyBuf[:0], array...), withinDim...), token.TextVariablePrefix...)
	a.keyBuf = append(append(a.keyBuf, index...), token.CharRightBracket)
	return a.keyBuf
}

func (a *Analyzer) marginOf(array, index string, s *scope) (int64, bool) {
	held := s.findKey(a.marginKey(array, index))
	if held < 0 {
		return 0, false
	}
	by, bounded := intBounds(s.vars.at(held).typ)
	return by.Min, bounded && by.HasMin
}

// marginsLeft gives the margins that a write to an item of an array leaves as they are: how far
// others stay below its count, and where that stays the same, how far it is below other counts.
func (a *Analyzer) marginsLeft(w dimWrite, s *scope) []variable {
	var margins []variable
	s.vars.readBy(w.container, &keptItems{container: w.container}, func(_ int, v *variable) {
		array, index, ok := strings.Cut(v.name, withinDim)
		if !ok {
			return
		}
		index = strings.TrimPrefix(strings.TrimSuffix(index, dimClose), token.TextVariablePrefix)
		below := array == w.container && index != token.TextNone
		own := array == w.container && index == token.TextNone || index == w.container
		if below || own && w.count == countStays {
			margins = append(margins, *v)
		}
	})
	return margins
}

// keepsWithin remembers how far a variable stays below the counts of arrays, but of none that
// other code may write to.
func (a *Analyzer) keepsWithin(name string, margins []indexMargin, s *scope) {
	if len(margins) == 0 || s.reachedElsewhere(variableOf(name)) {
		return
	}
	for _, m := range margins {
		if m.by < atCount || m.array == name || pathUnder(m.array, name) || indexedBy(m.array, name) || s.reachedElsewhere(variableOf(m.array)) {
			continue
		}
		if by, ok := a.marginOf(m.array, name, s); ok && by >= m.by {
			continue
		}
		s.narrowPath(a.arena.TextOf(a.marginKey(m.array, name)), documented(a.arena.IntLit(m.by)))
		arrays, above := a.arena.StringLit(m.array), a.arraysAbove(name)
		if known := s.findKey(above); known >= 0 {
			arrays = a.arena.Union(s.vars.at(known).typ, arrays)
		}
		s.narrowPath(a.arena.TextOf(above), documented(arrays))
	}
}

// indexAssigned remembers how far a variable stays below the counts of arrays that was assigned
// a count, or something that stays below one. What tells of its old value is forgotten.
func (a *Analyzer) indexAssigned(v ast.Variable, as ast.Assign, s *scope) {
	if !a.provesIndexes() || as.Op() != token.Equals || as.ByRef() {
		return
	}
	var marginsBuf [aliasBuffer]indexMargin
	a.keepsWithin(ast.VariableName(a.src.Text, v), a.appendMargins(marginsBuf[:0], as.Value(), s), s)
}

// indexStepped keeps for a variable that is counted up or down what is known of it before. One
// that is counted down stays where it was, so that a loop leaves it alike.
func (a *Analyzer) indexStepped(name string, op token.Kind, s *scope, step func()) {
	var marginsBuf [aliasBuffer]indexMargin
	margins := marginsBuf[:0]
	if a.provesIndexes() {
		margins = a.appendMarginsOf(margins, name, s)
	}
	step()
	for i := range margins {
		if op == token.Increment {
			margins[i].by--
		} else if margins[i].by < lastIndex {
			margins[i].by++
		}
	}
	a.keepsWithin(name, margins, s)
}

// indexesBelow learns from a comparison how far a variable stays below the counts of arrays.
func (a *Analyzer) indexesBelow(b ast.Binary, s *scope, truthy bool) {
	if !a.provesIndexes() {
		return
	}
	index, limit, op := b.Left(), b.Right(), b.Op()
	if op == token.GreaterThan || op == token.IsGreaterOrEqual {
		index, limit, op = limit, index, flipped[op]
	}
	if !truthy {
		index, limit, op = limit, index, flipped[negated[op]]
	}
	below := int64(0)
	if op == token.LessThan {
		below = 1
	}
	a.staysBelow(index, limit, below, s)
}

// countsEqual learns from two numbers that are the same how far each stays below the counts
// that the other does.
func (a *Analyzer) countsEqual(b ast.Binary, s *scope) {
	if a.provesIndexes() {
		a.staysBelow(b.Left(), b.Right(), 0, s)
		a.staysBelow(b.Right(), b.Left(), 0, s)
	}
}

// staysBelow remembers that a variable, or the count of one, is less than a limit by some
// number, or as much where that is 0.
func (a *Analyzer) staysBelow(index, limit ast.Expr, below int64, s *scope) {
	if sum, ok := ast.As[ast.Binary](index); ok {
		of, least, _, moves := a.movedBy(sum, s)
		if !moves {
			return
		}
		index, below = of, below+least
	}
	if operand, _, steps := stepped(index); steps && index.Kind() == ast.KindUnary {
		index = operand
	}
	name, ok := a.boundedName(assigned(index), s)
	if !ok {
		return
	}
	if as, ok := ast.As[ast.Assign](limit); ok && a.pathKey(as.Target()) == name {
		return
	}
	var marginsBuf [aliasBuffer]indexMargin
	margins := a.appendMargins(marginsBuf[:0], limit, s)
	for i := range margins {
		margins[i].by += below
	}
	a.keepsWithin(name, margins, s)
}

// keyIterated remembers that the key of a list stays below its count, unless the loop writes to
// the list, of which it goes through a copy.
func (a *Analyzer) keyIterated(f ast.Foreach, key string, s *scope) {
	list, ok := ast.As[ast.Variable](f.Subject())
	if !a.provesIndexes() || !ok || !a.allOf(a.quietly(f.Subject(), s).typ, types.Type.IsList) {
		return
	}
	name := ast.VariableName(a.src.Text, list)
	if !a.writesVariable(f.Body().Node(), name) {
		a.keepsWithin(key, []indexMargin{{array: name, by: lastIndex}}, s)
	}
}

// boundedName gives the variable or the property that holds an index, or the variable that is
// counted.
func (a *Analyzer) boundedName(index ast.Expr, s *scope) (string, bool) {
	if index.Kind() == ast.KindPropertyFetch {
		name, ok := a.pathOf(index)
		return name, ok && a.allOf(a.typeHeld(index, s), isInt)
	}
	if v, ok := ast.As[ast.Variable](index); ok {
		return ast.VariableName(a.src.Text, v), a.allOf(a.quietly(index, s).typ, isInt)
	}
	of, ok := a.measured(index, s)
	return of, ok && variableOf(of) == of
}

// provesIndex tells whether an index that is looked up is one that a list or a string has.
func (a *Analyzer) provesIndex(atom, key types.Type, l offsetLookup) bool {
	return l.in != nil && (atom.IsList() || isString(atom)) && a.staysBelowCount(l.read, key, lastIndex, l.in)
}

// staysBelowCount tells whether an index certainly is below the count of an array, or the
// length of a string, by more than a margin and not negative.
func (a *Analyzer) staysBelowCount(read ast.ArrayDimFetch, key types.Type, margin int64, s *scope) bool {
	within, ok := intBounds(key)
	if !ok || !within.HasMin || within.Min < 0 || !a.narrowable(read.Array()) {
		return false
	}
	path := a.pathKey(read.Array())
	var marginsBuf [aliasBuffer]indexMargin
	for _, m := range a.appendMargins(marginsBuf[:0], read.Dim(), s) {
		if m.array == path && m.by >= margin {
			return true
		}
	}
	size, known := a.sizeOf(read.Array(), s)
	least, bounded := intBounds(size.typ)
	return known && bounded && least.HasMin && within.HasMax && within.Max+margin < least.Min
}
