package analyzer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type enumReturning struct{}

func (enumReturning) Callees() []Callee {
	return []Callee{
		{Class: token.TextUnitEnum, Name: token.TextCases},
		{Class: token.TextBackedEnum, Name: token.TextFrom},
		{Class: token.TextBackedEnum, Name: token.TextTryFrom},
	}
}

func (enumReturning) ReturnType(c Call) (types.Type, bool) {
	if c.Receiver.Kind() != types.KindNamed {
		return types.Type{}, false
	}
	k, ok := c.from.classNamed(c.Receiver.Class())
	if !ok || k.Decl().Kind() != symbols.Enum {
		return types.Type{}, false
	}
	ar := c.Arena
	var declared []codex.Member
	for l := range k.Members() {
		if l.Member().Kind() == symbols.Case {
			declared = append(declared, l.Member())
		}
	}
	slices.SortFunc(declared, func(x, y codex.Member) int { return cmp.Compare(x.Span().Start, y.Span().Start) })
	cases := make([]types.Type, len(declared))
	for i, m := range declared {
		cases[i] = ar.EnumCase(k.Name(), m.Name())
	}
	if token.ToLowerASCII(c.Callee.Name) == token.TextCases {
		items := make([]types.Type, len(cases))
		for i, kase := range cases {
			items[i] = ar.ShapeItem(ar.IntLit(int64(i)), kase, false)
		}
		return ar.Shape(types.ShapeSpec{Items: items, List: true}), true
	}
	value, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	var found []types.Type
	missed := false
	for atom := range value.Atoms() {
		if atom.Kind() != types.KindIntLit && atom.Kind() != types.KindStringLit {
			return types.Type{}, false
		}
		hit := false
		for i, kase := range cases {
			if types.Equal(ar.Import(declared[i].Value()), atom) {
				found, hit = append(found, kase), true
			}
		}
		missed = missed || !hit
	}
	if token.ToLowerASCII(c.Callee.Name) == token.ToLowerASCII(token.TextTryFrom) && missed {
		found = append(found, ar.Null())
	}
	if len(found) == 0 {
		return types.Type{}, false
	}
	return ar.Union(found...), true
}
