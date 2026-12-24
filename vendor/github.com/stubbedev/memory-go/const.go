package memory

import (
	"fmt"
	"iter"
	"unsafe"
)

// ConstRef is a read-only, non-owning reference to an off-heap T: it hands out
// copies, never a pointer to write through. It may be stored off-heap. The zero
// ConstRef is nil.
type ConstRef[T any] struct {
	_ [0]*T
	p unsafe.Pointer
}

func (ConstRef[T]) offHeap() {}

// Load returns a copy of the T, valid to read as long as its owner is. It
// panics if r is nil.
func (r ConstRef[T]) Load() T { return *(*T)(r.p) }

// IsNil reports whether r refers to nothing.
func (r ConstRef[T]) IsNil() bool { return r.p == nil }

// Const returns a read-only reference to the T. It panics if the T is already
// freed.
func (p Ptr[T]) Const() ConstRef[T] { return ConstRef[T]{p: unsafe.Pointer(p.Value())} }

// Const returns a read-only reference to the T.
func (r Ref[T]) Const() ConstRef[T] { return ConstRef[T](r) }

// ConstView is a read-only, non-owning handle to consecutive off-heap Ts: it
// hands out copies, never a pointer or slice to write through. It may be stored
// off-heap. The zero ConstView is empty.
type ConstView[T any] struct {
	_ [0]*T
	p unsafe.Pointer
	n int
}

func (ConstView[T]) offHeap() {}

// Len returns the number of elements.
func (v ConstView[T]) Len() int { return v.n }

// At returns a copy of element i. It panics if i is out of range.
func (v ConstView[T]) At(i int) T { return v.elems()[i] }

// Ref returns a read-only reference to element i. It panics if i is out of
// range.
func (v ConstView[T]) Ref(i int) ConstRef[T] { return ConstRef[T]{p: unsafe.Pointer(&v.elems()[i])} }

// View returns elements [from, to). It panics if the range is out of bounds.
func (v ConstView[T]) View(from, to int) ConstView[T] {
	if from < 0 || to < from || to > v.n {
		panic(fmt.Sprintf("memory: view [%d:%d] out of range with length %d", from, to, v.n))
	}
	if from == to {
		return ConstView[T]{}
	}
	return ConstView[T]{p: unsafe.Pointer(&v.elems()[from]), n: to - from}
}

// CopyTo copies the elements into dst, as many as fit, and returns how many it
// copied.
func (v ConstView[T]) CopyTo(dst []T) int { return copy(dst, v.elems()) }

// All yields each index and a copy of its element in order.
func (v ConstView[T]) All() iter.Seq2[int, T] {
	return func(yield func(int, T) bool) {
		for i, e := range v.elems() {
			if !yield(i, e) {
				return
			}
		}
	}
}

// Values yields a copy of each element in order.
func (v ConstView[T]) Values() iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, e := range v.elems() {
			if !yield(e) {
				return
			}
		}
	}
}

func (v ConstView[T]) elems() []T { return unsafe.Slice((*T)(v.p), v.n) }

// ConstString returns the bytes of v as a string without copying, valid as
// long as their owner is.
func ConstString(v ConstView[byte]) string { return unsafe.String((*byte)(v.p), v.n) }

func constOf[T any](elems []T) ConstView[T] { return viewOf(elems).Const() }

// Const returns a read-only handle to the elements, valid until s is resized or
// freed. It panics if s is already freed.
func (s Slice[T]) Const() ConstView[T] { return constOf(s.Elems()) }

// Const returns a read-only handle to the elements.
func (v View[T]) Const() ConstView[T] { return ConstView[T](v) }

// Const returns a read-only handle to the bytes of s, valid until s is freed or
// appended to. It panics if s is already freed.
func (s String) Const() ConstView[byte] { return s.b.Const() }

// Const returns a read-only handle to the elements, valid until Truncate drops
// them or r is closed.
func (r *Region[T]) Const() ConstView[T] { return constOf(r.Elems()) }
