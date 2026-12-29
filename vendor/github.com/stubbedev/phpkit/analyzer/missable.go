package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// readsMissable tells whether an expression may give null only because an item that it reads
// is not there.
func (a *Analyzer) readsMissable(e ast.Expr, mark int) bool {
	switch e.Kind() {
	case ast.KindArrayDimFetch:
		d := ast.Narrow[ast.ArrayDimFetch](e)
		container := a.evaluated(d.Array(), mark)
		return container.missable || a.mayLackItem(container.typ, a.evaluated(d.Dim(), mark).typ)
	case ast.KindCall:
		callee := ast.Narrow[ast.Call](e).Callee()
		return callee.Kind() != ast.KindConstFetch && a.evaluated(callee, mark).yieldsMissable
	case ast.KindPropertyFetch:
		return a.evaluated(ast.Narrow[ast.PropertyFetch](e).Object(), mark).missable
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		object := a.evaluated(m.Object(), mark)
		return m.Nullsafe() && object.missable || a.givesPosition(m, object.typ)
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		return as.Op() == token.Equals && a.evaluated(as.Value(), mark).missable
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		return u.Op() == token.At && a.evaluated(u.Operand(), mark).missable
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op().Canonical() == token.Coalesce && a.evaluated(b.Right(), mark).missable
	}
	return false
}

// givesPosition tells whether a method gives what a generator or another iterator of PHP is at,
// which is null once it is past the end.
func (a *Analyzer) givesPosition(m ast.MethodCall, iterator types.Type) bool {
	name, named := codex.MemberName(m.Name(), a.src.Text)
	return named && givesPositionBy(name) && !iterator.IsNil() && a.anyOf(iterator, func(atom types.Type) bool {
		d := a.methodDeclared(MethodCall, atom, name, ast.Span{})
		return d.ok && a.cb.Builtin(d.member.File())
	})
}

func (a *Analyzer) mayLackItem(container, key types.Type) bool {
	if container.IsNil() || key.IsNil() {
		return false
	}
	key = a.arena.CastKey(key)
	return a.anyOf(a.unfolded(container), func(atom types.Type) bool {
		return elementless(atom) || isArray(atom) && !a.provesOffset(atom, key)
	})
}

func (a *Analyzer) orMissed(t types.Type, missable bool) types.Type {
	if !missable || t.IsNil() {
		return t
	}
	return a.arena.Union(t, a.arena.Null())
}

func (a *Analyzer) missableSince(mark int) bool {
	return slices.ContainsFunc(a.flow.evaluated[mark:], func(ev evaluation) bool { return ev.missable })
}

// unlessMissed leaves a test open that holds for a value and not for null in its place.
func (a *Analyzer) unlessMissed(truth types.Truth, args ast.ArgList, mark int) types.Truth {
	if truth == types.AlwaysTruthy && a.evaluated(args.Args().At(0).Value(), mark).missable {
		return types.MaybeTruthy
	}
	return truth
}

// refinedMissable refines a value that may be null for want of its item. What null does not
// pass is an item that is there, and what only null passes is null.
func (a *Analyzer) refinedMissable(v valued, r refinement) valued {
	held := a.refined(v.missing(false), r)
	switch {
	case held.typ.IsNil() || a.refinedType(a.arena.Null(), r).Kind() == types.KindNever:
		return held
	case held.typ.Kind() != types.KindNever:
		return held.missing(true)
	case v.certain():
		return certain(a.arena.Null()).missing(true)
	}
	return normalized(a.arena.Null(), held.native).missing(true)
}

// missed tells whether a value is known to be null, and only because its item is not there.
func (v valued) missed() bool { return v.missable && v.typ.Kind() == types.KindNull }

// missesWith tells whether one of two values that are joined may be missing. A null that is
// there stays one.
func (v valued) missesWith(other valued) bool {
	if v.typ.Kind() == types.KindNull && other.typ.Kind() == types.KindNull {
		return v.missable && other.missable
	}
	return v.missable || other.missable
}

func hasNull(t types.Type) bool {
	for atom := range t.Atoms() {
		if isNull(atom) || atom.Kind() == types.KindMixed && (atom.Mixed() == types.MixedAny || atom.Mixed() == types.MixedFalsy) {
			return true
		}
	}
	return false
}

// joinedMissable joins a value whose item is not there with another as one that may not be
// there, so that a test of an item leaves the item as it was after the test.
func joinedMissable(v, other valued, combine func(x, y types.Type) types.Type) (joined valued, ok bool) {
	switch {
	case v.missed() == other.missed():
		return valued{}, false
	case v.missed():
		v, other = other, v
	}
	if v.certain() && other.certain() || v.native.IsNil() {
		return v.missing(true), true
	}
	return normalized(v.typ, combine(v.native, other.native)).overflowing(v.overflows).doubting(v.doubted || other.doubted).missing(true), true
}

// yieldsAs tells whether a closure that returns the value gives null for want of an item: PHP
// checks what it returns against a native type.
func (v valued) yieldsAs(a *Analyzer, native types.Type, documented bool) bool {
	return v.missable && !documented && (native.IsNil() || a.refinedType(native, refinement{to: a.arena.Null()}).Kind() != types.KindNever)
}
