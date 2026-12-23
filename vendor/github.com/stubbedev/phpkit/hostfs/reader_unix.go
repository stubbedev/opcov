//go:build unix

package hostfs

import (
	"errors"
	"io"
	"io/fs"
	"syscall"
)

const openRead = syscall.O_RDONLY | syscall.O_CLOEXEC

func readFile(abs string) ([]byte, error) {
	fd, err := openPath(abs, openRead)
	if err != nil {
		return nil, &fs.PathError{Op: opOpen, Path: abs, Err: err}
	}
	var st syscall.Stat_t
	if _, err := retry(func() (int, error) { return 0, syscall.Fstat(fd, &st) }); err != nil {
		return nil, errors.Join(&fs.PathError{Op: opStat, Path: abs, Err: err}, syscall.Close(fd))
	}
	r := Reader{buf: make([]byte, max(st.Size, 0)+1)}
	return r.readOpen(fd, abs)
}

func (r *Reader) readHost(abs string) ([]byte, error) {
	fd, err := openPath(abs, openRead)
	if err != nil {
		return nil, &fs.PathError{Op: opOpen, Path: abs, Err: err}
	}
	return r.readOpen(fd, abs)
}

func (r *Reader) readOpen(fd int, abs string) ([]byte, error) {
	data, err := r.fill(func(b []byte) (int, error) {
		n, err := retry(func() (int, error) { return syscall.Read(fd, b) })
		if n == 0 && err == nil {
			return 0, io.EOF
		}
		return n, err
	})
	if err != nil {
		err = &fs.PathError{Op: opRead, Path: abs, Err: err}
	}
	return data, errors.Join(err, syscall.Close(fd))
}

func retry(call func() (int, error)) (int, error) {
	for {
		n, err := call()
		if !errors.Is(err, syscall.EINTR) {
			return max(n, 0), err
		}
	}
}
