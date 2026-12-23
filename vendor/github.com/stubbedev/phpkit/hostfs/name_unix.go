//go:build !windows

package hostfs

import (
	"path/filepath"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	root = string(filepath.Separator)
)

func Name(abs string) string {
	if abs == root {
		return token.TextCurrentDir
	}
	return strings.TrimPrefix(abs, root)
}

func Abs(name string) string {
	if name == token.TextCurrentDir {
		return root
	}
	return root + name
}
