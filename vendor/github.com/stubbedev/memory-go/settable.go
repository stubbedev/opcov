package memory

import (
	"reflect"
	"unsafe"
)

// Settable returns the variable v refers to without the read-only mark reflect
// puts on unexported struct fields, so that it can be set and its value taken
// with Interface. v must be addressable, such as a field reached through a
// pointer to its struct, or Settable panics. The caller takes over the invariants
// of the package that declared the field.
func Settable(v reflect.Value) reflect.Value {
	if v.CanSet() {
		return v
	}
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}
