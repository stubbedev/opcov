package index

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const (
	errMap   = "cannot map %s: %w"
	errUnmap = "cannot unmap the index cache: %w"
)

func ReadCache(path string, identity []byte) (*Cache, error) {
	data, err := mapped(path)
	if err != nil {
		return nil, err
	}
	c, err := DecodeCache(data, identity)
	if err != nil {
		return nil, errors.Join(err, unmap(data))
	}
	c.mapped = data
	return c, nil
}

func mapped(path string) (data []byte, err error) {
	file, err := os.Open(path) //nolint:gosec
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return nil, err
	}
	data, err = unix.Mmap(int(file.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		return nil, fmt.Errorf(errMap, path, err)
	}
	return data, nil
}

func unmap(data []byte) error {
	if data == nil {
		return nil
	}
	if err := unix.Munmap(data); err != nil {
		return fmt.Errorf(errUnmap, err)
	}
	return nil
}

func (c *Cache) close() error {
	if c == nil {
		return nil
	}
	data := c.mapped
	if data == nil {
		return nil
	}
	c.mapped, c.files = nil, nil
	return unmap(data)
}
