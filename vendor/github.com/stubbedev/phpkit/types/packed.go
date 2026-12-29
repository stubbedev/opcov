package types

import (
	"fmt"
	"io"
	"reflect"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/internal/cache"
	"github.com/stubbedev/phpkit/internal/packed"
)

// Packed has the sizes of the sections of an arena that is written to a file.
type Packed struct {
	Nodes uint32
	Lists uint32
	Text  uint32
}

func (a *Arena) Packed() Packed {
	return Packed{Nodes: uint32(len(a.nodes)), Lists: uint32(len(a.lists)), Text: uint32(len(a.text))}
}

func (p Packed) WordSize() int { return packed.Size[node](p.Nodes) + packed.Size[ID](p.Lists) }

func (a *Arena) Size() int { return a.Packed().WordSize() + len(a.text) }

func (a *Arena) Sections() (nodes, lists, text []byte) {
	return memory.BorrowBytes(a.nodes), memory.BorrowBytes(a.lists), a.text
}

func (a *Arena) Unpack(p Packed, words, text []byte) []byte {
	*a = Arena{}
	words = packed.Cut(&a.nodes, words, p.Nodes)
	words = packed.Cut(&a.lists, words, p.Lists)
	a.text = text[:p.Text:p.Text]
	return words
}

func PackedSchema(w io.Writer) {
	cache.Layout(w, reflect.TypeFor[node]())
	fmt.Fprint(w, cache.FieldSep, layouts)
}
