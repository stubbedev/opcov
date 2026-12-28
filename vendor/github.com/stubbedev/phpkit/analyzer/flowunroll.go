package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	foreachUnrollLimit       = 16
	foreachUnrollNestedLimit = 8
)

func (a *Analyzer) unrolledKeys(f ast.Foreach, iterated types.Type) (int, bool) {
	if a.infersFromValidParts() || f.ByRef() || f.Value().Kind() != ast.KindVariable || !f.Key().IsNil() && f.Key().Kind() != ast.KindVariable || iterated.IsNil() {
		return 0, false
	}
	keys := 0
	for atom := range iterated.Atoms() {
		if atom.Kind() != types.KindShape {
			return 0, false
		}
		keys += atom.Len()
	}
	switch factor := max(a.fn.unrollFactor, 1); {
	case keys == 0 || keys > foreachUnrollLimit:
		return 0, false
	case a.inLoopPass(len(a.exits)) && !a.writesOffsetWith(f):
		a.deferredUnrolls++
		return 0, false
	case factor > 1 && factor*keys > foreachUnrollNestedLimit:
		return 0, false
	}
	return keys, true
}

func (a *Analyzer) inLoopPass(enclosing int) bool {
	for _, e := range a.exits[a.fn.exits:enclosing] {
		if e.loop && !e.unrolled && !e.final {
			return true
		}
	}
	return false
}

func (a *Analyzer) unrollsInFinalWalk(deferred int) bool {
	return a.deferredUnrolls > deferred && !a.inLoopPass(len(a.exits)-1)
}

func (a *Analyzer) writesOffsetWith(f ast.Foreach) bool {
	names := make([]string, 0, 2)
	for _, v := range [...]ast.Expr{f.Key(), f.Value()} {
		if variable, ok := ast.As[ast.Variable](v); ok {
			names = append(names, ast.VariableName(a.src.Text, variable))
		}
	}
	writes := false
	ast.Walk(f.Body().Node(), func(n ast.Node) bool {
		if writes {
			return false
		}
		if as, ok := ast.As[ast.Assign](n); ok {
			writes = a.dimMentions(as.Target(), names)
		}
		return !writes
	})
	return writes
}

func (a *Analyzer) dimMentions(target ast.Expr, names []string) bool {
	for d, ok := ast.As[ast.ArrayDimFetch](target); ok; d, ok = ast.As[ast.ArrayDimFetch](d.Array()) {
		if !d.Dim().IsNil() && a.mentions(d.Dim().Node(), names) {
			return true
		}
	}
	return false
}

func (a *Analyzer) mentions(within ast.Node, names []string) bool {
	found := false
	ast.Walk(within, func(n ast.Node) bool {
		if v, ok := ast.As[ast.Variable](n); ok {
			name := ast.VariableName(a.src.Text, v)
			for _, want := range names {
				found = found || name == want
			}
		}
		return !found
	})
	return found
}

func (a *Analyzer) unroll(f ast.Foreach, iterated valued, keys int, s *scope) {
	a.exits = append(a.exits, exit{loop: true, unrolled: true, dim: a.iterationDim(f, iterated.typ), element: a.iterationElement(f)})
	outer := a.fn.unrollFactor
	a.fn.unrollFactor = max(outer, 1) * keys
	defer func() { a.fn.unrollFactor = outer }()
	thrown, points := len(a.flow.thrown), len(a.flow.points)
	start := a.entered(f.Stmt(), s)
	defer a.release(start)
	var body, ends *scope
	for shape := range iterated.typ.Atoms() {
		entries, end := a.unrolledShape(f, valued{shape, iterated.native, iterated.overflows}, start)
		if entries == nil {
			continue
		}
		a.collect(&body, entries)
		a.release(entries)
		if end != nil {
			a.collect(&ends, end)
			a.release(end)
		}
	}
	if ends != nil && a.anyOf(iterated.typ, types.Type.Unsealed) {
		a.beyondKeys(f, iterated, body, ends)
	}
	a.flow.thrown, a.flow.points = a.flow.thrown[:thrown], a.flow.points[:points]
	breaks := a.exits[len(a.exits)-1].scope
	a.exits[len(a.exits)-1].scope = nil
	a.stmt(f.Body(), body)
	a.release(body)
	last := a.exits[len(a.exits)-1]
	a.exits = a.exits[:len(a.exits)-1]
	a.leaveJumps()
	for _, dropped := range [...]*scope{last.scope, last.next} {
		if dropped != nil {
			a.release(dropped)
		}
	}
	if breaks != nil {
		a.collect(&ends, breaks)
		a.release(breaks)
	}
	if ends == nil {
		ends = a.clone(s)
		ends.exited = true
	}
	if !a.allOf(iterated.typ, nonEmptyArray) {
		a.neverEntered(f.Subject(), s)
		a.absorb(ends, s)
	}
	a.replace(s, ends)
}

func (a *Analyzer) beyondKeys(f ast.Foreach, iterated valued, body, ends *scope) {
	e := &a.exits[len(a.exits)-1]
	e.key, e.value = a.iterateValue(iterated)
	head := a.clone(ends)
	a.quiet++
	defer func() { a.quiet-- }()
	for round := 1; ; round++ {
		entry := a.clone(head)
		a.absorb(entry, ends)
		back, out := a.pass(f.Stmt(), entry)
		a.release(out)
		a.release(entry)
		if back.exited {
			a.release(back)
			break
		}
		a.absorb(body, back)
		if round >= widenAfter {
			a.widen(back, head)
		}
		if round == maxPasses || a.same(head, back) {
			a.release(back)
			break
		}
		a.release(head)
		head = back
	}
	a.absorb(ends, head)
	a.release(head)
}

func (a *Analyzer) unrolledShape(f ast.Foreach, shape valued, s *scope) (entries, end *scope) {
	chain := a.clone(s)
	walked := 0
	var held iteration
	for item := range shape.typ.Elems() {
		iter := a.clone(chain)
		held = a.itemIteration(shape, item)
		a.bindIteration(f, held, iter)
		a.collect(&entries, iter)
		walked++
		a.quiet++
		a.stmt(f.Body(), iter)
		a.continued(iter)
		a.quiet--
		switch {
		case iter.exited && item.Optional():
			a.release(iter)
		case iter.exited:
			a.release(iter)
			a.release(chain)
			return entries, nil
		case item.Optional():
			a.absorb(iter, chain)
			a.release(chain)
			chain = iter
		default:
			a.release(chain)
			chain = iter
		}
	}
	switch walked {
	case 0:
		a.release(chain)
		return nil, nil
	case 1:
		again := a.clone(chain)
		a.quiet++
		a.bindIteration(f, held, again)
		a.quiet--
		a.absorb(entries, again)
		a.release(again)
	}
	return entries, chain
}

var iterationTargetCodes = offsetWriteCodes.union(arrayKeyCodes)

func (a *Analyzer) entered(st ast.Stmt, s *scope) *scope {
	start := a.clone(s)
	f, ok := ast.As[ast.Foreach](st)
	if !ok || !a.narrowable(f.Subject()) {
		return start
	}
	if held := a.quietly(f.Subject(), s).typ; !held.IsNil() && a.allOf(held, isArray) && !a.allOf(held, types.Type.NonEmpty) {
		a.refineNonEmpty(f.Subject(), start)
	}
	return start
}

func (a *Analyzer) bindIteration(f ast.Foreach, it iteration, body *scope) {
	outer := a.silence(iterationTargetCodes)
	if !f.Key().IsNil() {
		a.assign(f.Key(), it.key, body)
	}
	element, refers := ast.As[ast.Variable](f.Value())
	refers = refers && f.ByRef()
	if refers {
		body.detach(ast.VariableName(a.src.Text, element))
	}
	a.assign(f.Value(), it.value, body)
	a.silent = outer
	if refers {
		a.referToItem(ast.VariableName(a.src.Text, element), f.Subject(), it.key.typ, body)
	}
	a.trackIteration(f, it.value, body)
	a.bindKeyed(f, body)
}

func (a *Analyzer) trackIteration(f ast.Foreach, value valued, body *scope) {
	if v, ok := ast.As[ast.Variable](f.Value()); ok {
		body.bind(ast.VariableName(a.src.Text, v), boundByForeach)
	}
	key, ok := ast.As[ast.Variable](f.Key())
	if !ok {
		return
	}
	body.bind(ast.VariableName(a.src.Text, key), boundByForeach)
	if dim := a.exits[len(a.exits)-1].dim; dim != token.TextNone && !value.typ.IsNil() {
		body.narrowPath(dim, value)
	}
}

func (a *Analyzer) bindKeyed(f ast.Foreach, body *scope) {
	key, ok := ast.As[ast.Variable](f.Value())
	if !ok {
		return
	}
	name, args, ok := a.calledFunction(f.Subject())
	if !ok || name != functionArrayKeys || args.Args().Len() == 0 {
		return
	}
	array := args.Args().At(0).Value()
	if !a.narrowable(array) {
		return
	}
	_, value := a.iterateValue(a.quietly(array, body))
	body.narrowPath(a.variableDim(a.pathKey(array), key), a.mixedOr(value))
}
