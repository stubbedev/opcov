package codex

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// Twins reports whether nothing the codex knows of two classes tells them
// apart, besides their names, their attributes, the defaults of their typed
// properties, and which methods theirs call and pass their parameters to. calls
// judges two methods that call different ones.
func Twins(x, y ClassLike, by Reader, calls func(x, y Member) bool) bool {
	t := twins{x.f, y.f}
	return t.f.strictTypes == t.g.strictTypes && len(t.f.fnAliases())+len(t.g.fnAliases()) == 0 && t.f.version == t.g.version && t.classes(*x.r(), *y.r()) && t.members(x, y, by, calls)
}

// onlyPassing says what a method does with the parameters it passes on.
const onlyPassing = CallsNamedClass | LendsToCalls

type twins struct{ f, g *File }

func (t twins) classes(x, y classRecord) bool {
	if x.templates.count+y.templates.count+x.aliases.count+y.aliases.count+x.adaptations.count+y.adaptations.count > 0 {
		return false
	}
	return t.header(x, y)
}

func (t twins) members(x, y ClassLike, by Reader, calls func(x, y Member) bool) bool {
	mine, theirs := slices.Collect(x.Members(by)), slices.Collect(y.Members(by))
	return slices.EqualFunc(mine, theirs, func(x, y Member) bool {
		return t.member(*x.r(), *y.r()) && t.signature(x.signature(), y.signature()) && t.body(x, y, by, calls)
	})
}

func (t twins) member(x, y memberRecord) bool {
	typed := x.kind == symbols.Property && x.native != 0 && x.value != 0 && y.value != 0
	alike := t.text(x.name, y.name) && t.typ(x.native, y.native) && t.typ(x.docType, y.docType) && (typed || t.typ(x.value, y.value)) &&
		slices.EqualFunc(cut(t.f.params, x.params), cut(t.g.params, y.params), t.param)
	for _, r := range [...]*memberRecord{&x, &y} {
		r.withoutPlaces()
		r.bodyFlags &^= onlyPassing
	}
	return alike && x == y
}

func (t twins) param(x, y paramRecord) bool {
	alike := t.text(x.name, y.name) && t.typ(x.native, y.native) && t.typ(x.docType, y.docType) && t.typ(x.out, y.out) && t.typ(x.closureThis, y.closureThis) && t.typ(x.def, y.def)
	for _, r := range [...]*paramRecord{&x, &y} {
		r.name, r.native, r.docType, r.out, r.closureThis, r.def, r.span = text{}, 0, 0, 0, 0, 0, ast.Span{}
	}
	return alike && x == y
}

func (t twins) signature(x, y signatureRecord) bool {
	return x.templates.count+y.templates.count+x.asserts.count+y.asserts.count == 0 && x.allows == y.allows && x.throwsOfGetter == y.throwsOfGetter &&
		t.types(x.throws, y.throws) && t.typ(x.selfOut, y.selfOut) && t.typ(x.ifThisIs, y.ifThisIs)
}

func (t twins) body(x, y Member, by Reader, calls func(x, y Member) bool) bool {
	b, c := x.Body(by), y.Body(by)
	p, q := b.r(), c.r()
	same := b.sameNames(c, p.writes, q.writes) && b.sameNames(c, p.lambdaWrites, q.lambdaWrites) && b.sameNames(c, p.parentCalls, q.parentCalls) && b.sameNames(c, p.lent, q.lent) && b.sameNames(c, p.chained, q.chained)
	return same && (b.sameNames(c, p.calls, q.calls) && b.sameNames(c, p.lambdaCalls, q.lambdaCalls) || !token.EqualFoldASCII(x.Name(), token.TextConstructor) && calls(x, y))
}

func (t twins) text(x, y text) bool { return t.f.str(x) == t.g.str(y) }

func (t twins) typ(x, y types.ID) bool {
	return (x == 0) == (y == 0) && (x == 0 || types.Equal(t.f.typ(x), t.g.typ(y)))
}

func (t twins) names(x, y list) bool {
	return slices.EqualFunc(cut(t.f.names(), x), cut(t.g.names(), y), t.text)
}

func (t twins) types(x, y list) bool {
	return slices.EqualFunc(cut(t.f.ids(), x), cut(t.g.ids(), y), t.typ)
}
