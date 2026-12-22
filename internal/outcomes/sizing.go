package outcomes

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

const padLength = 1

func sized(t types.Type) bool {
	return slices.ContainsFunc(atoms(t), func(atom types.Type) bool {
		return atom.Kind() == types.KindShape || nonEmptyKinds[atom.Kind()] && atom.NonEmpty()
	})
}

func (c callee) nonEmpty(f *file) bool {
	return c.external(f) && c.all(func(m codex.Member) bool { return nonEmpty(m.Type()) })
}

type sizer struct {
	param   string
	settles func(f *file, args ast.Nodes[ast.Arg]) bool
}

var sizers = map[string][]sizer{
	"explode":      {{param: "separator"}, {param: "limit"}},
	"range":        {},
	"str_split":    {{param: "string"}},
	"mb_str_split": {{param: "string"}},
	"array_chunk":  {{param: "array"}},
	"array_fill":   {{param: "count"}},
	"array_pad":    {{param: "array", settles: padded}, {param: "length"}},
}

func padded(f *file, args ast.Nodes[ast.Arg]) bool {
	if args.Len() <= padLength || anyOf(args, func(arg ast.Arg) bool { return arg.Unpack() || !arg.Name().IsNil() }) {
		return false
	}
	bounds, integer := integerBounds(f.result.TypeOf(args.At(padLength).Value().ID()))
	return integer && (bounds.HasMin && bounds.Min > 0 || bounds.HasMax && bounds.Max < 0)
}

func (f *file) resizes(n ast.Node, target callee, position int, arg ast.Arg) bool {
	call, isCall := ast.As[ast.Call](n)
	if !isCall || !target.builtin(f) {
		return true
	}
	name, named := f.functionName(call)
	deciding, listed := sizers[strings.ToLower(name)]
	if !named || !listed {
		return true
	}
	param, found := paramAt(target.members[0], position, arg, f.source.Src)
	return !found || slices.ContainsFunc(deciding, func(by sizer) bool {
		return by.param == param.Name() && (by.settles == nil || !by.settles(f, call.Args().Args()))
	})
}

func (f *file) sizing(n ast.Node, target callee) doubt {
	if !target.external(f) {
		return 0
	}
	var found doubt
	resized := false
	for position, arg := range ast.ArgsOf(n).Args().All() {
		given := f.taint(arg.Value())
		given.self &^= converted
		if arg.Unpack() {
			found |= given.element().self
			resized = resized || given.element().self != 0
			continue
		}
		if !target.all(func(m codex.Member) bool { return carries(m, position, arg, f.source.Src) }) {
			found |= given.self
			resized = resized || given.self != 0 && f.resizes(n, target, position, arg)
		}
	}
	switch {
	case resized:
		return found | missedLookup
	case found != 0:
		return documentedOnly
	}
	return 0
}

func carries(member codex.Member, position int, arg ast.Arg, src string) bool {
	param, found := paramAt(member, position, arg, src)
	if !found {
		return false
	}
	native := param.Native()
	return native.IsNil() || native.Kind() == types.KindMixed
}
