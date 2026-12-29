package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type conditionUse uint8

const (
	branching conditionUse = iota
	looping
)

type untrackedItem struct {
	path, base     string
	set, sought    bool
	then, rejected bool
}

func (a *Analyzer) untrackedItems(cond ast.Expr, s *scope, decides conditionUse) int {
	from := len(a.untracked)
	if !a.infersAsPsalm() || cond.Kind() == ast.KindAssign || decides == looping && conjoins(cond) {
		return from
	}
	known, rejectedKnown := branchesKnown(cond)
	ast.Walk(cond, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindArrayDimFetch:
		default:
			return true
		}
		item := ast.Narrow[ast.Expr](n)
		path, ok := a.pathOf(item)
		if !ok || s.tracks(path) {
			return true
		}
		base, beside, ok := a.unknownBase(item, cond, s)
		if !ok {
			return true
		}
		set := a.testsWhereSet(cond, path)
		a.untracked = append(a.untracked, untrackedItem{
			path: path, base: base, set: set, sought: beside && a.testsPresence(cond, path),
			then:     set || beside && known || a.testsBeforeLast(cond, path),
			rejected: set || beside && rejectedKnown && (literalOffset(item) || !a.testsMissing(cond, path)),
		})
		return true
	})
	return from
}

func (a *Analyzer) forgetUntracked(from int, then, rejected *scope) {
	for _, item := range a.untracked[from:] {
		if !item.then {
			then.untrack(item.path)
		}
		if !item.rejected {
			rejected.untrack(item.path)
		}
		if item.set {
			then.presentPath(item.path)
		}
		if item.sought && item.then {
			a.trackAbsent(item.path, then)
		}
		if item.sought && item.rejected {
			a.trackAbsent(item.path, rejected)
		}
	}
	for _, item := range a.untracked[from:] {
		if !item.then && then.indexes(item.base) {
			then.track(item.path)
		}
	}
	clear(a.untracked[from:])
	a.untracked = a.untracked[:from]
}

func (a *Analyzer) trackAbsent(path string, s *scope) {
	if s.find(path) < 0 {
		s.vars.edit(s.narrowPath(path, certain(a.arena.Mixed(types.MixedAny)))).bound = boundByAbsence
	}
}

func (a *Analyzer) namesItem(e ast.Expr, s *scope) bool {
	d, ok := ast.As[ast.ArrayDimFetch](e)
	return ok && !d.Dim().IsNil() && constant(d.Dim()) && a.arena.CastKey(a.quietly(d.Dim(), s).typ).Kind() == types.KindStringLit
}

func (a *Analyzer) itemOfUnknownItem(e ast.Expr, s *scope) bool {
	container := inner(e)
	if !a.namesItem(container, s) {
		return false
	}
	held := a.quietlyApart(container, s).typ
	return isUnknown(held) && held.Mixed() != types.MixedTruthy && isUnknown(a.quietlyApart(inner(container), s).typ)
}

func literalOffset(item ast.Expr) bool {
	d, ok := ast.As[ast.ArrayDimFetch](item)
	return ok && d.Dim().Kind() == ast.KindLiteral
}

func (a *Analyzer) testsMissing(cond ast.Expr, path string) bool {
	switch cond.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](cond)
		return b.Op().Connective() == token.BooleanOr && (a.testsMissing(b.Left(), path) || a.testsMissing(b.Right(), path))
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](cond)
		test, ok := ast.As[ast.Isset](u.Operand())
		return ok && u.Op() == token.Bang && test.Vars().Len() == 1 && a.pathKey(test.Vars().At(0)) == path
	}
	return false
}

func (a *Analyzer) untrackedRead(d ast.ArrayDimFetch, s *scope) bool {
	path, ok := a.pathOf(d.Expr())
	return ok && !s.tracks(path) && !s.indexes(a.pathKey(d.Array()))
}

func (a *Analyzer) indexed(e ast.Expr, s *scope) bool {
	return a.infersAsPsalm() && e.Kind() != ast.KindArrayDimFetch && s.indexes(a.pathKey(e))
}

func conjoins(cond ast.Expr) bool { return !conjoinedTail(cond).IsNil() }

func (a *Analyzer) unknownBase(item, cond ast.Expr, s *scope) (path string, beside, ok bool) {
	for base := inner(item); !base.IsNil(); base = inner(base) {
		if !a.tracked(base, s) {
			continue
		}
		held := a.quietlyApart(base, s).typ
		if !isUnknown(held) {
			continue
		}
		path := a.pathKey(base)
		return path, held.Joined(), !a.testsItself(cond, path) && !s.indexes(path)
	}
	return token.TextNone, false, false
}

func (a *Analyzer) tracked(e ast.Expr, s *scope) bool {
	switch e.Kind() {
	case ast.KindVariable:
		return s.find(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))) >= 0
	case ast.KindPropertyFetch:
		if isThis(ast.Narrow[ast.PropertyFetch](e).Object(), a.src.Text) {
			return true
		}
	}
	path, ok := a.pathOf(e)
	return ok && s.tracks(path)
}

func (a *Analyzer) testsItself(cond ast.Expr, path string) bool {
	switch cond.Kind() {
	case ast.KindUnary:
		return a.testsItself(ast.Narrow[ast.Unary](cond).Operand(), path)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](cond)
		return a.testsItself(b.Left(), path) || a.testsItself(b.Right(), path)
	case ast.KindEmpty:
		return a.testsItself(ast.Narrow[ast.Empty](cond).Operand(), path)
	case ast.KindIsset:
		for _, v := range ast.Narrow[ast.Isset](cond).Vars().All() {
			if a.testsItself(v, path) {
				return true
			}
		}
		return false
	case ast.KindInstanceOf, ast.KindCall:
		subject, ok := a.kindTested(cond)
		return ok && a.testsItself(subject, path)
	}
	return a.pathKey(cond) == path
}

func (a *Analyzer) testsBeforeLast(cond ast.Expr, path string) bool {
	for conjoins(cond) {
		b := ast.Narrow[ast.Binary](cond)
		if a.testsAnywhere(b.Left(), path) {
			return true
		}
		cond = b.Right()
	}
	return false
}

func (a *Analyzer) testsAnywhere(e ast.Expr, path string) bool {
	found := false
	ast.Walk(e, func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindArrayDimFetch && a.pathKey(ast.Narrow[ast.Expr](n)) == path
		return !found
	})
	return found
}

func (a *Analyzer) testsPresence(cond ast.Expr, path string) bool {
	found := false
	ast.Walk(cond, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindIsset, ast.KindEmpty:
			found = found || a.testsAnywhere(ast.Narrow[ast.Expr](n), path)
			return false
		}
		return !found
	})
	return found
}

func branchesKnown(cond ast.Expr) (then, rejected bool) {
	switch cond.Kind() {
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](cond); u.Op() == token.Bang {
			then, rejected = branchesKnown(u.Operand())
			return rejected, then
		}
	case ast.KindBinary:
		switch ast.Narrow[ast.Binary](cond).Op().Connective() {
		case token.BooleanAnd:
			return true, false
		case token.BooleanOr:
			return false, true
		}
	case ast.KindIsset:
		return true, ast.Narrow[ast.Isset](cond).Vars().Len() == 1
	}
	return true, true
}

func (a *Analyzer) testsWhereSet(cond ast.Expr, path string) bool {
	if conjoins(cond) {
		b := ast.Narrow[ast.Binary](cond)
		return a.testsWhereSet(b.Left(), path) || a.testsWhereSet(b.Right(), path)
	}
	subject, ok := a.kindTested(cond)
	if !ok {
		return false
	}
	c, ok := ast.As[ast.Binary](subject)
	return ok && c.Op() == token.Coalesce && a.pathKey(c.Left()) == path
}

func (a *Analyzer) kindTested(cond ast.Expr) (ast.Expr, bool) {
	switch cond.Kind() {
	case ast.KindInstanceOf:
		return ast.Narrow[ast.InstanceOf](cond).Operand(), true
	case ast.KindCall:
		args := ast.Narrow[ast.Call](cond).Args().Args()
		if _, asserts := a.asserting.at(cond.ID()); asserts && args.Len() > 0 {
			return args.At(0).Value(), true
		}
	}
	return ast.Expr{}, false
}
