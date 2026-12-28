package builtins

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins/internal/stubfile"
	"github.com/stubbedev/phpkit/internal/embedphp"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

//go:generate go run ./gen
//go:generate go run ./gen/constants

const (
	Path              = "php://builtins.php"
	UnknownDefault    = "UNKNOWN"
	Syntax            = token.Latest
	permanentPath     = stubfile.Dir + "/permanent.txt"
	permanentClass    = "\nclass "
	permanentFunction = "\nfunction "
	extensionsGlob    = stubfile.Dir + "/extensions/*.php.gz"
	reflectionPath    = stubfile.Dir + "/" + stubfile.Reflection
	errParse          = "parsing the embedded PHP %s %s: %v"
	errRead           = "reading the embedded PHP %s stubs: %v"
)

//go:embed stubs
var stubs embed.FS

type release struct {
	version    string
	extensions string
}

type cachedTable struct {
	once  sync.Once
	table *symbols.Table
}

func (t *cachedTable) fill(build func() *symbols.Table) *symbols.Table {
	t.once.Do(func() { t.table = build() })
	return t.table
}

var tables [token.Latest + 1]cachedTable

var extensionStubs = sync.OnceValue(func() []string {
	files, err := fs.Glob(stubs, extensionsGlob)
	if err != nil {
		panic(fmt.Sprintf(errRead, Syntax, err))
	}
	return files
})

var permanent = sync.OnceValue(func() string {
	text, err := stubs.ReadFile(permanentPath)
	if err != nil {
		panic(fmt.Sprintf(errRead, Syntax, err))
	}
	return token.TextNewline + string(text)
})

// PermanentClass reports whether every PHP that has the class was built with it,
// whichever extensions it loads.
func PermanentClass(name string) bool { return isPermanent(permanentClass, name) }

// PermanentFunction is PermanentClass for functions.
func PermanentFunction(name string) bool { return isPermanent(permanentFunction, name) }

func isPermanent(kind, name string) bool {
	return strings.Contains(permanent(), kind+token.ToLowerASCII(name)+token.TextNewline)
}

func read(v token.Version, extensions ...string) string {
	src, err := embedphp.ReadVersion(stubs, reflectionPath, int(v), extensions...)
	if err != nil {
		panic(fmt.Sprintf(errRead, v, err))
	}
	return src
}

func Source(v token.Version) string { return read(v, extensionStubs()...) }

func Reflection(v token.Version) string { return read(v) }

func inspect(v token.Version, use func(tree *ast.File, src string, resolved *names.Table)) {
	src := Source(v)
	err := parser.Inspect(src, Syntax, func(tree *ast.File) {
		names.Inspect(tree, src, func(resolved *names.Table) { use(tree, src, resolved) })
	})
	if err != nil {
		panic(fmt.Sprintf(errParse, v, Path, err))
	}
}

func Inspect(v token.Version, use func(tree *ast.File, src string, resolved *names.Table)) {
	inspect(v, func(tree *ast.File, src string, resolved *names.Table) {
		tables[v].fill(func() *symbols.Table { return symbols.BuildFor(v, tree, src, resolved) })
		use(tree, src, resolved)
	})
}

func Table(v token.Version) *symbols.Table {
	return tables[v].fill(func() *symbols.Table {
		var t *symbols.Table
		inspect(v, func(tree *ast.File, src string, resolved *names.Table) { t = symbols.BuildFor(v, tree, src, resolved) })
		return t
	})
}

// LaterClass reports whether PHP got the class only after v.
func LaterClass(v token.Version, name string) bool {
	_, now := Table(v).Class(name)
	_, latest := Table(token.Latest).Class(name)
	return latest && !now
}

// EncodeTable writes the symbol table of a version for DecodeTable.
func EncodeTable(w io.Writer, v token.Version) error { return Table(v).Encode(w, lexer.Stamp{}) }

// DecodeTable reads what EncodeTable wrote, under the terms of
// symbols.DecodeBorrowed. Bytes another build of this module wrote are ErrStale.
func DecodeTable(data []byte, v token.Version) (*symbols.Table, error) {
	return symbols.DecodeBorrowed(data, lexer.Stamp{}, v, lexer.ModeFile)
}

func Release(v token.Version) string { return releases[v].version }

func Extensions(v token.Version) []string {
	return strings.Split(releases[v].extensions, extensionSeparator)
}
