# memory-go

Typed manual memory management for Go without cgo: values and containers that
live outside the Go heap, so the garbage collector never scans or frees them.

Memory comes straight from the OS (`mmap`, `VirtualAlloc`) through an allocator
written for this module: size-classed spans for small values, a mapping each for
large ones. `CGO_ENABLED=0` builds work. The API follows
[mm-go](https://github.com/joetifa2003/mm-go), which does the same on top of C
`calloc` through cgo, but misuse panics instead of corrupting memory.

Where off-heap memory cannot reach, the module bridges to the Go heap: funcs,
interfaces and closures named from off-heap structures by pointer-free handles,
pinned Go pointers, off-heap memory freed by the GC, and chunked pools for types
that must stay on the Go heap. Regions can be backed by files and frozen
read-only, and a guard-page allocator catches every use after free in tests.

```sh
go get github.com/stubbedev/memory-go
```

## Usage

```go
var a memory.Local
defer a.Close()

type node struct {
	Key         int
	Name        memory.String
	Left, Right memory.Ptr[node]
}

n, err := memory.New[node](&a)
if err != nil {
	return err
}
n.Value().Key = 42

xs, err := vector.New[int](&a, 0)
if err != nil {
	return err
}
if err := xs.Push(42); err != nil {
	return err
}
```

## Why

A large pointer-rich structure costs the GC on every cycle, because it must
trace every pointer. Off-heap it costs nothing. Full `runtime.GC()` with a
balanced binary tree of 2²⁰ − 1 nodes alive (`just bench`, linux/amd64, 8 threads):

| Tree | GC cycle |
| --- | --- |
| `*goNode` on the Go heap | 3.64 ms |
| `memory.Ptr[offNode]` off-heap | 0.13 ms |

Allocation speed depends on which tool you use. General-purpose `New` and `Free`
cost more than Go's `new`. The typed `pool` and `typedarena` skip the allocator:
once a chunk has room, getting a value is a free-list pop or a bump of an index.
Per allocation (`just bench`, linux/amd64, 12 threads; this machine is noisy, so
read these as rough):

| Operation | Checked | `memory_unchecked` | Go |
| --- | --- | --- | --- |
| `pool` `Get` + `Put` | 7 ns | 5 ns | 15 ns (`new`) |
| `typedarena` `Alloc`, `Reset` every 1024 | 8 ns | 5 ns | 15 ns (`new`) |
| `Arena` `New`, `Reset` every 1024 | 26 ns | 17 ns | 15 ns (`new`) |
| `New` + `Free` | 57 ns | 29 ns | 15 ns (`new`) |
| `hashmap` get, `Int` hasher, 16K entries | 12 ns | 12 ns | |
| `hashmap` set + get | 164 ns | 77 ns | 80 ns (`map`) |
| `hashmap` set + get, `Int` hasher, presized | 79 ns | 70 ns | |

Go's numbers leave out the GC work its allocations cause later; the off-heap ones
have none.

Memory (`u64`-to-`u64`, or a 24-byte node):

| | memory-go | Go |
| --- | --- | --- |
| `hashmap` entry | 34 B at 8M entries, 19–39 B in general | 47 B |
| `New` of a 24-byte node | 24 B | 24 B plus GC headroom |
| `pool` of a 24-byte node | 32 B, 24 B unchecked | |
| Node with two 4-byte `Index` links | 16 B | |
| Vector pushed to 1 GiB | 1.05 GB peak RSS | 3.6 GB (`append`) |

## Handles

Off-heap memory may not hold Go pointers, since the GC cannot see them there.
Every allocation checks its type and returns `ErrHoldsPointers` naming the
offending field (`memory: main.user: .Name is string: type holds Go
pointers`). These handles point only into off-heap memory and may be stored
there:

| Handle | Owns | Created by | Released by |
| --- | --- | --- | --- |
| `Ptr[T]` | one `T` | `New` | `Free` |
| `Slice[T]` | `n` consecutive `T`s | `MakeSlice`, `ResizeSlice` | `FreeSlice` |
| `String` | UTF-8 bytes | `NewString`, `AppendString` | `FreeString` |
| `Ref[T]` | nothing | `Ptr.Ref`, `Slice.Ref`, `typedarena` | its owner |
| `View[T]` | nothing | `Slice.View`, `Region.View` | its owner |
| `ConstRef[T]` | nothing, read-only | `Ptr.Const`, `Ref.Const` | its owner |
| `ConstView[T]` | nothing, read-only | `Slice.Const`, `View.Const`, `String.Const`, `Region.Const`, `Vector.Const` | its owner |
| `Index[T]` | nothing, in 4 bytes | `Region.Grow`, `Region.IndexAt` | its `Region` |
| `pool.Item[T]` | one `T` | `Pool.Get` | `Pool.Put` |
| `Pinned[T]` | a pin of a Go `*T` | `Pin` | `Unpin`, `Pins.UnpinAll` |
| `heapref.Ref[T]` | a slot holding a Go `T` | `Table.Put` | `Table.Delete` |
| `heapref.WeakRef[T]` | a slot holding a weak `*T` | `Weak.Put` | `Weak.Delete` |
| `heapref.FuncID[F]` | nothing, in 4 bytes | `Funcs.Register` | never |
| `union.Value` | one registered value, inline up to 16 bytes | `union.Store` | `union.Free` |

`Ptr.Value`, `Slice.Elems` and `String.String` hand out ordinary Go pointers,
slices and strings for access. Those stay valid until the handle is freed or
resized and must not outlive it.

### Read-only handles

`ConstRef` and `ConstView` give code read access without write access: `Load`,
`At`, `All`, `Values` and `CopyTo` return copies, and nothing returns a pointer or
slice to write through. Like `Ref` and `View` they own nothing, are not checked
for liveness, and may be stored off-heap. `ConstString` reads a `ConstView[byte]`
as a string without copying.

### Pinned Go objects

A `Pinned[T]` is the exception: a real Go pointer, allowed off-heap the way cgo
allows C memory to hold pointers to pinned Go objects. `Pin(&pins, p)` pins `*p`
in a `memory.Pins`, which keeps it alive and unmoved from the Go heap, so `Pins`
must itself stay reachable until everything in it is unpinned; dropping it with
live pins makes the runtime panic about a leaking pinned pointer. `Unpin(&pins,
&h)` clears the handle before releasing the pin, because the collector inspects
the old value of a handle as it is overwritten and the object may be gone once
unpinned; clear any other copies first. Only pointers can be pinned, so keep a
func off-heap as a pinned `*func()`.

### Owned handles

`Own(a, h)` hands a `Ptr`, `Slice` or `String` from a `Shared` to a small owner
on the Go heap that frees it once the owner is unreachable, or right away on
`Close`, which also cancels the collection-time free. That free runs on a
goroutine of the runtime's, so only a `Shared` can own handles; the type of
`Own` enforces it. Keep the owner alive while using its `Handle`. An owner
collected after its `Shared` was closed leaves the memory alone, since `Close`
already released it.

## Borrowed memory

These read memory that something else owns, without copying it and without
`unsafe` in the calling code. None of them allocates, and none of them checks that
the owner still holds the memory:

| Function | Returns | Valid until |
| --- | --- | --- |
| `BorrowString(b)` | `b` as a string | `b` is next written, freed or unmapped |
| `BorrowBytes(elems)` | the memory of a `[]T` as bytes, readable and writable | `elems` is freed |
| `BorrowValueBytes(&v)` | the memory of one value as bytes | `v` is freed |
| `BorrowSlice[T](b)` | `b` as a `[]T`; panics if it does not fit | `b` is freed or unmapped |
| `BorrowRange[T](b, off, n)` | `n` `T`s at an offset into `b`; an error if they do not fit | `b` is freed or unmapped |
| `BorrowStringBytes(s)` | the bytes of a string, which must never be written | `s` is no longer held |
| `ConstFile.Bytes`, `ConstMapping.Bytes` | the bytes of a mapped file, read-only | `Close` |
| `Mapping.Bytes` | the bytes of a mapped file, readable and writable | `Close` or `Resize` |
| `Secret.Bytes` | memory for a key or a password | `Close` |

A substring of a borrowed string, or a subslice of borrowed bytes, is borrowed too.
Clone what has to live longer. In particular, look a borrowed string up in a map,
but never insert it as a key:

```go
path = append(append(path[:0], dir...), name...)
if _, ok := seen[memory.BorrowString(path)]; !ok {
	seen[string(path)] = struct{}{}
}
```

A buffer on the Go heap that is never written again gives an ordinary string, which
keeps the buffer alive.

`BorrowBytes` checks that `T` is plain data and panics otherwise, which takes about
3 ns per call. Copying 64 `uint16`s through it takes about 8 ns here, against 73 ns
for a loop over `encoding/binary`. The bytes are in the byte order of the machine.

`BorrowSlice` goes the other way, for loops that write whole pixels or samples into a
byte buffer. The layout is checked once and the loop then has ordinary bounds checks:

```go
pixels := memory.BorrowSlice[uint32](img.Pix)
for i := range pixels {
	pixels[i] = 0xff000000 | uint32(bgr[3*i])<<16 | uint32(bgr[3*i+1])<<8 | uint32(bgr[3*i+2])
}
```

It panics if `T` holds Go pointers, the length is not a whole number of `T`s, or the
bytes are not aligned for `T`. `BorrowRange` makes the same checks and the bounds
check, and returns an error, for offsets and counts read from a file or received from
another process. A mapping made at a page-aligned offset is aligned for any `T`. A
`[]byte` from `make` may not be, when it is small or stays on the stack: if the buffer
is yours, make a `[]T` and use `BorrowBytes` for the byte view instead.

`OffsetWithin(outer, inner)` tells whether `inner` is part of `outer`, by address, and
where.

`IdentityOf(s)` returns a `StringIdentity`: where the bytes of `s` are and how many
there are. It is comparable and hashes in constant time, so it keys a cache of
long strings that are passed around unchanged, or tells a test whether a string was
copied. Equal identities are the same bytes; equal texts in two places have
different ones. Holding one keeps an ordinary string alive, so its address is not
reused; the identity of a borrowed string means nothing once its memory changes.
`reflect.DeepEqual`, and with it `require.Equal`, agrees with `==` for identities and
for every handle.

`Settable(v)` returns a `reflect.Value` that can be set and read with `Interface`
although it was reached through an unexported struct field.

### Mapped files

A `ConstFile` is an existing file mapped read-only and shared. An empty file is
valid and has no bytes, and `OpenConstFilePrefix` returns an error wrapping
`io.ErrUnexpectedEOF` if the file is too short.

```go
c, err := memory.OpenConstFile("commands.snapshot")
if err != nil {
	return err
}
defer c.Close()
snapshot, err := decode(c.Bytes()) // may point into c, so must not outlive it
```

- Writing to the bytes faults. Reading them after `Close` faults, or reads what was
  mapped there since; calling a method of a closed `ConstFile` panics.
- On Unix the file can shrink while it is mapped, and reading a page that lies wholly
  past its new end faults. The process then dies unless the goroutine set
  `debug.SetPanicOnFault`. Map files that are replaced by renaming, or that no writer
  cuts below the mapped length. Windows refuses to shrink a mapped file.
- The bytes follow what other processes write, so they can change between two reads
  and be seen half written. `LoadUint32(off)` loads an aligned word atomically and in
  program order, which is what counters and headers written twice need. Several
  loads are not a snapshot.
- The file stays open until `Close`. On Unix, closing any descriptor of a file drops
  all POSIX record locks the process holds on it, so mapping a file of an open
  database and closing the descriptor right away would silently unlock the
  database. Close the `ConstFile` after the database.

### Mapped descriptors

These map `n` bytes at any offset of a file that is already open, given its
descriptor: shared memory received from another process, a camera or graphics buffer,
or a part of a file.

| Function | Access | Writes |
| --- | --- | --- |
| `NewConstMapping(fd, off, n)` | read-only, shared | fault |
| `NewMapping(fd, off, n)` | shared | reach the file and everyone who maps it |
| `NewPrivateMapping(fd, off, n)` | copy on write | stay in this mapping |

```go
m, err := memory.NewMapping(f.Fd(), 0, stride*height)
if err != nil {
	return err
}
defer m.Close()
pixels := memory.BorrowSlice[uint32](m.Bytes())
```

- The descriptor is used during the call only. It stays yours, and the mapping
  outlives it. Closing it drops POSIX record locks as described above.
- The bytes are never read, so a file offset shared with another process does not move.
- Map a memory file that another process may have sealed against writing with
  `NewPrivateMapping`: Linux before 6.7 refuses to map one shared, even read-only.
- The other side can change shared bytes at any time, and on Unix cut the file so that
  reading them faults. Copy what you validate before using it, and read the memory of
  a process you do not trust under `debug.SetPanicOnFault`.
- `Mapping.Populate(off, n)` takes the page faults of a range in one batch, and may run
  on another goroutine than the one using the mapping. On Linux `Mapping.Resize(n)`
  follows a file that grew or shrank and keeps the resident pages.

### Secrets

`NewSecret(n)` returns memory for a key or a password on pages of its own. The garbage
collector never copies it, Linux leaves it out of core dumps, and `Close` erases it
before giving it back. `Lock` also keeps it out of swap. That fails past
`RLIMIT_MEMLOCK`, and the `Secret` stays usable, so the program decides whether to go
on:

```go
key, err := memory.NewSecret(32)
if err != nil {
	return err
}
defer key.Close()
if err := key.Lock(); err != nil {
	log.Printf("the key may reach swap: %v", err)
}
derive(key.Bytes(), password)
```

## Go values

Off-heap memory cannot hold a func, interface, map or closure, but it can name
one. `heapref.Table[T]` keeps values of any type in a Go slice the collector
scans and hands out a `Ref[T]` of two 4-byte words, slot and generation, which
passes the pointer check and may sit in a `Ptr`, `vector` or `hashmap`. A value
stays alive while its slot does; `Delete` clears the slot so the collector can
reclaim the value, and the slot is reused under a new generation.

```go
var handlers heapref.Table[func(int)]
r, err := handlers.Put(func(n int) { fmt.Println(n) })
t, err := memory.New[timer](&a) // timer has a field OnFire heapref.Ref[func(int)]
t.Value().OnFire = r
handlers.Get(t.Value().OnFire)(42)
```

`heapref.Weak[T]` holds `weak.Pointer`s instead, so an off-heap cache can name Go
objects without keeping them alive: `Get` returns nil once the target is gone, and
the slot stays in use until `Delete`. `heapref.Funcs[F]` registers functions for
good and names each by a 4-byte `FuncID`. It does not deduplicate, since func
values are not comparable and closures share their code; register each function
once. With the guards compiled in, using a deleted `Ref` or one from another table
panics. None of these is safe for concurrent use.

## Interfaces off-heap

An interface holds Go pointers, so it cannot be stored off-heap. `union` stands
in for one when the concrete types are plain data: a `union.Registry` assigns
each registered type a 4-byte ID, and a `union.Value` holds the ID and the bytes
of the value, inline up to 16 bytes and in an allocation beyond that. A `Value`
holds no Go pointers itself, so vectors, hashmaps and `memory.New` take it.

```go
var r union.Registry
if _, err := union.Register[circle](&r); err != nil { // rejects pointer types
	return err
}
v, err := union.Store(a, &r, circle{R: 1}) // or StoreInterface(a, &r, shape)
if err != nil {
	return err
}
defer union.Free(a, v)
c, ok := union.Load[circle](&r, v)      // false for any other type
s := union.Interface(&r, v).(shape)      // rebuilt without reflection
```

Registered types may hold memory handles such as `memory.String`; the `Value`
copies the handle, not what it owns. `memory.CheckType` applies the same
pointer check to any type.

## Read-only containers

`hashmap.Const`, `hashmap.ConstStrings`, `btree.Const` and `intern.Const` are the
read-only sides of the containers: lookups, `Len` and iteration. A function that
only reads takes one, so it can be handed a `Map`, an `Inline` or a frozen map and
cannot change the entries through it short of a type assertion. `Vector.Const`
and `Inline.Const` return a `memory.ConstView`.

## Frozen containers

A lookup table built once and read many times, such as a dictionary, a routing
table or an index shipped with a binary, does not need to be a mutable hash table
rebuilt at every start. `hashmap.Freeze` and `hashmap.FreezeStrings` build an
immutable map into a `memory.Image`: a hash index of 4 bytes per entry and the
entries, each key stored next to its value, so a lookup reads two places in the
file. `WriteFile` saves it atomically, and
`OpenFrozen` and `OpenFrozenStrings` map the file read-only, so it loads in the
time it takes to map a file, costs the Go heap nothing, and is shared through the
page cache by every process that maps it.

```go
f, err := hashmap.Freeze(a, m.All()) // or maps.All(goMap), or any iter.Seq2
err = f.WriteFile("table.img")
err = f.Close()

g, err := hashmap.OpenFrozen[uint64, uint32]("table.img")
v, ok := g.Get(42)
```

The index hashes key bytes with a function that is the same in every process and
on every platform, so keys must be compared by their bytes: integers, booleans,
and arrays and structs of them without padding. Floats and padded structs return
`ErrKeyLayout`; a key given twice `ErrDuplicateKey`. Values must be plain data. A
bucket holds at most 32 keys, and the layout depends only on the entries, so the
same entries always write the same file. A file is tied to the byte order and to
the layout of its key and value types, which `OpenFrozen` checks. A lookup of
a `uint64` key takes about 24 ns here in a table of 2¹⁶ entries, which stays in
cache, and about 80 ns in one of 2²² entries, where both reads miss it.

`btree.Freeze` does the same for an ordered map: the entries, in any order, sorted
by the given comparison into a keys and a values section, searched by bisection.
`btree.OpenFrozen` takes the same comparison. It supports `Get`, `Min`, `Max` and
the ordered iterators of `Tree`, and keys need only be plain data.

`intern.Freeze` turns a `Table` into an `intern.Frozen` that keeps every
`Symbol` the table assigned, so Symbols stored in files or sent to other
processes resolve through `OpenFrozen` without loading the strings. Its slots
keep each Symbol next to the place of its text, so a lookup reads the index, one
slot and the text: about 380 ns in a table of 2²² strings where all three miss
the cache.

`intern.Open(a, path, maxBytes)` is a `Table` that keeps interning but persists:
each new string is appended to a file-backed region as it is interned, `Text`
reads it from the mapping, and a reopened file gives back the same Symbols. Only
the hash index is rebuilt on open, from the allocator. A string cut short by a
crash is dropped on the next open, and `Sync` makes the strings durable.

## Containers inside off-heap values

A `vector.Vector` or `hashmap.Map` holds its allocator and Go slices or closures,
so it lives on the Go heap and cannot be a field of an off-heap value.
`vector.Inline`, `hashmap.Inline`, `hashmap.InlineStrings`, `btree.Inline` and
`pool.Inline` hold only handles and plain data, so they can: as fields of a value
from `memory.New`, elements of a vector, or values of another map, which makes a
whole `map[K][]V`, `map[K]map[string]V` or map of ordered maps off-heap. Calls
that allocate or free take the allocator, which must be the same on every call.
The zero value is empty, holds no memory, and is ready for use, so a zeroed
allocation needs no setup. An inline container is a handle: copying it copies
the reference, not the entries.

```go
type node struct {
	ID    uint32
	Edges hashmap.Inline[uint32, float32]
}
n, err := memory.New[node](a)
err = n.Value().Edges.Set(a, 7, 0.5)
w, ok := n.Value().Edges.Get(7)
err = n.Value().Edges.Free(a)
```

A `btree.Tree` is sorted by a function, which an off-heap value cannot hold, so
`btree.Inline` takes its order as a type: `btree.Ordered[K]` for `cmp.Compare`,
or any type whose zero value has a `Compare(a, b K) int` method. The indirect call
makes it about 5% slower than a `Tree`. The zero `pool.Inline` is not usable;
`pool.MakeInline(chunkSize)` returns one that allocates nothing until its first
`Get`.

```go
type series struct {
	Points btree.Inline[int64, float64, btree.Ordered[int64]]
}
```

## Pointer-holding types

Types with strings, slices, maps, funcs or interfaces cannot live off-heap.
`heapslab` gives them the same chunked `Pool` (`Get`, `Put`, `Len`, `Reset`,
`Free`) and `Arena` (`Alloc`, `AllocSlice`, `Reset`, `Free`), but over ordinary
`[]T` chunks on the Go heap. The GC still scans every pointer, so this does not
remove its work the way off-heap memory does. What it buys: one GC object per
chunk instead of one per value, neighbours in the same cache lines, allocation
that is a pop or a bump, and bulk reuse. `Put` and `Reset` zero what they take
back, so whatever those values referenced is collectable at once. Use it for
many short-lived or batch-scoped values of one pointer-holding type: parse trees,
per-request graphs, connection state. For a few long-lived values, plain `new`
is simpler.

A pointer into a chunk keeps the whole chunk alive, so nothing dangles: the one
hazard is using a value after `Put` or `Reset`, which then aliases whatever the
slot holds next. Checked builds catch that for `Pool` items, like `pool` does, at
8 bytes per value; an `Arena` checks nothing. A pool keeps its free list in a slice
of pointers to the values put back.

A 40-byte node holding a string and two pointers (`go test -bench . ./heapslab`,
linux/amd64, 12 threads on a loaded machine, so read these as ratios):

| Operation | Checked | `memory_unchecked` | Go `new` |
| --- | --- | --- | --- |
| `Pool` `Get` + `Put` | 8–15 ns | 7 ns | 31–50 ns |
| `Arena` `Alloc`, `Reset` every 1024 | 3–5 ns | 3 ns | 31–50 ns |
| Build a 2²⁰ − 1 node tree, per node, GC included | 11 ns (`Arena`) | | 39 ns |
| Full `runtime.GC()` with that tree alive | 2.8 ms (`Arena`), 3.4 ms (`Pool`) | | 7.3 ms |

The same tree off-heap costs the GC 0.13 ms (see [Why](#why)), so prefer
`memory.Ptr` handles where the type allows it.

## Reservation

An allocation of up to 8 KiB takes a slot from a size class, four to a doubling,
so rounding wastes at most a quarter. Slots of a power-of-two size are aligned to
it, up to 4 KiB. `MakeSliceAligned` asks for an alignment, and `NewUninit`,
`MakeSliceUninit`, `MakeSliceAlignedUninit` and `Pool.GetUninit` skip zeroing a value
about to be overwritten, except that a new value of a type holding handles is always
zeroed: the collector inspects the old contents of a handle as it is overwritten. `NewFrom` and `SliceFrom` allocate and copy in one call.

Anything larger gets its own mapping rounded up to whole OS pages, starting on a
page: a 1024×1024 RGBA buffer (4 MiB) reserves 4 MiB plus at most one page. The
allocator's table of these mappings is itself off-heap, mapped from the OS, so
they cost the collector nothing however many there are: a full `runtime.GC()`
with 200,000 live 16 KiB allocations took 2.5 ms while the table was a Go map and
takes 0.11 ms now.
`Stats.Bytes` reports these reservations. On Linux, growing one remaps it instead
of copying, so no moment holds both copies, and shrinking unmaps the tail in place
on every Unix.

Freed large mappings are kept for reuse by an allocation of the same page count,
up to the allocator's peak of live large bytes plus 4 MiB; beyond that the oldest
are unmapped. Retired mappings stay committed only within a budget: the largest of
4 MiB, an eighth of live large bytes, and the newest mapping if it is at most 32
MiB, so a frame buffer stays warm while the old doublings of a growing vector do not
stay resident. The rest are decommitted except for their last page, which keeps
the freed trailer readable, and read as zero without being touched when reused.
`Trim` returns every retained mapping and empty span. `Stats` covers what is
allocated; `Footprint` covers what is held from the OS, which is what `Trim` and
memory limits care about.

### Huge pages

`UseHugePages` aligns later allocations of at least 2 MiB to 2 MiB and asks Linux
for huge pages, including where THP is set to `madvise`. Pointer chasing over 1 GiB
took 105 ns per step on 4 KiB pages and about 75 ns on huge pages here. It is
opt-in because such memory can become resident in 2 MiB steps, first touch can take
much longer when physical memory is fragmented, and growing an allocation copies
instead of remapping. `Region.UseHugePages` does the same for a region.

### Regions

`Region[T]` reserves address space for up to 2³²−2 elements and uses memory only
for those it holds, so it grows without ever moving and pointers into it stay valid.
An `Index[T]` names an element in four bytes and stays meaningful wherever the
region is mapped. `vector.NewStable` gives a vector the same property. Regions are
checked for bounds only.

#### Files

`OpenRegion[T](path, maxLen)` and `NewRegionFile[T](f, maxLen)` back a region
with a file mapped shared, so a structure linked by `Index` persists across runs
and can be shared between processes. The file starts with a 64-byte header
recording the element size, alignment, a fingerprint of the field layout, the
byte order and the length; reopening with a different `T` returns
`ErrRegionMismatch` naming the difference, and a file that is not a region
`ErrNotRegionFile`. Address space for `maxLen` elements is reserved up front, so
elements never move; the file grows in 1 MiB steps on `Grow` and shrinks on
`Truncate`. On Windows the file is extended to the full reservation while mapped
(sparse where the file system allows) and cut back on `Close`. `Sync` flushes
the elements and length to stable storage (`msync` and `fsync`, or
`FlushViewOfFile` and `FlushFileBuffers`). On Linux, `NewSharedRegion` backs a
region with a memfd; hand `r.File()` to a child in `exec.Cmd.ExtraFiles` and open
it there with `NewRegionFile`.

`OpenConstRegion[T](path)` and `NewConstRegionFile[T](f)` map a region file
read-only, from a file opened read-only, so any number of readers share the
page cache. A `ConstRegion` has no `Grow`, `Truncate` or element pointers:
`At`, `Ref` and `Elems` hand out copies and read-only handles, and the mapping
itself is read-only. It sees the elements the file held when it was opened, and
reading an element that a writer truncated away since faults.

`OpenConstFile(path)` maps an existing file of any format, and
`OpenConstFilePrefix(path, n)` its first `n` bytes; see
[Borrowed memory](#borrowed-memory). `NewMapping` and its siblings map a range of a file
that is already open.

What is guaranteed:

- Writes reach the file's page cache at once: other processes mapping it see
  them, and they survive a crash or kill of the writing process without `Sync`.
- The length is raised only after the file has grown and lowered only after the
  dropped elements were cleared, so after a process crash the file always opens,
  and elements past the length read as zero. An interrupted `Truncate` can leave
  dropped elements zeroed but still counted.
- After an operating system crash or power loss, only what the last completed
  `Sync` covered is guaranteed. Pages written since may be lost in any
  combination, including the length disagreeing with the elements. No write is
  atomic beyond what the hardware gives an aligned word. On macOS, `fsync` does
  not flush the drive's cache.
- Files are tied to the byte order and the layout of `T`, not to an address.
- One process at a time may `Grow` or `Truncate`; others see the length the file
  had when they opened it.

#### Images

An `Image` is an immutable set of typed sections of plain data, the format the
frozen containers are stored in. `NewImageBuilder` and `MakeSection` fill
sections from an allocator, `Build` seals them, `WriteFile` writes them to a
temporary file, syncs it and renames it into place, and `OpenImage` maps the
file back read-only. `Section[T]` returns a section as a `ConstView[T]` straight
from the mapping, with no decoding and no Go heap.

A section made with `MakeSection` stays in memory until the image is closed. To
write large data that is already elsewhere, add it with `StreamSection`, which
takes the size and a function that writes the bytes while `WriteFile` runs, so
that the size of the section adds nothing to peak memory:

```go
err := b.StreamSection(size, func(w io.Writer) error {
	for _, part := range parts {
		if _, err := io.WriteString(w, part); err != nil {
			return err
		}
	}
	return nil
})
```

The file is the same as one written from a `MakeSection[byte]`, but only the
file holds the bytes: `Section` returns `ErrSectionStreamed` on the image itself.
If the function fails, or writes more or fewer bytes than announced
(`ErrSectionSize`), `WriteFile` leaves an existing file at the path untouched.

The file records a kind, checked on open, and the size, alignment and field
layout of each section's type, checked by `Section`. Sections may not hold
memory handles, whose addresses mean nothing in a file. The structure of a file
is validated on open; the contents of its sections are trusted.

#### Protection

`Region.Freeze` makes a region read-only with `mprotect` or `VirtualProtect`, so
a stray write faults instead of corrupting it; `Grow`, `Truncate` and `Populate`
return `ErrFrozen` until `Thaw`. `FreezeSlice` and `ThawSlice` do the same for a
`Slice` over 8 KiB, which owns whole pages; smaller ones return
`ErrSharesPages`. Resizing a frozen `Slice` returns `ErrFrozen`, and freeing it
thaws it first, so the allocator never writes to a frozen page. `Populate` must
not be called on a frozen `Slice`.

### Prefaulting

`Populate`, `Region.Populate` and `Mapping.Populate` make memory resident in one batch, so a
latency-sensitive section takes no page faults on it. Contents do not change.

### The runtime

The Go runtime cannot see off-heap memory, so `GOMEMLIMIT` alone lets a process
overshoot. `SyncMemoryLimit` sets the runtime's limit to a total minus what your
allocators hold committed; call it periodically. `SetProfile` records the call
stack of every live allocation in a `pprof` profile, for finding leaks.

For the final binary, profile-guided optimisation (`default.pgo`, see `go help
build`) inlines this module's hot paths past the normal budget, including the
liveness checks on handles.

## Panics instead of corruption

Every small allocation has an entry in a side table of its span, recording its
size and whether it is live, and every span records its allocator; a large
allocation has a 16-byte trailer. Neither sits between values, so checked builds
use the same slots as unchecked ones. These panic at the point of the mistake:

- freeing twice, or freeing, resizing or reading a handle that was already
  resized, even when the resize kept the same address
- freeing or resizing through a different allocator than the one that allocated
- reading a freed `Ptr`, `Slice` or `String` through the handle
- putting a `pool.Item` or `heapslab.Item` back twice or into another pool, or
  reading it after `Put`
- using one `Local` from several goroutines at once
- out-of-range indices in every container

Handing a `Mark` to `Release` after a `Reset` or `Free`, or from another arena,
panics too.

Not caught by `Local`, `Shared` and `Arena`: a stale handle whose memory was freed
and has since been handed out again, `Ref`s, `View`s and `Index`es, Go pointers
or slices obtained from a handle and kept after it was freed, and
[borrowed memory](#borrowed-memory) kept after its owner released or changed it. Run the tests on
`memory.Guarded` (see [Finding use after free](#finding-use-after-free)) to catch
all of these except `Index`es, which belong to a `Region`. An `Arena` panics on a
handle past its mark but not on one whose space was handed out again, and does not
detect a double free.
`Release` frees everything allocated or resized since the `Mark`, so a container
from before the `Mark` that grew after it is gone too, and a `Vector` caches its
elements without rechecking them, so using one after that goes uncaught.
Reading through an old handle faults instead of panicking once its pages are
unmapped: after `Close` or `Trim`, once a freed large mapping leaves the retention
budget, after a large resize that remapped or shrank it, or on Windows once a span
has been decommitted. Freeing or resizing a large allocation is checked against the
allocator's own table of live mappings, so a stale or foreign large handle panics
even then, and in `memory_unchecked` builds too.

Allocation failures (out of memory, negative or overflowing sizes, pointer
types) come back as errors.

### Opting out

Build with `-tags memory_unchecked` to compile the guards out: no side table or
trailer, no liveness or owner checks and no concurrency guard. Misuse then corrupts memory
silently instead of panicking, so test without the tag first. The
pointer-type check and `Stats` remain. Only the final binary's build decides,
so a library depending on memory-go cannot turn the checks off for its users.
`memory.Checked` reports which build you are in. See [Why](#why) for what it
saves.

## Allocators

| Type | Use |
| --- | --- |
| `memory.Local` | One goroutine. Zero value is ready; must not be copied after use. |
| `memory.Shared` | Several goroutines. Each call works in a shard of its own, and memory freed on another shard returns to its owner without a lock. |
| `memory.Arena` | One goroutine. Mixed types bump-allocated from a parent's spans; `Mark`, `Release` and `Reset` free in bulk, and `WithArena` scopes one to a function. |
| `memory.Guarded` | Debugging, from several goroutines. Pages of its own and a guard page per allocation, freed addresses never reused; slow and wasteful, for tests. |

All satisfy `memory.Allocator`, which every function and container takes, so a
hashmap can live in an arena and vanish with it. `Stats` reports live allocations
and bytes, `Footprint` what is held from the OS, `Trim` returns retained empty pages
to the OS, and `Close` releases everything at once. An arena's `Footprint` and its
parent's add up to the true total, so pass both to `SyncMemoryLimit`.

## Packages

| Package | What it is |
| --- | --- |
| `memory` | Allocators, `Region` (anonymous or file-backed), the `Ptr`, `Ref`, `Slice`, `View`, `Index`, `String` and `Pinned` handles, `Owned`, `ConstFile`, `Mapping` and `ConstMapping` for existing files, `Secret`, and the `Borrow` functions, `OffsetWithin` and `IdentityOf` |
| `vector` | Growable slice: `Push`, `Pop`, `At`, `Ptr`, `Set`, `RemoveAt`, `DeleteFunc`, `Truncate`, `Reserve`, `Clip`, `All`, `Values`, `Const`, `From`, and `Append` for bulk copies; `NewStable` never moves; `Inline` to store inside off-heap values |
| `hashmap` | Swiss table: `Map` for comparable keys with an optional `Hasher` such as `Int`, `Strings` for text keys looked up without allocating, `Inline` and `InlineStrings` to store inside off-heap values; `Contains`, `Keys`, `Values`, `Clear`, `Clip`, a capacity hint, `Map.GetOrSet` and `Map.Upsert` that hash once, and `Map.GetMany` for batched lookups that overlap their cache misses; `Freeze` and `FreezeStrings` for immutable maps in an `Image` |
| `btree` | Ordered map with `Min`, `Max`, `All`, `Keys`, `Values`, `From`, `Range` and `Backward`; `Inline` to store inside off-heap values, `Freeze` for an immutable one in an `Image` |
| `intern` | One copy of each distinct string, named by a 4-byte `Symbol`; `Open` for a table whose strings and Symbols persist in a file, `Freeze` for an immutable one in an `Image` |
| `bufpool` | Recycled byte buffers of power-of-two sizes, aligned for direct I/O |
| `ring` | Bounded lock-free queue from one goroutine to one other |
| `linkedlist` | Doubly linked list in one pooled node vector linked by index; freed nodes are reused, `Clip` compacts |
| `minheap` | Binary heap ordered by a `less` func, with `DeleteFunc` and `Clip` |
| `typedarena` | Chunked bump allocator for one type, handing out `Ref`s; `Reset` reuses its warm chunks, `Free` releases them |
| `pool` | Free-list allocator for one type: `Get` and `Put` individual values without touching the allocator; `Inline` to store inside off-heap values |
| `heapref` | Go-heap values such as funcs, interfaces and maps named from off-heap memory by pointer-free handles: `Table`, `Weak` and `Funcs` |
| `union` | Tagged union: a `Value` holds one value of any registered pointer-free type, so interface-typed data can live off-heap |
| `heapslab` | `Pool` and `Arena` for one type that holds Go pointers, carved from Go-heap chunks; `Put` and `Reset` zero what they take back |
| `memtest` | `Local`, `Shared` and `Guarded` allocators that fail a test on a leak |

Containers are not safe for concurrent use, even on a `Shared` allocator.
`memory.String` is not comparable, because `==` could only compare addresses; use
`hashmap.Strings` to key by text. Adding or removing entries of a `hashmap`, `btree`
or `linkedlist` while ranging over `All`, `From`, `Range`, `Backward`, `Keys` or `Values` panics instead of reading freed or reused slots.

## Testing failure paths

Allocation failures are hard to provoke, so `memory.NewFaulty` wraps an allocator and
fails it on demand: `FailAllocsAfter(n)` for out-of-memory, `FailFreesAfter(n)` for
the operating system refusing memory back. This module's own containers are swept
this way, failing each allocation and free in turn.

## Finding use after free

`memory.Guarded` gives every allocation pages of its own, ending the value exactly
at an inaccessible guard page, and on free makes the pages inaccessible and never
hands their addresses out again. Any later use of freed memory faults at the point
of the mistake, whether through the handle, a `Ref`, a `View` or a Go pointer kept
from `Value` or `Elems`, and so does writing past the end. Reading a freed `Ptr`,
`Slice` or `String` through its handle panics with a message instead, resizing
always moves, and freeing twice, through the wrong allocator or with a stale handle
panics. Not guarded: the rest of the value's first page before it, and the padding
after it that a larger requested alignment needs.

`memtest.Guarded(t)` returns one that fails the test on a leak, so a suite written
against `memtest.Local` runs on it by swapping the constructor. Turn faults into
recoverable panics with `debug.SetPanicOnFault(true)` to assert on them.

Each allocation costs at least a page of memory, two of address space and, on
Linux, a mapping of the `vm.max_map_count` limit (65530 by default), so keep it
out of production. Freed address space stays reserved until `Close`;
`NewGuarded(quarantine)` caps it, returning the oldest fully freed blocks to the
operating system beyond that. Those still fault until the operating system maps
something else at their addresses, which can then hide a use after free.

## Recipes

| Recipe | What it does |
| --- | --- |
| `just check` | Every release gate in order: vet, lint, test, test-unchecked, test-32bit, race, build |
| `just vet` | Static analysis with `go vet` |
| `just lint` | `golangci-lint run` against the strict config in `.golangci.yml` |
| `just test` | `go test ./...` |
| `just test-unchecked` | `go test ./...` with the guards compiled out |
| `just test-32bit` | `go test ./...` as a 32-bit program |
| `just race` | Tests under the race detector (needs cgo; the library itself never does) |
| `just build` | Compile-check every package |
| `just fuzz [time]` | Fuzz each allocator and container against its model, 30s each by default |
| `just bench` | All benchmarks, including the GC comparison |
| `just fmt` | Format every Go source in place |

Every dev tool (Go toolchain pinned to the version go.mod declares, gopls,
golangci-lint, delve, just, git, gh) comes from the flake: `direnv allow`
on entry, or `nix develop` explicitly. `GOTOOLCHAIN=local` keeps the compiler
from downloading itself.

## Nix

- `nix build` builds and tests the module (`nix/package.nix`; the dev shell
  is `nix/shell.nix`, both imported by `flake.nix`; update `vendorHash`
  whenever go.sum changes)
- `nix fmt` formats the nix files with alejandra

## CI

`.github/workflows/test.yml` runs vet and tests on Linux and Windows,
with and without `memory_unchecked`,
the race detector on Linux, the tests as a 32-bit program, cross-builds for
arm64, 386, macOS, FreeBSD and Windows on arm64, golangci-lint, and a minute of fuzzing per
allocator and container.
`.github/workflows/security.yml` runs CodeQL (Go and GitHub Actions), Grype and
govulncheck, uploading findings to code scanning; dependency review gates pull
requests. Dependabot keeps the module and the workflows current.

## Linting

`.golangci.yml` starts from the standard linter set and layers on bodyclose,
copyloopvar, errorlint, gosec, intrange, misspell, modernize, nolintlint,
perfsprint, revive (default rules plus `exported`), unconvert, unparam,
usestdlibvars and whitespace, with gofumpt and gci as formatters. No issue
caps: every finding fails the build. gosec's unsafe audit (G103) is waived only
for the files that form the boundary between typed values and raw memory, listed in
`.golangci.yml`.
