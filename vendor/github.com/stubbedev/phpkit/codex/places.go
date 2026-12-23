package codex

import (
	"math"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// memberPlaces is an open-addressed table of the members of a class by name,
// each as its place plus one. Classes with few members have none.
type memberPlaces []uint16

const (
	scannedMembers = 8
	placesPerName  = 2
	nameHashStart  = 2166136261
	nameHashFactor = 16777619
	nameHashFold   = 16
)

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
		at := places.start(members[i].kind, members[i].name)
		for places[at] != 0 {
			at = (at + 1) & uint32(size-1)
		}
		places[at] = uint16(i + 1)
	}
	return places
}

func (p memberPlaces) start(kind symbols.MemberKind, name string) uint32 {
	h := uint32(nameHashStart) ^ uint32(kind)
	for i := range len(name) {
		h = (h ^ uint32(token.LowerASCII(name[i]))) * nameHashFactor
	}
	return (h ^ h>>nameHashFold) & uint32(len(p)-1)
}

func (p memberPlaces) find(members []resolved, kind symbols.MemberKind, name string) (*resolved, bool) {
	for at := p.start(kind, name); p[at] != 0; at = (at + 1) & uint32(len(p)-1) {
		if r := &members[p[at]-1]; r.names(kind, name) {
			return r, true
		}
	}
	return nil, false
}

func (r *resolved) names(kind symbols.MemberKind, name string) bool {
	return r.kind == kind && len(r.name) == len(name) && (r.name == name || kind == symbols.Method && token.EqualFoldASCII(r.name, name))
}
