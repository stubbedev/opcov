package report

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/encoding"
	"github.com/stubbedev/opcov/internal/quote"
)

const (
	schemaFamily     = "opcov-report"
	schemaSeparator  = "/"
	schemaMajor      = 2
	SchemaID         = "opcov-report/2"
	spanParts        = 4
	spanFormat       = "%s:%d-%s:%d"
	sha256Size       = sha256.Size
	sha256HexLength  = 2 * sha256Size
	pathSeparator    = "/"
	currentSegment   = "."
	parentSegment    = ".."
	sourcePathDebug  = "SourcePath(%s)"
	pathModeRelative = "relative"
	pathModeAbsolute = "absolute"
	pathModeEnum     = "PathMode"
	vmCallName       = "CALL"
	vmSwitchName     = "SWITCH"
	vmGotoName       = "GOTO"
	vmHybridName     = "HYBRID"
	vmTailcallName   = "TAILCALL"
	vmKindEnum       = "VmKind"
	digitZero        = '0'
	digitNine        = '9'
	lowerA           = 'a'
	lowerF           = 'f'
)

func checkSchema(found string) error {
	rest, inFamily := strings.CutPrefix(found, schemaFamily+schemaSeparator)
	if !inFamily {
		return &InvalidSchemaError{Found: found}
	}
	major, canonical := parseCanonicalU32(rest)
	switch {
	case !canonical:
		return &InvalidSchemaError{Found: found}
	case major != schemaMajor:
		return &UnsupportedSchemaError{Found: found}
	}
	return nil
}

func ensureAscending[T any](items []T, collection Collection, compare func(a, b T) int, render func(T) string) error {
	for index := 1; index < len(items); index++ {
		previous, next := items[index-1], items[index]
		if compare(previous, next) >= 0 {
			return &NotAscendingError{Collection: collection, Previous: render(previous), Next: render(next)}
		}
	}
	return nil
}

type Column uint32

type Span struct {
	startLine   cfg.Line
	startColumn Column
	endLine     cfg.Line
	endColumn   Column
}

func NewSpan(raw [spanParts]uint32) (Span, error) {
	startLine, startOK := cfg.NewLine(raw[0])
	endLine, endOK := cfg.NewLine(raw[2])
	if !startOK || !endOK || raw[1] == 0 || raw[3] == 0 {
		return Span{}, &InvalidSpanError{Span: raw}
	}
	span := Span{startLine: startLine, startColumn: Column(raw[1]), endLine: endLine, endColumn: Column(raw[3])}
	if cmp.Or(cfg.CompareLines(span.startLine, span.endLine), cmp.Compare(span.startColumn, span.endColumn)) >= 0 {
		return Span{}, &InvalidSpanError{Span: raw}
	}
	return span, nil
}

func (s Span) Start() (cfg.Line, Column) {
	return s.startLine, s.startColumn
}

func (s Span) End() (cfg.Line, Column) {
	return s.endLine, s.endColumn
}

func (s Span) ContainsLine(line cfg.Line) bool {
	return cfg.CompareLines(s.startLine, line) <= 0 && cfg.CompareLines(line, s.endLine) <= 0
}

func (s Span) String() string {
	return fmt.Sprintf(spanFormat, s.startLine, s.startColumn, s.endLine, s.endColumn)
}

func (s Span) raw() [spanParts]uint32 {
	return [spanParts]uint32{s.startLine.Get(), uint32(s.startColumn), s.endLine.Get(), uint32(s.endColumn)}
}

type Sha256 [sha256Size]byte

func Digest(content []byte) Sha256 {
	return sha256.Sum256(content)
}

func ParseSha256(text string) (Sha256, error) {
	var sum Sha256
	if len(text) != sha256HexLength {
		return sum, &InvalidSha256Error{Value: text}
	}
	for index := range len(text) {
		c := text[index]
		if (c < digitZero || c > digitNine) && (c < lowerA || c > lowerF) {
			return sum, &InvalidSha256Error{Value: text}
		}
	}
	if _, err := hex.Decode(sum[:], []byte(text)); err != nil {
		return sum, &InvalidSha256Error{Value: text}
	}
	return sum, nil
}

func (s Sha256) String() string {
	return hex.EncodeToString(s[:])
}

type SourcePath struct {
	text string
}

func NewSourcePath(raw string) (SourcePath, error) {
	if _, err := encoding.Decode(raw); err != nil {
		return SourcePath{}, &EncodingError{Err: err}
	}
	if !normalized(strings.TrimPrefix(raw, pathSeparator)) {
		return SourcePath{}, &InvalidPathError{Path: raw}
	}
	return SourcePath{text: raw}, nil
}

func SourcePathFromBytes(raw string) (SourcePath, error) {
	return NewSourcePath(encoding.Encode(raw))
}

func (p SourcePath) String() string {
	return p.text
}

func (p SourcePath) IsAbsolute() bool {
	return strings.HasPrefix(p.text, pathSeparator)
}

func (p SourcePath) debug() string {
	return fmt.Sprintf(sourcePathDebug, quote.Debug(p.text))
}

func CompareSourcePaths(a, b SourcePath) int {
	return strings.Compare(a.text, b.text)
}

func normalized(relative string) bool {
	if len(relative) == 0 {
		return false
	}
	for segment := range strings.SplitSeq(relative, pathSeparator) {
		if len(segment) == 0 || segment == currentSegment || segment == parentSegment {
			return false
		}
	}
	return true
}

type Root struct {
	text string
}

func NewRoot(raw string) (Root, error) {
	if _, err := encoding.Decode(raw); err != nil {
		return Root{}, &EncodingError{Err: err}
	}
	rest, absolute := strings.CutPrefix(raw, pathSeparator)
	if !absolute || (len(rest) > 0 && !normalized(rest)) {
		return Root{}, &InvalidRootError{Root: raw}
	}
	return Root{text: raw}, nil
}

func (r Root) String() string {
	return r.text
}

func (r Root) DiskPath() string {
	return encoding.Unescape(r.text)
}

func (r Root) isFilesystemRoot() bool {
	return r.text == pathSeparator
}

type PathMode uint8

const (
	PathModeRelative PathMode = iota
	PathModeAbsolute
)

var pathModeNames = []string{pathModeRelative, pathModeAbsolute}

func (m PathMode) String() string {
	return pathModeNames[m]
}

type PathBase struct {
	mode PathMode
	root Root
}

func RelativeTo(root Root) PathBase {
	return PathBase{mode: PathModeRelative, root: root}
}

func AbsolutePaths() PathBase {
	return PathBase{mode: PathModeAbsolute}
}

func (b PathBase) Mode() PathMode {
	return b.mode
}

func (b PathBase) Root() (Root, bool) {
	return b.root, b.mode == PathModeRelative
}

func (b PathBase) Location(path SourcePath) string {
	switch {
	case b.mode == PathModeAbsolute:
		return path.text
	case b.root.isFilesystemRoot():
		return pathSeparator + path.text
	}
	return b.root.text + pathSeparator + path.text
}

func (b PathBase) DiskPath(path SourcePath) string {
	return encoding.Unescape(b.Location(path))
}

func (b PathBase) Locate(compiled string) (SourcePath, error) {
	raw := compiled
	if b.mode == PathModeRelative {
		prefix := b.root.text + pathSeparator
		if b.root.isFilesystemRoot() {
			prefix = pathSeparator
		}
		inside, found := strings.CutPrefix(compiled, prefix)
		if !found {
			return SourcePath{}, &OutsideRootError{Path: compiled, Root: b.root}
		}
		raw = inside
	}
	path, err := NewSourcePath(raw)
	if err != nil {
		return SourcePath{}, err
	}
	return path, b.admits(path)
}

func (b PathBase) admits(path SourcePath) error {
	if path.IsAbsolute() != (b.mode == PathModeAbsolute) {
		return &PathModeMismatchError{Path: path, Mode: b.mode}
	}
	return nil
}

type VMKind uint8

const (
	VMCall VMKind = iota
	VMSwitch
	VMGoto
	VMHybrid
	VMTailcall
)

var vmKindNames = []string{vmCallName, vmSwitchName, vmGotoName, vmHybridName, vmTailcallName}

func (k VMKind) String() string {
	return vmKindNames[k]
}

type Generator struct {
	Opcov string
	PHP   string
	ZTS   bool
	VM    VMKind
}

type PathSet struct {
	items []string
}

func NewPathSet(items ...string) PathSet {
	sorted := slices.Clone(items)
	slices.Sort(sorted)
	return PathSet{items: slices.Compact(sorted)}
}

func (s PathSet) Items() []string {
	return slices.Clone(s.items)
}

type Settings struct {
	CollectPaths   PathSet
	ExcludePaths   PathSet
	ExcludePattern *string
}

type Header struct {
	Generator Generator
	Settings  Settings
	Paths     PathBase
	Tests     TestTable
}
