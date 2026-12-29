package project

import (
	"hash/maphash"

	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
)

// Decl is a declaration and the file it is in.
type Decl[S any] struct {
	Path   string
	Symbol S
}

type named interface{ Name() string }

type declaration interface {
	named
	located
}

const keyBuffer = 256

type fileID uint32

type entryRef uint32

const endOfList entryRef = 0

type declEntry struct {
	file   fileID
	symbol uint32
	next   entryRef
}

type declared[S named] struct {
	sym     names.Symbol
	seed    maphash.Seed
	count   func(*symbols.Table) uint32
	symbol  func(*symbols.Table, uint32) S
	heads   map[uint64]entryRef
	entries []declEntry
	free    entryRef
}

func newDeclared[S named](sym names.Symbol, seed maphash.Seed, count func(*symbols.Table) uint32, symbol func(*symbols.Table, uint32) S) declared[S] {
	return declared[S]{sym: sym, seed: seed, count: count, symbol: symbol, heads: map[uint64]entryRef{}}
}

func (d *declared[S]) addAll(files []indexed, file fileID) {
	t := files[file].table
	for i := range d.count(t) {
		d.add(files, file, i, d.symbol(t, i).Name())
	}
}

func (d *declared[S]) removeAll(files []indexed, file fileID) {
	t := files[file].table
	for i := range d.count(t) {
		d.remove(file, d.symbol(t, i).Name())
	}
}

func (d *declared[S]) hash(name string) uint64 {
	var buf [keyBuffer]byte
	return maphash.Bytes(d.seed, names.AppendKey(buf[:0], d.sym, name))
}

func (d *declared[S]) entry(r entryRef) *declEntry { return &d.entries[r-1] }

func (d *declared[S]) alloc(e declEntry) entryRef {
	if d.free == endOfList {
		d.entries = append(d.entries, e)
		return entryRef(len(d.entries))
	}
	r := d.free
	d.free = d.entry(r).next
	*d.entry(r) = e
	return r
}

func (d *declared[S]) add(files []indexed, file fileID, symbol uint32, name string) {
	h, path := d.hash(name), files[file].path
	prev, next := endOfList, d.heads[h]
	for next != endOfList && files[d.entry(next).file].path <= path {
		prev, next = next, d.entry(next).next
	}
	r := d.alloc(declEntry{file: file, symbol: symbol, next: next})
	if prev == endOfList {
		d.heads[h] = r
		return
	}
	d.entry(prev).next = r
}

func (d *declared[S]) remove(file fileID, name string) {
	h := d.hash(name)
	head, prev := d.heads[h], endOfList
	for r := head; r != endOfList; {
		e := d.entry(r)
		next := e.next
		switch {
		case e.file != file:
			prev = r
		case prev == endOfList:
			head = next
		default:
			d.entry(prev).next = next
		}
		if e.file == file {
			e.next, d.free = d.free, r
		}
		r = next
	}
	if head == endOfList {
		delete(d.heads, h)
		return
	}
	d.heads[h] = head
}

func (d *declared[S]) matching(files []indexed, r entryRef, name string) (Decl[S], entryRef, bool) {
	for ; r != endOfList; r = d.entry(r).next {
		e := d.entry(r)
		f := files[e.file]
		if s := d.symbol(f.table, e.symbol); names.SameName(d.sym, s.Name(), name) {
			return Decl[S]{f.path, s}, e.next, true
		}
	}
	return Decl[S]{}, endOfList, false
}

func (d *declared[S]) matches(files []indexed, name string) []Decl[S] {
	var all []Decl[S]
	for decl, next, ok := d.matching(files, d.heads[d.hash(name)], name); ok; decl, next, ok = d.matching(files, next, name) {
		all = append(all, decl)
	}
	return all
}

// once tells whether there is one declaration of a name, and no more.
func (d *declared[S]) once(files []indexed, name string) bool {
	_, next, ok := d.matching(files, d.heads[d.hash(name)], name)
	if !ok {
		return false
	}
	_, _, more := d.matching(files, next, name)
	return !more
}

func chosen[S declaration](d *declared[S], files []indexed, name, from string, p policy[S], order precedence) (Decl[S], bool) {
	first, next, ok := d.matching(files, d.heads[d.hash(name)], name)
	if !ok {
		return Decl[S]{}, false
	}
	onePath := true
	for decl, more := first, true; more; decl, next, more = d.matching(files, next, name) {
		if decl.Path == builtins.Path {
			return decl, true
		}
		onePath = onePath && decl.Path == first.Path
	}
	if onePath {
		return first, true
	}
	return choose(d.matches(files, name), from, p, order)
}
