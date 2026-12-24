package index

import (
	"errors"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/opcov/internal/mapped"
)

func ReadCache(path string, identity []byte) (*Cache, error) {
	file, err := mapped.Open(path, cacheKind)
	switch {
	case errors.Is(err, memory.ErrImageMismatch):
		return NewCache(identity), nil
	case errors.Is(err, memory.ErrNotImageFile):
		return nil, corrupt(err.Error())
	case err != nil:
		return nil, err
	}
	sections, err := file.Sections(cacheSections)
	if err != nil {
		return nil, errors.Join(corrupt(err.Error()), file.Close())
	}
	c, current, err := decodeCache(sections, identity)
	if err != nil || !current {
		return c, errors.Join(err, file.Close())
	}
	c.mapped = file
	return c, nil
}
