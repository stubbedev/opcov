package packed

import (
	"fmt"
	"reflect"
	"slices"
	"unsafe"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/token"
)

const (
	wordSize    = int(unsafe.Sizeof(uint32(0)))
	alwaysKept  = 1 << 20
	spareFactor = 8
	errBorrow   = "packed: borrowing %d bytes as a block: %w"
)

func Size[T any](n uint32) int {
	var zero T
	return int(unsafe.Sizeof(zero)) * int(n)
}

func Block(size int) []byte {
	return memory.BorrowBytes(make([]uint32, (size+wordSize-1)/wordSize))[:size:size]
}

// Borrow checks that body can be read in place as a block, which needs it to
// start at a multiple of 4 bytes.
func Borrow(body []byte) ([]byte, error) {
	if _, err := memory.BorrowRange[uint32](body, 0, len(body)/wordSize); err != nil {
		return nil, fmt.Errorf(errBorrow, len(body), err)
	}
	return body, nil
}

func Cut[S ~[]T, T any](dst *S, body []byte, n uint32) []byte {
	size := Size[T](n)
	if n > 0 {
		*dst = memory.BorrowSlice[T](slices.Clip(body)[:size])
	}
	return body[size:]
}

func Move[S ~[]T, T any](dst *S, body []byte, src S) []byte {
	copy(body, memory.BorrowBytes(src))
	return Cut(dst, body, uint32(len(src)))
}

func Text(body []byte) string {
	if len(body) == 0 {
		return token.TextNone
	}
	return memory.BorrowString(body)
}

func Oversized[S ~[]T, T any](s S, used int) bool {
	return Size[T](uint32(cap(s))) > alwaysKept && used < cap(s)/spareFactor
}

func Emptied[S ~[]T, T any](s S) S {
	if Oversized(s, len(s)) {
		return nil
	}
	return s[:0]
}

func At[T any](body []byte, at, n uint32) []T {
	if n == 0 {
		return nil
	}
	return memory.BorrowSlice[T](slices.Clip(body)[at : int(at)+Size[T](n)])
}

func Reserve[S ~[]T, T any](s S, n int) S {
	if cap(s)-len(s) >= n {
		return s
	}
	return slices.Grow(s, max(n, 2*cap(s)-len(s)))
}

// Same compares records, or a struct that holds slices of them, field by field.
// What points into something else is known to refer, which compares what it stands
// for.
func Same(x, y reflect.Value, refer func(x, y reflect.Value) (same, known bool)) bool {
	if same, known := refer(x, y); known {
		return same
	}
	switch x.Kind() {
	case reflect.Struct:
		for i := range x.NumField() {
			if !Same(x.Field(i), y.Field(i), refer) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if x.Len() != y.Len() {
			return false
		}
		for i := range x.Len() {
			if !Same(x.Index(i), y.Index(i), refer) {
				return false
			}
		}
		return true
	default:
		return x.Equal(y)
	}
}
