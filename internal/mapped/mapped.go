package mapped

import (
	"errors"
	"fmt"
	"io"
	"sync/atomic"

	memory "github.com/stubbedev/memory-go"
)

// File is an image mapped read-only. Each owner closes it, and the last one
// unmaps it.
type File struct {
	image  *memory.Image
	owners atomic.Int32
}

func Open(path, kind string) (*File, error) {
	image, err := memory.OpenImage(path, kind)
	if err != nil {
		return nil, err
	}
	f := &File{image: image}
	f.owners.Store(1)
	return f, nil
}

const errSections = "%w: %s holds %d section(s) instead of %d"

func (f *File) Sections(want int) ([]string, error) {
	if got := f.image.Len(); got != want {
		return nil, fmt.Errorf(errSections, memory.ErrNotImageFile, f.image.Kind(), got, want)
	}
	sections := make([]string, want)
	for i := range sections {
		view, err := memory.Section[byte](f.image, i)
		if err != nil {
			return nil, err
		}
		sections[i] = memory.ConstString(view)
	}
	return sections, nil
}

func Write(path, kind string, sections ...[]string) (err error) {
	var a memory.Local
	defer func() { err = errors.Join(err, a.Close()) }()
	b, err := memory.NewImageBuilder(&a, kind)
	if err != nil {
		return err
	}
	for _, parts := range sections {
		size := 0
		for _, part := range parts {
			size += len(part)
		}
		stream := func(w io.Writer) error {
			for _, part := range parts {
				if _, err := io.WriteString(w, part); err != nil {
					return err
				}
			}
			return nil
		}
		if err := b.StreamSection(size, stream); err != nil {
			return errors.Join(err, b.Free())
		}
	}
	image := b.Build()
	return errors.Join(image.WriteFile(path), image.Close())
}

func (f *File) Share() *File {
	if f != nil {
		f.owners.Add(1)
	}
	return f
}

func (f *File) Close() error {
	if f == nil || f.owners.Add(-1) > 0 {
		return nil
	}
	return f.image.Close()
}
