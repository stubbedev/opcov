package project

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/internal/parallel"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// Workspace is where the files of a project are.
type Workspace struct {
	FS       fs.FS
	Dir      string
	Autoload *composer.Autoload
	Excludes []string
}

// Sources lists the PHP files below the folder, without the excluded ones. Folders whose name
// begins with a dot, as those of version control and tools, are left out unless an autoload
// rule leads into them.
func (w Workspace) Sources() ([]string, error) {
	if !filepath.IsAbs(w.Dir) {
		return nil, fmt.Errorf(errNotAbsolute, w.Dir)
	}
	w.Dir = physical(w.Autoload, w.Dir)
	skip := make(map[string]bool, len(w.Excludes)+1)
	for _, e := range w.Excludes {
		if !filepath.IsAbs(e) {
			e = filepath.Join(w.Dir, e)
		}
		skip[hostfs.Key(physical(w.Autoload, e))] = true
	}
	var files []string
	walk := func(root string) error {
		err := hostfs.Walk(w.FS, root, func(p string, dir bool) bool {
			if skip[hostfs.Key(p)] || dir && len(p) > len(root) && hidden(filepath.Base(p)) {
				return false
			}
			if !dir && hostfs.HasSuffix(p, token.TextSourceExtension) {
				files = append(files, strings.Clone(p))
			}
			return true
		})
		if err != nil {
			return hostfs.ListError(root, err)
		}
		return nil
	}
	if w.Autoload != nil {
		skip[hostfs.Key(w.Autoload.VendorDir())] = true
	}
	if err := walk(w.Dir); err != nil {
		return nil, err
	}
	if w.Autoload != nil {
		vendor := w.Autoload.VendorDir()
		delete(skip, hostfs.Key(vendor))
		for _, root := range w.Autoload.Roots() {
			if below, ok := hostfs.Within(w.Dir, root); ok && !within(vendor, root) && !belowHidden(below) {
				continue
			}
			if err := walk(root); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func physical(autoload *composer.Autoload, p string) string {
	if autoload == nil {
		return filepath.Clean(p)
	}
	return autoload.Physical(p)
}

func hidden(name string) bool { return name[0] == token.CharDot }

func belowHidden(p string) bool {
	for folder := range strings.SplitSeq(p, string(filepath.Separator)) {
		if hidden(folder) {
			return true
		}
	}
	return false
}

func within(dir, p string) bool {
	_, ok := hostfs.Within(dir, p)
	return ok
}

// Parse reads files and sets the symbols of each.
func (x *Index) Parse(fsys fs.FS, files []string) error {
	tables := make([]*symbols.Table, len(files))
	errs := make([]error, len(files))
	parallel.For(len(files), 1, func(int) func(int) {
		r := hostfs.NewReader(fsys)
		return func(i int) { tables[i], errs[i] = build(r, files[i], x.version) }
	})
	for i, t := range tables {
		if t != nil {
			x.Set(files[i], t)
		}
	}
	return errors.Join(errs...)
}

func build(r *hostfs.Reader, name string, version token.Version) (*symbols.Table, error) {
	data, err := r.Read(name)
	if err != nil {
		return nil, hostfs.ReadError(name, err)
	}
	table, err := symbols.Parse(memory.BorrowString(data), version)
	if err != nil {
		return nil, parser.FileError(name, err)
	}
	return table, nil
}
