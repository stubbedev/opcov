package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

// storedPart is the part of a variable that a value is stored in.
type storedPart uint8

const (
	storedInItem storedPart = iota
	storedAsWhole
)

// storedValue is what a body stores in a variable: a value, or, where that is nil, one that is
// not known. With a call it stores something only if that takes the argument by reference.
type storedValue struct {
	value  ast.Expr
	call   ast.Node
	arg    ast.Arg
	at     int32
	before int32
	part   storedPart
}

// storedValues are what one body stores in each of its variables, which are read together: last
// is one more than the place of the last one of a variable, and before that of the one before.
type storedValues struct {
	last   map[string]int32
	all    []storedValue
	opaque bool
	known  bool
}

func (v *storedValues) forget() {
	if !v.known {
		return
	}
	clear(v.last)
	v.all, v.opaque, v.known = v.all[:0], false, false
}

func (v *storedValues) wipe() {
	clear(v.last)
	wipe(&v.all)
}

func (v *storedValues) note(src string, target ast.Expr, stored storedValue) bool {
	root, ok := dimRoot(target)
	if !ok {
		return false
	}
	if target.Kind() == ast.KindVariable {
		stored.part = storedAsWhole
	}
	if v.last == nil {
		v.last = map[string]int32{}
	}
	name := ast.VariableName(src, root)
	stored.before = v.last[name]
	v.all = append(v.all, stored)
	v.last[name] = int32(len(v.all))
	return true
}

func (v *storedValues) read(body ast.Node, src string) {
	v.known = true
	unknown := func(target ast.Expr) { v.note(src, target, storedValue{}) }
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
			v.opaque = true
		case ast.KindCall:
			v.opaque = v.opaque || codex.CallsByName(ast.Narrow[ast.Call](n), src)
		case ast.KindGlobal, ast.KindStaticVar, ast.KindCatch, ast.KindParam:
			ast.Children(n, func(c ast.Node) { unknown(ast.Narrow[ast.Expr](c)) })
		case ast.KindClosureUse:
			if use := ast.Narrow[ast.ClosureUse](n); use.ByRef() {
				unknown(use.Var().Expr())
			}
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); !as.ByRef() && v.assigned(as, src) {
				return true
			}
		}
		codex.WriteTargets(n, unknown)
		for i, arg := range handedArgs(n).All() {
			v.note(src, arg.Value(), storedValue{call: n, arg: arg, at: int32(i)})
		}
		return !v.opaque
	})
}

func (v *storedValues) assigned(as ast.Assign, src string) bool {
	stored := storedValue{}
	if as.Op() == token.Equals {
		stored.value = as.Value()
	}
	return v.note(src, as.Target(), stored)
}

// storesOnly tells whether the body stores nothing in a variable but what fits, and something
// at all unless the variable is given something already.
func (w *lossWalk) storesOnly(name string, least storedPart, given bool, fits func(ast.Expr) bool) bool {
	if !w.stored.known {
		w.a.searches(w.site.body)
		w.stored.read(w.site.body, w.site.src.Text)
	}
	if w.stored.opaque {
		return false
	}
	for at := w.stored.last[name]; at > 0; at = w.stored.all[at-1].before {
		if s := &w.stored.all[at-1]; s.part >= least && s.value.IsNil() && (s.call.IsNil() || w.refers(s.call, s.arg, int(s.at))) {
			return false
		}
	}
	for at := w.stored.last[name]; at > 0; at = w.stored.all[at-1].before {
		s := &w.stored.all[at-1]
		if s.part < least || s.value.IsNil() {
			continue
		}
		w.a.searches(s.value.Node())
		if !fits(s.value) {
			return false
		}
		given = true
	}
	return given
}
