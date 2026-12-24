package canonical

import (
	"errors"
	"io/fs"
	"path/filepath"
)

const Verb = "resolve"

func Existing(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func Path(path string) (string, bool, error) {
	resolved, err := Existing(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return resolved, err == nil, err
}

func Physical(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, found, err := Path(absolute)
	if err != nil || found {
		return resolved, err
	}
	parent := filepath.Dir(absolute)
	if parent == absolute {
		return absolute, nil
	}
	directory, err := Physical(parent)
	return filepath.Join(directory, filepath.Base(absolute)), err
}
