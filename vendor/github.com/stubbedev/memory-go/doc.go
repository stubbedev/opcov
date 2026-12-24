// Package memory allocates typed values outside the Go heap without cgo.
//
// Memory comes straight from the operating system: small allocations from
// size-classed spans, large ones from a mapping of their own, rounded up to whole
// pages. The garbage collector neither scans nor frees it, so every value placed there must be free of Go pointers: no
// pointers, slices, strings, maps, channels, functions or interfaces. Every
// allocation checks this and returns ErrHoldsPointers otherwise. The handle
// types of this package, Ptr, Ref, Slice, View, Index and String, and the
// read-only ConstRef and ConstView, refer only to memory
// the garbage collector does not manage and may be stored off-heap. So may
// Pinned, a Go pointer to an object a Pins keeps pinned on the Go heap, as cgo
// allows C memory to hold pointers to pinned Go objects. Owned frees a handle
// from a Shared once a small owner on the Go heap becomes unreachable.
//
// Local serves a single goroutine, Shared several without contending, and Arena
// frees whole groups of allocations at once. Region grows in place without moving,
// and OpenRegion backs one with a file so that it persists and can be shared
// between processes; OpenConstRegion maps one read-only, and OpenConstFile an
// existing file of any format. Region.Freeze and
// FreezeSlice make memory read-only, so that
// a stray write faults.
// Guarded is for tests: it gives every allocation pages of its own followed by a
// guard page and never reuses freed addresses, so use after free and overruns
// fault where they happen.
//
// NewMapping, NewConstMapping and NewPrivateMapping map a range of a file that is
// already open, such as memory shared by another process. Secret holds a key or a
// password outside the Go heap and erases it when closed.
//
// The functions whose names start with Borrow, and the Bytes methods of mappings,
// give access to memory that something else owns, without copying. What they
// return is valid only while the owner keeps the memory in place and, for strings,
// unchanged; this is not checked.
//
// Misuse panics instead of corrupting memory. Every allocation is tracked in a
// side table or trailer recording its allocator, its size and whether it is live, so a
// double free, a free or resize through the wrong allocator, and reading a
// freed Ptr, Slice or String, or one that has since been resized, through its
// handle all panic, as does using a Local from
// several goroutines at once. A handle to memory that has since been freed
// and handed out again cannot be told apart from its new owner, and Refs and
// Go pointers obtained from handles are not checked, except on Guarded.
//
// Building with the memory_unchecked tag compiles these checks out: no
// side table, no liveness or owner checks and no concurrency guard, roughly
// halving the cost of an allocation. Misuse then corrupts memory silently.
// The pointer-type check and Stats remain.
package memory
