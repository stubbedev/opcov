// Package raw reads Go values as their bytes, for callers that already know the
// type is plain data.
package raw

import "unsafe"

// ValueBytes returns the memory of *p, valid as long as *p is.
func ValueBytes[T any](p *T) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(p)), unsafe.Sizeof(*p))
}

// TextBytes returns the bytes of s, which must not be written.
func TextBytes(s string) []byte { return unsafe.Slice(unsafe.StringData(s), len(s)) }
