package composer

const cachesDir = slash + "Library" + slash + "Caches"

func (l *locator) platformCacheDir(_, user string, _ bool) string {
	return user + cachesDir + xdgComposerDir
}
