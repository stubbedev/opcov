//go:build !windows

package composer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const (
	xdgPrefix      = "XDG_"
	xdgSystemDir   = "/etc/xdg"
	xdgConfigEnv   = "XDG_CONFIG_HOME"
	xdgDataEnv     = "XDG_DATA_HOME"
	xdgConfigDir   = slash + ".config"
	xdgComposerDir = slash + "composer"
	legacyHomeDir  = slash + ".composer"
	xdgDataDir     = slash + ".local" + slash + "share"
	numXdgProbes   = 1
	numHomeProbes  = 2
	numCacheProbes = 1
	numProbes      = numXdgProbes + numHomeProbes + numCacheProbes
)

func envKey(name string) string { return name }

func (l *locator) envValue(name string) string {
	v, _ := l.env.get(name)
	return v
}

func (l *locator) userDirectory() (string, error) {
	if v, ok := l.env.get(userHomeEnv); ok {
		return v, nil
	}
	home, err := l.host.PasswdHome()
	if err != nil {
		return token.TextNone, fmt.Errorf(errNoUserDirectory, userHomeEnv, err, ErrEnvironment)
	}
	return home, nil
}

func (l *locator) platformDirs() (factoryDirs, error) {
	user, ok := l.env.truthy(userHomeEnv)
	if !ok {
		return factoryDirs{}, fmt.Errorf(errNoHome, HomeEnv, userHomeEnv, ErrEnvironment)
	}
	user = strings.TrimRight(slashes(user), slash)
	xdg := l.useXdg()
	home := l.homeDir(user, xdg)
	cache := l.cacheDirOr(func() string { return l.platformCacheDir(home, user, xdg) })
	if home == user+legacyHomeDir || !xdg {
		return factoryDirs{home: home, cache: cache, data: home}, nil
	}
	data, ok := l.env.truthy(xdgDataEnv)
	if !ok {
		data = user + xdgDataDir
	}
	return factoryDirs{home: home, cache: cache, data: data + xdgComposerDir}, nil
}

func (r *envReads) hasPrefix(prefix string) bool {
	if !slices.Contains(r.prefixes, prefix) {
		r.prefixes = append(r.prefixes, prefix)
	}
	return r.env.HasPrefix(prefix)
}

func (l *locator) useXdg() bool {
	return l.env.hasPrefix(xdgPrefix) || l.isDir(xdgSystemDir)
}

func (l *locator) homeDir(user string, xdg bool) string {
	dirs := make([]string, 0, numHomeProbes)
	if xdg {
		config, ok := l.env.truthy(xdgConfigEnv)
		if !ok {
			config = user + xdgConfigDir
		}
		dirs = append(dirs, config+xdgComposerDir)
	}
	dirs = append(dirs, user+legacyHomeDir)
	for _, dir := range dirs {
		if l.isDir(dir) {
			return dir
		}
	}
	return dirs[0]
}

func (l *locator) isDir(dir string) bool {
	probe := resolve(l.dir, dir)
	l.probed = append(l.probed, probe)
	return hostfs.IsDir(l.host.FS, probe)
}
