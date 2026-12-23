// Package codec writes and reads small records with one description of each.
package codec

import (
	"encoding/binary"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/token"
)

const (
	digitBits = 7
	digitMask = 1<<digitBits - 1
	wordBits  = 64
)

type integer interface {
	~uint8 | ~uint16 | ~uint32
}

// Codec either appends the values it is shown to its data or reads them back.
type Codec struct {
	data    []byte
	text    string
	reading bool
	short   bool
}

func Writer() *Codec { return &Codec{} }

// Reader reads from a copy of data, which the texts it gives share.
func Reader(data []byte) *Codec { return &Codec{text: string(data), reading: true} }

func (c *Codec) Data() []byte { return c.data }

// Whole reports whether everything was read, and nothing was missing.
func (c *Codec) Whole() bool { return !c.short && c.text == token.TextNone }

func Number[T integer](c *Codec, v *T) {
	n := uint64(*v)
	c.number(&n)
	if *v = T(n); uint64(*v) != n {
		c.short = true
	}
}

func (c *Codec) number(v *uint64) {
	if !c.reading {
		c.data = binary.AppendUvarint(c.data, *v)
		return
	}
	*v = 0
	for shift := 0; shift < wordBits; shift += digitBits {
		if len(c.text) == 0 {
			break
		}
		b := c.text[0]
		c.text = c.text[1:]
		if *v |= uint64(b&digitMask) << shift; b <= digitMask {
			return
		}
	}
	*v, c.short = 0, true
}

func (c *Codec) length(n int) int {
	v := uint64(n)
	if c.number(&v); v > uint64(len(c.text))+1 && c.reading {
		c.short = true
		return 0
	}
	return int(v)
}

func (c *Codec) Flag(v *bool) {
	var n uint8
	if *v {
		n = 1
	}
	Number(c, &n)
	*v = n != 0
}

func (c *Codec) Text(v *string) {
	n := c.length(len(*v))
	switch {
	case !c.reading:
		c.data = append(c.data, *v...)
	case n > len(c.text):
		*v, c.short = token.TextNone, true
	default:
		*v, c.text = c.text[:n], c.text[n:]
	}
}

func (c *Codec) Raw(v []byte) { c.data = append(c.data, v...) }

// Take reads what Raw wrote.
func (c *Codec) Take(n int) ([]byte, bool) {
	if n > len(c.text) {
		c.short = true
		return nil, false
	}
	v := []byte(c.text[:n])
	c.text = c.text[n:]
	return v, true
}

// List keeps a nil list apart from an empty one.
func List[T any](c *Codec, v *[]T, each func(*Codec, *T)) {
	n := 0
	if *v != nil {
		n = len(*v) + 1
	}
	if n = c.length(n); n == 0 {
		return
	}
	if c.reading {
		*v = make([]T, n-1)
	}
	for i := range *v {
		each(c, &(*v)[i])
	}
}

func Texts(c *Codec, v *[]string) { List(c, v, (*Codec).Text) }

type entry struct{ key, value string }

func (c *Codec) entry(e *entry) {
	c.Text(&e.key)
	c.Text(&e.value)
}

// Table writes the entries in the order of their keys.
func Table(c *Codec, v *map[string]string) {
	var entries []entry
	if *v != nil {
		entries = make([]entry, 0, len(*v))
		for _, key := range slices.Sorted(maps.Keys(*v)) {
			entries = append(entries, entry{key, (*v)[key]})
		}
	}
	if List(c, &entries, (*Codec).entry); !c.reading || entries == nil {
		return
	}
	*v = make(map[string]string, len(entries))
	for _, e := range entries {
		(*v)[e.key] = e.value
	}
}
