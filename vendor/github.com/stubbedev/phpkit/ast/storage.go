package ast

import (
	"fmt"
	"runtime"
	"unsafe"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/internal/offheap"
)

const (
	recordWords = int(unsafe.Sizeof(record{})) / wordSize
	docWords    = int(unsafe.Sizeof(DocComment{})) / wordSize
	parenWords  = int(unsafe.Sizeof(parenSpan{})) / wordSize
)

//nolint:gosec // The records, node data and doc comments share one 4-byte aligned block, so a tree is a single allocation.
func (f *File) allocate(nodes, extra, docs int) error {
	mem, err := memory.MakeSliceUninit[uint32](&offheap.Allocator, nodes*recordWords+extra+docs*docWords)
	if err != nil {
		return fmt.Errorf(errAllocatingTree, nodes, err)
	}
	words := mem.Elems()
	f.nodes = unsafe.Slice((*record)(unsafe.Pointer(unsafe.SliceData(words))), nodes)
	words = words[nodes*recordWords:]
	f.extra = words[:extra:extra]
	words = words[extra:]
	f.docs = unsafe.Slice((*DocComment)(unsafe.Pointer(unsafe.SliceData(words))), docs)
	f.mem = mem
	f.cleanup = runtime.AddCleanup(f, freeUnreachable, mem)
	return nil
}

func (f *File) adopt(s *sections) error {
	if err := f.allocate(len(s.nodes), len(s.extra), len(s.docs)); err != nil {
		return err
	}
	copy(f.nodes, s.nodes)
	copy(f.extra, s.extra)
	copy(f.docs, s.docs)
	return nil
}

//nolint:gosec // The cache format is the tree's own block, written and read as bytes.
func (f *File) block() []byte {
	words := f.mem.Elems()
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(words))), len(words)*wordSize)
}

func freeTree(mem memory.Slice[uint32]) error {
	if err := memory.FreeSlice(&offheap.Allocator, mem); err != nil {
		return fmt.Errorf(errFreeingTree, err)
	}
	return nil
}

func freeUnreachable(mem memory.Slice[uint32]) {
	if err := freeTree(mem); err != nil {
		panic(err)
	}
}
