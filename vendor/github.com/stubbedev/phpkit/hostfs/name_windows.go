package hostfs

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	uncElement = "UNC"
	volumeRoot = `\`
)

// Name gives the name that an absolute path has in the fs.FS that OS gives: with slashes,
// and UNC/ for a share.
func Name(abs string) string {
	volume := filepath.VolumeName(abs)
	rest := filepath.ToSlash(abs[len(volume):])
	if share, ok := strings.CutPrefix(volume, UNCPrefix); ok {
		volume = path.Join(uncElement, filepath.ToSlash(share))
	}
	return path.Join(volume, strings.TrimPrefix(rest, token.TextPathSeparator))
}

// Abs gives the path of what Name named.
func Abs(name string) string {
	first, rest, _ := strings.Cut(name, token.TextPathSeparator)
	if first == uncElement {
		return UNCPrefix + filepath.FromSlash(rest)
	}
	return filepath.Join(first+volumeRoot, filepath.FromSlash(rest))
}
