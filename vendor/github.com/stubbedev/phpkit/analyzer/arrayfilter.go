package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type arrayEntryType struct {
	key, value types.Type
}

type entryFilter func(arrayEntryType) (kept arrayEntryType, always bool)

func arrayFilter(c Call) (types.Type, bool) {
	if c.unknownArg(iteratedArg) {
		return c.Arena.MixedArray(types.MaybeEmpty), true
	}
	t, ok := c.arg(iteratedArg)
	if !ok || !c.from.allOf(t, isArray) {
		return types.Type{}, false
	}
	filter, ok := c.entryFilter()
	if !ok {
		return types.Type{}, false
	}
	return c.Arena.Map(t, func(atom types.Type) (types.Type, bool) { return c.filteredEntries(atom, filter), true }), true
}

func (c Call) entryFilter() (entryFilter, bool) {
	if len(c.Args) <= iterationCallArg || c.Args[iterationCallArg].Kind() == types.KindNull {
		return c.truthyEntry, true
	}
	params, ok := c.filteredBy()
	if !ok || iterationCallArg >= len(c.args) || c.args[iterationCallArg].unpack {
		return nil, false
	}
	callback := c.args[iterationCallArg].value
	if callback.IsNil() {
		return nil, false
	}
	switch callback.Kind() {
	case ast.KindArrowFunction:
		f := ast.Narrow[ast.ArrowFunction](callback)
		return c.conditionFilter(f.Params(), f.Body(), params), f.Params().Len() > 0
	case ast.KindClosure:
		f := ast.Narrow[ast.Closure](callback)
		returned, ok := onlyReturned(f)
		return c.conditionFilter(f.Params(), returned, params), ok && f.Params().Len() > 0
	}
	predicate, ok := c.from.predicate(c.Args[iterationCallArg])
	if !ok || predicate.member.NumAssertions() == 0 {
		return nil, false
	}
	return c.assertionFilter(predicate, params), true
}

type filteredBy uint8

const (
	filteredByValue filteredBy = iota
	filteredByKey
	filteredByBoth
)

func (c Call) filteredBy() (filteredBy, bool) {
	if len(c.Args) <= filterModeArg {
		return filteredByValue, true
	}
	mode, ok := c.intArg(filterModeArg)
	switch mode {
	case arrayFilterUseKey:
		return filteredByKey, ok
	case arrayFilterUseBoth:
		return filteredByBoth, ok
	}
	return filteredByValue, ok && mode == 0
}

func (by filteredBy) positions() (value, key int) {
	switch by {
	case filteredByKey:
		return -1, 0
	case filteredByBoth:
		return 0, 1
	}
	return 0, -1
}

func onlyReturned(c ast.Closure) (ast.Expr, bool) {
	stmts := c.Body().Stmts()
	if stmts.Len() != 1 {
		return ast.Expr{}, false
	}
	r, ok := ast.As[ast.Return](stmts.At(0))
	if !ok || r.Value().IsNil() {
		return ast.Expr{}, false
	}
	return r.Value(), true
}

func (c Call) conditionFilter(params ast.Nodes[ast.Param], cond ast.Expr, by filteredBy) entryFilter {
	a := c.from
	value, key := by.positions()
	name := func(i int) (string, bool) {
		if i < 0 || i >= params.Len() {
			return token.TextNone, false
		}
		return ast.VariableName(a.src.Text, params.At(i).Var()), true
	}
	valueName, byValue := name(value)
	keyName, byKey := name(key)
	return func(e arrayEntryType) (arrayEntryType, bool) {
		s := a.clone(c.scope)
		s.exited = false
		if byValue {
			s.set(valueName, c.filteredItem(e))
		}
		if byKey {
			s.set(keyName, e.keyRead())
		}
		outer, anything, open := a.rec, a.flow.anything, a.flow.open
		a.rec = nil
		a.quiet++
		body, _ := a.enter(cond, s)
		a.quiet--
		a.rec, a.flow.anything, a.flow.open = outer, anything, open
		defer func() {
			a.release(body)
			a.release(s)
		}()
		if body.exited {
			return arrayEntryType{a.arena.Never(), a.arena.Never()}, false
		}
		always := s.exited
		held := func(name string, by bool, t types.Type) types.Type {
			if !by {
				return t
			}
			if left, ok := s.get(name); ok && left.typ.Kind() == types.KindNever {
				always = true
			}
			kept, _ := body.get(name)
			return a.orMixed(kept.typ)
		}
		return arrayEntryType{held(keyName, byKey, e.key), held(valueName, byValue, e.value)}, always
	}
}

func (c Call) filteredItem(e arrayEntryType) valued {
	return documented(e.value).overflowing(c.args[iteratedArg].overflows &^ keyedByTaken)
}

func (e arrayEntryType) keyRead() valued {
	key := documented(e.key)
	if onlyKeyText(e.key) {
		return key.overflowing(readAsKey)
	}
	return key
}

func (a *Analyzer) predicate(callback types.Type) (declared, bool) {
	origin, ok := callback.Origin()
	if callback.Kind() == types.KindStringLit {
		origin, ok = types.CallableOrigin{Function: callback.Literal()}, true
	}
	if !ok {
		return declared{}, false
	}
	if origin.Class == token.TextNone {
		fn, ok := a.functionSeen(origin.Function)
		return declared{kind: FunctionCall, member: fn}, ok
	}
	k, ok := a.classNamed(origin.Class)
	if !ok {
		return declared{}, false
	}
	look, ok := k.Method(origin.Function)
	if !ok {
		return declared{}, false
	}
	return declared{kind: MethodCall, class: k, look: look, member: look.Member()}, true
}

func (c Call) assertionFilter(d declared, by filteredBy) entryFilter {
	a := c.from
	params := a.declaredParams(d)
	value, key := by.positions()
	return func(e arrayEntryType) (arrayEntryType, bool) {
		always := false
		for n := range d.member.NumAssertions() {
			assertion := d.member.Assertion(n)
			negated, applies := a.applying(d.member, assertion, codex.AssertsIfTrue)
			if !applies || memberTarget(assertion) {
				continue
			}
			for i, p := range params {
				if p.name != assertion.Target() || i != value && i != key {
					continue
				}
				held, passed := &e.value, c.filteredItem(e)
				if i == key {
					held, passed = &e.key, e.keyRead()
				}
				asserted := a.expand(a.bind(assertion.Type(), nil, callee{}))
				always = always || a.refined(passed, assertedRefinement(asserted, !negated)).typ.Kind() == types.KindNever
				*held = a.refined(passed, assertedRefinement(asserted, negated)).typ
			}
		}
		return e, always
	}
}

func (c Call) truthyEntry(e arrayEntryType) (arrayEntryType, bool) {
	always := types.Truthiness(e.value) == types.AlwaysTruthy
	e.value = c.from.check.Intersect(c.Arena, e.value, c.Arena.Mixed(types.MixedTruthy))
	return e, always
}

func (e arrayEntryType) dropped() bool {
	return e.key.Kind() == types.KindNever || e.value.Kind() == types.KindNever
}

func (c Call) filteredEntries(atom types.Type, filter entryFilter) types.Type {
	if atom.Kind() != types.KindShape {
		key, value := c.from.keyValue(atom)
		kept, _ := filter(arrayEntryType{key, value})
		if kept.dropped() {
			return c.Arena.Shape(types.ShapeSpec{})
		}
		return c.Arena.Array(kept.key, kept.value, types.MaybeEmpty)
	}
	mark := len(c.from.typeBuf)
	defer func() { c.from.typeBuf = c.from.typeBuf[:mark] }()
	for item := range atom.Elems() {
		kept, always := filter(arrayEntryType{item.Key(), item.Value()})
		if !kept.dropped() {
			c.from.typeBuf = append(c.from.typeBuf, c.Arena.ShapeItem(item.Key(), kept.value, item.Optional() || !always))
		}
	}
	spec := atom.SpecWith(c.from.typeBuf[mark:])
	spec.List, spec.NonEmpty, spec.NextKey = false, false, types.Type{}
	if spec.Unsealed {
		rest, _ := filter(arrayEntryType{spec.RestKey, spec.RestValue})
		spec.RestKey, spec.RestValue = rest.key, rest.value
		if rest.dropped() {
			spec.Unsealed, spec.RestKey, spec.RestValue = false, types.Type{}, types.Type{}
		}
	}
	return c.Arena.Shape(spec)
}
