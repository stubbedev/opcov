package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// The owners of the templates that stand for undeclared parameters while a body is read for
// what it returns, and for what these return when the body calls them. No class or function
// can have the names.
const (
	standInOwner       = token.TextVar
	standInResultOwner = token.TextFunction
)

func (a *Analyzer) standIn(param string) types.Type {
	return a.arena.Template(param, standInOwner, a.arena.Mixed(types.MixedAny))
}

func (a *Analyzer) standInResult(param string) types.Type {
	return a.arena.Template(param, standInResultOwner, a.arena.Mixed(types.MixedAny))
}

// standInCalled gives what stands for the result of calling a variable, if that holds the
// very value of a parameter.
func (a *Analyzer) standInCalled(e ast.Expr, s *scope) types.Type {
	if a.inferred.handsOn == nil || e.Kind() != ast.KindVariable {
		return types.Type{}
	}
	held, _ := s.get(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)))
	return a.resultOfStandIn(held.typ)
}

func (a *Analyzer) resultOfStandIn(t types.Type) types.Type {
	switch {
	case t.IsNil():
	case standsForParam(t):
		return a.standInResult(t.Name())
	case t.Kind() == types.KindIntersection:
		for part := range t.Elems() {
			if standsForParam(part) {
				return a.standInResult(part.Name())
			}
		}
	}
	return types.Type{}
}

func isStandIn(t types.Type) bool {
	return standsForParam(t) || isTemplate(t) && t.Owner() == standInResultOwner
}

func standsForParam(t types.Type) bool { return isTemplate(t) && t.Owner() == standInOwner }

func holdsStandIn(t types.Type) bool {
	if !types.HasTemplate(t) {
		return false
	}
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || isStandIn(atom)
		return !found
	})
	return found
}

// withoutStandIns gives what is known of a value whatever the call passes.
func (a *Analyzer) withoutStandIns(t types.Type) types.Type {
	if !holdsStandIn(t) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		switch {
		case isStandIn(atom):
			return a.orMixed(atom.Bound()), true
		case atom.Kind() == types.KindIntersection && holdsStandIn(atom):
			var met types.Type
			for part := range atom.Elems() {
				if part = a.withoutStandIns(part); met.IsNil() || isUnknown(met) {
					met = part
				} else if !isUnknown(part) {
					met = a.check.Intersect(a.arena, met, part)
				}
			}
			return met, true
		}
		return types.Type{}, false
	})
}

// bindStandIns has the undeclared parameters of which nothing is known stand for what a call
// passes, as long as the body does no more than hand the value on.
func (a *Analyzer) bindStandIns(d declared, body ast.Node, s *scope) {
	a.inferred.handsOn = nil
	var h *handingOn
	for _, p := range a.declaredParams(d) {
		if held, _ := s.get(p.name); !undeclaredParam(p) || !isUnknown(held.typ) {
			continue
		}
		if h == nil {
			h = a.handingOnIn(body)
		}
		if len(h.exprs) == 0 {
			return
		}
		if h.changed.has(p.name) || h.filled.has(p.name) {
			continue
		}
		s.set(p.name, documented(a.standIn(p.name)))
		s.bind(p.name, boundAs(p.flags))
		a.inferred.handsOn = h.exprs
	}
}

// handingOn are the expressions of a body that give the very value that a part of them gives,
// on its own or as an item, to something that hands it on too or to who called. Everything else
// is worked out without what stands for a parameter.
type handingOn struct {
	a     *Analyzer
	exprs []ast.NodeID
	// changed are the variables that change without being assigned a new value, other than
	// filled, which only get items.
	changed, filled aliasedNames
}

func (a *Analyzer) handingOnIn(body ast.Node) *handingOn {
	h := &handingOn{a: a}
	a.collectAliased(&h.changed, body)
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		if n.Kind() == ast.KindVariableVariable {
			h.changed.every = true
		}
		codex.WriteTargets(n, func(target ast.Expr) { h.written(n, target) })
		return !h.changed.every
	})
	if !h.changed.every {
		h.code(body)
		slices.Sort(h.exprs)
	}
	return h
}

func (h *handingOn) written(n ast.Node, target ast.Expr) {
	v, ok := root(target)
	if !ok {
		return
	}
	name, replaces := ast.VariableName(h.a.src.Text, v), assigns(n, target)
	switch {
	case replaces && target.Kind() == ast.KindVariable:
	case replaces && isItemOfVariable(target):
		h.filled.add(name)
	default:
		h.changed.add(name)
	}
}

// assigns tells whether code replaces what the target holds.
func assigns(n ast.Node, target ast.Expr) bool {
	as, ok := ast.As[ast.Assign](n)
	return ok && !as.ByRef() && as.Op() == token.Equals && as.Target().ID() == target.ID()
}

func isItemOfVariable(e ast.Expr) bool {
	d, ok := ast.As[ast.ArrayDimFetch](e)
	return ok && d.Array().Kind() == ast.KindVariable
}

func (h *handingOn) code(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl, ast.KindClassDecl:
			return false
		case ast.KindReturn:
			h.value(ast.Narrow[ast.Return](n).Value())
		case ast.KindYield:
			y := ast.Narrow[ast.Yield](n)
			h.value(y.Key())
			h.value(y.Value())
		case ast.KindAssign:
			h.assigned(ast.Narrow[ast.Assign](n))
		}
		return true
	})
}

func (h *handingOn) assigned(as ast.Assign) {
	v, ok := dimRoot(as.Target())
	if !ok || !assigns(as.Node(), as.Target()) {
		return
	}
	name := ast.VariableName(h.a.src.Text, v)
	switch {
	case h.changed.has(name):
	case as.Target().Kind() == ast.KindVariable && h.filled.has(name):
		h.items(as.Value())
	default:
		h.value(as.Value())
	}
}

func (h *handingOn) value(e ast.Expr) {
	if e.IsNil() {
		return
	}
	switch e.Kind() {
	case ast.KindVariable, ast.KindAssign:
		h.exprs = append(h.exprs, e.ID())
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		h.exprs = append(h.exprs, e.ID())
		for _, arg := range handedArgs(e.Node()).All() {
			if !isLambda(arg.Value()) && !h.a.holdsLambda(arg.Value()) {
				h.value(arg.Value())
			}
		}
	default:
		h.within(e, h.value)
	}
}

// items hands on what the value of an expression holds, but not the value itself.
func (h *handingOn) items(e ast.Expr) {
	if !e.IsNil() {
		h.within(e, h.items)
	}
}

func (h *handingOn) within(e ast.Expr, branch func(ast.Expr)) {
	switch e.Kind() {
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() && !item.Unpack() && !item.ByRef() {
				h.value(item.Value())
			}
		}
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		if t.Then().IsNil() {
			branch(t.Cond())
		} else {
			branch(t.Then())
		}
		branch(t.Else())
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() != token.Coalesce {
			return
		}
		branch(b.Left())
		branch(b.Right())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			branch(arm.Body())
		}
	case ast.KindClosure:
		h.code(ast.Narrow[ast.Closure](e).Body().Node())
	case ast.KindArrowFunction:
		h.value(ast.Narrow[ast.ArrowFunction](e).Body())
	default:
		return
	}
	h.exprs = append(h.exprs, e.ID())
}

// handedOn leaves what stands for a parameter to the expressions that only hand it on.
func (a *Analyzer) handedOn(e ast.Expr, v valued) valued {
	if a.inferred.handsOn == nil || !types.HasTemplate(v.typ) {
		return v
	}
	if _, hands := slices.BinarySearch(a.inferred.handsOn, e.ID()); hands {
		return v
	}
	return v.each(a.withoutStandIns)
}

// referredTo gives up what a variable stands for before a callee may take a reference to it.
func (a *Analyzer) referredTo(d declared, i int, arg ast.Arg, name string, s *scope) {
	if a.inferred.handsOn == nil || !arg.Unpack() && !d.among && !d.byRef(i, name) {
		return
	}
	v, ok := dimRoot(arg.Value())
	if !ok {
		return
	}
	variable := ast.VariableName(a.src.Text, v)
	if held, _ := s.get(variable); holdsStandIn(held.typ) {
		s.renew(variable, held.each(a.withoutStandIns))
	}
}

// bindPassed binds the parameters that an inferred return type follows to what the call passes.
func (a *Analyzer) bindPassed(c callee, args []argument, matched []pairing, binds []bound) []bound {
	if !a.infersUndeclared() || !types.HasTemplate(c.returns) {
		return binds
	}
	for _, p := range c.params {
		if !undeclaredParam(p) {
			continue
		}
		value, result := a.standIn(p.name), a.standInResult(p.name)
		follows, calls := types.HasTemplateNamed(c.returns, value), types.HasTemplateNamed(c.returns, result)
		if !follows && !calls {
			continue
		}
		passed := a.passedFor(p, args, matched)
		if isUnknown(passed.typ) {
			continue
		}
		a.inferredSource(slotValue{overflows: passed.overflows & overflowsTyped, doubted: passed.doubted, missable: passed.missable})
		if follows {
			binds = append(binds, bound{template: value, value: passed.typ, raw: passed.typ})
		}
		if !calls {
			continue
		}
		if returned := a.resultPassed(passed.typ); !isUnknown(returned) {
			binds = append(binds, bound{template: result, value: returned, raw: returned})
		}
	}
	return binds
}

// resultPassed gives what calling a passed value returns.
func (a *Analyzer) resultPassed(passed types.Type) types.Type {
	if follows := a.resultOfStandIn(passed); !follows.IsNil() {
		return follows
	}
	result := a.nullForVoid(a.returnOfAny(passed))
	if !result.IsNil() && isVoid(result) {
		return a.arena.Null()
	}
	return a.keptByCallee(result)
}

// passedFor gives what a parameter holds when the body starts. Nothing is known of what may
// come out of an unpacked argument, nor of an array of which others hold items.
func (a *Analyzer) passedFor(p parameter, args []argument, matched []pairing) valued {
	at := slices.IndexFunc(matched, func(m pairing) bool { return m.param.name == p.name })
	switch {
	case at < 0 && (p.def.IsNil() || spreads(args)):
		return valued{}
	case at < 0:
		return documented(a.arena.Passed(a.expand(p.def)))
	case matched[at].arg.unpack || matched[at].arg.shared:
		return valued{}
	}
	arg := matched[at].arg
	if !arg.follows.IsNil() {
		arg.typ = arg.follows
	}
	return documented(a.keptByCallee(arg.typ)).overflowing(arg.overflows).doubting(arg.doubted).missing(arg.missable)
}

// keptByCallee leaves out what is known of the properties of an object, as the callee may write
// them.
func (a *Analyzer) keptByCallee(t types.Type) types.Type {
	if t.IsNil() || isVoid(t) {
		return types.Type{}
	}
	return a.arena.Passed(a.withoutState(t))
}

func (a *Analyzer) withoutState(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if castShape(atom) {
			return a.arena.Named(token.TextStdClass, types.Exact), true
		}
		return a.arena.Object(), atom.Kind() == types.KindObjectShape
	})
}

// strictAsPassed takes the leniency from a union of what a body returns when a call passes a
// union for one of its members that is not lenient itself.
func (a *Analyzer) strictAsPassed(returns types.Type, binds []bound) types.Type {
	if !returns.Benevolent() || !types.HasTemplate(returns) {
		return returns
	}
	for _, b := range binds {
		if isStandIn(b.template) && strictUnion(b.raw) && a.anyOf(returns, func(atom types.Type) bool { return sameTemplate(b.template, atom) }) {
			return a.withoutLeniency(returns)
		}
	}
	return returns
}
