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
	if a.features&FeatureStaticVariablesFromUsages == 0 {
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
	return a.arena.Mixed(types.MixedAny)
}
