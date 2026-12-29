package codex

import (
	"encoding/binary"
	"math"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// memberPlaces is an open-addressed table of the members of a class by name,
// each as its place plus one. Classes with few members have none.
type memberPlaces []uint16

// ancestorPlaces is such a table of the ancestors of a class.
type ancestorPlaces []uint16

const (
	scannedMembers   = 8
	scannedAncestors = 16
	placesPerName    = 2
	nameHashFactor   = 0x9e3779b97f4a7c15
	nameHashFold     = 32
	wordBytes        = 8
	byteBits         = 8
	anyCaseOfByte    = token.CharLowerA - token.CharUpperA
	anyCase          = anyCaseOfByte * (1<<(wordBytes*byteBits) - 1) / (1<<byteBits - 1)
)

// placeAncestor adds the last of the ancestors to the table, which is made anew where that one
// is too many for it.
func placeAncestor(places ancestorPlaces, ancestors []ancestor) ancestorPlaces {
	if len(ancestors) <= scannedAncestors {
		return nil
	}
	from := len(ancestors) - 1
	if len(places) < placesPerName*len(ancestors) {
		places, from = make(ancestorPlaces, max(2*len(places), 2*placesPerName*scannedAncestors)), 0
	}
	for i := from; i < len(ancestors); i++ {
		at := startOf(places, hashName(0, ancestors[i].cls.decl.Name()))
		for places[at] != 0 {
			at = after(places, at)
		}
		places[at] = uint16(i + 1)
	}
	return places
}

func (p ancestorPlaces) find(ancestors []ancestor, name string) int {
	for at := startOf(p, hashName(0, name)); p[at] != 0; at = after(p, at) {
		if i := int(p[at] - 1); ancestors[i].named(name) {
			return i
		}
	}
	return ownClass
}

func startOf(places []uint16, hash uint32) uint32 { return hash & uint32(len(places)-1) }

func after(places []uint16, at uint32) uint32 { return (at + 1) & uint32(len(places)-1) }

func placeMembers(members []resolved) memberPlaces {
	if len(members) <= scannedMembers || len(members) >= math.MaxUint16 {
		return nil
	}
	size := scannedMembers
	for size < placesPerName*len(members) {
		size *= 2
	}
	places := make(memberPlaces, size)
	for i := range members {
		at := startOf(places, hashMember(members[i].kind, members[i].name))
		for places[at] != 0 {
			at = after(places, at)
		}
		places[at] = uint16(i + 1)
	}
	return places
}

func hashMember(kind symbols.MemberKind, name string) uint32 { return hashName(uint32(kind), name) }

// hashName hashes a name eight bytes at a time, of which the last may be read twice. Names that
// differ in case have the same hash, and so have some others that differ in a bit of what is no
// letter.
func hashName(seed uint32, name string) uint32 {
	h := (uint64(seed)<<nameHashFold | uint64(len(name))) * nameHashFactor
	n := len(name)
	switch {
	case n > wordBytes:
		for at := 0; at < n-wordBytes; at += wordBytes {
			h = mixed(h ^ (binary.LittleEndian.Uint64([]byte(name[at:at+wordBytes])) | anyCase))
		}
		h ^= binary.LittleEndian.Uint64([]byte(name[n-wordBytes:])) | anyCase
	case n >= wordBytes/2:
		first, last := binary.LittleEndian.Uint32([]byte(name[:wordBytes/2])), binary.LittleEndian.Uint32([]byte(name[n-wordBytes/2:]))
		h ^= uint64(first)<<nameHashFold | uint64(last) | anyCase
	case n > 0:
		h ^= uint64(name[0])<<(2*byteBits) | uint64(name[n/2])<<byteBits | uint64(name[n-1]) | anyCase
	}
	return uint32(mixed(h) >> nameHashFold)
}

func mixed(h uint64) uint64 {
	h *= nameHashFactor
	return h ^ h>>nameHashFold
}

func (p memberPlaces) find(members []resolved, hash uint32, kind symbols.MemberKind, name string) (*resolved, bool) {
	for at := startOf(p, hash); p[at] != 0; at = after(p, at) {
		if r := &members[p[at]-1]; r.names(kind, name) {
			return r, true
		}
	}
	return nil, false
}

func (r *resolved) names(kind symbols.MemberKind, name string) bool {
	return r.kind == kind && len(r.name) == len(name) && (r.name == name || kind == symbols.Method && token.EqualFoldASCII(r.name, name))
}
