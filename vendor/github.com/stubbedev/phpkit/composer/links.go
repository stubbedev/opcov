package composer

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

// link is a symbolic link to a directory. Neither path goes through another link.
type link struct{ from, to string }

type links []link

func (l links) at(p string) (string, bool) {
	i := slices.IndexFunc(l, func(known link) bool { return known.from == p })
	if i < 0 {
		return token.TextNone, false
	}
	return l[i].to, true
}

func (l links) physical(p string) string {
	for i := 0; i < len(l); i++ {
		if rest, within := hostfs.Within(l[i].from, p); within {
			p, i = filepath.Join(l[i].to, rest), -1
		} else if hostfs.Same(l[i].from, p) {
			p, i = l[i].to, -1
		}
	}
	return p
}

// Physical gives the one path by which a file is known, as PHP has it in __FILE__: that without the
// symbolic links to the project, its vendor directory and the directories of its packages.
func (a *Autoload) Physical(path string) string { return a.links.physical(filepath.Clean(path)) }

// Vendored tells whether a file is of a dependency, also of one that is linked into the vendor
// directory from outside of the project.
func (a *Autoload) Vendored(path string) bool {
	if _, within := hostfs.Within(a.layout.VendorDir, path); within {
		return true
	}
	if _, own := hostfs.Within(a.layout.Dir, path); own {
		return false
	}
	return slices.ContainsFunc(a.links, func(l link) bool {
		_, linked := hostfs.Within(a.layout.VendorDir, l.from)
		_, within := hostfs.Within(l.to, path)
		return linked && within
	})
}

// linkSearch finds the links that directories are reached through. What is below a directory with
// a rule is not looked at, as links there are not followed for the files of the project either.
type linkSearch struct {
	paths *physicalPaths
	ruled map[string]bool
}

func (s linkSearch) look(dir string) (ruled bool, err error) {
	if ruled, seen := s.ruled[dir]; seen {
		return ruled, nil
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return false, nil
	}
	if ruled, err = s.look(parent); err != nil {
		return false, err
	}
	if s.ruled[dir] = ruled; ruled {
		return true, nil
	}
	if at := s.paths.links.physical(parent); at != parent || !s.paths.isDir(dir) {
		_, err = s.paths.resolve(at, filepath.Base(dir))
	}
	return false, err
}

func (s linkSearch) lookAround(file string) error {
	if strings.HasPrefix(file, pharScheme) {
		return nil
	}
	_, err := s.look(filepath.Dir(file))
	return err
}

func (a *Autoload) followLinks(paths *physicalPaths) error {
	s := linkSearch{paths: paths, ruled: map[string]bool{}}
	ruled := a.ruledDirs()
	for _, dirs := range ruled {
		for _, dir := range *dirs {
			if _, err := s.look(dir); err != nil {
				return err
			}
		}
	}
	for _, dirs := range ruled {
		for _, dir := range *dirs {
			s.ruled[dir] = true
		}
	}
	for _, file := range a.files {
		if err := s.lookAround(file); err != nil {
			return err
		}
	}
	for _, file := range a.classMap {
		if err := s.lookAround(file); err != nil {
			return err
		}
	}
	if err := a.classTable.lookAround(s); err != nil {
		return err
	}
	a.links = paths.links
	a.classTable.links = paths.links
	if len(a.links) == 0 {
		return nil
	}
	for _, known := range append(ruled, &a.files, &a.includePaths) {
		for i, p := range *known {
			(*known)[i] = a.links.physical(p)
		}
	}
	for class, file := range a.classMap {
		a.classMap[class] = a.links.physical(file)
	}
	return nil
}

func (a *Autoload) ruledDirs() []*[]string {
	dirs := make([]*[]string, 0, len(a.psr4)+len(a.psr0)+5)
	for i := range a.psr4 {
		dirs = append(dirs, &a.psr4[i].dirs)
	}
	for i := range a.psr0 {
		dirs = append(dirs, &a.psr0[i].dirs)
	}
	return append(dirs, &a.psr4Fallback, &a.psr0Fallback, &a.classPaths)
}

func (t *classTable) lookAround(s linkSearch) error {
	last := entryPath{base: numPathBases}
	for e := range t.live() {
		name := strings.LastIndexByte(t.text(e.file), token.CharSlash)
		if e.phar || name <= 0 {
			continue
		}
		dir := entryPath{at: span{e.file.start, e.file.start + uint32(name)}, base: e.base}
		if dir.base == last.base && t.text(dir.at) == t.text(last.at) {
			continue
		}
		last = dir
		if _, err := s.look(t.dirs.resolve(dir, t.src)); err != nil {
			return err
		}
	}
	return nil
}
