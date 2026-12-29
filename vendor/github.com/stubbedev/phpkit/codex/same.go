package codex

import (
	"reflect"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/types"
)

// DeclaresAs tells whether two scans found the same declarations, wherever in the file
// they are. BodiesDoAs tells it of the bodies.
func (f *File) DeclaresAs(other *File) bool {
	x, y := f.records(), other.records()
	return packed.Same(reflect.ValueOf(&x).Elem(), reflect.ValueOf(&y).Elem(), func(x, y reflect.Value) (same, known bool) {
		switch x.Type() {
		case reflect.TypeFor[text]():
			return f.str(*(*text)(x.Addr().UnsafePointer())) == other.str(*(*text)(y.Addr().UnsafePointer())), true
		case reflect.TypeFor[types.ID]():
			s, t := f.typ(types.ID(x.Uint())), other.typ(types.ID(y.Uint()))
			return s.IsNil() == t.IsNil() && (s.IsNil() || types.Equal(s, t)), true
		case reflect.TypeFor[ast.Span](), reflect.TypeFor[bodyPlace](), reflect.TypeFor[BodyFlags](), reflect.TypeFor[fileScope](),
			reflect.TypeFor[[]bodyRecord](), reflect.TypeFor[[]bodyName](), reflect.TypeFor[[]handedRecord]():
			return true, true
		}
		return false, false
	})
}
