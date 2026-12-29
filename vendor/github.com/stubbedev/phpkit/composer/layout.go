package composer

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const (
	manifestEnv         = "COMPOSER"
	HomeEnv             = "COMPOSER_HOME"
	userHomeEnv         = "HOME"
	cacheDirEnv         = "COMPOSER_CACHE_DIR"
	globalConfigFile    = "config.json"
	authFile            = "auth.json"
	authEnv             = "COMPOSER_AUTH"
	defaultManifest     = "composer.json"
	manifestExtension   = ".json"
	lockExtension       = ".lock"
	defaultVendorDir    = "vendor"
	cacheSubdir         = "cache"
	userHomePrefix      = "~" + slash
	slash               = token.TextPathSeparator
	backslash           = string(rune(token.CharBackslash))
	envReferencePattern = `^(?:\$(\w+)|%(\w+)%)`
)

var envReference = lazyRegexp(envReferencePattern)

// Layout is where Composer keeps the files of a project.
type Layout struct {
	Dir             string
	VendorDir       string
	Manifest        string
	GlobalConfig    string
	globalAuth      string
	localAuth       string
	cafile          string
	capath          string
	globalManifest  string
	globalLocalAuth string
	globalCafile    string
	globalCapath    string
	probes          probes
	envNames        string
	envPrefixes     string
}

type probes [numProbes]string

// Lock is the path of the composer.lock that belongs to the manifest, whether it exists or
// not.
func (l Layout) Lock() string {
	if base, ok := strings.CutSuffix(l.Manifest, manifestExtension); ok {
		return base + lockExtension
	}
	return l.Manifest + lockExtension
}

// Inputs gives the files whose change may change what Load gives, also those that do not
// exist.
func (l Layout) Inputs() []string {
	inputs := make([]string, 0, 10+numProbes+int(numGenerated))
	inputs = append(inputs, l.Manifest)
	for _, probe := range l.probes {
		if probe != token.TextNone {
			inputs = append(inputs, probe)
		}
	}
	inputs = append(inputs, l.GlobalConfig, l.globalAuth, l.localAuth)
	for _, optional := range [...]string{l.cafile, l.capath, l.globalManifest, l.globalLocalAuth, l.globalCafile, l.globalCapath} {
		if optional != token.TextNone {
			inputs = append(inputs, optional)
		}
	}
	maps := mapsDir(l.VendorDir)
	for f := range numGenerated {
		inputs = append(inputs, f.in(maps))
	}
	return inputs
}

// EnvInputs gives the environment variables whose change may change the layout.
func (l Layout) EnvInputs() EnvInputs {
	return EnvInputs{Names: unpackEnvNames(l.envNames), Prefixes: unpackEnvNames(l.envPrefixes)}
}

// Locate finds the manifest and the vendor directory of a project as Composer does, with its
// environment variables and global configuration.
func Locate(host Host, dir string) (Layout, error) {
	layout, _, err := LocateRules(host, dir)
	return layout, err
}

// LocateRules is Locate that also gives the rules of the manifest, of which the paths are as
// it states them: Autoload.Root has them without symbolic links.
func LocateRules(host Host, dir string) (Layout, RootRules, error) {
	layout, m, _, err := locate(host, dir)
	if err != nil {
		return layout, RootRules{}, err
	}
	return layout, m.root(layout.Dir), nil
}

func locate(host Host, dir string) (Layout, manifest, *physicalPaths, error) {
	if !filepath.IsAbs(dir) {
		return Layout{}, manifest{}, nil, fmt.Errorf(errNotAbsolute, dir)
	}
	paths := newPhysicalPaths(host.FS)
	dir, err := paths.resolve(dir, dir)
	if err != nil {
		return Layout{}, manifest{}, nil, err
	}
	l := &locator{host: host, paths: paths, env: &envReads{env: host.Environ}, dir: dir}
	name, fromEnv, err := l.manifestName()
	if err != nil {
		return Layout{}, manifest{}, nil, err
	}
	m, data, err := readManifest(host.FS, name)
	if err != nil && fromEnv && hostfs.IsDir(host.FS, name) {
		err = fmt.Errorf(errManifestDir, manifestEnv, name, ErrManifestDir)
	}
	if err != nil {
		return Layout{}, m, nil, err
	}
	l.manifest = m
	if err := l.createConfig(); err != nil {
		return Layout{}, m, nil, err
	}
	created := maps.Clone(l.config)
	realManifest, err := paths.resolve(filepath.Dir(name), filepath.Base(name))
	if err != nil {
		return Layout{}, m, nil, err
	}
	if err := l.mergeProject(filepath.Join(filepath.Dir(realManifest), authFile)); err != nil {
		return Layout{}, m, nil, err
	}
	vendorDir, err := l.vendorDir()
	if err != nil {
		return Layout{}, m, nil, err
	}
	if err := l.createHTTPDownloader(); err != nil {
		return Layout{}, m, nil, err
	}
	if err := checkRootPackage(data, projectRootVersion(l.env)); err != nil {
		return Layout{}, m, nil, fmt.Errorf(errInFile, name, err)
	}
	if err := l.createInstallers(); err != nil {
		return Layout{}, m, nil, err
	}
	if err := l.checkGlobalComposer(created, filepath.Dir(name)); err != nil {
		return Layout{}, m, nil, err
	}
	layout := Layout{
		Dir: l.dir, VendorDir: vendorDir, Manifest: name, GlobalConfig: l.global,
		globalAuth: l.globalAuth, localAuth: l.localAuth, cafile: l.cafile, capath: l.capath, globalManifest: l.globalManifest,
		globalLocalAuth: l.globalLocalAuth, globalCafile: l.globalCafile, globalCapath: l.globalCapath,
	}
	copy(layout.probes[:], l.probed)
	layout.envNames, layout.envPrefixes = l.env.packed()
	return layout, m, paths, nil
}

type factoryDirs struct {
	home  string
	cache string
	data  string
}

type locator struct {
	host            Host
	paths           *physicalPaths
	env             *envReads
	dir             string
	manifest        manifest
	config          config
	probed          []string
	global          string
	globalAuth      string
	localAuth       string
	cafile          string
	capath          string
	globalManifest  string
	globalLocalAuth string
	globalCafile    string
	globalCapath    string
	evaluating      []string
}

func (l *locator) manifestName() (string, bool, error) {
	v, _ := l.env.get(manifestEnv)
	if v = phpTrim(v); v == token.TextNone {
		return filepath.Join(l.dir, defaultManifest), false, nil
	}
	at := strings.LastIndexFunc(v, isSeparator)
	dir, err := l.paths.resolve(l.dir, v[:at+1])
	return filepath.Join(dir, v[at+1:]), true, err
}

func (l *locator) vendorDir() (string, error) {
	dir, err := l.setting(keyVendorDir)
	if err != nil || configURL().MatchString(dir) {
		return dir, err
	}
	return l.paths.resolve(l.dir, dir)
}

func (l *locator) createConfig() error {
	factory, err := l.factoryDirs()
	if err != nil {
		return err
	}
	l.config = newConfig(factory)
	if l.global, err = l.homeFile(globalConfigFile); err != nil {
		return err
	}
	global, err := readConfigFile(l.host.FS, l.global)
	if err != nil {
		return err
	}
	if err := l.config.merge(global); err != nil {
		return err
	}
	if err := l.evaluateCreatedConfig(); err != nil {
		return err
	}
	if l.globalAuth, err = l.homeFile(authFile); err != nil {
		return err
	}
	auth, err := readAuthFile(l.host.FS, l.globalAuth)
	if err != nil {
		return err
	}
	if err := l.config.merge(auth); err != nil {
		return err
	}
	return l.mergeAuthEnv()
}

func (l *locator) homeFile(name string) (string, error) {
	home, err := l.setting(keyHome)
	if err != nil {
		return token.TextNone, err
	}
	return resolve(l.dir, home+slash+name), nil
}

func (l *locator) mergeProject(localAuth string) error {
	if _, err := l.get(keyHome); err != nil {
		return err
	}
	if err := l.config.merge(withoutHome(l.manifest.Config)); err != nil {
		return err
	}
	l.localAuth = localAuth
	auth, err := readLocalAuthFile(l.host.FS, localAuth)
	if err != nil {
		return err
	}
	if err := l.config.merge(auth); err != nil {
		return err
	}
	return l.mergeAuthEnv()
}

func (l *locator) mergeAuthEnv() error {
	v, ok := l.env.get(authEnv)
	if !ok || v == token.TextNone {
		return nil
	}
	auth, err := decodeAuth([]byte(v))
	if err != nil {
		return fmt.Errorf(errEnvAuth, authEnv, err, ErrEnvironment)
	}
	return l.config.merge(auth)
}

func (l *locator) evaluateCreatedConfig() error {
	protect, err := l.get(keyHtaccessProtect)
	if err != nil {
		return err
	}
	if protect == true {
		return l.evaluate(htaccessProtected...)
	}
	return l.evaluate(keyHome)
}

func (l *locator) evaluate(keys ...string) error {
	for _, key := range keys {
		if _, err := l.get(key); err != nil {
			return err
		}
	}
	return nil
}

func (l *locator) factoryDirs() (factoryDirs, error) {
	if home, ok := l.env.truthy(HomeEnv); ok {
		return factoryDirs{home: home, cache: l.cacheDirOr(func() string { return home + slash + cacheSubdir }), data: home}, nil
	}
	return l.platformDirs()
}

func (l *locator) cacheDirOr(platform func() string) string {
	if v, ok := l.env.truthy(cacheDirEnv); ok {
		return v
	}
	return platform()
}

func (l *locator) expandPath(p string) (string, error) {
	if rest, ok := strings.CutPrefix(p, userHomePrefix); ok {
		user, err := l.userDirectory()
		return user + slash + rest, err
	}
	if m := envReference().FindStringSubmatchIndex(p); m != nil {
		start, end := m[2], m[3]
		if start < 0 {
			start, end = m[4], m[5]
		}
		return l.envValue(p[start:end]) + p[m[1]:], nil
	}
	return p, nil
}

func slashes(p string) string { return strings.ReplaceAll(p, backslash, slash) }
