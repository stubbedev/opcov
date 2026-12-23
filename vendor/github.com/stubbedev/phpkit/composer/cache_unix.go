//go:build !windows && !darwin

package composer

const (
	xdgCacheEnv = "XDG_CACHE_HOME"
	xdgCacheDir = slash + ".cache"
)

func (l *locator) platformCacheDir(home, user string, xdg bool) string {
	legacy := home + slash + cacheSubdir
	if home == user+legacyHomeDir && l.isDir(legacy) {
		return legacy
	}
	if !xdg {
		return legacy
	}
	cache, ok := l.env.truthy(xdgCacheEnv)
	if !ok {
		cache = user + xdgCacheDir
	}
	return cache + xdgComposerDir
}
