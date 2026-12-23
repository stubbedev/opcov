package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const msgRedundantNativeType = "type %s is redundant with type %s"

// redundantNames reports the classes of a declared type that PHP refuses as
// repeated. The parser reports what the text alone shows; this resolves names.
func (a *Analyzer) redundantNames(declared ast.Type) {
	if !a.enabled.has(InvalidNativeType) {
		return
	}
	var members ast.Nodes[ast.Type]
	switch declared.Kind() {
	case ast.KindUnionType:
		members = ast.Narrow[ast.UnionType](declared).Types()
	case ast.KindIntersectionType:
		members = ast.Narrow[ast.IntersectionType](declared).Types()
	default:
		return
	}
	for i, member := range members.All() {
		a.redundantNames(member)
		for j := range i {
			other := members.At(j)
			if a.eitherWithin(member, other, a.sameText) {
				break
			}
			if a.eitherWithin(member, other, a.sameName) {
				a.breach(InvalidNativeType, member.Span(), msgRedundantNativeType, a.typeText(member), a.typeText(other))
				break
			}
		}
	}
}

func (a *Analyzer) typeText(t ast.Type) string { return t.Span().Text(a.src.Text) }

func (a *Analyzer) eitherWithin(t, other ast.Type, same func(narrow, wide ast.Type) bool) bool {
	return namesWithin(t, other, same) || namesWithin(other, t, same)
}

// namesWithin tells whether every class wide asks for is one narrow names too.
// PHP knows no hierarchy of classes while it compiles.
func namesWithin(narrow, wide ast.Type, same func(narrow, wide ast.Type) bool) bool {
	if both, ok := ast.As[ast.IntersectionType](wide); ok {
		if narrow.Kind() != ast.KindIntersectionType {
			return false
		}
		for _, part := range both.Types().All() {
			if !namesWithin(narrow, part, same) {
				return false
			}
		}
		return true
	}
	if parts, ok := ast.As[ast.IntersectionType](narrow); ok {
		for _, part := range parts.Types().All() {
			if same(part, wide) {
				return true
			}
		}
		return false
	}
	return same(narrow, wide)
}

func (a *Analyzer) sameText(x, y ast.Type) bool {
	return strings.EqualFold(a.typeText(x), a.typeText(y))
}

func (a *Analyzer) sameName(narrow, wide ast.Type) bool {
	name, ok := a.classWritten(narrow)
	if !ok {
		return false
	}
	other, ok := a.classWritten(wide)
	if !ok {
		return strings.EqualFold(name.Name, token.TextTraversable) && a.native(wide).Kind() == types.KindIterable
	}
	return strings.EqualFold(name.Name, other.Name) && name.Late == other.Late
}

func (a *Analyzer) classWritten(t ast.Type) (codex.ClassRef, bool) {
	named, ok := ast.As[ast.NamedType](t)
	if !ok {
		return codex.ClassRef{}, false
	}
	return codex.ClassNamed(named.Name(), a.src)
}
