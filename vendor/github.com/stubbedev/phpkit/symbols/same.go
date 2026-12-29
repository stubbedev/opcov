package symbols

import (
	"reflect"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
)

// DeclaresAs tells whether two versions of a file declare and include the same,
// wherever in the file they do.
func (t *Table) DeclaresAs(other *Table) bool {
	x, y := t.records(), other.records()
	return packed.Same(reflect.ValueOf(&x).Elem(), reflect.ValueOf(&y).Elem(), func(x, y reflect.Value) (same, known bool) {
		switch x.Type() {
		case reflect.TypeFor[text]():
			return t.str(*(*text)(x.Addr().UnsafePointer())) == other.str(*(*text)(y.Addr().UnsafePointer())), true
		case reflect.TypeFor[ast.Span]():
			return true, true
		}
		return false, false
	})
}

// LinksAs tells whether two versions of a file include the same after as many of their
// declarations, and give classes the same other names.
func (t *Table) LinksAs(other *Table) bool {
	return slices.EqualFunc(t.aliases(), other.aliases(), func(x, y aliasRecord) bool {
		return t.str(x.name) == other.str(y.name) && t.str(x.original) == other.str(y.original)
	}) && slices.EqualFunc(t.includes(), other.includes(), func(x, y includeRecord) bool {
		alike := t.str(x.path) == other.str(y.path) && slices.Equal(t.partsOf(x.parts), other.partsOf(y.parts)) && t.declaredBefore(x.span) == other.declaredBefore(y.span)
		for _, r := range [...]*includeRecord{&x, &y} {
			r.parts, r.path, r.span = list{}, text{}, ast.Span{}
		}
		return alike && x == y
	})
}

// declaredBefore counts the declarations of each kind before a place.
func (t *Table) declaredBefore(at ast.Span) [3]int {
	return [...]int{
		before(t.classes(), func(r *classRecord) ast.Span { return r.span }, at),
		before(t.functions(), func(r *functionRecord) ast.Span { return r.span }, at),
		before(t.constants(), func(r *constantRecord) ast.Span { return r.span }, at),
	}
}

func before[R any](records []R, span func(*R) ast.Span, at ast.Span) (n int) {
	for i := range records {
		if span(&records[i]).Start < at.Start {
			n++
		}
	}
	return n
}
