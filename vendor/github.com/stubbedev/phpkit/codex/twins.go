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
func Twins(x, y ClassLike, calls func(x, y Member) bool) bool {
	t := twins{x.f, y.f}
	return t.f.strictTypes == t.g.strictTypes && len(t.f.fnAliases())+len(t.g.fnAliases()) == 0 && t.f.version == t.g.version && t.classes(*x.r(), *y.r()) && t.members(x, y, calls)
}

// onlyPassing says what a method does with the parameters it passes on.
const onlyPassing = CallsNamedClass | LendsToCalls

type twins struct{ f, g *File }

func (t twins) classes(x, y classRecord) bool {
	if x.templates.count+y.templates.count+x.aliases.count+y.aliases.count+x.adaptations.count+y.adaptations.count > 0 {
		return false
	}
	alike := t.text(x.parent, y.parent) && t.names(x.interfaces, y.interfaces) && t.names(x.traits, y.traits) && t.types(x.mixins, y.mixins) &&
		t.typ(x.backing, y.backing) &&
		slices.EqualFunc(cut(t.f.inherits(), x.inherits), cut(t.g.inherits(), y.inherits), func(x, y inheritRecord) bool {
			return x.kind == y.kind && t.text(x.name, y.name) && t.types(x.args, y.args)
		})
	for _, r := range [...]*classRecord{&x, &y} {
		r.name, r.parent, r.backing, r.span, r.nameSpan = text{}, text{}, 0, ast.Span{}, ast.Span{}
		r.interfaces, r.traits, r.inherits, r.mixins, r.attributes, r.members = list{}, list{}, list{}, list{}, list{}, list{}
		r.templates, r.aliases, r.adaptations = list{}, list{}, list{}
	}
	return alike && x == y
}

func (t twins) members(x, y ClassLike, calls func(x, y Member) bool) bool {
	mine, theirs := slices.Collect(x.Members()), slices.Collect(y.Members())
	return slices.EqualFunc(mine, theirs, func(x, y Member) bool {
		return t.member(*x.r(), *y.r()) && t.signature(x.signature(), y.signature()) && t.body(x, y, calls)
	})
}

func (t twins) member(x, y memberRecord) bool {
	typed := x.kind == symbols.Property && x.native != 0 && x.value != 0 && y.value != 0
	alike := t.text(x.name, y.name) && t.typ(x.native, y.native) && t.typ(x.docType, y.docType) && (typed || t.typ(x.value, y.value)) &&
		slices.EqualFunc(cut(t.f.params, x.params), cut(t.g.params, y.params), t.param)
	for _, r := range [...]*memberRecord{&x, &y} {
		r.name, r.native, r.docType, r.value, r.span, r.nameSpan = text{}, 0, 0, 0, ast.Span{}, ast.Span{}
		r.attributes, r.params, r.signature, r.body = list{}, list{}, 0, 0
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
	return x.templates.count+y.templates.count+x.asserts.count+y.asserts.count == 0 && x.allows == y.allows &&
		t.types(x.throws, y.throws) && t.typ(x.selfOut, y.selfOut) && t.typ(x.ifThisIs, y.ifThisIs)
}

func (t twins) body(x, y Member, calls func(x, y Member) bool) bool {
	b, c := x.body(), y.body()
	same := t.names(b.writes, c.writes) && t.names(b.lambdaWrites, c.lambdaWrites) && t.names(b.parentCalls, c.parentCalls) && t.names(b.lent, c.lent) && t.names(b.chained, c.chained)
	return same && (t.names(b.calls, c.calls) && t.names(b.lambdaCalls, c.lambdaCalls) || !token.EqualFoldASCII(x.Name(), token.TextConstructor) && calls(x, y))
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
