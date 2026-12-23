package cache

import (
	"errors"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"io"
	"path"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"unsafe"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	byteOrderMark  = 0x01020304
	FieldSep       = "/"
	develVersion   = "(devel)"
	vcsRevisionKey = "vcs.revision"
	vcsModifiedKey = "vcs.modified"
	msgStale       = "cached data is stale"
	msgCorrupt     = "cached data is corrupt"
	HeaderSize     = int(unsafe.Sizeof(Header{}))
)

var (
	ErrStale        = errors.New(msgStale)
	ErrCorrupt      = errors.New(msgCorrupt)
	ErrBodyChecksum = fmt.Errorf(errBodyChecksum, ErrCorrupt)
)

var castagnoli = sync.OnceValue(func() *crc32.Table { return crc32.MakeTable(crc32.Castagnoli) })

func Checksum(b []byte) uint32 { return crc32.Checksum(b, castagnoli()) }

func Update(crc uint32, b []byte) uint32 { return crc32.Update(crc, castagnoli(), b) }

type Source struct {
	Text    string
	Version token.Version
	Mode    lexer.Mode
}

type Format struct {
	Name   string
	Magic  string
	Number uint32
	Schema func() uint64
}

type Header struct {
	magic     [8]byte
	schema    uint64
	source    uint64
	format    uint32
	order     uint32
	sourceLen uint32
	version   token.Version
	mode      lexer.Mode
	_         [2]byte
}

func (f Format) Header(src Source) Header {
	h := Header{
		schema:    f.Schema(),
		source:    SourceHash(src.Text),
		format:    f.Number,
		order:     byteOrderMark,
		sourceLen: uint32(len(src.Text)),
		version:   src.Version,
		mode:      src.Mode,
	}
	copy(h.magic[:], f.Magic)
	return h
}

func (h *Header) Check(f Format, src Source, intact func() bool) error {
	switch {
	case string(h.magic[:]) != f.Magic:
		return fmt.Errorf(errNotEncoded, f.Name, ErrCorrupt)
	case h.order != byteOrderMark:
		return fmt.Errorf(errByteOrder, ErrStale)
	case h.format != f.Number:
		return fmt.Errorf(errFormat, h.format, f.Number, ErrStale)
	case !intact():
		return fmt.Errorf(errHeaderChecksum, ErrCorrupt)
	case h.schema != f.Schema():
		return fmt.Errorf(errSchema, ErrStale)
	case h.version != src.Version:
		return fmt.Errorf(errVersion, h.version, src.Version, ErrStale)
	case h.mode != src.Mode:
		return fmt.Errorf(errMode, h.mode, src.Mode, ErrStale)
	case h.sourceLen != uint32(len(src.Text)) || h.source != SourceHash(src.Text):
		return fmt.Errorf(errSource, ErrStale)
	}
	return nil
}

//nolint:gosec // The checksums only read the source.
func SourceHash(src string) uint64 {
	b := unsafe.Slice(unsafe.StringData(src), len(src))
	return uint64(Checksum(b))<<32 | uint64(crc32.ChecksumIEEE(b))
}

func ReadFull(r io.Reader, buf []byte) error {
	_, err := io.ReadFull(r, buf)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf(errShortRead, ErrCorrupt, err)
	}
	return err
}

func Schema(layout func(w io.Writer)) uint64 {
	h := fnv.New64a()
	layout(h)
	fmt.Fprint(h, FieldSep, token.Latest, FieldSep, moduleBuild())
	return h.Sum64()
}

func Layout(w io.Writer, types ...reflect.Type) {
	for _, t := range types {
		if at, ok := padding(t); ok {
			panic(fmt.Sprintf(msgPadded, t, at))
		}
		fmt.Fprint(w, FieldSep, t.Name(), FieldSep, t.Size())
		for f := range t.Fields() {
			fmt.Fprint(w, FieldSep, f.Name, FieldSep, f.Type, FieldSep, f.Offset)
		}
	}
}

func padding(t reflect.Type) (uintptr, bool) {
	if t.Kind() == reflect.Array {
		at, ok := padding(t.Elem())
		return at, ok && t.Len() > 0
	}
	if t.Kind() != reflect.Struct {
		return 0, false
	}
	var end uintptr
	for f := range t.Fields() {
		if f.Offset != end {
			return end, true
		}
		if at, ok := padding(f.Type); ok {
			return f.Offset + at, true
		}
		end = f.Offset + f.Type.Size()
	}
	return end, end != t.Size()
}

func moduleBuild() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return develVersion
	}
	module := path.Dir(path.Dir(reflect.TypeFor[Header]().PkgPath()))
	if info.Main.Path == module {
		var build strings.Builder
		build.WriteString(info.Main.Version)
		for _, s := range info.Settings {
			if s.Key == vcsRevisionKey || s.Key == vcsModifiedKey {
				build.WriteString(FieldSep + s.Value)
			}
		}
		return build.String()
	}
	for _, dep := range info.Deps {
		if dep.Path != module {
			continue
		}
		if dep.Replace != nil {
			dep = dep.Replace
		}
		return dep.Version + FieldSep + dep.Sum
	}
	return develVersion
}
