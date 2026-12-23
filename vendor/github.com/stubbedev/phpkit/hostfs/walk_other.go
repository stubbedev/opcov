//go:build !linux

package hostfs

import (
	"os"
	"unsafe"
)

func walkHost(root string, visit Visit) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !visit(root, info.IsDir()) || !info.IsDir() {
		return nil
	}
	return walkDir([]byte(root), visit)
}

func walkDir(dir []byte, visit Visit) error {
	entries, err := os.ReadDir(string(dir))
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := appendEntry(dir, e.Name())
		if visit(unsafe.String(unsafe.SliceData(path), len(path)), e.IsDir()) && e.IsDir() { //nolint:gosec // the path is not changed while visit runs
			if err := walkDir(path, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
