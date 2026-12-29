package codex

import (
	"iter"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
)

// ask is the hash of something that a codebase can be asked for, by the names in it. Two that
// share one are taken for the same, which has a file checked again that need not be.
type ask uint32

// question tells what is asked for by a name.
type question uint32

const (
	ofClass question = iota + 1<<8
	ofFunction
	ofConstant
	ofAllConstants
	ofMovedCode
	ofReferences
	ofDeclaring
	ofMembers
	ofSubtypes
	ofBelow
	ofHeirs
	ofTraitUsers
	ofExtended
	ofUnset
	ofFiles
)

func (q question) about(name string) ask { return ask(hashName(uint32(q), name)) }

// of gives what the question asks about a class.
func (q question) of(class ask) ask { return ask(mixed(uint64(class)<<askBits|uint64(q)) >> askBits) }

func (class ask) member(kind symbols.MemberKind, name string) ask {
	return class.memberHashed(hashMember(kind, name))
}

func (class ask) memberHashed(hash uint32) ask { return question(hash).of(class) }

const (
	fewestAsks = 16
	fullShare  = 8
	askSpread  = 0x9e3779b1
	recentAsks = 1 << recentBits
	recentBits = 9
	keyBits    = 64

	recentClasses   = 1 << recentClassBits
	recentClassBits = 8
	askBits         = 32
)

// Asks are what the code of a file asked a codebase for, also where that found nothing. They
// are an open-addressed table, in which none is zero. Several goroutines may add to them.
type Asks struct {
	lock  sync.Mutex
	id    uint32
	count int
	table []ask
}

var lastAsks atomic.Uint32

func NewAsks() *Asks { return &Asks{id: lastAsks.Add(1)} }

func placeOf(table []ask, k ask) int {
	at := int(uint32(k)*askSpread) & (len(table) - 1)
	for table[at] != 0 && table[at] != k {
		at = (at + 1) & (len(table) - 1)
	}
	return at
}

func (a *Asks) add(k ask) {
	k = max(k, 1)
	a.lock.Lock()
	defer a.lock.Unlock()
	if a.count*fullShare >= len(a.table)*(fullShare-1) {
		grown := make([]ask, max(fewestAsks, 2*len(a.table)))
		for _, held := range a.table {
			if held != 0 {
				grown[placeOf(grown, held)] = held
			}
		}
		a.table = grown
	}
	if at := placeOf(a.table, k); a.table[at] == 0 {
		a.table[at] = k
		a.count++
	}
}

func (a *Asks) has(k ask) bool {
	return len(a.table) > 0 && a.table[placeOf(a.table, max(k, 1))] != 0
}

// Forget empties the asks before the file is analysed again.
func (a *Asks) Forget() {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.id, a.count, a.table = lastAsks.Add(1), 0, nil
}

// asker notes what a view is asked for. Noted holds what it noted of late, by keys that are
// those of one file. Classes are those it gave of late, for a view that one goroutine asks.
type asker struct {
	keeps   *Asks
	noted   *[recentAsks]atomic.Uint64
	classes *classesByPlace
}

// classesByPlace holds classes by the name that they declare, each where the name that was
// asked for lay.
type classesByPlace [recentClasses]namedClass

type namedClass struct {
	name string
	*class
}

func (c *classesByPlace) of(name string) *namedClass {
	at := uint64(uintptr(unsafe.Pointer(unsafe.StringData(name)))) * nameHashFactor //nolint:gosec // the address only chooses a place
	return &c[at>>(keyBits-recentClassBits)]
}

func (a *asker) note(k ask) {
	if a.keeps != nil {
		a.keep(k)
	}
}

// noteName notes what the question asks about a name.
func (a *asker) noteName(q question, name string) {
	if a.keeps != nil {
		a.keep(q.about(lexer.TrimLeadingSeparator(name)))
	}
}

// noteAll notes what was asked before for what is given now.
func (a *asker) noteAll(asks *Asks) {
	if a.keeps == nil {
		return
	}
	for _, k := range asks.table {
		if k != 0 {
			a.keep(k)
		}
	}
}

// noteMember notes a member of a class by what hashMember gives.
func (a *asker) noteMember(class ask, hash uint32) {
	if a.keeps != nil {
		a.keep(class.memberHashed(hash))
	}
}

func (a *asker) keep(k ask) {
	key := (uint64(a.keeps.id)<<askBits | uint64(k)) * nameHashFactor
	if held := &a.noted[key>>(keyBits-recentBits)]; held.Load() != key {
		held.Store(key)
		a.keeps.add(k)
	}
}

func (a *asker) keepIn(asks *Asks) {
	if a.keeps = asks; asks != nil && a.noted == nil {
		a.noted = new([recentAsks]atomic.Uint64)
	}
}

// View gives another view of the codebase, for which several goroutines may ask as long as
// nobody tells it to Keep other asks. Without asks it notes nothing.
func (c *Codebase) View(asks *Asks) *Codebase {
	view := c.d.view()
	view.keepIn(asks)
	return view
}

// Keep has the view note from now on in the asks what it is asked for.
func (c *Codebase) Keep(asks *Asks) {
	if c.classes == nil {
		c.classes = new(classesByPlace)
	}
	c.keepIn(asks)
}

// Kept gives where the view notes what it is asked for.
func (c *Codebase) Kept() *Asks { return c.keeps }

// MemberReader is told of each class or trait of which it goes through what that declares, and
// how much that is.
type MemberReader interface {
	ReadsMembers(of ClassLike, members int)
}

// Reader is told what it reads of a file.
type Reader interface {
	BodyReader
	MemberReader
}

// Unnoted is the Reader of code that keeps nothing of what it reads, or only of what PHP itself
// declares.
type Unnoted struct{}

func (Unnoted) ReadsBodies(*File)           {}
func (Unnoted) ReadsMembers(ClassLike, int) {}

func (c *Codebase) ReadsMembers(of ClassLike, _ int) {
	c.note(ofMembers.of(ofClass.about(of.Name())))
}

// DeclaredMethod gives the method of a name that the class or trait itself declares.
func (c ClassLike) DeclaredMethod(by MemberReader, name string) (Member, bool) {
	by.ReadsMembers(c, int(c.r().members.count))
	return c.declaredMethod(name)
}

// Members gives what the class or trait declares to who then rests on all of that.
func (c ClassLike) Members(by MemberReader) iter.Seq[Member] {
	return func(yield func(Member) bool) {
		own := c.r().members
		by.ReadsMembers(c, int(own.count))
		for i := range own.count {
			if !yield(Member{c.f, own.first + i, classMembers}) {
				return
			}
		}
	}
}
