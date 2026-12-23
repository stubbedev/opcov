package fold

import "github.com/stubbedev/phpkit/token"

const longestName = 64

func Lookup[V any](table map[string]V, name string) (V, bool) {
	var buffer [longestName]byte
	found, ok := table[string(token.AppendLowerASCII(buffer[:0], name))]
	return found, ok
}

func Get[V any](table map[string]V, name string) V {
	found, _ := Lookup(table, name)
	return found
}
