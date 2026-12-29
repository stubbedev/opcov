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

// Name gives the name that an absolute path has in the fs.FS that OS gives: the path without
// the leading slash.
func Name(abs string) string {
	if abs == root {
		return token.TextCurrentDir
	}
	return strings.TrimPrefix(abs, root)
}

// Abs gives the path of what Name named.
func Abs(name string) string {
	if name == token.TextCurrentDir {
		return root
	}
	return root + name
}
