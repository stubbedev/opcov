package composer

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	userProfileEnv  = "USERPROFILE"
	appDataEnv      = "APPDATA"
	localAppDataEnv = "LOCALAPPDATA"
	appDataHomeDir  = slash + "Composer"
	numProbes       = 0
)

func envKey(name string) string { return strings.ToUpper(name) }

func (l *locator) envValue(name string) string {
	if name == userHomeEnv {
		if v, ok := l.env.truthy(userHomeEnv); ok {
			return v
		}
		name = userProfileEnv
	}
	v, _ := l.env.get(name)
	return v
}

func (l *locator) userDirectory() (string, error) {
	if v, ok := l.env.get(userHomeEnv); ok {
		return v, nil
	}
	if v, ok := l.env.get(userProfileEnv); ok {
		return v, nil
	}
	return token.TextNone, fmt.Errorf(errNoUserProfile, userHomeEnv, userProfileEnv, ErrEnvironment)
}

func (l *locator) platformDirs() (factoryDirs, error) {
	appData, ok := l.env.truthy(appDataEnv)
	if !ok {
		return factoryDirs{}, fmt.Errorf(errNoHome, HomeEnv, appDataEnv, ErrEnvironment)
	}
	home := strings.TrimRight(slashes(appData), slash) + appDataHomeDir
	cache := l.cacheDirOr(func() string {
		cache := home + slash + cacheSubdir
		if local, ok := l.env.truthy(localAppDataEnv); ok {
			cache = local + appDataHomeDir
		}
		return strings.TrimRight(slashes(cache), slash)
	})
	return factoryDirs{home: home, cache: cache, data: home}, nil
}
