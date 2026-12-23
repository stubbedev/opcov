//go:build !unix

package hostfs

import (
	"errors"
	"os"
)

func readFile(abs string) ([]byte, error) {
	return os.ReadFile(abs) //nolint:gosec // reading any host path is what this file system is for
}

func (r *Reader) readHost(abs string) ([]byte, error) {
	f, err := os.Open(abs) //nolint:gosec // reading any host path is what this file system is for
	if err != nil {
		return nil, err
	}
	data, err := r.fill(f.Read)
	if err != nil {
		err = &os.PathError{Op: opRead, Path: abs, Err: err}
	}
	return data, errors.Join(err, f.Close())
}
