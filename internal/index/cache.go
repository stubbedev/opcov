package index

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
)

const (
	cacheMagic    = "opcov index cache\x00"
	checksumSize  = crc32.Size
	sourceMode    = lexer.ModeFile
	errCacheShort = "it is not an index cache"
	errCacheSum   = "its checksum does not match"
	errCacheField = "its %s ends early"
	errCacheTrail = "%d byte(s) follow its last entry"
	errCacheEntry = "cannot decode the cached %s: %w"
	errEncodeFile = "cannot encode %s for the index cache: %w"

	fieldIdentity   = "build identity"
	fieldCount      = "entry count"
	fieldPath       = "entry path"
	fieldReach      = "entry reach"
	fieldReferences = "entry references"
	fieldTree       = "entry syntax tree"
	fieldTable      = "entry symbol table"
	fieldScan       = "entry codebase scan"
)

var (
	ErrCorruptCache = errors.New("corrupt index cache")
	castagnoli      = crc32.MakeTable(crc32.Castagnoli)
)

type Cache struct {
	identity []byte
	files    map[string]cachedFile
	mapped   []byte
}

type cachedFile struct {
	reach      reach
	references packedStrings
	tree       []byte
	table      []byte
	scan       []byte
}

type packedStrings []byte

func packStrings(values []string) packedStrings {
	size := binary.MaxVarintLen64
	for _, value := range values {
		size += binary.MaxVarintLen32 + len(value)
	}
	packed := binary.AppendUvarint(make([]byte, 0, size), uint64(len(values)))
	for _, value := range values {
		packed = append(binary.AppendUvarint(packed, uint64(len(value))), value...)
	}
	return packed
}

func (p packedStrings) unpack() []string {
	count, at := binary.Uvarint(p)
	text := string(p)
	values := make([]string, count)
	for i := range values {
		length, prefix := binary.Uvarint(p[at:])
		at += prefix
		values[i] = text[at : at+int(length)]
		at += int(length)
	}
	return values
}

type Cached struct {
	Index   *Index
	Cache   *Cache
	Changed bool
}

func NewCache(identity []byte) *Cache {
	return &Cache{identity: slices.Clone(identity), files: map[string]cachedFile{}}
}

func DecodeCache(data, identity []byte) (*Cache, error) {
	if len(data) < len(cacheMagic)+checksumSize || string(data[:len(cacheMagic)]) != cacheMagic {
		return nil, corrupt(errCacheShort)
	}
	body, sum := data[:len(data)-checksumSize], data[len(data)-checksumSize:]
	if crc32.Checksum(body, castagnoli) != binary.LittleEndian.Uint32(sum) {
		return nil, corrupt(errCacheSum)
	}
	r := cacheReader{rest: body[len(cacheMagic):]}
	written := r.bytes(fieldIdentity)
	if r.err == nil && !bytes.Equal(written, identity) {
		return NewCache(identity), nil
	}
	count := r.uvarint(fieldCount)
	c := &Cache{identity: slices.Clone(identity), files: make(map[string]cachedFile, min(count, uint64(len(r.rest))))}
	for range count {
		if r.err != nil {
			break
		}
		path := string(r.bytes(fieldPath))
		f := cachedFile{reach: reach(r.uvarint(fieldReach))}
		f.references = r.strings(fieldReferences)
		f.tree, f.table, f.scan = r.bytes(fieldTree), r.bytes(fieldTable), r.bytes(fieldScan)
		c.files[path] = f
	}
	if r.err != nil {
		return nil, r.err
	}
	if len(r.rest) > 0 {
		return nil, corrupt(fmt.Sprintf(errCacheTrail, len(r.rest)))
	}
	return c, nil
}

func corrupt(reason string) error { return fmt.Errorf("%w: %s", ErrCorruptCache, reason) }

type cacheReader struct {
	rest []byte
	err  error
}

func (r *cacheReader) uvarint(field string) uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.rest)
	if n <= 0 {
		r.err = corrupt(fmt.Sprintf(errCacheField, field))
		return 0
	}
	r.rest = r.rest[n:]
	return v
}

func (r *cacheReader) bytes(field string) []byte {
	n := r.uvarint(field)
	if r.err != nil {
		return nil
	}
	if n > uint64(len(r.rest)) {
		r.err = corrupt(fmt.Sprintf(errCacheField, field))
		return nil
	}
	b := r.rest[:n:n]
	r.rest = r.rest[n:]
	return b
}

func (r *cacheReader) strings(field string) packedStrings {
	from := r.rest
	for range r.uvarint(field) {
		if r.bytes(field); r.err != nil {
			return nil
		}
	}
	return packedStrings(from[:len(from)-len(r.rest)])
}

type cacheWriter struct {
	w      io.Writer
	sum    uint32
	prefix [binary.MaxVarintLen64]byte
	err    error
}

func (w *cacheWriter) raw(b []byte) {
	if w.err == nil {
		w.sum = crc32.Update(w.sum, castagnoli, b)
		_, w.err = w.w.Write(b)
	}
}

func (w *cacheWriter) uvarint(v uint64) { w.raw(binary.AppendUvarint(w.prefix[:0], v)) }

func (w *cacheWriter) bytes(b []byte) {
	w.uvarint(uint64(len(b)))
	w.raw(b)
}

func (c *Cache) Encode(to io.Writer) error {
	w := &cacheWriter{w: to}
	w.raw([]byte(cacheMagic))
	w.bytes(c.identity)
	w.uvarint(uint64(len(c.files)))
	for _, path := range slices.Sorted(maps.Keys(c.files)) {
		f := c.files[path]
		w.bytes([]byte(path))
		w.uvarint(uint64(f.reach))
		w.raw(f.references)
		w.bytes(f.tree)
		w.bytes(f.table)
		w.bytes(f.scan)
	}
	w.raw(binary.LittleEndian.AppendUint32(nil, w.sum))
	return w.err
}

func (f cachedFile) decode(path, abs, src string) (scanned, error) {
	table, err := symbols.Decode(bytes.NewReader(f.table), src, Version, sourceMode)
	if err != nil {
		return scanned{}, err
	}
	scan, err := codex.Decode(bytes.NewReader(f.scan), abs, src, Version, sourceMode)
	if err != nil {
		return scanned{}, err
	}
	source := &Source{Path: path, Abs: abs, Scan: scan, References: f.references.unpack(), includes: included(abs, table)}
	if f.reach.parsed() {
		tree, err := ast.Decode(bytes.NewReader(f.tree), src, Version, sourceMode)
		if err != nil {
			return scanned{}, err
		}
		source.hold(src, tree, names.Resolve(tree, src))
	}
	return scanned{source: source, table: table, reach: f.reach, cached: f}, nil
}

func encodeFile(f scanned, src string) (cachedFile, error) {
	encoded := cachedFile{reach: f.reach, references: packStrings(f.source.References)}
	var tree, table, scan bytes.Buffer
	if f.reach.parsed() {
		if err := f.source.Tree.Encode(&tree, src); err != nil {
			return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
		}
	}
	if err := f.table.Encode(&table, src); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	if err := f.source.Scan.Encode(&scan, src); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	encoded.tree, encoded.table, encoded.scan = tree.Bytes(), table.Bytes(), scan.Bytes()
	return encoded, nil
}

func (c *Cache) load(path, abs, src string, r reach) (scanned, error) {
	if c == nil {
		return parse(path, abs, src, r)
	}
	if f, ok := c.files[abs]; ok && f.reach == r {
		decoded, err := f.decode(path, abs, src)
		if err == nil {
			return decoded, nil
		}
		if !errors.Is(err, ast.ErrStale) {
			return scanned{}, fmt.Errorf(errCacheEntry, abs, err)
		}
	}
	f, err := parse(path, abs, src, r)
	if err != nil {
		return scanned{}, err
	}
	f.cached, err = encodeFile(f, src)
	f.fresh = true
	return f, err
}

func (c *Cache) next(files []scanned) (*Cache, bool) {
	held, changed := 0, false
	for _, f := range files {
		if f.cached.table != nil {
			held++
			changed = changed || f.fresh
		}
	}
	if !changed && held == len(c.files) {
		return c, false
	}
	next := &Cache{identity: c.identity, files: make(map[string]cachedFile, held)}
	for _, f := range files {
		if f.cached.table != nil {
			next.files[f.source.Abs] = f.cached
		}
	}
	return next, true
}
