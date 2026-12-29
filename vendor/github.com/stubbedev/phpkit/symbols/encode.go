package symbols

import (
	"fmt"
	"io"
	"reflect"
	"sync"
	"unsafe"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/internal/cache"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	encodingMagic  = "phpsym\x00\x01"
	encodingFormat = 7
	encodingName   = "symbol table"
	headerSize     = int(unsafe.Sizeof(header{}))
	headerSummed   = int(unsafe.Offsetof(header{}.sum))
)

var (
	ErrStale   = cache.ErrStale
	ErrCorrupt = cache.ErrCorrupt
)

var tableFormat = cache.Format{Name: encodingName, Magic: encodingMagic, Number: encodingFormat, Schema: sync.OnceValue(func() uint64 {
	return cache.Schema(func(w io.Writer) {
		sep := cache.FieldSep
		fmt.Fprint(w, encodingFormat, sep, headerSize)
		cache.Layout(w, reflect.TypeFor[header](), reflect.TypeFor[classRecord](), reflect.TypeFor[memberRecord](), reflect.TypeFor[paramRecord](),
			reflect.TypeFor[functionRecord](), reflect.TypeFor[constantRecord](), reflect.TypeFor[includeRecord](),
			reflect.TypeFor[aliasRecord](), reflect.TypeFor[partRecord](), reflect.TypeFor[text](), reflect.TypeFor[ast.Span]())
		fmt.Fprint(w, sep, consteval.PartConstantOrGlobal,
			sep, classKindNames, sep, memberKindNames, sep, visibilityNames, sep, pathBaseNames, sep, Optional)
	})
})}

type layout struct {
	classes   uint32
	members   uint32
	params    uint32
	functions uint32
	constants uint32
	includes  uint32
	aliases   uint32
	parts     uint32
	names     uint32
	text      uint32
}

type header struct {
	cache.Header
	layout
	body uint32
	sum  uint32
}

func (h *header) bytes() []byte { return memory.BorrowValueBytes(h) }

func (h *header) checksum() uint32 {
	return cache.Checksum(h.bytes()[:headerSummed])
}

func (h *header) intact() bool { return h.sum == h.checksum() }

func (l *layout) membersAt() int { return packed.Size[classRecord](l.classes) }

func (l *layout) paramsAt() int { return l.membersAt() + packed.Size[memberRecord](l.members) }

func (l *layout) functionsAt() int { return l.paramsAt() + packed.Size[paramRecord](l.params) }

func (l *layout) constantsAt() int { return l.functionsAt() + packed.Size[functionRecord](l.functions) }

func (l *layout) includesAt() int { return l.constantsAt() + packed.Size[constantRecord](l.constants) }

func (l *layout) aliasesAt() int { return l.includesAt() + packed.Size[includeRecord](l.includes) }

func (l *layout) partsAt() int { return l.aliasesAt() + packed.Size[aliasRecord](l.aliases) }

func (l *layout) namesAt() int { return l.partsAt() + packed.Size[partRecord](l.parts) }

func (l *layout) textAt() int { return l.namesAt() + packed.Size[text](l.names) }

func (l layout) size() int { return l.textAt() + int(l.text) }

func (r *records) layout(text []byte) layout {
	return layout{
		classes:   uint32(len(r.classes)),
		members:   uint32(len(r.members)),
		params:    uint32(len(r.params)),
		functions: uint32(len(r.functions)),
		constants: uint32(len(r.constants)),
		includes:  uint32(len(r.includes)),
		aliases:   uint32(len(r.aliases)),
		parts:     uint32(len(r.parts)),
		names:     uint32(len(r.names)),
		text:      uint32(len(text)),
	}
}

const numRecords = 9

func (r *records) sections() [numRecords][]byte {
	return [numRecords][]byte{
		memory.BorrowBytes(r.classes), memory.BorrowBytes(r.members), memory.BorrowBytes(r.params), memory.BorrowBytes(r.functions),
		memory.BorrowBytes(r.constants), memory.BorrowBytes(r.includes), memory.BorrowBytes(r.aliases), memory.BorrowBytes(r.parts), memory.BorrowBytes(r.names),
	}
}

func (l layout) pack(records [numRecords][]byte, text []byte) []byte {
	body := packed.Block(l.size())
	at := 0
	for _, s := range records {
		at += copy(body[at:], s)
	}
	copy(body[at:], text)
	return body
}

func (l layout) table(body []byte, version token.Version, mode lexer.Mode) *Table {
	t := &Table{layout: l, version: version, mode: mode, text: packed.Text(body[l.textAt():])}
	if len(body) > 0 {
		t.block = unsafe.Pointer(unsafe.SliceData(body)) //nolint:gosec // the table keeps the block alive and reads it only as the layout cut it
	}
	return t
}

// Version is the version of PHP the table holds the declarations for.
func (t *Table) Version() token.Version { return t.version }

// Encode writes the table for Decode, with the stamp of the source that it is of.
func (t *Table) Encode(w io.Writer, src lexer.Stamp) error {
	h := header{Header: tableFormat.Header(cache.Source{Stamp: src, Version: t.version, Mode: t.mode}), layout: t.layout}
	records := t.records()
	parts := records.sections()
	sections := append(parts[:], memory.BorrowStringBytes(t.text))
	for _, s := range sections {
		h.body = cache.Update(h.body, s)
	}
	h.sum = h.checksum()
	if _, err := w.Write(h.bytes()); err != nil {
		return fmt.Errorf(errEncoding, t.layout.classes, err)
	}
	for _, s := range sections {
		if _, err := w.Write(s); err != nil {
			return fmt.Errorf(errEncoding, t.layout.classes, err)
		}
	}
	return nil
}

// Decode reads what Encode wrote. It fails when that is of another source, version, mode or
// format.
func Decode(r io.Reader, src lexer.Stamp, version token.Version, mode lexer.Mode) (*Table, error) {
	var h header
	if err := cache.ReadFull(r, h.bytes()); err != nil {
		return nil, fmt.Errorf(errDecodingHeader, err)
	}
	if err := h.Check(tableFormat, cache.Source{Stamp: src, Version: version, Mode: mode}, h.intact); err != nil {
		return nil, err
	}
	body := packed.Block(h.size())
	if err := cache.ReadFull(r, body); err != nil {
		return nil, fmt.Errorf(errDecodingBody, len(body), err)
	}
	return h.decoded(body)
}

// DecodeBorrowed decodes like Decode and reads the records in place instead of
// copying them. The table and everything taken from it, its strings included,
// refer to data, which has to start at a multiple of 4 bytes and may be read-only.
// It must not change or be unmapped while any of that is in use.
func DecodeBorrowed(data []byte, src lexer.Stamp, version token.Version, mode lexer.Mode) (*Table, error) {
	var h header
	if copy(h.bytes(), data) < headerSize {
		return nil, fmt.Errorf(errDecodingHeader, ErrCorrupt)
	}
	if err := h.Check(tableFormat, cache.Source{Stamp: src, Version: version, Mode: mode}, h.intact); err != nil {
		return nil, err
	}
	body, err := cache.Lent(data[headerSize:], h.size())
	if err != nil {
		return nil, fmt.Errorf(errDecodingBody, h.size(), err)
	}
	return h.decoded(body)
}

func (h *header) decoded(body []byte) (*Table, error) {
	if cache.Checksum(body) != h.body {
		return nil, cache.ErrBodyChecksum
	}
	return h.table(body, h.Version(), h.Mode()), nil
}
