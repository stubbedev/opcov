package discovery

import (
	"path/filepath"
	"strings"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

const (
	bootstrapCacheDir     = "bootstrap/cache/"
	ConfigCache           = bootstrapCacheDir + "config" + token.TextSourceExtension
	ConfigCacheVariable   = "APP_CONFIG_CACHE"
	ServicesCache         = bootstrapCacheDir + "services" + token.TextSourceExtension
	ServicesCacheVariable = "APP_SERVICES_CACHE"
	PackagesCache         = bootstrapCacheDir + "packages" + token.TextSourceExtension
	PackagesCacheVariable = "APP_PACKAGES_CACHE"
	RoutesCache           = bootstrapCacheDir + "routes-v7" + token.TextSourceExtension
	RoutesCacheVariable   = "APP_ROUTES_CACHE"
	EventsCache           = bootstrapCacheDir + "events" + token.TextSourceExtension
	EventsCacheVariable   = "APP_EVENTS_CACHE"
	absolutePathPrefixes  = token.TextPathSeparator + token.TextNamespaceSeparator
)

type bootstrapCache struct{ variable, file string }

func ConfigCachePath(root string, env func(name string) (string, bool)) string {
	return bootstrapCache{ConfigCacheVariable, ConfigCache}.path(root, env)
}

func ServicesCachePath(root string, env func(name string) (string, bool)) string {
	return bootstrapCache{ServicesCacheVariable, ServicesCache}.path(root, env)
}

func PackagesCachePath(root string, env func(name string) (string, bool)) string {
	return bootstrapCache{PackagesCacheVariable, PackagesCache}.path(root, env)
}

func RoutesCachePath(root string, env func(name string) (string, bool)) string {
	return bootstrapCache{RoutesCacheVariable, RoutesCache}.path(root, env)
}

func EventsCachePath(root string, env func(name string) (string, bool)) string {
	return bootstrapCache{EventsCacheVariable, EventsCache}.path(root, env)
}

func (c bootstrapCache) path(root string, env func(name string) (string, bool)) string {
	raw, set := env(c.variable)
	if !set {
		return filepath.Join(root, c.file)
	}
	v := EnvValue(raw)
	path, _ := v.StringCast()
	switch {
	case v.Kind() == consteval.Null:
		return filepath.Join(root, c.file)
	case path != token.TextNone && strings.ContainsRune(absolutePathPrefixes, rune(path[0])):
		return path
	}
	return filepath.Join(root, path)
}
