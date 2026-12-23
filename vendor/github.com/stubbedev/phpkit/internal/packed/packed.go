package packed

import (
	"fmt"
	"slices"
	"unsafe"

	"github.com/stubbedev/phpkit/token"
)

const (
	wordSize          = int(unsafe.Sizeof(uint32(0)))
	alwaysKept        = 1 << 20
	spareFactor       = 8
	msgOverAligned    = "packed: %T needs %d-byte alignment, more than a block's %d"
	errMisaligned     = "packed: borrowed bytes start %d bytes past a multiple of %d"
	msgShortBlockBody = "packed: %d %T need %d bytes, the block has %d"
)

func Size[T any](n uint32) int {
	var zero T
	return int(unsafe.Sizeof(zero)) * int(n)
}

//nolint:gosec // Packed types hold only fixed-size integers and are stored as their bytes.
func Bytes[S ~[]T, T any](s S) []byte {
	if len(s) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), Size[T](uint32(len(s))))
}

//nolint:gosec // A packed value is stored as its bytes.
func Of[T any](v *T) []byte { return unsafe.Slice((*byte)(unsafe.Pointer(v)), Size[T](1)) }

//nolint:gosec // A block is made of 4-byte words, so it is aligned for every packed type.
func Block(size int) []byte {
	words := make([]uint32, (size+wordSize-1)/wordSize)
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(words))), size)
}

// Borrow checks that body can be read in place as a block, which needs it to
// start at a multiple of 4 bytes.
//
//nolint:gosec // Only the address is looked at.
func Borrow(body []byte) ([]byte, error) {
	if past := int(uintptr(unsafe.Pointer(unsafe.SliceData(body))) % uintptr(wordSize)); past != 0 {
		return nil, fmt.Errorf(errMisaligned, past, wordSize)
	}
	return body, nil
}

//nolint:gosec // body starts at a multiple of 4 bytes of a block, the most any packed type needs.
func Cut[S ~[]T, T any](dst *S, body []byte, n uint32) []byte {
	var zero T
	if align := int(unsafe.Alignof(zero)); align > wordSize {
		panic(fmt.Sprintf(msgOverAligned, zero, align, wordSize))
	}
	size := Size[T](n)
	if size > len(body) {
		panic(fmt.Sprintf(msgShortBlockBody, n, zero, size, len(body)))
	}
	if n > 0 {
		*dst = unsafe.Slice((*T)(unsafe.Pointer(unsafe.SliceData(body))), n)
	}
	return body[size:]
}

func Move[S ~[]T, T any](dst *S, body []byte, src S) []byte {
	copy(body, Bytes(src))
	return Cut(dst, body, uint32(len(src)))
}

//nolint:gosec // The caller never writes the bytes again while the string is in use.
func Text(body []byte) string {
	if len(body) == 0 {
		return token.TextNone
	}
	return unsafe.String(unsafe.SliceData(body), len(body))
}

//nolint:gosec // The string is only read.
func TextBytes(s string) []byte { return unsafe.Slice(unsafe.StringData(s), len(s)) }

func Oversized[S ~[]T, T any](s S, used int) bool {
	return Size[T](uint32(cap(s))) > alwaysKept && used < cap(s)/spareFactor
}

func Emptied[S ~[]T, T any](s S) S {
	if Oversized(s, len(s)) {
		return nil
	}
	return s[:0]
}

//nolint:gosec // at is a multiple of 4 bytes in a block that holds n records from there.
func At[T any](body []byte, at, n uint32) []T {
	if n == 0 {
		return nil
	}
	records := body[at:]
	_ = records[Size[T](n)-1]
	return unsafe.Slice((*T)(unsafe.Pointer(unsafe.SliceData(records))), n)
}

func Reserve[S ~[]T, T any](s S, n int) S {
	if cap(s)-len(s) >= n {
		return s
	}
	return slices.Grow(s, max(n, 2*cap(s)-len(s)))
}
