package consumers

import (
	"bytes"
	"cmp"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/types"
)

type storedBody struct {
	path    string
	body    uint32
	round   uint8
	depth   uint8
	typ     types.ID
	asked   []uint32
	failure string
}

type storedReturns struct {
	packed  types.Packed
	words   []byte
	text    []byte
	members []memberRef
	bodies  []storedBody
}

func returnsFingerprint() []byte {
	var schema bytes.Buffer
	types.PackedSchema(&schema)
	return append(schema.Bytes(), returnsCodec().Fingerprint()...)
}

func (m memberRef) compare(other memberRef) int {
	return cmp.Or(cmp.Compare(m.class, other.class), cmp.Compare(m.method, other.method))
}

func (r *inferredReturns) stored() *storedReturns {
	read := r.all()
	slices.SortFunc(read, func(a, b placedType) int {
		return cmp.Or(cmp.Compare(a.path, b.path), a.body.compare(b.body), cmp.Compare(a.round, b.round))
	})
	arena, numbers := types.NewArena(), map[memberRef]uint32{}
	found := &storedReturns{bodies: make([]storedBody, len(read))}
	number := func(member memberRef) uint32 {
		known, ok := numbers[member]
		if !ok {
			known = uint32(len(found.members))
			numbers[member] = known
			found.members = append(found.members, member)
		}
		return known
	}
	for i, placed := range read {
		stored := storedBody{
			path: placed.path, body: number(placed.body), round: uint8(placed.round), depth: uint8(placed.read.depth),
			typ: arena.Import(placed.read.typ).ID(), failure: placed.read.failure,
		}
		for _, callee := range slices.SortedFunc(maps.Keys(placed.read.asked), memberRef.compare) {
			stored.asked = append(stored.asked, number(callee))
		}
		found.bodies[i] = stored
	}
	nodes, lists, text := arena.Sections()
	found.packed, found.words, found.text = arena.Packed(), slices.Concat(nodes, lists), text
	return found
}

func (t *storedReturns) into(r *inferredReturns) {
	arena := &types.Arena{}
	arena.Unpack(t.packed, t.words, t.text)
	for _, stored := range t.bodies {
		read := &inferredType{asked: make(map[memberRef]bool, len(stored.asked)), depth: int(stored.depth), failure: stored.failure}
		if stored.typ != 0 {
			read.typ = arena.Type(stored.typ)
		}
		for _, callee := range stored.asked {
			read.asked[t.members[callee]] = true
		}
		body := &inferredBody{path: stored.path}
		body.once.Do(func() { body.read.Store(read) })
		r.rounds[stored.round].read.Store(t.members[stored.body], body)
	}
}
