package hostfs

import (
	"io/fs"
	"path/filepath"
)

// Visit is called with each path a walk reaches and whether it is a
// directory, and returns false to leave a directory's entries out. The path
// is only valid during the call.
type Visit func(abs string, dir bool) bool

// Walk calls visit for root and every path under it, the entries of each
// directory in byte order. Symbolic links below root are visited, not
// followed.
func Walk(fsys fs.FS, root string, visit Visit) error {
	if _, ok := fsys.(host); ok {
		return walkHost(root, visit)
	}
	return fs.WalkDir(fsys, Name(root), func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !visit(Abs(name), d.IsDir()) && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
}

func appendEntry(dir []byte, name string) []byte {
	if len(dir) > 0 && dir[len(dir)-1] != filepath.Separator {
		dir = append(dir, filepath.Separator)
	}
	return append(dir, name...)
}
