package hostfs

import (
	"os"
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/token"
)

// Key gives the same string for all paths that are Same, as the key of a map.
func Key(p string) string {
	if !foldsCase {
		return p
	}
	return fold(p)
}

// Same tells whether two paths differ at most in case, where file systems usually ignore
// that.
func Same(a, b string) bool {
	if !foldsCase {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// HasSuffix compares as Same does.
func HasSuffix(p, suffix string) bool {
	return len(p) >= len(suffix) && Same(p[len(p)-len(suffix):], suffix)
}

// Within gives the path of p from dir, and whether p is below it.
func Within(dir, p string) (string, bool) {
	if dir != token.TextNone && os.IsPathSeparator(dir[len(dir)-1]) {
		dir = dir[:len(dir)-1]
	}
	if len(p) <= len(dir)+1 || !os.IsPathSeparator(p[len(dir)]) || !Same(p[:len(dir)], dir) {
		return token.TextNone, false
	}
	return p[len(dir)+1:], true
}

func fold(s string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		return least
	}, s)
}
