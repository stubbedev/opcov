package local

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	directory   = ".opcov"
	privateMode = 0o700
	errCreate   = "cannot create %s: %w"
)

func Path(root, name string) string { return filepath.Join(root, directory, name) }

func CreateParent(path string) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, privateMode); err != nil {
		return fmt.Errorf(errCreate, parent, err)
	}
	return nil
}
