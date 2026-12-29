package types

import "github.com/stubbedev/phpkit/internal/packed"

// Importer brings types from one arena into another, each part once.
type Importer struct {
	from, to *Arena
	ids      []ID
}

// Reset makes the importer copy from one arena to another.
func (i *Importer) Reset(from, to *Arena) {
	clear(i.ids)
	i.from, i.to, i.ids = from, to, i.ids[:0]
}

// Import copies a type, once for each that is asked for again.
func (i *Importer) Import(t Type) Type {
	if t.a != i.from || t.IsNil() {
		return i.to.Import(t)
	}
	if at := int(t.id); at >= len(i.ids) {
		i.ids = packed.Reserve(i.ids, at+1-len(i.ids))[:at+1]
	}
	if id := i.ids[t.id]; id != 0 {
		return i.to.Type(id)
	}
	imported := i.to.Import(t)
	i.ids[t.id] = imported.id
	return imported
}
