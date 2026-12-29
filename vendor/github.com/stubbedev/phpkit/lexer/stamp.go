package lexer

import (
	"hash/crc32"

	memory "github.com/stubbedev/memory-go"
)

// Stamp tells one source text from another. The encoded forms of a file's
// tree, table and scan carry the stamp of the text they were made from, so
// whoever keeps it beside a file known unchanged need not read the file.
type Stamp struct {
	Hash uint64
	Len  uint32
}

// StampOf gives a checksum and the length of a text, to tell whether it changed.
func StampOf(src string) Stamp {
	b := memory.BorrowStringBytes(src)
	return Stamp{Hash: uint64(crc32.Checksum(b, crc32.MakeTable(crc32.Castagnoli)))<<32 | uint64(crc32.ChecksumIEEE(b)), Len: uint32(len(src))}
}
