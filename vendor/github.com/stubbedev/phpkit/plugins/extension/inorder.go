package extension

import (
	"iter"
	"maps"
	"slices"
)

// InOrder gives what is made of each entry of a map, in the order of the keys.
func InOrder[V, T any](entries map[string]V, of func(key string, value V) T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if !yield(of(key, entries[key])) {
				return
			}
		}
	}
}
