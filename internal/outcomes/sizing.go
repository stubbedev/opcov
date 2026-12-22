package outcomes

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

func sized(t types.Type) bool {
	return slices.ContainsFunc(atoms(t), func(atom types.Type) bool {
		return atom.Kind() == types.KindShape || nonEmptyKinds[atom.Kind()] && atom.NonEmpty()
	})
}

func (c callee) nonEmpty(f *file) bool {
	return c.external(f) && c.all(func(m codex.Member) bool { return nonEmpty(m.Type()) })
}

func (f *file) sizing(n ast.Node, target callee) doubt {
	if !target.external(f) {
		return 0
	}
	var found doubt
	for position, arg := range ast.ArgsOf(n).Args().All() {
		given := f.taint(arg.Value())
		if arg.Unpack() {
			found |= given.element().self
			continue
		}
		if !target.all(func(m codex.Member) bool { return carries(m, position, arg, f.source.Src) }) {
			found |= given.self
		}
	}
	if found != 0 {
		return found | missedLookup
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
