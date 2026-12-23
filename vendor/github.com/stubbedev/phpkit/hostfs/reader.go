package hostfs

import (
	"errors"
	"io"
	"io/fs"
	"slices"
)

const minReadBuffer = 64 << 10

type Reader struct {
	fsys fs.FS
	buf  []byte
}

func NewReader(fsys fs.FS) *Reader { return &Reader{fsys: fsys} }

func (r *Reader) Clone() *Reader { return NewReader(r.fsys) }

func (r *Reader) Read(abs string) ([]byte, error) {
	if _, ok := r.fsys.(host); ok {
		return r.readHost(abs)
	}
	f, err := r.fsys.Open(Name(abs))
	if err != nil {
		return nil, err
	}
	data, err := r.fill(f.Read)
	if err != nil {
		err = &fs.PathError{Op: opRead, Path: abs, Err: err}
	}
	return data, errors.Join(err, f.Close())
}

func (r *Reader) fill(read func([]byte) (int, error)) ([]byte, error) {
	n := 0
	for {
		if n == len(r.buf) {
			r.buf = slices.Grow(r.buf, max(n, minReadBuffer))
			r.buf = r.buf[:cap(r.buf)]
		}
		m, err := read(r.buf[n:])
		n += m
		if errors.Is(err, io.EOF) {
			return r.buf[:n], nil
		}
		if err != nil {
			return nil, err
		}
	}
}
