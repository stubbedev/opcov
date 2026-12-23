package embedphp

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const (
	sizeTrailer  = 4
	packedBuffer = 4 << 10
	textBuffer   = 32 << 10
	errNoRandom  = "%T cannot be read at an offset"
	errOpenTag   = "reading %s: it does not start with %s"
)

type archive struct {
	name string
	file fs.File
}

type archives []archive

func open(fsys fs.FS, names []string) (archives, error) {
	files := make(archives, 0, len(names))
	for _, name := range names {
		f, err := fsys.Open(name)
		if err != nil {
			return nil, errors.Join(hostfs.ReadError(name, err), files.close())
		}
		files = append(files, archive{name: name, file: f})
	}
	return files, nil
}

func (as archives) close() error {
	var err error
	for _, a := range as {
		err = errors.Join(err, a.file.Close())
	}
	return err
}

func (as archives) textSize() (int, error) {
	size := 0
	trailer := make([]byte, sizeTrailer)
	for _, a := range as {
		info, err := a.file.Stat()
		if err != nil {
			return 0, hostfs.ReadError(a.name, err)
		}
		at, ok := a.file.(io.ReaderAt)
		if !ok {
			return 0, hostfs.ReadError(a.name, fmt.Errorf(errNoRandom, a.file))
		}
		if _, err := at.ReadAt(trailer, info.Size()-sizeTrailer); err != nil {
			return 0, hostfs.ReadError(a.name, err)
		}
		size += int(binary.LittleEndian.Uint32(trailer))
	}
	return size, nil
}

type reader struct {
	packed *bufio.Reader
	gzip   gzip.Reader
	text   *bufio.Reader
	out    strings.Builder
}

func newReader() *reader {
	r := &reader{packed: bufio.NewReaderSize(nil, packedBuffer)}
	r.text = bufio.NewReaderSize(&r.gzip, textBuffer)
	return r
}

func (r *reader) start(a archive) error {
	r.packed.Reset(a.file)
	if err := r.gzip.Reset(r.packed); err != nil {
		return hostfs.ReadError(a.name, err)
	}
	r.text.Reset(&r.gzip)
	return nil
}

func (r *reader) whole(a archive) error {
	if err := r.start(a); err != nil {
		return err
	}
	if r.out.Len() > 0 {
		tag, err := r.text.Peek(len(token.TextOpenTag))
		if err != nil {
			return hostfs.ReadError(a.name, err)
		}
		if string(tag) != token.TextOpenTag {
			return fmt.Errorf(errOpenTag, a.name, token.TextOpenTag)
		}
		if _, err := r.text.Discard(len(tag)); err != nil {
			return hostfs.ReadError(a.name, err)
		}
	}
	if _, err := r.text.WriteTo(&r.out); err != nil {
		return hostfs.ReadError(a.name, err)
	}
	return nil
}

func (r *reader) append(files archives) error {
	for _, a := range files {
		if err := r.whole(a); err != nil {
			return err
		}
	}
	return nil
}

func read(fsys fs.FS, names []string, fill func(r *reader, files archives) error) (_ string, err error) {
	files, err := open(fsys, names)
	if err != nil {
		return token.TextNone, err
	}
	defer func() { err = errors.Join(err, files.close()) }()
	r := newReader()
	if err := fill(r, files); err != nil {
		return token.TextNone, err
	}
	return r.out.String(), nil
}

func Read(fsys fs.FS, names ...string) (string, error) {
	return read(fsys, names, func(r *reader, files archives) error {
		size, err := files.textSize()
		if err != nil {
			return err
		}
		r.out.Grow(size)
		return r.append(files)
	})
}
