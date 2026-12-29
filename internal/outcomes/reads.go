package outcomes

import (
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

var (
	sizeReaders     = map[string]bool{countMethod: true, "sizeof": true, arrayKeysFunction: true, "array_values": true}
	argumentReaders = map[string]bool{token.TextFuncGetArgs: true, token.TextFuncGetArg: true}
)

func (w *flow) read(e ast.Expr) promise {
	p := w.promised(e)
	w.f.promises[e.ID()] = p
	return p
}

func (w *flow) promised(e ast.Expr) promise {
	switch e.Kind() {
	case ast.KindVariable:
		name := w.f.name(ast.Narrow[ast.Variable](e))
		w.f.tested[e.ID()] = w.now.tested[name]
		return w.now.vars[name]
	case ast.KindAssign:
		return w.assign(ast.Narrow[ast.Assign](e))
	case ast.KindMethodCall:
		return w.call(ast.Narrow[ast.MethodCall](e))
	case ast.KindTernary:
		return w.ternary(ast.Narrow[ast.Ternary](e))
	case ast.KindBinary:
		return w.binary(ast.Narrow[ast.Binary](e))
	case ast.KindMatch:
		return w.match(ast.Narrow[ast.Match](e))
	case ast.KindClosure, ast.KindArrowFunction:
		w.capture(e)
		return promise{}
	case ast.KindThrow, ast.KindExit:
		w.visit(e.Node())
		w.die()
		return promise{}
	case ast.KindNew:
		created := ast.Narrow[ast.New](e)
		if created.Anonymous().IsNil() {
			w.visit(created.Class().Node())
		}
		w.visit(created.Args().Node())
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if name, named := w.f.functionName(call); named && fold.Get(argumentReaders, name) {
			w.shareAll()
		}
		w.visit(e.Node())
	case ast.KindUnary:
		w.read(ast.Narrow[ast.Unary](e).Operand())
	case ast.KindInstanceOf:
		w.read(ast.Narrow[ast.InstanceOf](e).Operand())
	case ast.KindIsset, ast.KindEmpty:
		ast.Children(e.Node(), func(n ast.Node) {
			if operand, isExpr := ast.As[ast.Expr](n); isExpr {
				w.read(operand)
			}
		})
	default:
		w.visit(e.Node())
	}
	w.settle(e.Node())
	return promise{}
}

func (w *flow) shareAll() {
	for name, p := range w.now.vars {
		w.now.vars[name] = p.shared()
	}
	w.observe()
}

func (w *flow) visit(n ast.Node) {
	ast.Children(n, func(child ast.Node) {
		if e, isExpr := ast.As[ast.Expr](child); isExpr {
			w.value(e)
			return
		}
		w.visit(child)
	})
}

func (w *flow) settle(n ast.Node) {
	w.rewritten(n)
	if w.f.disturbs(n) {
		w.disturb()
	}
}

func (w *flow) capture(closure ast.Expr) {
	w.f.capturing[closure.ID()] = maps.Clone(w.now.tested)
	ast.Walk(closure, func(n ast.Node) bool {
		if v, isVariable := ast.As[ast.Variable](n); isVariable {
			w.share(w.f.name(v))
		}
		return true
	})
}

func (w *flow) assign(assign ast.Assign) promise {
	value := assign.Value()
	if assign.Op() == token.CoalesceEqual {
		before := w.read(assign.Target())
		skipped := w.now.clone()
		p := w.value(value).meet(before)
		w.define(assign.Target(), p)
		w.now = w.now.meet(skipped)
		return p
	}
	p := w.value(value)
	if assign.ByRef() || assign.Op() != token.Equals {
		p = promise{}
	}
	w.settle(assign.Node())
	w.define(assign.Target(), p)
	return p
}

func (w *flow) define(target ast.Expr, p promise) {
	if name, isVariable := w.f.variableName(target); isVariable {
		w.set(name, p)
		return
	}
	w.target(target)
}

func (w *flow) target(target ast.Expr) {
	switch target.Kind() {
	case ast.KindArray, ast.KindList:
		ast.Walk(target, func(n ast.Node) bool {
			if v, isVariable := ast.As[ast.Variable](n); isVariable {
				w.set(w.f.name(v), promise{})
			}
			return true
		})
		w.disturb()
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](target)
		if index := fetch.Dim(); !index.IsNil() {
			w.value(index)
		}
		if name, isVariable := w.f.variableName(fetch.Array()); isVariable {
			w.set(name, promise{})
			w.test(name, truthy)
			return
		}
		w.target(fetch.Array())
	case ast.KindVariable:
	default:
		w.visit(target.Node())
		w.disturb()
	}
}

func (w *flow) call(call ast.MethodCall) promise {
	object := call.Object()
	retained := w.f.collectionCall(call)
	receiver := w.read(object)
	skipped, before := w.now.clone(), w.disturbed
	w.visit(call.Args().Node())
	if name := call.Name(); name.Kind() != ast.KindIdentifierExpr {
		w.value(name)
	}
	var p promise
	switch {
	case retained == 0:
		if v, found := base(object); found {
			w.set(w.f.name(v), promise{})
		}
		p = w.f.fetched(call)
		if _, plucked := w.f.pluckedCollection(call); plucked {
			w.f.receivers[call.ID()] = received{call: call}
			p = promise{typed: true, fresh: true}
		}
	case w.disturbed == before:
		w.f.receivers[call.ID()] = received{call: call, held: receiver}
		p = w.f.kept(retained, receiver, call)
	default:
		delete(w.f.receivers, call.ID())
		p = w.f.kept(retained, promise{}, call)
	}
	w.settle(call.Node())
	if call.Nullsafe() {
		w.now = w.now.meet(skipped)
	}
	return p
}

func (w *flow) ternary(ternary ast.Ternary) promise {
	yes, no := w.condition(ternary.Cond())
	w.now = yes
	chosen := ternary.Then()
	if chosen.IsNil() {
		chosen = ternary.Cond()
		if name, isVariable := w.root(chosen); isVariable {
			w.share(name)
		}
		p := w.f.promises[chosen.ID()].shared()
		return w.join(p, no, ternary.Else())
	}
	return w.join(w.value(chosen), no, ternary.Else())
}

func (w *flow) join(p promise, otherwise held, other ast.Expr) promise {
	chosen := w.now
	w.now = otherwise
	q := w.value(other)
	switch {
	case w.now.dead:
		q = p
	case chosen.dead:
		p = q
	}
	w.now = chosen.meet(w.now)
	return p.meet(q)
}

func (w *flow) binary(binary ast.Binary) promise {
	switch binary.Op() {
	case token.BooleanAnd, token.And, token.BooleanOr, token.Or:
		yes, no := w.condition(binary.Expr())
		w.now = yes.meet(no)
		return promise{}
	case token.Coalesce:
		p := w.value(binary.Left())
		return w.join(p, w.now.clone(), binary.Right())
	}
	w.read(binary.Left())
	w.read(binary.Right())
	w.settle(binary.Node())
	return promise{}
}

func (w *flow) match(match ast.Match) promise {
	w.value(match.Subject())
	entry := w.now.clone()
	for _, arm := range match.Arms().All() {
		for _, cond := range arm.Conds().All() {
			w.value(cond)
			entry = entry.meet(w.now)
		}
	}
	after := nothingHeld(true)
	var p promise
	reached := false
	for _, arm := range match.Arms().All() {
		w.now = entry.clone()
		q := w.value(arm.Body())
		if !w.now.dead {
			if reached {
				q = p.meet(q)
			}
			p, reached = q, true
		}
		after = after.meet(w.now)
	}
	w.now = after
	return p
}

func (f *file) quietIteration(loop ast.Foreach) bool {
	if loop.Value().Kind() != ast.KindVariable {
		return false
	}
	subject := loop.Subject()
	return kindsOnly(f.result.TypeOf(subject.ID()), nonEmptyKinds) || f.iterates(subject)
}

func (f *file) quietCode(root ast.Node) bool {
	quiet := true
	ast.Walk(root, func(n ast.Node) bool {
		quiet = quiet && !f.disturbs(n)
		return quiet
	})
	return quiet
}

func (f *file) quietClosure(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindClosure:
		return f.quietCode(ast.Narrow[ast.Closure](e).Body().Node())
	case ast.KindArrowFunction:
		return f.quietCode(ast.Narrow[ast.ArrowFunction](e).Body().Node())
	}
	return false
}

func (f *file) plain(e ast.Expr) bool { return f.inert(f.result.TypeOf(e.ID())) }

func (f *file) isArray(e ast.Expr) bool {
	return kindsOnly(f.result.TypeOf(e.ID()), nonEmptyKinds)
}

func anyOf[T ast.View[T]](nodes ast.Nodes[T], holds func(T) bool) bool {
	for _, node := range nodes.All() {
		if holds(node) {
			return true
		}
	}
	return false
}

func (f *file) disturbs(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindVariable, ast.KindLiteral, ast.KindMagicConst, ast.KindConstFetch, ast.KindClassConstFetch, ast.KindIdentifierExpr,
		ast.KindIdentifier, ast.KindName, ast.KindArray, ast.KindArrayItem, ast.KindClosure, ast.KindClosureUse, ast.KindArrowFunction, ast.KindParam,
		ast.KindNamedType, ast.KindNullableType, ast.KindUnionType, ast.KindIntersectionType, ast.KindModifier,
		ast.KindIsset, ast.KindEmpty, ast.KindTernary, ast.KindMatch, ast.KindMatchArm, ast.KindInstanceOf, ast.KindThrow, ast.KindArg, ast.KindArgList,
		ast.KindStringPart, ast.KindBlock, ast.KindExprStmt, ast.KindReturn, ast.KindIf, ast.KindElseIf, ast.KindFor, ast.KindWhile, ast.KindDoWhile,
		ast.KindCase, ast.KindBreak, ast.KindContinue, ast.KindNop, ast.KindTry, ast.KindCatch:
		return false
	case ast.KindForeach:
		return !f.quietIteration(ast.Narrow[ast.Foreach](n))
	case ast.KindSwitch:
		choice := ast.Narrow[ast.Switch](n)
		return !f.plain(choice.Subject()) || anyOf(choice.Cases(), func(branch ast.Case) bool {
			return !branch.Cond().IsNil() && !f.plain(branch.Cond())
		})
	case ast.KindUnset:
		return anyOf(ast.Narrow[ast.Unset](n).Vars(), f.writesObject)
	case ast.KindAssign:
		return f.assignDisturbs(ast.Narrow[ast.Assign](n))
	case ast.KindBinary:
		return f.operatorDisturbs(ast.Narrow[ast.Binary](n))
	case ast.KindUnary:
		unary := ast.Narrow[ast.Unary](n)
		return unary.Op() != token.Bang && (f.writesObject(unary.Operand()) || !f.plain(unary.Operand()))
	case ast.KindPostfix:
		operand := ast.Narrow[ast.Postfix](n).Operand()
		return f.writesObject(operand) || !f.plain(operand)
	case ast.KindCast:
		return !f.plain(ast.Narrow[ast.Cast](n).Operand())
	case ast.KindEcho, ast.KindPrint, ast.KindInterpolatedString:
		plain := true
		ast.Children(n, func(child ast.Node) {
			if e, isExpr := ast.As[ast.Expr](child); isExpr {
				plain = plain && f.plain(e)
			}
		})
		return !plain
	case ast.KindArrayDimFetch:
		array := ast.Narrow[ast.ArrayDimFetch](n).Array()
		return !f.isArray(array) && !f.plain(array)
	case ast.KindPropertyFetch:
		return f.propertyDisturbs(ast.Narrow[ast.PropertyFetch](n))
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		if f.collectionCall(call) == 0 {
			return true
		}
		if itemReaders[f.methodName(call)] && !f.quietItems(call.Object()) {
			return true
		}
		return anyOf(call.Args().Args(), func(arg ast.Arg) bool {
			return arg.Unpack() || !f.plain(arg.Value()) && !f.quietClosure(arg.Value())
		})
	case ast.KindCall:
		return f.functionDisturbs(ast.Narrow[ast.Call](n))
	}
	return true
}

func (f *file) writesObject(target ast.Expr) bool {
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
		if !f.isArray(target) {
			return true
		}
	}
	return target.Kind() != ast.KindVariable
}

func (f *file) assignDisturbs(assign ast.Assign) bool {
	if f.writesObject(assign.Target()) {
		return true
	}
	switch assign.Op() {
	case token.Equals, token.CoalesceEqual:
		return false
	}
	return !f.plain(assign.Target()) || !f.plain(assign.Value())
}

func (f *file) operatorDisturbs(binary ast.Binary) bool {
	switch binary.Op() {
	case token.BooleanAnd, token.And, token.BooleanOr, token.Or, token.Xor, token.Coalesce, token.IsIdentical, token.IsNotIdentical:
		return false
	}
	return !f.plain(binary.Left()) || !f.plain(binary.Right())
}

func (f *file) propertyDisturbs(fetch ast.PropertyFetch) bool {
	members, resolved := f.propertyMembers(fetch)
	own := false
	if name, isVariable := f.variableName(fetch.Object()); isVariable {
		own = name == token.TextThis
	}
	return !resolved || slices.ContainsFunc(members, func(m codex.Member) bool {
		return m.Origin() != codex.Declared || m.Stated()&codex.GetHook != 0 || !own && m.Visibility() != symbols.Public
	})
}

func (f *file) functionDisturbs(call ast.Call) bool {
	name, named := f.functionName(call)
	target := f.callees(call.Node())
	if !named || !target.builtin(f) || !target.mutationFree() || ast.ArgsOf(call.Node()).RestPlaceholder() {
		return true
	}
	sizes := fold.Get(sizeReaders, name)
	for _, arg := range call.Args().Args().All() {
		value := arg.Value()
		switch {
		case arg.Unpack():
			return true
		case !f.plain(value) && (!sizes || !f.isArray(value)):
			return true
		}
	}
	return false
}
