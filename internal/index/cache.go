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

	"github.com/stubbedev/opcov/internal/mapped"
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
	cacheLayout   = 2
	errEncodeFile = "cannot encode %s for the index cache: %w"

	fieldIdentity   = "build identity"
	fieldCount      = "entry count"
	fieldPath       = "entry path"
	fieldReach      = "entry reach"
	fieldState      = "entry file state"
	fieldStamp      = "entry source stamp"
	fieldReads      = "entry framework use"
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
	mapped   *mapped.File
}

type cachedFile struct {
	reach      reach
	state      fileState
	stamp      lexer.Stamp
	discovered bool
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

func NewCache(identity []byte) *Cache { return newCache(identity, 0) }

func newCache(identity []byte, files int) *Cache {
	return &Cache{identity: binary.AppendUvarint(slices.Clone(identity), cacheLayout), files: make(map[string]cachedFile, files)}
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
	if empty := NewCache(identity); r.err == nil && !bytes.Equal(written, empty.identity) {
		return empty, nil
	}
	count := r.uvarint(fieldCount)
	c := newCache(identity, int(min(count, uint64(len(r.rest)))))
	for range count {
		if r.err != nil {
			break
		}
		path := string(r.bytes(fieldPath))
		f := cachedFile{reach: reach(r.uvarint(fieldReach))}
		for _, part := range f.state.parts() {
			*part = r.uvarint(fieldState)
		}
		f.stamp = lexer.Stamp{Hash: r.uvarint(fieldStamp), Len: uint32(r.uvarint(fieldStamp))}
		f.discovered = r.uvarint(fieldReads) != 0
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

func (w *cacheWriter) flag(set bool) {
	if set {
		w.uvarint(1)
		return
	}
	w.uvarint(0)
}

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
		for _, part := range f.state.parts() {
			w.uvarint(*part)
		}
		w.uvarint(f.stamp.Hash)
		w.uvarint(uint64(f.stamp.Len))
		w.flag(f.discovered)
		w.raw(f.references)
		w.bytes(f.tree)
		w.bytes(f.table)
		w.bytes(f.scan)
	}
	w.raw(binary.LittleEndian.AppendUint32(nil, w.sum))
	return w.err
}

func (f cachedFile) decode(path, abs string) (scanned, error) {
	table, err := symbols.Decode(bytes.NewReader(f.table), f.stamp, Version, sourceMode)
	if err != nil {
		return scanned{}, fmt.Errorf(errCacheEntry, abs, err)
	}
	scan, err := codex.Decode(bytes.NewReader(f.scan), abs, f.stamp, Version, sourceMode)
	if err != nil {
		return scanned{}, fmt.Errorf(errCacheEntry, abs, err)
	}
	source := &Source{Path: path, Abs: abs, Scan: scan, References: f.references.unpack(), includes: included(abs, table)}
	return scanned{source: source, table: table, reach: f.reach, discovered: f.discovered, cached: f}, nil
}

func (f cachedFile) decodeParsed(path, abs, src string) (scanned, error) {
	decoded, err := f.decode(path, abs)
	if err != nil {
		return scanned{}, err
	}
	tree, err := ast.Decode(bytes.NewReader(f.tree), f.stamp, Version, sourceMode)
	if err != nil {
		return scanned{}, fmt.Errorf(errCacheEntry, abs, err)
	}
	decoded.source.hold(src, tree, names.Resolve(tree, src))
	return decoded, nil
}

func encodeFile(f scanned, stamp lexer.Stamp, state fileState) (cachedFile, error) {
	encoded := cachedFile{reach: f.reach, state: state, stamp: stamp, discovered: f.discovered, references: packStrings(f.source.References)}
	var tree, table, scan bytes.Buffer
	if f.reach.parsed() {
		if err := f.source.Tree.Encode(&tree, stamp); err != nil {
			return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
		}
	}
	if err := f.table.Encode(&table, stamp); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	if err := f.source.Scan.Encode(&scan, stamp); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	encoded.tree, encoded.table, encoded.scan = tree.Bytes(), table.Bytes(), scan.Bytes()
	return encoded, nil
}

func (c *Cache) unread(path, abs string, state fileState) (scanned, bool, error) {
	if c == nil || !state.settled() {
		return scanned{}, false, nil
	}
	f, ok := c.files[abs]
	if !ok || f.reach != declarations || f.state != state {
		return scanned{}, false, nil
	}
	decoded, err := f.decode(path, abs)
	return decoded, err == nil, err
}

func (c *Cache) load(path, abs, src string, r reach, state fileState) (scanned, error) {
	if c == nil {
		return parse(path, abs, src, r)
	}
	stamp := lexer.StampOf(src)
	known, ok := c.files[abs]
	if ok && known.reach == r && known.stamp == stamp {
		if r.parsed() {
			return known.decodeParsed(path, abs, src)
		}
		f, err := known.decode(path, abs)
		if state.settled() {
			f.cached.state, f.fresh = state, true
		}
		return f, err
	}
	f, err := parse(path, abs, src, r)
	if err != nil {
		return scanned{}, err
	}
	f.cached, err = encodeFile(f, stamp, state)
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
