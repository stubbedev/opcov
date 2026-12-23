package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

type offsetWriteBack struct {
	depth          int
	leaf           ast.ArrayDimFetch
	value, checked types.Type
}

type offsetWritten struct {
	at                    offsetTarget
	container, key, value valued
}

type writtenProperty struct {
	fetch    ast.Expr
	class    codex.Class
	receiver types.Type
	name     string
}

func (a *Analyzer) writeBackOffset(w offsetWritten, held valued, s *scope) {
	outer := a.writing
	stored := a.storedIn(w.at, held, w.key, w.value)
	if a.quiet == 0 {
		a.writing = offsetWriteBack{leaf: w.at.ArrayDimFetch, value: w.value.typ, checked: w.value.typ}
	}
	if a.quiet == a.writing.depth {
		switch {
		case a.writeFails(w.at.ArrayDimFetch, w.container.typ, w.key.typ, w.value.typ):
			a.writing.checked = a.arena.Mixed(types.MixedAny)
		case w.container.typ.IsNil() || w.container.typ.Kind() == types.KindNever:
			a.writing.checked = a.stored(w.at, held.typ, w.key.typ, a.writing.checked)
		default:
			a.writing.checked = a.stored(w.at, w.container.typ, w.key.typ, a.writing.checked)
		}
		a.writing.depth++
	}
	a.quiet++
	a.assign(w.at.Array(), stored, s)
	a.quiet--
	a.writing = outer
}

func (a *Analyzer) writeFails(at ast.ArrayDimFetch, container, key, value types.Type) bool {
	return a.anyOf(container, func(atom types.Type) bool {
		if isString(atom) {
			return at.Dim().IsNil() || !isUnknown(key) && !a.allOf(key, isInt) || characterWriteFails(atom, key, value)
		}
		return isScalar(atom)
	})
}

func characterWriteFails(text, key, value types.Type) bool {
	if isArray(value) {
		return true
	}
	character, constant := value.StringValue()
	return text.Kind() == types.KindStringLit && isIntLit(key) && constant && (key.IntValue() < 0 || len(character) != 1)
}

func (a *Analyzer) offsetWrittenProperty(p writtenProperty, w offsetWritten, s *scope) {
	if width := a.widths.find(p.class, p.name); width != nil {
		width.assigned = append(width.assigned, a.stored(w.at, w.container.typ, w.key.typ, w.value.typ))
	}
	if a.quiet != a.writing.depth || !a.enabled.intersects(propertyCodes) {
		return
	}
	look, ok := p.class.Property(p.name)
	if !ok {
		return
	}
	declared := a.propertyType(p.class, look, p.receiver)
	base := declared
	if declared.IsUnion() {
		base = a.filter(declared, func(atom types.Type) bool {
			return a.check.Intersect(a.arena, atom, w.container.typ).Kind() != types.KindNever
		})
	}
	if !w.at.Dim().IsNil() && isUnknown(w.key.typ) && a.allOf(base, isString) {
		return
	}
	leaf, value, checked := w.at.ArrayDimFetch, w.value.typ, w.value.typ
	if a.quiet > 0 {
		leaf, value, checked = a.writing.leaf, a.writing.value, a.writing.checked
	}
	written, key := a.arena.Mixed(types.MixedAny), w.key.typ
	if a.holdsOffset(w.at.ArrayDimFetch, s) && a.allOf(base, generalArray) {
		key, _ = a.keyValue(base)
	}
	if !a.writeFails(w.at.ArrayDimFetch, base, w.key.typ, checked) {
		written = a.stored(w.at, base, key, checked)
	}
	fit := a.accepts(declared, written)
	if fit == acceptsSome && !a.anyOf(w.container.typ, isNull) && a.missedLiteralOffset(leaf, p.fetch, declared, value, s) {
		fit = acceptsNone
	}
	outer := a.quiet
	a.quiet = 0
	a.misassigned(p.class, declared, access{kind: propertyWrite, name: p.name, at: p.fetch.Span(), value: written}, fit)
	a.quiet = outer
}

func (a *Analyzer) holdsOffset(d ast.ArrayDimFetch, s *scope) bool {
	path, ok := a.pathOf(d.Expr())
	if !ok {
		return false
	}
	held, ok := s.get(path)
	return ok && !held.maybe
}

func (a *Analyzer) missedLiteralOffset(leaf ast.ArrayDimFetch, property ast.Expr, declared, value types.Type, s *scope) bool {
	held := a.declaredAt(leaf.Expr(), property, declared, s)
	return !held.IsNil() && a.accepts(held, value) == acceptsNone
}

func (a *Analyzer) declaredAt(e, property ast.Expr, declared types.Type, s *scope) types.Type {
	if e.ID() == property.ID() {
		return declared
	}
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok || d.Dim().IsNil() {
		return types.Type{}
	}
	arrays := a.filter(a.declaredAt(d.Array(), property, declared, s), isArray)
	a.quiet++
	key := a.arena.CastKey(a.expr(d.Dim(), s))
	a.quiet--
	if !literalKey(key) || arrays.IsNil() || arrays.Kind() == types.KindNever {
		return types.Type{}
	}
	if arrays.Kind() == types.KindShape {
		item, _ := shapeItem(arrays, key)
		return item
	}
	_, value := a.keyValue(arrays)
	return value
}
