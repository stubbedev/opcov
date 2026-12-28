package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const staticPasses = 4

type staticVar struct {
	name     string
	declared types.Type
	typ      types.Type
}

func (a *Analyzer) staticSites(body ast.Block) []staticVar {
	if a.features&FeatureStaticVariablesFromUsages == 0 || a.infersFromValidParts() {
		return nil
	}
	var sites []staticVar
	ast.Walk(body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindStatic:
			for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
				sites = append(sites, staticVar{name: ast.VariableName(a.src.Text, v.Var())})
			}
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		}
		return !isDeclaration(n)
	})
	if len(sites) == 0 {
		return nil
	}
	u := variableUses{a: a}
	ast.Walk(body.Node(), u.visit)
	if u.opaque {
		return nil
	}
	return sites
}

func (a *Analyzer) inferStatics(body ast.Block, s *scope, sites []staticVar) []staticVar {
	defer a.observing()()
	f := a.fn
	for range staticPasses {
		exit := a.fresh()
		exit.exited = true
		a.fn.statics, a.fn.exit = sites, exit
		pass := a.clone(s)
		a.walkBody(body, pass)
		a.absorb(exit, pass)
		changed := false
		for i := range sites {
			next := sites[i].declared
			if v, ok := exit.get(sites[i].name); ok {
				next = a.join(next, v.typ)
			}
			next = a.arena.WithoutPrefix(next)
			switch {
			case sites[i].typ.IsNil():
				sites[i].typ, changed = next, true
			case !types.Equal(next, sites[i].typ):
				sites[i].typ, changed = a.widened(sites[i].typ, a.join(sites[i].typ, next)), true
			}
		}
		a.release(pass)
		a.release(exit)
		a.fn = f
		if !changed {
			return sites
		}
	}
	return nil
}

func (a *Analyzer) observing() func() {
	rec, outs, overwritten, writes := a.rec, a.outs, a.overwritten, len(a.writes)
	a.rec, a.outs, a.overwritten = nil, nil, nil
	a.quiet++
	return func() {
		a.quiet--
		a.rec, a.outs, a.overwritten, a.writes = rec, outs, overwritten, a.writes[:writes]
	}
}

func (a *Analyzer) staticType(name string, declared types.Type) types.Type {
	for i := range a.fn.statics {
		v := &a.fn.statics[i]
		if v.name != name {
			continue
		}
		v.declared = declared
		if v.typ.IsNil() {
			return declared
		}
		return v.typ
	}
	if a.infersFromValidParts() && a.keepsInitializer(name) {
		return declared
	}
	return a.arena.Mixed(types.MixedAny)
}

// keepsInitializer tells whether nothing in the function writes the static
// variable, so that it holds what it started with in every call. Psalm takes
// any argument it is part of as a write, as the parameter may be by reference.
func (a *Analyzer) keepsInitializer(name string) bool {
	if a.fn.body.IsNil() {
		return false
	}
	u := variableUses{a: a}
	ast.Walk(a.fn.body.Node(), u.visit)
	if u.opaque {
		return false
	}
	w := staticWrites{a: a, name: name}
	ast.Walk(a.fn.body.Node(), w.visit)
	return !w.found
}

type staticWrites struct {
	a     *Analyzer
	name  string
	found bool
}

func (w *staticWrites) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			w.found = w.found || use.ByRef() && ast.VariableName(w.a.src.Text, use.Var()) == w.name
		}
		return false
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		w.writes(as.Target().Node())
		if as.ByRef() {
			w.writes(as.Value().Node())
		}
	case ast.KindUnary, ast.KindPostfix:
		if operand, _, steps := stepped(ast.Narrow[ast.Expr](n)); steps {
			w.writes(operand.Node())
		}
	case ast.KindArg:
		w.writes(ast.Narrow[ast.Arg](n).Value().Node())
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			w.writes(item.Value().Node())
		}
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		w.writes(f.Key().Node())
		w.writes(f.Value().Node())
		if f.ByRef() {
			w.writes(f.Subject().Node())
		}
	case ast.KindCatch:
		w.writes(ast.Narrow[ast.Catch](n).Var().Node())
	case ast.KindUnset, ast.KindGlobal:
		w.writes(n)
	}
	return !w.found && !isDeclaration(n)
}

func (w *staticWrites) writes(target ast.Node) {
	if target.IsNil() {
		return
	}
	ast.Walk(target, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindVariable:
			w.found = w.found || ast.VariableName(w.a.src.Text, ast.Narrow[ast.Variable](n)) == w.name
		}
		return !w.found && !isDeclaration(n)
	})
}
