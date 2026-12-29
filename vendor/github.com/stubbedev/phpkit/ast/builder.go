package ast

import (
	"errors"
	"fmt"
	"runtime"
	"slices"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/internal/offheap"
	"github.com/stubbedev/phpkit/token"
)

// Builder makes a File node by node, children first.
type Builder struct {
	file *File
	work *workspace
	sections
	parens []parenSpan
	stack  []NodeID
	lost   []uint32
	seen   []bool
	open   int
	err    error
}

type workspace struct {
	nodes  memory.Slice[record]
	extra  memory.Slice[uint32]
	docs   memory.Slice[DocComment]
	parens memory.Slice[parenSpan]
}

const minGrowth = 256

func grow[T any](mem *memory.Slice[T], used []T, n int) ([]T, error) {
	next, err := memory.ResizeSlice(&offheap.Allocator, *mem, max(len(used)+n, 2*cap(used), minGrowth))
	*mem = next
	return next.Elems()[:len(used)], err
}

func freeUnusedWorkspace(w *workspace) {
	err := errors.Join(
		memory.FreeSlice(&offheap.Allocator, w.nodes),
		memory.FreeSlice(&offheap.Allocator, w.extra),
		memory.FreeSlice(&offheap.Allocator, w.docs),
		memory.FreeSlice(&offheap.Allocator, w.parens),
	)
	if err != nil {
		panic(fmt.Errorf(errFreeingBuilder, err))
	}
}

// NewBuilder returns a Builder for one tree after another: Finish hands over
// the tree and starts the next. Its memory is freed when it becomes
// unreachable.
func NewBuilder() *Builder {
	b := &Builder{work: &workspace{}}
	runtime.AddCleanup(b, freeUnusedWorkspace, b.work)
	b.start()
	return b
}

func (b *Builder) start() {
	b.file, b.err, b.open = &File{}, nil, 0
	b.nodes, b.extra, b.docs, b.parens, b.stack = b.nodes[:0], b.extra[:0], b.docs[:0], b.parens[:0], b.stack[:0]
	b.file.nodes, b.file.extra, b.file.docs = b.nodes[:cap(b.nodes)], b.extra[:cap(b.extra)], b.docs
	b.add(KindInvalid, Span{}, token.Invalid, 0, 0)
	empty, _ := b.reserve(1)
	empty[0] = 0
}

func (b *Builder) fail(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *Builder) add(kind Kind, span Span, tok token.Kind, flags uint8, data uint32) node {
	if len(b.nodes) == cap(b.nodes) && !b.growNodes(1) {
		return node{f: b.file}
	}
	id := NodeID(len(b.nodes))
	b.nodes = b.nodes[:id+1]
	r := &b.nodes[id]
	r.span, r.data, r.token, r.kind, r.flags = span, data, tok, kind, flags
	return node{b.file, id}
}

func (b *Builder) growNodes(n int) bool {
	nodes, err := grow(&b.work.nodes, b.nodes, n)
	b.nodes, b.file.nodes = nodes, nodes[:cap(nodes)]
	if err != nil {
		b.fail(fmt.Errorf(errAddingNodes, n, err))
		return false
	}
	return true
}

func (b *Builder) reserve(n int) ([]uint32, uint32) {
	at := len(b.extra)
	if at+n > cap(b.extra) {
		extra, err := grow(&b.work.extra, b.extra, n)
		b.extra, b.file.extra = extra, extra[:cap(extra)]
		if err != nil {
			b.fail(fmt.Errorf(errAddingWords, n, err))
			b.lost = slices.Grow(b.lost[:0], n)[:n]
			return b.lost, 0
		}
	}
	b.extra = b.extra[:at+n]
	return b.extra[at:], uint32(at)
}

// AddDoc takes the comments in the order of the source.
func (b *Builder) AddDoc(d DocComment) {
	if len(b.docs) == cap(b.docs) {
		docs, err := grow(&b.work.docs, b.docs, 1)
		b.docs = docs
		if err != nil {
			b.fail(fmt.Errorf(errAddingDoc, err))
			return
		}
	}
	b.docs = append(b.docs, d)
	b.file.docs = b.docs
}

func (b *Builder) Docs() []DocComment { return b.docs }

// Parenthesize records that parentheses stand around an expression, from outer.Start to
// outer.End. Of several around the same one the last call counts.
func (b *Builder) Parenthesize(e Expr, outer Span) {
	b.file.nodes[e.id].flags |= 1 << parenthesizedBit
	at := len(b.parens)
	for at > 0 && b.parens[at-1].id > e.id {
		at--
	}
	if at > 0 && b.parens[at-1].id == e.id {
		b.parens[at-1].span = outer
		return
	}
	b.addParens(at, parenSpan{id: e.id, span: outer})
}

func (b *Builder) addParens(at int, spans ...parenSpan) {
	if len(b.parens)+len(spans) > cap(b.parens) {
		parens, err := grow(&b.work.parens, b.parens, len(spans))
		b.parens = parens
		if err != nil {
			b.fail(fmt.Errorf(errAddingParens, len(spans), err))
			return
		}
	}
	b.parens = slices.Insert(b.parens, at, spans...)
}

// Destructure turns a [...] that turned out to be assigned to into a list, with all such
// arrays in it. Any other expression stays as it is.
func (b *Builder) Destructure(e Expr) Expr {
	arr, ok := As[Array](e)
	if !ok || !arr.Short() {
		return e
	}
	return b.AddList(ListData{Span: arr.Span(), Short: true, Items: b.DestructureItems(arr.Items())}).Expr()
}

// DestructureItems is Destructure for the value of each item, which it changes in place.
func (b *Builder) DestructureItems(items Nodes[ArrayItem]) Nodes[ArrayItem] {
	for _, item := range items.All() {
		if !item.IsNil() {
			item.setValue(b.Destructure(item.Value()))
		}
	}
	return items
}

type NodesBuilder[T View[T]] struct {
	b     *Builder
	from  int
	level int
}

// StartNodes begins a list whose length is not known yet. Lists nest: one that is started
// within another is finished first.
func StartNodes[T View[T]](b *Builder) NodesBuilder[T] {
	b.open++
	return NodesBuilder[T]{b: b, from: len(b.stack), level: b.open}
}

func (l NodesBuilder[T]) Add(n T) {
	l.checkOpen()
	l.b.stack = append(l.b.stack, n.base().id)
}

func (l NodesBuilder[T]) Len() int { return len(l.b.stack) - l.from }

func (l NodesBuilder[T]) Finish() Nodes[T] {
	l.checkOpen()
	l.b.open--
	ids := l.b.stack[l.from:]
	l.b.stack = l.b.stack[:l.from]
	return writeNodes[T](l.b, len(ids), func(i int) NodeID { return ids[i] })
}

func (l NodesBuilder[T]) checkOpen() {
	if l.b.open != l.level {
		panic(fmt.Sprintf(msgListsInterleaved, l.level, l.b.open))
	}
}

// NodesOf makes a list of nodes that are all there. StartNodes is for those that are not.
func NodesOf[T View[T]](b *Builder, items []T) Nodes[T] {
	return writeNodes[T](b, len(items), func(i int) NodeID { return items[i].base().id })
}

func writeNodes[T View[T]](b *Builder, n int, id func(int) NodeID) Nodes[T] {
	if n == 0 {
		return Nodes[T]{f: b.file}
	}
	dst, at := b.reserve(n + 1)
	dst[0] = uint32(n)
	for i := range n {
		dst[i+1] = uint32(id(i))
	}
	return Nodes[T]{b.file, at}
}

func (b *Builder) seal(root Program) (*File, error) {
	words, at := b.reserve(len(b.parens) * parenWords)
	copy(memory.BorrowBytes(words), memory.BorrowBytes(b.parens))
	b.file.root, b.file.parensAt = root.id, at
	return b.file, b.err
}

// View lends use the tree rooted at root in the builder's own memory, which
// the next tree reuses: the tree is closed once use returns. Then it starts
// the next tree.
func (b *Builder) View(root Program, use func(*File)) error {
	f, err := b.seal(root)
	defer b.start()
	defer func() { f.sections = sections{} }()
	if err != nil {
		return err
	}
	f.sections = b.sections
	use(f)
	return nil
}

// Finish gives the tree memory of its own, which Close frees, and starts the next one. View
// lends a tree without copying it.
func (b *Builder) Finish(root Program) (*File, error) {
	f, err := b.seal(root)
	defer b.start()
	f.sections = sections{}
	if err != nil {
		return nil, err
	}
	if err := f.adopt(&b.sections); err != nil {
		return nil, err
	}
	return f, nil
}
