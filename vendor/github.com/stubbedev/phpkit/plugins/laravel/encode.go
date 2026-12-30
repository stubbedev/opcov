package laravel

import (
	"fmt"
	"io"
	"sync"
	"unsafe"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/internal/cache"
	"github.com/stubbedev/phpkit/internal/codec"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	encodingMagic      = "phplrv\x00\x01"
	encodingFormat     = 2
	encodingName       = "file of Laravel findings"
	headerSize         = int(unsafe.Sizeof(header{}))
	headerSummed       = int(unsafe.Offsetof(header{}.sum))
	errEncoding        = "writing the Laravel findings of a file: %w"
	errDecoding        = "reading the Laravel findings of %s: %w"
	errFindingsVersion = "the Laravel findings of %s are for PHP %s, want %s"
)

var findingsFormat = cache.Format{Name: encodingName, Magic: encodingMagic, Number: encodingFormat, Schema: sync.OnceValue(func() uint64 {
	return cache.Schema(func(w io.Writer) {
		types.PackedSchema(w)
		fmt.Fprint(w, cache.FieldSep, encodingFormat, cache.FieldSep, discovery.NumModelFields, cache.FieldSep, discovery.NumRelationKinds)
	})
})}

type header struct {
	cache.Header
	path uint64
	body uint32
	sum  uint32
}

func (h *header) checksum() uint32 { return cache.Checksum(memory.BorrowValueBytes(h)[:headerSummed]) }

func (h *header) intact() bool { return h.sum == h.checksum() }

// Encode writes the findings of the file at path, whose text src stamps.
func (found *Findings) Encode(w io.Writer, path string, src lexer.Stamp) error {
	c := codec.Writer()
	found.code(c)
	h := header{
		Header: findingsFormat.Header(cache.Source{Stamp: src, Version: found.version}),
		path:   lexer.StampOf(path).Hash,
		body:   cache.Checksum(c.Data()),
	}
	h.sum = h.checksum()
	for _, part := range [...][]byte{memory.BorrowValueBytes(&h), c.Data()} {
		if _, err := w.Write(part); err != nil {
			return fmt.Errorf(errEncoding, err)
		}
	}
	return nil
}

// DecodeFindings reads what Encode wrote and keeps nothing of data.
func DecodeFindings(data []byte, path string, src lexer.Stamp, version token.Version) (*Findings, error) {
	found, err := decodeFindings(data, path, src, version)
	if err != nil {
		return nil, fmt.Errorf(errDecoding, path, err)
	}
	return found, nil
}

func decodeFindings(data []byte, path string, src lexer.Stamp, version token.Version) (*Findings, error) {
	var h header
	if copy(memory.BorrowValueBytes(&h), data) < headerSize {
		return nil, cache.ErrCorrupt
	}
	if err := h.Check(findingsFormat, cache.Source{Stamp: src, Version: version}, h.intact); err != nil {
		return nil, err
	}
	if h.path != lexer.StampOf(path).Hash {
		return nil, cache.ErrStale
	}
	body := data[headerSize:]
	if cache.Checksum(body) != h.body {
		return nil, cache.ErrBodyChecksum
	}
	found, c := &Findings{version: version}, codec.Reader(body)
	if found.code(c); !c.Whole() {
		return nil, cache.ErrCorrupt
	}
	return found, nil
}

func (found *Findings) code(c *codec.Codec) {
	c.Flag(&found.migrates)
	c.Flag(&found.ownQuery)
	found.arena = codeArena(c, found.arena)
	codec.List(c, &found.macros, func(c *codec.Codec, m *macro) {
		c.Text(&m.class)
		c.Text(&m.name)
		found.codeType(c, &m.signature)
	})
	codec.List(c, &found.additions, func(c *codec.Codec, a *addition) {
		c.Text(&a.class)
		c.Text(&a.maker)
		c.Text(&a.name)
	})
	codec.List(c, &found.bindings, func(c *codec.Codec, b *foundBinding) {
		c.Text(&b.abstract)
		c.Text(&b.bound.concrete)
		for _, flag := range [...]*bool{&b.bound.named, &b.bound.settled, &b.bound.shared, &b.extends, &b.replaces} {
			c.Flag(flag)
		}
	})
	codec.Texts(c, &found.constructed)
	codec.List(c, &found.contextuals, func(c *codec.Codec, b *ContextualBinding) {
		c.Text(&b.When)
		c.Text(&b.Needs)
		c.Text(&b.Give)
	})
	codec.List(c, &found.accessors, func(c *codec.Codec, a *foundAccessor) {
		c.Text(&a.facade)
		c.Text(&a.accessor)
	})
	codec.List(c, &found.models, func(c *codec.Codec, m *foundModel) {
		c.Text(&m.class)
		codeModel(c, &m.model)
	})
	codec.List(c, &found.attributes, func(c *codec.Codec, a *foundAttribute) {
		c.Text(&a.member.Class)
		c.Text(&a.member.Name)
		c.Flag(&a.read.stored)
		found.codeType(c, &a.read.typ)
	})
}

// codeType writes a type by its place in the arena, where no type has the
// first.
func (found *Findings) codeType(c *codec.Codec, t *types.Type) {
	var id types.ID
	if !t.IsNil() {
		id = t.ID()
	}
	if codec.Number(c, &id); id != 0 {
		*t = found.arena.Type(id)
	}
}

func codeArena(c *codec.Codec, arena *types.Arena) *types.Arena {
	holds := arena != nil
	if c.Flag(&holds); !holds {
		return nil
	}
	var p types.Packed
	var nodes, lists, text []byte
	if arena != nil {
		p = arena.Packed()
		nodes, lists, text = arena.Sections()
	}
	for _, n := range [...]*uint32{&p.Nodes, &p.Lists, &p.Text} {
		codec.Number(c, n)
	}
	if arena != nil {
		c.Raw(nodes)
		c.Raw(lists)
		c.Raw(text)
		return arena
	}
	words, ok := c.Take(p.WordSize())
	if !ok {
		return nil
	}
	text, ok = c.Take(int(p.Text))
	if !ok {
		return nil
	}
	read := &types.Arena{}
	block := packed.Block(len(words))
	copy(block, words)
	read.Unpack(p, block, text)
	return read
}

func codeModel(c *codec.Codec, m *discovery.Model) {
	for _, text := range [...]*string{&m.Table, &m.PrimaryKey, &m.KeyType, &m.CreatedAt, &m.UpdatedAt, &m.DeletedAt} {
		c.Text(text)
	}
	c.Flag(&m.Incrementing)
	c.Flag(&m.Timestamps)
	codec.Texts(c, &m.Fillable)
	codec.Texts(c, &m.Guarded)
	codec.Table(c, &m.Casts)
	codec.List(c, &m.UnreadCasts, codeUnread)
	for _, table := range [...]*discovery.CastTable{&m.MethodCasts, &m.FirstReturnedCasts} {
		codec.Table(c, &table.Casts)
		codec.List(c, &table.Unread, codeUnread)
		c.Flag(&table.Partial)
	}
	codec.List(c, &m.Relations, func(c *codec.Codec, r *discovery.Relation) {
		c.Text(&r.Method)
		codec.Number(c, &r.Kind)
		c.Text(&r.Related)
	})
	codec.Number(c, &m.Read)
	codec.Number(c, &m.Unread)
}

func codeUnread(c *codec.Codec, u *discovery.UnreadCast) {
	c.Text(&u.Attribute)
	codec.Number(c, &u.Expr)
	c.Text(&u.Caster.Class)
	c.Text(&u.Caster.Method)
	c.Text(&u.Caster.Cast)
}
