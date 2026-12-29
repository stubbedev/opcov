package lexer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

// LastSegment returns what follows the last `\` of a name as written:
// `View` for `View`, `Facades\View` and `\Illuminate\Support\Facades\View`.
func LastSegment(name string) string {
	return name[strings.LastIndexByte(name, token.CharBackslash)+1:]
}

// IsLabel tells whether s can be the name of a variable, function or class.
func IsLabel(s string) bool { return s != token.TextNone && labelEndAt(s, 0) == len(s) }

// TrimLeadingSeparator takes the \ off a fully qualified name.
func TrimLeadingSeparator(name string) string {
	return strings.TrimPrefix(name, token.TextNamespaceSeparator)
}
