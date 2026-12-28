//go:build !linux

package hostfs

import (
	"os"

	memory "github.com/stubbedev/memory-go"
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
		if visit(memory.BorrowString(path), e.IsDir()) && e.IsDir() {
			if err := walkDir(path, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
