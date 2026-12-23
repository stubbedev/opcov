package composer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const maxSymlinks = 40

type physicalPaths struct {
	fsys fs.FS
	dirs map[string]bool
}

func newPhysicalPaths(fsys fs.FS) physicalPaths { return physicalPaths{fsys, map[string]bool{}} }

func (r physicalPaths) resolve(base, p string) (string, error) {
	resolved := base
	if root, rest, ok := rootOf(p, base); ok {
		resolved, p = root, rest
	}
	pending := splitPath(p)
	for links := 0; len(pending) > 0; {
		name := pending[0]
		pending = pending[1:]
		switch name {
		case token.TextCurrentDir:
			continue
		case token.TextParentDir:
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, name)
		if r.dirs[next] {
			resolved = next
			continue
		}
		info, err := fs.Lstat(r.fsys, hostfs.Name(next))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return unresolved(next, pending), nil
		case err != nil:
			return token.TextNone, fmt.Errorf(errResolving, next, err)
		case info.Mode()&fs.ModeSymlink == 0 && !info.IsDir() && len(pending) > 0:
			return unresolved(next, pending), nil
		case info.Mode()&fs.ModeSymlink == 0:
			r.dirs[next] = info.IsDir()
			resolved = next
			continue
		}
		if links++; links > maxSymlinks {
			return unresolved(next, pending), nil
		}
		target, err := fs.ReadLink(r.fsys, hostfs.Name(next))
		if err != nil {
			return token.TextNone, fmt.Errorf(errResolving, next, err)
		}
		if root, rest, ok := rootOf(target, resolved); ok {
			resolved, target = root, rest
		}
		pending = append(splitPath(target), pending...)
	}
	return resolved, nil
}

func unresolved(prefix string, rest []string) string {
	return filepath.Join(append([]string{prefix}, rest...)...)
}

func rootOf(p, ref string) (string, string, bool) {
	volume := filepath.VolumeName(p)
	rest := p[len(volume):]
	if rest == token.TextNone || !os.IsPathSeparator(rest[0]) {
		return token.TextNone, p, false
	}
	if volume == token.TextNone {
		volume = filepath.VolumeName(ref)
	}
	return volume + string(filepath.Separator), rest, true
}

func splitPath(p string) []string { return strings.FieldsFunc(p, isSeparator) }

func isSeparator(r rune) bool { return r < utf8.RuneSelf && os.IsPathSeparator(uint8(r)) }
