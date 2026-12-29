package builtins

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"strconv"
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
	Path           = "php://builtins.php"
	UnknownDefault = "UNKNOWN"
	Syntax         = token.Latest
	permanentPath  = stubfile.Dir + "/permanent.txt"
	deprecatedPath = stubfile.Dir + "/deprecated.txt"
	effectlessPath = stubfile.Dir + "/effectless.txt"
	throwsPath     = stubfile.Dir + "/throws.txt"
	refusedPath    = stubfile.Dir + "/refused.txt"
	throwsPlain    = "plain"
	throwsNext     = ","
	refusedSince   = ":"
	KindClass      = "class"
	KindFunction   = "function"
	KindConstant   = "constant"
	kindEnd        = " "
	symbolEnd      = " "
	extensionsGlob = stubfile.Dir + "/extensions/*.php.gz"
	reflectionPath = stubfile.Dir + "/" + stubfile.Reflection
	errParse       = "parsing the embedded PHP %s %s: %v"
	errDeprecated  = "reading when %s was deprecated: %v"
	errRefused     = "reading which arguments %s refuses: %v"
	errRead        = "reading the embedded PHP %s stubs: %v"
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

var (
	permanent  = sync.OnceValue(func() string { return symbolList(permanentPath) })
	deprecated = sync.OnceValue(func() string { return symbolList(deprecatedPath) })
	effectless = sync.OnceValue(func() string { return symbolList(effectlessPath) })
	throws     = sync.OnceValue(func() string { return symbolList(throwsPath) })
	refused    = sync.OnceValue(func() string { return symbolList(refusedPath) })
)

func symbolList(path string) string {
	text, err := stubs.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf(errRead, Syntax, err))
	}
	return string(text)
}

// PermanentClass reports whether every PHP that has the class was built with it,
// whichever extensions it loads.
func PermanentClass(name string) bool {
	return isPermanent(KindClass, token.ToLowerASCII(name))
}

// PermanentFunction is PermanentClass for functions.
func PermanentFunction(name string) bool {
	return isPermanent(KindFunction, token.ToLowerASCII(name))
}

func PermanentConstant(name string) bool { return isPermanent(KindConstant, name) }

func isPermanent(kind, name string) bool {
	_, ok := listed(permanent(), kind+kindEnd+name+token.TextNewline)
	return ok
}

// DeprecatedSince is the first PHP that calls the symbol deprecated, of those
// that were not always deprecated. The name is as PHP declares it, a member's
// after its class and a double colon.
func DeprecatedSince(kind, name string) (token.Version, bool) {
	since, ok := listed(deprecated(), kind+kindEnd+name+symbolEnd)
	if !ok {
		return 0, false
	}
	v, err := token.ParseVersion(strings.TrimSuffix(since, token.TextNewline))
	if err != nil {
		panic(fmt.Sprintf(errDeprecated, name, err))
	}
	return v, true
}

// Effectless reports whether PHP's own source says that it may run the function while it
// compiles, so that a call does nothing but give a result that its arguments tell. Of the
// others it says nothing.
func Effectless(function string) bool {
	_, ok := listed(effectless(), token.ToLowerASCII(function)+token.TextNewline)
	return ok
}

// Thrown is what a function was seen to throw that PHP itself declares: the classes, when it
// is given only values of the types it takes, and whether that holds as well when it is given
// objects, whose code it does not run.
type Thrown struct {
	Classes  []string
	RunsNone bool
}

// ThrownBy tells what a function throws besides what its callbacks do. Of most that work on
// files, processes and the state of PHP nothing is known.
func ThrownBy(function string) (Thrown, bool) {
	rest, ok := listed(throws(), token.ToLowerASCII(function)+symbolEnd)
	if !ok {
		return Thrown{}, false
	}
	fields := strings.Fields(rest)
	thrown := Thrown{RunsNone: fields[0] != throwsPlain}
	if len(fields) > 1 {
		thrown.Classes = strings.Split(fields[1], throwsNext)
	}
	return thrown, true
}

// Arguments are some of the arguments of a function, counted from 0.
type Arguments uint32

func (a Arguments) Has(i int) bool { return a>>i&1 != 0 }

// RefusedBy tells which arguments a function throws an Error for with every value that it does
// not accept, whatever else is passed.
func RefusedBy(function string, v token.Version) (refuses Arguments) {
	rest, _ := listed(refused(), token.ToLowerASCII(function)+symbolEnd)
	for place := range strings.FieldsSeq(rest) {
		at, since, _ := strings.Cut(place, refusedSince)
		i, err := strconv.Atoi(at)
		if err != nil {
			panic(fmt.Sprintf(errRefused, function, err))
		}
		from, err := token.ParseVersion(since)
		if err != nil {
			panic(fmt.Sprintf(errRefused, function, err))
		}
		if v >= from {
			refuses |= 1 << i
		}
	}
	return refuses
}

func DeprecatedSymbol(kind, name string, since token.Version) string {
	return kind + kindEnd + name + symbolEnd + since.String() + token.TextNewline
}

func listed(sorted, wanted string) (rest string, ok bool) {
	for sorted != token.TextNone {
		start := strings.LastIndexByte(sorted[:len(sorted)/2], token.CharNewline) + 1
		end := start + strings.IndexByte(sorted[start:], token.CharNewline) + 1
		line := sorted[start:end]
		switch strings.Compare(wanted, line[:min(len(wanted), len(line))]) {
		case 0:
			return line[len(wanted):], true
		case -1:
			sorted = sorted[:start]
		default:
			sorted = sorted[end:]
		}
	}
	return token.TextNone, false
}

func read(v token.Version, extensions ...string) string {
	src, err := embedphp.ReadVersion(stubs, reflectionPath, int(v), extensions...)
	if err != nil {
		panic(fmt.Sprintf(errRead, v, err))
	}
	return src
}

// Source gives the stubs of all PHP declares in a version, with docblocks for what its
// reflection does not tell.
func Source(v token.Version) string { return read(v, extensionStubs()...) }

// Reflection gives only what PHP's own reflection tells, as PHP source.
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

// Inspect lends use the parsed Source.
func Inspect(v token.Version, use func(tree *ast.File, src string, resolved *names.Table)) {
	inspect(v, func(tree *ast.File, src string, resolved *names.Table) {
		tables[v].fill(func() *symbols.Table { return symbols.BuildFor(v, tree, src, resolved) })
		use(tree, src, resolved)
	})
}

// Table gives the symbols of PHP in a version.
func Table(v token.Version) *symbols.Table {
	return tables[v].fill(func() *symbols.Table {
		var t *symbols.Table
		inspect(v, func(tree *ast.File, src string, resolved *names.Table) { t = symbols.BuildFor(v, tree, src, resolved) })
		return t
	})
}

// LaterClass tells whether PHP got a class only after v.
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

// Release gives the full version of PHP that the stubs of v were made from.
func Release(v token.Version) string { return releases[v].version }

// Extensions gives the extensions that the stubs of v cover.
func Extensions(v token.Version) []string {
	return strings.Split(releases[v].extensions, extensionSeparator)
}
