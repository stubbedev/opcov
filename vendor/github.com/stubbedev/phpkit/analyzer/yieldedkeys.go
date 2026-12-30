package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type yieldedKeys struct {
	keys       types.Type
	from       []declared
	order, low int
	settled    bool
}

func (a *Analyzer) exactReturn(call ast.Expr, d declared, returned types.Type) types.Type {
	return a.yieldedReturn(call, d, a.prefixedReturn(call, d, returned))
}

func (a *Analyzer) yieldedReturn(call ast.Expr, d declared, returned types.Type) types.Type {
	if a.features&FeatureCheckSpreadKeys == 0 || !a.anyOf(returned, a.leavesKeysOpen) || !a.yieldsReadably(d) {
		return returned
	}
	if a.fn.delegating == call.ID() {
		a.delegates = append(a.delegates, d)
		return returned
	}
	key := a.keysYielded(d)
	if isUnknown(key) || types.HasTemplate(key) {
		return returned
	}
	return a.arena.Map(returned, func(atom types.Type) (types.Type, bool) {
		if !a.leavesKeysOpen(atom) {
			return atom, true
		}
		return a.keyedBy(atom, key), true
	})
}

func (a *Analyzer) leavesKeysOpen(atom types.Type) bool {
	return (atom.Kind() == types.KindIterable || traversableByGenerator(atom)) && a.keyedOtherwise(atom)
}

func isGenerator(atom types.Type) bool {
	return atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), token.TextGenerator)
}

func traversableByGenerator(atom types.Type) bool {
	return isGenerator(atom) || atom.Kind() == types.KindNamed && (strings.EqualFold(atom.Class(), token.TextIterator) || strings.EqualFold(atom.Class(), token.TextTraversable))
}

func (a *Analyzer) keyedBy(atom, key types.Type) types.Type {
	_, value := a.keyValue(atom)
	value = a.orMixed(value)
	if atom.Kind() == types.KindIterable {
		return a.arena.Iterable(key, value)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = append(a.typeBuf, key, value)
	for i := 2; i < atom.Len(); i++ {
		a.typeBuf = append(a.typeBuf, atom.At(i))
	}
	return a.arena.Named(atom.Class(), atom.Late(), a.typeBuf[mark:]...)
}

func (a *Analyzer) yieldsReadably(d declared) bool {
	file := d.member.File()
	return d.ok && a.readable(file) && mayYield(d.member.Span().Text(a.fileInput(file).Src))
}

func (a *Analyzer) delegate(operand ast.Expr, s *scope) (from types.Type, left bool) {
	if !a.fn.followed || a.fn.lambda != noLambda {
		return a.expr(operand, s), false
	}
	outer, mark := a.fn.delegating, len(a.delegates)
	a.fn.delegating = operand.ID()
	from = a.expr(operand, s)
	a.fn.delegating = outer
	return from, len(a.delegates) > mark
}

func (a *Analyzer) keysYielded(d declared) types.Type {
	yielded := a.yieldedKeysOf(d)
	if !yielded.settled {
		a.readDelegates(yielded)
		(&keySettling{a: a}).settle(yielded)
	}
	if yielded.keys.Kind() == types.KindNever {
		return a.arena.Int()
	}
	return yielded.keys
}

func (a *Analyzer) readDelegates(first *yieldedKeys) {
	read := map[*yieldedKeys]bool{first: true}
	for pending := []*yieldedKeys{first}; len(pending) > 0; {
		last := len(pending) - 1
		yielded := pending[last]
		pending = pending[:last]
		for _, d := range yielded.from {
			if next := a.yieldedKeysOf(d); !next.settled && !read[next] {
				read[next] = true
				pending = append(pending, next)
			}
		}
	}
}

type keySettling struct {
	a     *Analyzer
	order int
	open  []*yieldedKeys
}

func (k *keySettling) settle(yielded *yieldedKeys) {
	k.order++
	yielded.order, yielded.low = k.order, k.order
	first := len(k.open)
	k.open = append(k.open, yielded)
	for _, d := range yielded.from {
		next := k.a.followedKeys[followedKeyOf(d)]
		switch {
		case next.settled:
		case next.order == 0:
			k.settle(next)
			yielded.low = min(yielded.low, next.low)
		default:
			yielded.low = min(yielded.low, next.order)
		}
		yielded.keys = k.a.arena.Union(yielded.keys, next.keys)
	}
	if yielded.low != yielded.order {
		return
	}
	for _, member := range k.open[first:] {
		member.keys, member.settled = yielded.keys, true
	}
	k.open = k.open[:first]
}

func (a *Analyzer) yieldedKeysOf(d declared) *yieldedKeys {
	key := followedKeyOf(d)
	if known, ok := a.followedKeys[key]; ok {
		return known
	}
	yielded := &yieldedKeys{keys: a.arena.ExplicitMixed(), settled: true}
	a.followedKeys[key] = yielded
	if keys, from, ok := a.followYields(d); ok {
		*yielded = yieldedKeys{keys: keys, from: from}
	}
	return yielded
}

func (a *Analyzer) followYields(d declared) (keys types.Type, from []declared, read bool) {
	defer a.enterFile(d.member.File())()
	defer a.leaveFollowed(a.enterFollowed())
	f, body, s, ok := a.followedEntry(d)
	if !ok {
		return types.Type{}, nil, false
	}
	defer a.leaveBody(s)
	if generates(body.Node()) != generatorYes || d.kind == FunctionCall && !a.declaredOutright(d) {
		return types.Type{}, nil, false
	}
	f.followed = true
	mark := len(a.delegates)
	defer func() { a.delegates = a.delegates[:mark] }()
	a.body(f, body, s)
	return a.flow.result.typ.At(0), slices.Clone(a.delegates[mark:]), true
}

func (a *Analyzer) declaredOutright(d declared) bool {
	at, outright := d.member.Span(), true
	ast.Walk(a.tree.Program(), func(n ast.Node) bool {
		if span := n.Span(); span == at || span.Start > at.Start || span.End < at.End {
			return false
		}
		switch n.Kind() {
		case ast.KindProgram, ast.KindNamespace, ast.KindDeclare, ast.KindBlock:
		default:
			outright = false
		}
		return outright
	})
	return outright
}
