package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

type lambdaKey struct {
	file *codex.File
	id   ast.NodeID
}

func (a *Analyzer) lambdaKey(id ast.NodeID) lambdaKey { return lambdaKey{file: a.file, id: id} }

func (a *Analyzer) parametersGiven(params ast.Nodes[ast.Param], inner *scope) bool {
	if !a.followsValues() {
		return false
	}
	given := false
	for _, p := range params.All() {
		name := ast.VariableName(a.src.Text, p.Var())
		held, ok := inner.get(name)
		if !ok {
			continue
		}
		if can, _ := a.handleable(held.typ); can != 0 {
			inner.give(name)
			given = true
		}
	}
	return given
}

func (a *Analyzer) arrowParametersGiven(f ast.ArrowFunction, inner *scope) (leave func(returned types.Type)) {
	if !a.parametersGiven(f.Params(), inner) {
		return func(types.Type) {}
	}
	outer, given := a.fn.given, &givenValues{}
	a.fn.given = given
	return func(returned types.Type) {
		if can, depth := a.handleable(returned); can&^unsure != 0 {
			var keyBuf [aliasBuffer]string
			for _, key := range a.appendHolders(keyBuf[:0], f.Body(), depth, inner) {
				a.handleValue(key, can, inner)
			}
		}
		a.fn.given = outer
		a.lambdaHandled(f.Expr(), given)
		if outer == nil {
			return
		}
		for _, v := range given.all {
			if !takes(f.Params(), v.name, a.src.Text) {
				outer.note(v.name, v.all())
			}
		}
	}
}

func (a *Analyzer) lambdaHandled(lambda ast.Expr, given *givenValues) {
	if given != nil && !a.peeking() {
		a.lambdasGiven[a.lambdaKey(lambda.ID())] = given
	}
}

func (a *Analyzer) callbacksHandling(d declared, args []argument, s *scope) handling {
	does := handling(0)
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || !a.anyOf(a.arena.Import(p.Type()), isCallable) || a.allOf(arg.typ, isNull) {
			continue
		}
		does |= a.callbackHandling(arg, s)
	}
	return does
}

func (a *Analyzer) callbackHandling(callback argument, s *scope) handling {
	called := a.held(callback.value, s)
	if given, ok := a.lambdasGiven[a.lambdaKey(called.ID())]; ok {
		return given.any()
	}
	if called.Kind() == ast.KindClosure || called.Kind() == ast.KindArrowFunction {
		return 0
	}
	callee, ok := a.knownCallee(callback.typ)
	if !ok {
		return handlesAnyhow
	}
	d := callee.declared()
	if !a.cb.Builtin(d.member.File()) {
		if given := a.givenHandling(d); given != nil {
			return given.any()
		}
		return handlesAnyhow
	}
	does, i := handling(0), 0
	for p := range d.member.Params() {
		does |= a.builtinHandling(d, nil, i, p, s)
		i++
	}
	return does
}

func (g *givenValues) any() handling {
	does := handling(0)
	for _, v := range g.all {
		does |= v.all()
	}
	return does
}
