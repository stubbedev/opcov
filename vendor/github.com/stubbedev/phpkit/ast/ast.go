package ast

import (
	"cmp"
	"fmt"
	"iter"
	"runtime"
	"slices"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

//go:generate go run ./gen

// Span is a range of bytes of the source. End is not part of it.
type Span struct {
	Start uint32
	End   uint32
}

func (s Span) Text(src string) string { return src[s.Start:s.End] }

func (s Span) Covers(inner Span) bool { return s.Start <= inner.Start && inner.End <= s.End }

type Kind uint8

func (k Kind) String() string { return kindNames[k] }

// NodeID is the place of a node in its File. It is 0 for no node, and changes when the file is
// parsed again.
type NodeID uint32

type category uint8

const (
	categoryNone category = iota
	categoryExpr
	categoryStmt
	categoryMember
	categoryType
)

type slot uint8

const (
	slotChild slot = iota
	slotNodes
	slotSpan
)

type layout struct {
	inline bool
	slots  []slot
}

const parenthesizedBit = 7

type record struct {
	span  Span
	data  uint32
	token token.Kind
	kind  Kind
	flags uint8
	_     uint8
}

type node struct {
	f  *File
	id NodeID
}

var nilRecord record

func (n node) rec() *record {
	if n.id == 0 {
		return &nilRecord
	}
	return n.f.record(n.id)
}

func (n node) ID() NodeID { return n.id }

func (n node) IsNil() bool { return n.id == 0 }

func (n node) Kind() Kind {
	k := n.rec().kind
	runtime.KeepAlive(n.f)
	return k
}

func (n node) Span() Span {
	s := n.rec().span
	runtime.KeepAlive(n.f)
	return s
}

func (n node) Node() Node { return Node{node: n} }

func (n node) base() node { return n }

func (n node) inline() uint32 {
	d := n.rec().data
	runtime.KeepAlive(n.f)
	return d
}

func (n node) token() token.Kind {
	t := n.rec().token
	runtime.KeepAlive(n.f)
	return t
}

func (n node) word(i uint32) uint32 {
	if n.id == 0 {
		return 0
	}
	return n.f.word(n.inline() + i)
}

func (n node) setWord(i, w uint32) { n.f.extra[n.rec().data+i] = w }

func (n node) at(w uint32) node { return node{n.f, NodeID(w)} }

func (n node) flag(bit uint8) bool {
	set := n.rec().flags&(1<<bit) != 0
	runtime.KeepAlive(n.f)
	return set
}

func bit(set bool, i uint8) uint8 {
	if set {
		return 1 << i
	}
	return 0
}

// Node is a node of any kind. As and Narrow give it as one of its own type.
type Node struct {
	_ [0]*Node
	node
}

func (Node) is(Kind) bool { return true }

func (Node) wrap(n node) Node { return Node{node: n} }

// Parenthesized tells whether parentheses stand around the expression, which Span leaves
// out.
func (e Expr) Parenthesized() bool { return e.flag(parenthesizedBit) }

// OuterSpan is Span with the parentheses around the expression.
func (e Expr) OuterSpan() Span { return e.outerSpan() }

func (n node) outerSpan() Span {
	if !n.flag(parenthesizedBit) {
		return n.Span()
	}
	return n.f.parenSpan(n.id)
}

type View[T any] interface {
	ID() NodeID
	IsNil() bool
	Kind() Kind
	Span() Span
	is(Kind) bool
	base() node
	wrap(node) T
}

// As gives a node as the type T when it is of a kind that T is for.
func As[T View[T], V View[V]](n V) (T, bool) {
	var t T
	if n.IsNil() || !t.is(n.Kind()) {
		return t, false
	}
	return t.wrap(n.base()), true
}

// Narrow is As for a node whose kind is known. It is nil when the kind is another.
func Narrow[T View[T], V View[V]](n V) T {
	t, _ := As[T](n)
	return t
}

type Nodes[T View[T]] struct {
	f   *File
	off uint32
}

func (l Nodes[T]) Len() int {
	if l.f == nil {
		return 0
	}
	return int(l.f.word(l.off))
}

// At panics when i is out of range.
func (l Nodes[T]) At(i int) T {
	if i < 0 || i >= l.Len() {
		panic(fmt.Sprintf(msgListIndexOutOfRange, i, l.Len()))
	}
	var t T
	return t.wrap(node{l.f, NodeID(l.f.word(l.off + 1 + uint32(i)))})
}

func (l Nodes[T]) All() iter.Seq2[int, T] {
	return func(yield func(int, T) bool) {
		for i := range l.Len() {
			if !yield(i, l.At(i)) {
				return
			}
		}
	}
}

// File is the tree of a source file. It is not changed once it is parsed, and serves any number
// of goroutines.
type File struct {
	Version  token.Version
	Mode     lexer.Mode
	Shebang  Span
	Errors   []Error
	Warnings []Error
	sections
	root     NodeID
	parensAt uint32
	mem      memory.Slice[uint32]
	cleanup  runtime.Cleanup
}

type sections struct {
	nodes []record
	extra []uint32
	docs  []DocComment
}

type parenSpan struct {
	id   NodeID
	span Span
}

func (f *File) parenSpan(id NodeID) Span {
	f.checkOpen()
	defer runtime.KeepAlive(f)
	parens := f.parenSpans()
	i, _ := slices.BinarySearchFunc(parens, id, parenOf)
	return parens[i].span
}

func (f *File) parenSpans() []parenSpan {
	var parens []parenSpan
	words := f.extra[f.parensAt:]
	packed.Cut(&parens, memory.BorrowBytes(words), uint32(len(words)/parenWords))
	return parens
}

func parenOf(p parenSpan, id NodeID) int { return cmp.Compare(p.id, id) }

func (f *File) checkOpen() {
	if f.nodes == nil {
		panic(ClosedMessage)
	}
}

func (f *File) record(id NodeID) *record {
	f.checkOpen()
	return &f.nodes[id]
}

func (f *File) word(i uint32) uint32 {
	f.checkOpen()
	w := f.extra[i]
	runtime.KeepAlive(f)
	return w
}

func (f *File) Program() Program { return Program{node: node{f, f.root}} }

// NumNodes is one more than the highest NodeID, as no node has the ID 0.
func (f *File) NumNodes() int {
	f.checkOpen()
	return len(f.nodes)
}

// Node panics for an ID that the tree does not have. That of ID 0 is nil.
func (f *File) Node(id NodeID) Node {
	f.checkOpen()
	if int(id) >= len(f.nodes) {
		panic(fmt.Sprintf(msgNodeOutOfRange, id, len(f.nodes)))
	}
	return Node{node: node{f, id}}
}

// Docs gives every doc comment of the file in order, also those that belong to no
// declaration.
func (f *File) Docs() iter.Seq[DocComment] {
	return func(yield func(DocComment) bool) {
		f.checkOpen()
		for i := range len(f.docs) {
			f.checkOpen()
			d := f.docs[i]
			runtime.KeepAlive(f)
			if !yield(d) {
				return
			}
		}
	}
}

// Close frees the memory of the tree now rather than when the File becomes
// unreachable. Using any node or list of the tree afterwards panics. Closing
// twice does nothing.
func (f *File) Close() error {
	if f.nodes == nil {
		return nil
	}
	f.cleanup.Stop()
	mem := f.mem
	f.sections, f.mem = sections{}, memory.Slice[uint32]{}
	return freeTree(mem)
}

type DocComment struct {
	Doc  Span
	Next uint32
}

// DocBefore gives the last doc comment before the token at off, with no other token between.
func (f *File) DocBefore(off uint32) (Span, bool) {
	d, ok := f.LastDoc(off)
	if !ok || d.Next != off {
		return Span{}, false
	}
	return d.Doc, true
}

// DocsBefore gives every doc comment that stands before the token at off, in
// order. DocBefore gives the last of them.
func (f *File) DocsBefore(off uint32) iter.Seq[Span] {
	return func(yield func(Span) bool) {
		f.checkOpen()
		defer runtime.KeepAlive(f)
		i, _ := slices.BinarySearchFunc(f.docs, off, func(d DocComment, at uint32) int { return cmp.Compare(d.Next, at) })
		for ; i < len(f.docs) && f.docs[i].Next == off; i++ {
			if !yield(f.docs[i].Doc) {
				return
			}
		}
	}
}

// LastDoc gives the last doc comment whose next token starts no later than at.
func (f *File) LastDoc(at uint32) (DocComment, bool) {
	f.checkOpen()
	defer runtime.KeepAlive(f)
	i, _ := slices.BinarySearchFunc(f.docs, at+1, func(d DocComment, at uint32) int { return cmp.Compare(d.Next, at) })
	if i == 0 {
		return DocComment{}, false
	}
	return f.docs[i-1], true
}

// Clean tells whether the parser had neither errors nor warnings.
func (f *File) Clean() bool {
	return len(f.Errors) == 0 && len(f.Warnings) == 0
}

// Error is a syntax error and its place.
type Error struct {
	Span
	Message string
}

// SyntaxError is an Error in a file. Lines and columns count from 1, columns in bytes.
type SyntaxError struct {
	Path         string
	Line, Column int
	Message      string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf(errSyntax, e.Path, e.Line, e.Column, e.Message)
}

// In tells where in the file with the source src the error is.
func (e Error) In(path, src string) *SyntaxError {
	line, col := NewLines(src).Position(e.Start)
	return &SyntaxError{Path: path, Line: line + 1, Column: col + 1, Message: e.Message}
}

// Err gives the first of the Errors as a SyntaxError, or nil where PHP accepts the file.
func (f *File) Err(path, src string) error {
	if len(f.Errors) == 0 {
		return nil
	}
	return f.Errors[0].In(path, src)
}

// Children visits the direct children of a node in the order of the fields of its kind,
// without those that are nil.
func Children(n Node, visit func(Node)) {
	f, r := n.f, n.rec()
	lay := kindLayouts[r.kind]
	if lay.inline {
		f.visitSlot(lay.slots[0], r.data, visit)
		return
	}
	at := r.data
	for _, s := range lay.slots {
		if s == slotSpan {
			at += 2
			continue
		}
		f.visitSlot(s, f.word(at), visit)
		at++
	}
}

func (f *File) visitSlot(s slot, w uint32, visit func(Node)) {
	switch s {
	case slotChild:
		if w != 0 {
			visit(Node{node: node{f, NodeID(w)}})
		}
	case slotNodes:
		if f == nil {
			return
		}
		f.checkOpen()
		for _, id := range f.extra[w+1 : w+1+f.extra[w]] {
			if id != 0 {
				visit(Node{node: node{f, NodeID(id)}})
			}
		}
		runtime.KeepAlive(f)
	}
}

// Walk calls enter for a node and all below it, each before its children, and leaves out
// what is below a node for which enter gives false.
func Walk[V View[V]](n V, enter func(Node) bool) {
	walk(n.base().Node(), enter)
}

const walkDepth = 128

type walkFrame struct {
	at   uint32
	item uint32
	kind Kind
	slot uint8
}

func frameOf(n node) walkFrame {
	r := n.rec()
	f := walkFrame{at: r.data, kind: r.kind}
	runtime.KeepAlive(n.f)
	return f
}

func (f *File) nextChild(fr *walkFrame) NodeID {
	lay := &kindLayouts[fr.kind]
	for int(fr.slot) < len(lay.slots) {
		s, w := lay.slots[fr.slot], fr.at
		if !lay.inline {
			if s == slotSpan {
				fr.at += 2
				fr.slot++
				continue
			}
			w = f.word(fr.at)
		}
		if s == slotNodes {
			for count := f.word(w); fr.item < count; {
				fr.item++
				if id := f.word(w + fr.item); id != 0 {
					return NodeID(id)
				}
			}
			fr.item = 0
		}
		fr.slot++
		if !lay.inline {
			fr.at++
		}
		if s == slotChild && w != 0 {
			return NodeID(w)
		}
	}
	return 0
}

func walk(n Node, enter func(Node) bool) {
	if !enter(n) {
		return
	}
	f := n.f
	var frames [walkDepth]walkFrame
	stack := append(frames[:0], frameOf(n.node))
	for len(stack) > 0 {
		id := f.nextChild(&stack[len(stack)-1])
		if id == 0 {
			stack = stack[:len(stack)-1]
			continue
		}
		c := node{f, id}
		if enter(c.Node()) {
			stack = append(stack, frameOf(c))
		}
	}
}
