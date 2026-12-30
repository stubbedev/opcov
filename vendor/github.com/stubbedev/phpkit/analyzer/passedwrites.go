package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type passedObject struct {
	to    declared
	param codex.Param
}

// passedWalk is the walk of a body for what it does to an object that it is passed. Lowest is
// the oldest parameter still walked that the object comes to.
type passedWalk struct {
	a      *Analyzer
	own    paramWritten
	lowest int
}

// passedUses keeps what is found of parameters, and which of them are still walked.
type passedUses struct {
	places  map[codex.Param]int
	found   []passedUse
	walking []int
}

type passedUse struct {
	paramWritten
	lowest int
}

func (u *passedUses) reset() {
	clear(u.places)
	clear(u.found)
	u.found = u.found[:0]
}

type paramWritten struct {
	ownUse
	computed propertySet
}

func (w paramWritten) computes(rest string) bool {
	property, isProperty := propertyOf(rest)
	return isProperty && w.computed.has(property)
}

func (a *Analyzer) passedWrites(passed passedObject) paramWritten {
	a.readsTwin(passed.to.member.File())
	return a.passedUses.found[a.passedUse(passed)].paramWritten
}

func (a *Analyzer) passedUse(passed passedObject) int {
	u := &a.passedUses
	if at, ok := u.places[passed.param]; ok {
		return at
	}
	at, depth := len(u.found), len(u.walking)
	u.places[passed.param], u.found, u.walking = at, append(u.found, passedUse{lowest: depth}), append(u.walking, at)
	w := passedWalk{a: a, lowest: depth}
	w.follow(passed)
	if u.found[at] = (passedUse{paramWritten: w.own, lowest: w.lowest}); w.lowest < depth {
		return at
	}
	for _, together := range u.walking[depth:] {
		u.found[together] = passedUse{paramWritten: w.own, lowest: missing}
	}
	u.walking = u.walking[:depth]
	return at
}

func (w *passedWalk) follow(object passedObject) {
	site, ok := w.a.siteOf(object.to)
	if !ok || object.param.Flags()&(symbols.ByRef|symbols.Variadic) != 0 {
		w.own.unknown = !w.a.cb.Builtin(object.to.member.File()) || w.a.writesArguments(object.to)
		return
	}
	w.a.searches(site.body.Node())
	ast.WalkOwnCode(site.body, func(n ast.Node) bool {
		w.enter(site, object.param, n)
		return !w.own.unknown
	})
}

func (w *passedWalk) enter(site bodySite, param codex.Param, n ast.Node) {
	is := func(e ast.Expr) bool {
		v, ok := ast.As[ast.Variable](e)
		return ok && ast.VariableName(site.src.Text, v) == param.Name()
	}
	codex.WriteTargets(n, func(target ast.Expr) {
		if !is(target) {
			w.wrote(target, param, site, n)
		}
	})
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
		w.own.unknown = true
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		w.own.unknown = w.own.unknown || as.Target().Kind() == ast.KindVariable && mayGive(as.Value(), is)
	case ast.KindMethodCall:
		if call := ast.Narrow[ast.MethodCall](n); is(call.Object()) {
			w.called(site, param, call)
		}
	}
	w.passedOn(site, param, n, is)
}

func mayGive(value ast.Expr, is func(ast.Expr) bool) bool {
	switch value.Kind() {
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		return mayGive(t.Then(), is) || mayGive(t.Else(), is) || t.Then().IsNil() && mayGive(t.Cond(), is)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](value)
		return b.Op() == token.Coalesce && (mayGive(b.Left(), is) || mayGive(b.Right(), is))
	}
	return is(value)
}

func (w *passedWalk) wrote(target ast.Expr, param codex.Param, site bodySite, by ast.Node) {
	if v, ok := root(target); !ok || ast.VariableName(site.src.Text, v) != param.Name() {
		return
	}
	state := codex.StateOf(target, param.Name(), site.src.Text)
	if state.Written != codex.WritesThis {
		w.own.unknown = true
		return
	}
	switch {
	case state.Beneath:
		w.own.properties = w.a.withProperty(w.own.properties, state.Property)
	case computesValue(by):
		w.own.computed = w.a.withProperty(w.own.computed, state.Property)
	default:
		w.own.properties = w.a.withProperty(w.own.properties, state.Property)
		w.own.replaced = w.a.withProperty(w.own.replaced, state.Property)
	}
}

func computesValue(write ast.Node) bool {
	switch write.Kind() {
	case ast.KindAssign:
		op := ast.Narrow[ast.Assign](write).Op()
		return op != token.Equals && op != token.CoalesceEqual
	case ast.KindPostfix:
		return ast.Narrow[ast.Postfix](write).Op() == token.Increment
	case ast.KindUnary:
		return ast.Narrow[ast.Unary](write).Op() == token.Increment
	}
	return false
}

func (w *passedWalk) called(site bodySite, param codex.Param, call ast.MethodCall) {
	var fewClasses [fewTargets]codex.Class
	classes, ok := w.a.classesOf(param.Type(), fewClasses[:0])
	var few [fewTargets]declared
	targets, named := methodsNamed(classes, call.Name(), site.src.Text, few[:0])
	if !ok || !named {
		w.own.unknown = true
		return
	}
	for _, target := range targets {
		if receiverEffectOf(target.member) == keepsReceiver {
			continue
		}
		own := w.a.declaredWrites(target.class, target.look)
		w.own.unknown = w.own.unknown || own.unknown
		w.own.properties = w.own.properties.with(own.properties)
		w.own.replaced = w.own.replaced.with(own.replaced)
	}
}

func (w *passedWalk) passedOn(site bodySite, param codex.Param, n ast.Node, is func(ast.Expr) bool) {
	args := handedArgs(n).All()
	var few [fewTargets]declared
	var targets []declared
	resolved, asked := false, false
	unpacked := false
	for i, arg := range args {
		unpacked = unpacked || arg.Unpack()
		held, ok := root(arg.Value())
		if !ok || ast.VariableName(site.src.Text, held) != param.Name() {
			continue
		}
		if !asked {
			targets, resolved = w.a.siteTargets(site, n, few[:0])
			asked = true
		}
		whole := is(arg.Value())
		if !resolved || unpacked {
			w.own.unknown = w.own.unknown || whole
			if !whole {
				w.wrote(arg.Value(), param, site, n)
			}
			continue
		}
		if !whole {
			if takesByRef(targets, i, arg, site.src.Text) {
				w.wrote(arg.Value(), param, site, n)
			}
			continue
		}
		for _, target := range targets {
			if p, ok := memberParam(target.member, i, argumentName(arg, site.src.Text)); ok {
				w.pass(passedObject{to: target, param: p})
			}
		}
	}
}

// pass adds what is done to the object where it is passed on.
func (w *passedWalk) pass(object passedObject) {
	next := &w.a.passedUses.found[w.a.passedUse(object)]
	if next.lowest != missing {
		w.lowest = min(w.lowest, next.lowest)
	}
	w.own.unknown = w.own.unknown || next.unknown
	w.own.properties = w.own.properties.with(next.properties)
	w.own.replaced = w.own.replaced.with(next.replaced)
	w.own.computed = w.own.computed.with(next.computed)
}

func (a *Analyzer) classesOf(declared types.Type, classes []codex.Class) ([]codex.Class, bool) {
	if declared.IsNil() {
		return nil, false
	}
	for atom := range declared.Atoms() {
		if atom.Kind() == types.KindNull {
			continue
		}
		if atom.Kind() != types.KindNamed {
			return nil, false
		}
		k, ok := a.cb.Class(atom.Class())
		if !ok {
			return nil, false
		}
		classes = append(classes, k)
	}
	return classes, true
}
