package codex

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const maxNativeParts = 16

func (s *scanner) native(t ast.Type) types.ID {
	if t.IsNil() {
		return 0
	}
	out, _ := NativeType(s.arena, t, s.source())
	return out.ID()
}

// ParamNative gives the declared type of a parameter, which a default of null makes nullable.
func ParamNative(a *types.Arena, native types.Type, def ast.Expr, src string) types.Type {
	fetch, ok := ast.As[ast.ConstFetch](def)
	if native.IsNil() || !ok {
		return native
	}
	if null, ok := KeywordConstant(a, fetch.Name().Span().Text(src)); !ok || null.Kind() != types.KindNull {
		return native
	}
	return a.UnionInMixed(native, a.Null())
}

// Source is the text that a node is from, and what its names stand for. In is the class around
// the node.
type Source struct {
	Path  string
	Text  string
	Names *names.Table
	In    Enclosing
}

// NativeType gives the type that a declaration in code stands for.
func NativeType(a *types.Arena, t ast.Type, src Source) (types.Type, bool) {
	switch t.Kind() {
	case ast.KindNamedType:
		return namedType(a, ast.Narrow[ast.NamedType](t).Name(), src)
	case ast.KindNullableType:
		inner, ok := NativeType(a, ast.Narrow[ast.NullableType](t).Inner(), src)
		return a.Union(inner, a.Null()), ok
	case ast.KindUnionType:
		parts, ok := nativeParts(a, ast.Narrow[ast.UnionType](t).Types(), src)
		return a.Union(parts.types()...), ok
	case ast.KindIntersectionType:
		parts, ok := nativeParts(a, ast.Narrow[ast.IntersectionType](t).Types(), src)
		return a.Intersection(parts.types()...), ok
	}
	return types.Type{}, false
}

type parts struct {
	buf  [maxNativeParts]types.Type
	n    int
	more []types.Type
}

func (p *parts) add(t types.Type) {
	switch {
	case p.more != nil:
		p.more = append(p.more, t)
	case p.n == len(p.buf):
		p.more = append(slices.Clone(p.buf[:]), t)
	default:
		p.buf[p.n] = t
		p.n++
	}
}

func (p *parts) types() []types.Type {
	if p.more != nil {
		return p.more
	}
	return p.buf[:p.n]
}

func nativeParts(a *types.Arena, ts ast.Nodes[ast.Type], src Source) (parts, bool) {
	var out parts
	for i := range ts.Len() {
		t, ok := NativeType(a, ts.At(i), src)
		if !ok {
			return parts{}, false
		}
		out.add(t)
	}
	return out, true
}

func namedType(a *types.Arena, name ast.Name, src Source) (types.Type, bool) {
	if r, ok := src.Names.Lookup(name.ID()); ok {
		return a.Class(r.Name), true
	}
	if ref, ok := ClassNamed(name, src); ok {
		return a.Named(ref.Name, ref.Late), true
	}
	text := name.Span().Text(src.Text)
	if strings.EqualFold(text, token.TextParent) {
		return src.In.ParentType(a)
	}
	var buf [keyBuffer]byte
	return a.Keyword(string(token.AppendLowerASCII(buf[:0], text)))
}

var magicReturns = func() map[string]func(*types.Arena) types.Type {
	void := (*types.Arena).Void
	m := map[string]func(*types.Arena) types.Type{
		token.TextConstructor: void, token.TextDestructor: void, token.TextUnsetMethod: void, token.TextWakeup: void,
		token.TextCloneMethod: void, token.TextSet: void, token.TextUnserializeMethod: void,
		token.TextToString:    func(a *types.Arena) types.Type { return a.String(0) },
		token.TextIssetMethod: (*types.Arena).Bool,
		token.TextSleep:       func(a *types.Arena) types.Type { return a.Array(a.Int(), a.String(0), types.MaybeEmpty) },
		token.TextSerializeMethod: func(a *types.Arena) types.Type {
			return a.Array(a.ExplicitMixed(), a.ExplicitMixed(), types.MaybeEmpty)
		},
		token.TextDebugInfo: func(a *types.Arena) types.Type {
			return a.Union(a.Array(a.ExplicitMixed(), a.ExplicitMixed(), types.MaybeEmpty), a.Null())
		},
	}
	lowered := make(map[string]func(*types.Arena) types.Type, len(m))
	for name, build := range m {
		lowered[token.ToLowerASCII(name)] = build
	}
	return lowered
}()

// ImpliesReturn tells whether PHP fixes what a method returns by its name, so that
// its native type is that one and not a written one.
func ImpliesReturn(method string) bool {
	var buf [keyBuffer]byte
	_, implied := magicReturns[string(token.AppendLowerASCII(buf[:0], method))]
	return implied
}
