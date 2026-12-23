package index

import (
	"errors"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/stubbedev/phpkit/hostfs"
)

const (
	opOpen          = "open"
	opRead          = "read"
	opReadDirectory = "readdir"
	opStat          = "stat"
)

type overlaidDir struct {
	children map[string]struct{}
	holds    bool
}

type overlayFS struct {
	base    fs.FS
	root    string
	overlay map[string]Overlaid
	files   fstest.MapFS
	dirs    map[string]*overlaidDir
}

func newOverlayFS(base fs.FS, root string, overlay map[string]Overlaid) overlayFS {
	o := overlayFS{base: base, root: root, overlay: overlay, files: fstest.MapFS{}, dirs: map[string]*overlaidDir{}}
	for abs, entry := range overlay {
		if entry.present {
			o.files[hostfs.Name(abs)] = &fstest.MapFile{Data: entry.contents}
		}
		for child := abs; child != root; child = filepath.Dir(child) {
			parent := filepath.Dir(child)
			dir, ok := o.dirs[parent]
			if !ok {
				dir = &overlaidDir{children: map[string]struct{}{}}
				o.dirs[parent] = dir
			}
			dir.children[filepath.Base(child)] = struct{}{}
			dir.holds = dir.holds || entry.present
		}
	}
	return o
}

func (o overlayFS) withManifest(abs string) overlayFS {
	if entry, overlaid := o.overlay[abs]; !overlaid || entry.present {
		return o
	}
	overlay := maps.Clone(o.overlay)
	overlay[abs] = Contents([]byte(noManifest))
	return newOverlayFS(o.base, o.root, overlay)
}

func missing(op, name string) error {
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

func invalid(op, name string) error {
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
}

func (o overlayFS) Open(name string) (fs.File, error) {
	abs := hostfs.Abs(name)
	if entry, ok := o.overlay[abs]; ok && entry.present {
		return o.files.Open(name)
	}
	if _, changed := o.dirs[abs]; changed {
		return nil, invalid(opOpen, name)
	}
	if _, overlaid := o.overlay[abs]; overlaid {
		return nil, missing(opOpen, name)
	}
	return o.base.Open(name)
}

func (o overlayFS) ReadFile(name string) ([]byte, error) {
	if entry, ok := o.overlay[hostfs.Abs(name)]; ok {
		if !entry.present {
			return nil, missing(opRead, name)
		}
		return slices.Clone(entry.contents), nil
	}
	return fs.ReadFile(o.base, name)
}

func (o overlayFS) Stat(name string) (fs.FileInfo, error) {
	abs := hostfs.Abs(name)
	entry, overlaid := o.overlay[abs]
	if entry.present {
		return o.files.Stat(name)
	}
	dir, changed := o.dirs[abs]
	if !changed {
		if overlaid {
			return nil, missing(opStat, name)
		}
		return fs.Stat(o.base, name)
	}
	info, err := fs.Stat(o.base, name)
	directory := err == nil && info.IsDir()
	switch {
	case dir.holds && !directory:
		return o.files.Stat(name)
	case dir.holds:
		return info, nil
	case overlaid && !directory:
		return nil, missing(opStat, name)
	case !directory:
		return info, err
	}
	if _, err := o.ReadDir(name); err != nil {
		return nil, err
	}
	return info, nil
}

func (o overlayFS) ReadDir(name string) ([]fs.DirEntry, error) {
	abs := hostfs.Abs(name)
	dir, changed := o.dirs[abs]
	if o.overlay[abs].present {
		return nil, invalid(opReadDirectory, name)
	}
	if !changed {
		return fs.ReadDir(o.base, name)
	}
	var entries []fs.DirEntry
	if !dir.holds || hostfs.IsDir(o.base, abs) {
		listed, err := fs.ReadDir(o.base, name)
		if err != nil {
			return nil, err
		}
		entries = slices.DeleteFunc(slices.Clone(listed), func(entry fs.DirEntry) bool {
			_, overlaid := dir.children[entry.Name()]
			return overlaid
		})
	}
	for child := range dir.children {
		info, err := o.Stat(path.Join(name, child))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, fs.FileInfoToDirEntry(info))
	}
	if len(entries) == 0 {
		return nil, missing(opReadDirectory, name)
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}
