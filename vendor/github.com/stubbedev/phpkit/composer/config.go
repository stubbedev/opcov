package composer

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/token"
)

const (
	settingEnvPrefix       = "COMPOSER_"
	settingDirSuffix       = "-dir"
	settingTrimmed         = slash + backslash
	settingRefPattern      = `\{\$(.+)\}`
	configAbsolutePattern  = `(?i)^(?:/|[a-z]:|[a-z0-9.]+://|\\\\)`
	configURLPattern       = `(?i)^[a-z0-9.]+://`
	maxsizePattern         = `(?i)^` + phpSpaces + `*([0-9.]+)` + phpSpaces + `*(?:([kmg])(?:i?b)?)?` + phpSpaces + `*$`
	maxsizeKilo            = "k"
	maxsizeMega            = "m"
	maxsizeGiga            = "g"
	maxsizeUnit            = 1024
	binCompatEnv           = "COMPOSER_BIN_COMPAT"
	discardChangesEnv      = "COMPOSER_DISCARD_CHANGES"
	policyEnv              = "COMPOSER_POLICY"
	discardStash           = "stash"
	envTrue                = "true"
	envOn                  = "on"
	envOff                 = "off"
	keyHome                = "home"
	keyVendorDir           = "vendor-dir"
	keyBinDir              = "bin-dir"
	keyDataDir             = "data-dir"
	keyCacheDir            = "cache-dir"
	keyCacheFilesDir       = "cache-files-dir"
	keyCacheRepoDir        = "cache-repo-dir"
	keyCacheVcsDir         = "cache-vcs-dir"
	keyCafile              = "cafile"
	keyCapath              = "capath"
	keyProcessTimeout      = "process-timeout"
	keyCacheReadOnly       = "cache-read-only"
	keyHtaccessProtect     = "htaccess-protect"
	keyDisableTLS          = "disable-tls"
	keySecureHTTP          = "secure-http"
	keyUseGithubAPI        = "use-github-api"
	keyLock                = "lock"
	keySourceFallback      = "source-fallback"
	keyStrictPSRAutoloader = "strict-psr-autoloader"
	keyCacheTTL            = "cache-ttl"
	keyCacheFilesMaxsize   = "cache-files-maxsize"
	keyCacheFilesTTL       = "cache-files-ttl"
	keyBinCompat           = "bin-compat"
	keyDiscardChanges      = "discard-changes"
	keyGithubProtocols     = "github-protocols"
	keyAutoloaderSuffix    = "autoloader-suffix"
	keyAudit               = "audit"
	keyAuditIgnore         = "ignore"
	keyPolicy              = "policy"
	keyPreferredInstall    = "preferred-install"
	keyBitbucketOAuth      = "bitbucket-oauth"
	keyGithubOAuth         = "github-oauth"
	keyGitlabOAuth         = "gitlab-oauth"
	keyGitlabToken         = "gitlab-token"
	keyHTTPBasic           = "http-basic"
	keyBearer              = "bearer"
	keyCustomHeaders       = "custom-headers"
	keyClientCertificate   = "client-certificate"
	keyForgejoToken        = "forgejo-token"
	keyGitlabDomains       = "gitlab-domains"
	keyGithubDomains       = "github-domains"
	keyForgejoDomains      = "forgejo-domains"
	binCompatAuto          = "auto"
	binCompatFull          = "full"
	binCompatProxy         = "proxy"
	binCompatSymlink       = "symlink"
	defaultConfig          = `{
		"process-timeout": 300,
		"use-include-path": false,
		"allow-plugins": [],
		"use-parent-dir": "prompt",
		"preferred-install": "dist",
		"audit": {"ignore": [], "abandoned": "fail"},
		"policy": true,
		"notify-on-install": true,
		"github-protocols": ["https", "ssh", "git"],
		"gitlab-protocol": null,
		"vendor-dir": "vendor",
		"bin-dir": "{$vendor-dir}/bin",
		"cache-dir": "{$home}/cache",
		"data-dir": "{$home}",
		"cache-files-dir": "{$cache-dir}/files",
		"cache-repo-dir": "{$cache-dir}/repo",
		"cache-vcs-dir": "{$cache-dir}/vcs",
		"cache-ttl": 15552000,
		"cache-files-ttl": null,
		"cache-files-maxsize": "300MiB",
		"cache-read-only": false,
		"bin-compat": "auto",
		"discard-changes": false,
		"autoloader-suffix": null,
		"sort-packages": false,
		"optimize-autoloader": false,
		"strict-psr-autoloader": false,
		"classmap-authoritative": false,
		"apcu-autoloader": false,
		"prepend-autoloader": true,
		"update-with-minimal-changes": false,
		"github-domains": ["github.com"],
		"bitbucket-expose-hostname": true,
		"disable-tls": false,
		"secure-http": true,
		"secure-svn-domains": [],
		"cafile": null,
		"capath": null,
		"github-expose-hostname": true,
		"gitlab-domains": ["gitlab.com"],
		"store-auths": "prompt",
		"platform": [],
		"archive-format": "tar",
		"archive-dir": ".",
		"htaccess-protect": true,
		"use-github-api": true,
		"lock": true,
		"platform-check": "php-only",
		"bitbucket-oauth": [],
		"github-oauth": [],
		"gitlab-oauth": [],
		"gitlab-token": [],
		"http-basic": [],
		"bearer": [],
		"custom-headers": [],
		"bump-after-update": false,
		"allow-missing-requirements": false,
		"client-certificate": [],
		"forgejo-domains": ["codeberg.org"],
		"forgejo-token": [],
		"source-fallback": false
	}`
)

var (
	settingRef     = lazyRegexp(settingRefPattern)
	configAbsolute = lazyRegexp(configAbsolutePattern)
	configURL      = lazyRegexp(configURLPattern)
	maxsize        = lazyRegexp(maxsizePattern)
	defaults       = sync.OnceValue(decodeDefaults)
)

var (
	credentialSettings = []string{
		keyBitbucketOAuth, keyGithubOAuth, keyGitlabOAuth, keyGitlabToken, keyForgejoToken, keyHTTPBasic, keyBearer,
		keyCustomHeaders, keyClientCertificate,
	}
	arrayMergedSettings  = slices.Concat(credentialSettings, []string{keyGitlabDomains, keyGithubDomains, keyAudit})
	binCompatValues      = []string{binCompatAuto, binCompatFull, binCompatProxy, binCompatSymlink}
	discardChangesValues = []string{discardStash, envTrue, phpFalse, phpTrue, phpZero}
	boolEnvValues        = []string{phpZero, phpTrue, phpFalse, envTrue, envOff, envOn}
	boolEnvTrue          = []string{phpTrue, envTrue, envOn}
	htaccessProtected    = []string{keyHome, keyCacheDir, keyDataDir}
	authSettings         = slices.Concat(credentialSettings, []string{keyGithubDomains, keyGitlabDomains, keyForgejoDomains})
)

type config map[string]any

func decodeDefaults() config {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(defaultConfig), &raw); err != nil {
		panic(err)
	}
	c := make(config, len(raw))
	for key, v := range raw {
		value, err := decodePHP(v)
		if err != nil {
			panic(err)
		}
		c[key] = value
	}
	return c
}

func newConfig(factory factoryDirs) config {
	c := maps.Clone(defaults())
	c[keyHome], c[keyCacheDir], c[keyDataDir] = factory.home, factory.cache, factory.data
	return c
}

func (c config) merge(settings map[string]json.RawMessage) error {
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if phpIntKey(key) {
			return fmt.Errorf(errSettingIntKey, key, ErrSetting)
		}
		raw := settings[key]
		v, err := decodePHP(raw)
		if err != nil {
			return fmt.Errorf(errSettingValue, key, err)
		}
		if c[key], err = c.merged(key, v, raw); err != nil {
			return err
		}
	}
	return nil
}

func (c config) merged(key string, v any, raw json.RawMessage) (any, error) {
	old := c[key]
	_, oldArray := old.(phpArray)
	_, array := v.(phpArray)
	switch {
	case slices.Contains(arrayMergedSettings, key):
		if !array || key == keyAudit && !auditIgnoreMerges(raw) {
			return nil, fmt.Errorf(errSettingMerge, key, ErrSetting)
		}
		if slices.Contains(credentialSettings, key) {
			merged, err := mergeCredentials(old, raw)
			if err != nil {
				return nil, fmt.Errorf(errSettingValue, key, err)
			}
			return merged, nil
		}
	case key == keyPreferredInstall && old != nil && (array || oldArray):
		if !stringOrArray(v) || !stringOrArray(old) {
			return nil, fmt.Errorf(errSettingMerge, key, ErrSetting)
		}
		if !array {
			return old, nil
		}
	case key == keyPolicy:
		if v == true || array {
			return phpCount(0), nil
		}
		if v != false {
			return old, nil
		}
	}
	return v, nil
}

func auditIgnoreMerges(raw json.RawMessage) bool {
	var audit map[string]json.RawMessage
	if json.Unmarshal(raw, &audit) != nil {
		return true
	}
	ignore, ok := audit[keyAuditIgnore]
	if !ok {
		return true
	}
	v, err := decodePHP(ignore)
	_, array := v.(phpArray)
	return err == nil && (v == nil || array)
}

func stringOrArray(v any) bool {
	switch v.(type) {
	case string, phpArray:
		return true
	}
	return false
}

func (l *locator) createHTTPDownloader() error {
	if err := l.loadCredentials(); err != nil {
		return err
	}
	if err := requireSetting[int64](l, keyProcessTimeout); err != nil {
		return err
	}
	disabled, err := l.get(keyDisableTLS)
	if err != nil {
		return err
	}
	if disabled != true {
		return l.checkTLS()
	}
	return nil
}

func (l *locator) createInstallers() error {
	ttl, err := l.get(keyCacheFilesTTL)
	if err != nil {
		return err
	}
	if ttl.(int64) > 0 {
		if err := l.evaluate(keyCacheFilesDir, keyCacheReadOnly); err != nil {
			return err
		}
	}
	if err := l.evaluate(keyPreferredInstall, keyBinDir); err != nil {
		return err
	}
	return requireSetting[string](l, keyBinCompat)
}

func requireSetting[T any](l *locator, key string) error {
	v, err := l.get(key)
	if err != nil {
		return err
	}
	if _, ok := v.(T); !ok {
		return fmt.Errorf(errSettingInvalid, key, v, ErrSetting)
	}
	return nil
}

func (l *locator) setting(key string) (string, error) {
	v, err := l.get(key)
	if err != nil {
		return token.TextNone, err
	}
	s, ok := phpString(v)
	if !ok {
		return token.TextNone, fmt.Errorf(errSettingArray, key, ErrSetting)
	}
	return s, nil
}

func (l *locator) get(key string) (any, error) {
	if slices.Contains(l.evaluating, key) {
		return nil, fmt.Errorf(errSettingCycle, key, ErrSetting)
	}
	l.evaluating = append(l.evaluating, key)
	defer func() { l.evaluating = l.evaluating[:len(l.evaluating)-1] }()
	v := l.config[key]
	switch key {
	case keyVendorDir, keyBinDir, keyDataDir, keyCacheDir, keyCacheFilesDir, keyCacheRepoDir, keyCacheVcsDir, keyCafile, keyCapath:
		return l.pathSetting(key)
	case keyProcessTimeout:
		if env, ok := l.env.get(settingEnv(key)); ok {
			return max(0, phpStringInt(env)), nil
		}
		return phpMaxZero(v), nil
	case keyCacheReadOnly, keyHtaccessProtect:
		if env, ok := l.env.get(settingEnv(key)); ok {
			return phpFlag(env), nil
		}
		return phpFlag(v), nil
	case keyDisableTLS, keyUseGithubAPI, keyLock, keySourceFallback, keyStrictPSRAutoloader:
		return phpFlag(v), nil
	case keySecureHTTP:
		disabled, err := l.get(keyDisableTLS)
		return disabled != true && phpFlag(v), err
	case keyCacheTTL:
		return nonNegativeInt(key, v)
	case keyCacheFilesMaxsize:
		return l.cacheFilesMaxsize(v)
	case keyCacheFilesTTL:
		if v != nil {
			return nonNegativeInt(key, v)
		}
		return l.get(keyCacheTTL)
	case keyHome:
		return l.home(v)
	case keyBinCompat:
		return l.binCompat(v)
	case keyDiscardChanges:
		return l.discardChanges(v)
	case keyGithubProtocols:
		return nil, fmt.Errorf(errSettingArray, key, ErrSetting)
	case keyAutoloaderSuffix:
		if v == token.TextNone {
			return nil, nil
		}
	case keyPolicy:
		return l.policy(v)
	}
	if s, ok := v.(string); ok {
		return l.process(s)
	}
	return v, nil
}

func settingEnv(key string) string {
	return settingEnvPrefix + strings.ToUpper(strings.ReplaceAll(key, string(rune(token.CharMinus)), string(rune(token.CharUnderscore))))
}

func (l *locator) pathSetting(key string) (string, error) {
	v := l.config[key]
	if env, ok := l.env.get(settingEnv(key)); ok {
		v = env
	}
	if s, ok := v.(string); ok {
		processed, err := l.process(s)
		if err != nil {
			return token.TextNone, err
		}
		v = processed
	}
	s, ok := phpString(v)
	if !ok {
		return token.TextNone, fmt.Errorf(errSettingArray, key, ErrSetting)
	}
	s, err := l.expandPath(strings.TrimRight(s, settingTrimmed))
	if err != nil || !strings.HasSuffix(key, settingDirSuffix) {
		return s, err
	}
	return configRealpath(l.dir, s), nil
}

func configRealpath(base, p string) string {
	if configAbsolute().MatchString(p) {
		return p
	}
	return base + slash + p
}

func nonNegativeInt(key string, v any) (int64, error) {
	n, ok := phpInt(v)
	if !ok {
		return 0, fmt.Errorf(errSettingInvalid, key, v, ErrSetting)
	}
	return max(0, n), nil
}

func (l *locator) cacheFilesMaxsize(v any) (int64, error) {
	s, ok := phpString(v)
	if !ok {
		return 0, fmt.Errorf(errSettingArray, keyCacheFilesMaxsize, ErrSetting)
	}
	m := maxsize().FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf(errSettingInvalid, keyCacheFilesMaxsize, s, ErrSetting)
	}
	size := 0.0
	if num := phpNumeric().FindStringSubmatch(m[1]); num != nil {
		size, _ = parseFloat(num[1])
	}
	switch strings.ToLower(m[2]) {
	case maxsizeGiga:
		size *= maxsizeUnit * maxsizeUnit * maxsizeUnit
	case maxsizeMega:
		size *= maxsizeUnit * maxsizeUnit
	case maxsizeKilo:
		size *= maxsizeUnit
	}
	return nonNegativeInt(keyCacheFilesMaxsize, size)
}

func (l *locator) home(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return token.TextNone, fmt.Errorf(errSettingInvalid, keyHome, v, ErrSetting)
	}
	s, err := l.expandPath(s)
	if err != nil {
		return token.TextNone, err
	}
	s, err = l.process(s)
	return strings.TrimRight(s, settingTrimmed), err
}

func (l *locator) binCompat(v any) (any, error) {
	if env, ok := l.env.truthy(binCompatEnv); ok {
		v = env
	}
	if s, ok := v.(string); v == true || ok && slices.Contains(binCompatValues, s) {
		return v, nil
	}
	return nil, fmt.Errorf(errSettingInvalid, keyBinCompat, v, ErrSetting)
}

func (l *locator) discardChanges(v any) (any, error) {
	env, ok := l.env.get(discardChangesEnv)
	switch {
	case !ok:
	case !slices.Contains(discardChangesValues, env):
		return nil, fmt.Errorf(errEnvInvalid, discardChangesEnv, env, ErrSetting)
	case env == discardStash:
		return env, nil
	default:
		return phpFlag(env), nil
	}
	switch v {
	case true, false, discardStash:
		return v, nil
	}
	return nil, fmt.Errorf(errSettingInvalid, keyDiscardChanges, v, ErrSetting)
}

func (l *locator) policy(v any) (any, error) {
	env, ok := l.env.get(policyEnv)
	switch {
	case !ok || env == token.TextNone:
		return v, nil
	case !slices.Contains(boolEnvValues, env):
		return nil, fmt.Errorf(errEnvInvalid, policyEnv, env, ErrSetting)
	case !slices.Contains(boolEnvTrue, env):
		return false, nil
	case v == false:
		return true, nil
	}
	return v, nil
}

func (l *locator) process(v string) (string, error) {
	refs := settingRef().FindAllStringSubmatchIndex(v, -1)
	if refs == nil {
		return v, nil
	}
	var b strings.Builder
	last := 0
	for _, ref := range refs {
		key := v[ref[2]:ref[3]]
		value, err := l.setting(key)
		if err != nil {
			return token.TextNone, err
		}
		b.WriteString(v[last:ref[0]])
		b.WriteString(value)
		last = ref[1]
	}
	b.WriteString(v[last:])
	return b.String(), nil
}
