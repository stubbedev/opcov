package index

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	application "github.com/stubbedev/phpkit/plugins/laravel"
	"github.com/stubbedev/phpkit/symbols"

	"github.com/stubbedev/opcov/internal/blade"
	"github.com/stubbedev/opcov/internal/frozen"
	"github.com/stubbedev/opcov/internal/mapped"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/views"
)

const (
	cacheMagic        = "opcov index cache\x00\x00\x00\x00\x00\x00\x00"
	sourceMode        = lexer.ModeFile
	errCacheShort     = "it is not an index cache"
	errCacheSum       = "its checksum does not match"
	errCacheSize      = "it holds %d byte(s) of files instead of %d"
	errCacheEntry     = "cannot decode the cached %s: %w"
	errEncodeFile     = "cannot encode %s for the index cache: %w"
	errCacheBuiltins  = "cannot decode the cached builtins of PHP: %w"
	errEncodeBuiltins = "cannot encode the builtins of PHP for the index cache: %w"
)

var (
	ErrCorruptCache = errors.New("corrupt index cache")
	castagnoli      = crc32.MakeTable(crc32.Castagnoli)
	contentsCodec   = sync.OnceValue(func() *frozen.Codec[cacheContents] { return frozen.MustCodec[cacheContents]() })
	collectedCodec  = sync.OnceValue(func() *frozen.Codec[collected] {
		return frozen.MustCodec[collected](append(views.Kinds(), scripts.Locations()...)...)
	})
)

type cacheContents struct {
	files     []cachedPath
	templates []keptTemplate
	builtins  uint32
	size      uint64
	checksum  uint32
}

type cachedPath struct {
	path  string
	entry cachedEntry
	sizes [5]uint32
}

type keptTemplate struct {
	path string
	size uint32
}

type Cache struct {
	identity  []byte
	files     map[string]cachedFile
	templates map[string][]byte
	builtins  []byte
	mapped    *mapped.File
}

type cachedEntry struct {
	reach      reach
	state      fileState
	stamp      lexer.Stamp
	references []string
}

type cachedFile struct {
	cachedEntry
	tree      []byte
	table     []byte
	scan      []byte
	collected []byte
	findings  []byte
}

func (f *cachedFile) encoded() [5]*[]byte {
	return [...]*[]byte{&f.tree, &f.table, &f.scan, &f.collected, &f.findings}
}

type Cached struct {
	Index   *Index
	Cache   *Cache
	Changed bool
}

func NewCache(identity []byte) *Cache { return &Cache{identity: identity} }

func (c *Cache) keptTemplates() map[string][]byte {
	if c == nil {
		return nil
	}
	return c.templates
}

func (c *Cache) fingerprint() []byte {
	sum := sha256.Sum256(slices.Concat(contentsCodec().Fingerprint(), collectedCodec().Fingerprint(), blade.KeptFingerprint(), c.identity))
	return sum[:]
}

func DecodeCache(data, identity []byte) (*Cache, error) {
	c := NewCache(identity)
	mark := c.fingerprint()
	if len(data) < len(cacheMagic)+len(mark) || string(data[:len(cacheMagic)]) != cacheMagic {
		return nil, corrupt(errCacheShort)
	}
	data = data[len(cacheMagic):]
	if !bytes.Equal(data[:len(mark)], mark) {
		return c, nil
	}
	data = data[len(mark):]
	size, err := frozen.Check(data)
	if err != nil {
		return nil, corrupt(err.Error())
	}
	held := contentsCodec().Thaw(data)
	data = data[size:]
	if uint64(len(data)) != held.size {
		return nil, corrupt(fmt.Sprintf(errCacheSize, len(data), held.size))
	}
	if crc32.Checksum(data, castagnoli) != held.checksum {
		return nil, corrupt(errCacheSum)
	}
	take := func(size uint32) []byte {
		taken := data[:size:size]
		data = data[frozen.Aligned(int(size)):]
		return taken
	}
	c.files, c.templates = make(map[string]cachedFile, len(held.files)), make(map[string][]byte, len(held.templates))
	for i := range held.files {
		at := &held.files[i]
		f := cachedFile{cachedEntry: at.entry}
		for part, encoded := range f.encoded() {
			*encoded = take(at.sizes[part])
		}
		c.files[at.path] = f
	}
	for _, template := range held.templates {
		c.templates[template.path] = take(template.size)
	}
	c.builtins = take(held.builtins)
	return c, nil
}

func (c *Cache) scannedBuiltins() (*codex.File, error) {
	if c == nil || len(c.builtins) == 0 {
		return codex.Builtins(Version), nil
	}
	found, err := codex.DecodeBuiltins(bytes.Clone(c.builtins), Version)
	if err != nil {
		return nil, fmt.Errorf(errCacheBuiltins, err)
	}
	return found, nil
}

func (c *Cache) encodedBuiltins() ([]byte, error) {
	if len(c.builtins) > 0 {
		return c.builtins, nil
	}
	var encoded bytes.Buffer
	if err := codex.EncodeBuiltins(&encoded, Version); err != nil {
		return nil, fmt.Errorf(errEncodeBuiltins, err)
	}
	return encoded.Bytes(), nil
}

func corrupt(reason string) error { return fmt.Errorf("%w: %s", ErrCorruptCache, reason) }

func (c *Cache) Encode(to io.Writer) error {
	contents := cacheContents{files: make([]cachedPath, 0, len(c.files)), templates: make([]keptTemplate, 0, len(c.templates))}
	blocks := make([][]byte, 0, len((&cachedFile{}).encoded())*len(c.files)+len(c.templates))
	add := func(block []byte) uint32 {
		blocks = append(blocks, block)
		contents.size += uint64(frozen.Aligned(len(block)))
		contents.checksum = crc32.Update(crc32.Update(contents.checksum, castagnoli, block), castagnoli, frozen.Padding(len(block)))
		return uint32(len(block))
	}
	for _, path := range slices.Sorted(maps.Keys(c.files)) {
		f := c.files[path]
		at := cachedPath{path: path, entry: f.cachedEntry}
		for part, encoded := range f.encoded() {
			at.sizes[part] = add(*encoded)
		}
		contents.files = append(contents.files, at)
	}
	for _, path := range slices.Sorted(maps.Keys(c.templates)) {
		contents.templates = append(contents.templates, keptTemplate{path: path, size: add(c.templates[path])})
	}
	contents.builtins = add(c.builtins)
	head, err := contentsCodec().Freeze(&contents)
	if err != nil {
		return err
	}
	for _, block := range [][]byte{[]byte(cacheMagic), c.fingerprint(), head} {
		if _, err := to.Write(block); err != nil {
			return err
		}
	}
	for _, block := range blocks {
		if _, err := to.Write(block); err != nil {
			return err
		}
		if _, err := to.Write(frozen.Padding(len(block))); err != nil {
			return err
		}
	}
	return nil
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
	var findings *application.Findings
	if len(f.findings) > 0 {
		if findings, err = application.DecodeFindings(f.findings, abs, f.stamp, Version); err != nil {
			return scanned{}, fmt.Errorf(errCacheEntry, abs, err)
		}
	}
	source := &Source{Path: path, Abs: abs, Scan: scan, References: f.references, includes: included(abs, table)}
	return scanned{source: source, table: table, reach: f.reach, findings: findings, cached: f}, nil
}

func (f cachedFile) decodeParsed(path, abs, src string) (scanned, error) {
	decoded, err := f.decode(path, abs)
	if err != nil {
		return scanned{}, err
	}
	decoded.source.hold(src, sync.OnceValue(func() scripts.Syntax { return f.syntax(abs, src) }))
	decoded.source.recollect(collectedCodec().Thaw(f.collected))
	return decoded, nil
}

func encodeFile(f scanned, stamp lexer.Stamp, state fileState) (cachedFile, error) {
	encoded := cachedFile{reach: f.reach, state: state, stamp: stamp, references: f.source.References}
	var tree, table, scan, findings bytes.Buffer
	if f.reach.parsed() {
		if err := f.source.Tree().Encode(&tree, stamp); err != nil {
			return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
		}
	}
	if err := f.table.Encode(&table, stamp); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	if err := f.source.Scan.Encode(&scan, stamp); err != nil {
		return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
	}
	if f.findings != nil {
		if err := f.findings.Encode(&findings, f.source.Abs, stamp); err != nil {
			return encoded, fmt.Errorf(errEncodeFile, f.source.Abs, err)
		}
	}
	encoded.tree, encoded.table, encoded.scan, encoded.findings = tree.Bytes(), table.Bytes(), scan.Bytes(), findings.Bytes()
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

// The checksum of the cache held when it was opened, so a tree that cannot be
// decoded is a mistake in this package.
func (f cachedFile) syntax(abs, src string) scripts.Syntax {
	tree, err := ast.Decode(bytes.NewReader(f.tree), f.stamp, Version, sourceMode)
	if err != nil {
		panic(fmt.Errorf(errCacheEntry, abs, err))
	}
	return scripts.Syntax{Tree: tree, Names: names.Resolve(tree, src)}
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

// What is kept of a source grows until the walk ends, so it is encoded here.
func recollected(files []scanned) (bool, error) {
	fresh, errs := make([]bool, len(files)), make([]error, len(files))
	parallel.For(len(files), func(i int) {
		f := &files[i]
		if f.cached.table == nil || !f.reach.parsed() {
			return
		}
		if _, grown := f.source.parsed.CallSites(); !grown && f.cached.collected != nil {
			return
		}
		if f.cached.collected, errs[i] = collectedCodec().Freeze(f.source.collected()); errs[i] != nil {
			errs[i] = fmt.Errorf(errEncodeFile, f.source.Abs, errs[i])
		}
		fresh[i] = true
	})
	return slices.Contains(fresh, true), errors.Join(errs...)
}

func (c *Cache) next(files []scanned, templates map[string]blade.Kept) (*Cache, bool, error) {
	collected, err := recollected(files)
	if err != nil {
		return nil, false, err
	}
	held, changed := 0, collected || len(templates) != len(c.templates)
	for _, template := range templates {
		changed = changed || template.Fresh
	}
	for _, f := range files {
		if f.cached.table != nil {
			held++
			changed = changed || f.fresh
		}
	}
	if !changed && held == len(c.files) {
		return c, false, nil
	}
	builtins, err := c.encodedBuiltins()
	if err != nil {
		return nil, false, err
	}
	next := &Cache{identity: c.identity, files: make(map[string]cachedFile, held), templates: make(map[string][]byte, len(templates)), builtins: builtins}
	for path, template := range templates {
		next.templates[path] = template.Stored
	}
	for _, f := range files {
		if f.cached.table != nil {
			next.files[f.source.Abs] = f.cached
		}
	}
	return next, true, nil
}
