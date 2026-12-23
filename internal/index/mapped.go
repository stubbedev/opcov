package index

import (
	"errors"

	"github.com/stubbedev/opcov/internal/mapped"
)

func ReadCache(path string, identity []byte) (*Cache, error) {
	file, err := mapped.Open(path)
	if err != nil {
		return nil, err
	}
	c, err := DecodeCache(file.Bytes(), identity)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	c.mapped = file
	return c, nil
}

func (c *Cache) close() error {
	if c == nil || c.mapped == nil {
		return nil
	}
	file := c.mapped
	c.mapped, c.files, c.templates, c.builtins = nil, nil, nil, nil
	return file.Close()
}
