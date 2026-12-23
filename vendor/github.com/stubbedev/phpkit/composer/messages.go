package composer

import "errors"

var (
	ErrFormat         = errors.New(msgFormat)
	ErrRule           = errors.New(msgRule)
	ErrManifestDir    = errors.New(msgManifestDir)
	ErrSetting        = errors.New(msgSetting)
	ErrEnvironment    = errors.New(msgEnvironment)
	ErrSchema         = errors.New(msgSchema)
	ErrConfigSource   = errors.New(msgConfigSource)
	ErrRootPackage    = errors.New(msgRootPackage)
	errNotGenerated   = errors.New(msgNotGenerated)
	errNotPHPArray    = errors.New(msgNotPHPArray)
	errMissingField   = errors.New(msgMissingField)
	errNotCertificate = errors.New(msgNotCertificate)
	errNotDirectory   = errors.New(msgNotDirectory)
	errNotReadable    = errors.New(msgNotReadable)
)

const (
	msgFormat        = "not in the form Composer writes"
	msgNotGenerated  = "no generated autoload maps"
	msgRule          = "not a rule Composer's ClassLoader accepts"
	msgManifestDir   = "a directory where Composer needs a composer.json"
	msgSetting       = "not a config setting phpkit evaluates as Composer does"
	msgEnvironment   = "an environment Composer refuses to run in"
	msgSchema        = "a composer.json that does not match Composer's JSON schema"
	msgConfigSource  = "a config file Composer cannot merge"
	msgRootPackage   = "a composer.json whose root package Composer refuses to load"
	msgRootTypeError = "a TypeError"

	msgPackageNameForm     = "not a vendor name, a slash and a package name, each of words separated by -, . or _"
	msgPackageNameReserved = "reserved"
	msgPackageNameJSON     = "ending in .json"
	msgPackageNameUpper    = "not lower case"
	msgNotPHPArray         = "not a JSON object or array"
	msgMissingField        = "no such field"
	msgNotCertificate      = "no certificate OpenSSL can parse"
	msgNotDirectory        = "not a directory"
	msgNotReadable         = "not a readable file"
)

const (
	errDecoding     = "decoding %s: %w"
	errNotMap       = "%s does not return a constant array: %w"
	errEntry        = "%s: entry %q: %w"
	errNotAbsolute  = "project dir %s is not an absolute path"
	errManifestDir  = "environment variable %s names %s: %w"
	errPrefix       = "PSR-4 prefix %q does not end with a namespace separator: %w"
	errRelativeDir  = "dir %s of PSR-4 prefix %q is not an absolute path: %w"
	errRelativeFile = "file %s of class %s is not an absolute path: %w"

	errSettingCycle    = "config setting %s refers to itself: %w"
	errSettingArray    = "config setting %s is an array, which Composer cannot convert to a string: %w"
	errSettingInvalid  = "config setting %s holds %v, which Composer rejects: %w"
	errSettingMerge    = "config setting %s holds a value Composer cannot merge: %w"
	errSettingIntKey   = "config setting %s is an integer array key, which Composer cannot merge: %w"
	errSettingValue    = "config setting %s holds a value Composer cannot decode: %w"
	errEnvInvalid      = "environment variable %s holds %q, which Composer rejects: %w"
	errEnvAuth         = "environment variable %s: %w: %w"
	errConfigFile      = "%s: %w: %w"
	errInFile          = "%s: %w"
	errNoHome          = "neither %s nor %s names the Composer home directory: %w"
	errNoUserDirectory = "expanding ~: %s is not set and the passwd entry is not found: %w: %w"
	errNoUserProfile   = "expanding ~: neither %s nor %s is set: %w"
	errResolving       = "resolving %s: %w"
	errPackageName     = "package name %q is %s"
	errRootName        = "root package name: %w: %w"
	errSelfRequire     = "root package %s requires itself in %s: %w"
	errLinkName        = "%s: %w: %w"
	errVersionString   = "version %q is not a version Composer can normalize"
	errConstraint      = "version constraint %q: Composer cannot parse %q"
	errRootVersion     = "root package version: %w: %w"
	errLinkConstraint  = "%s %s: %w: %w"
	errLinkKeyType     = "%s: package name %s is an integer array key, which Composer rejects with %w: %w"
	errAliasForm       = "%s %s: alias %q is not of the form \"exact-version as other-exact-version\": %w"
	errAlias           = "%s %s: alias: %w: %w"
	errBranchAliasType = "extra.branch-alias %s: a target that is not a string makes Composer's getBranchAlias() raise %w: %w"
	errSetterType      = "%s: a value that is not a string makes Composer's ArrayLoader raise %w: %w"
	errLinkList        = "%s: package name 0 turns Composer's link map into a list, which its error handler rejects: %w"
	errCAFile          = "config setting %s: %w, which Composer's HTTP downloader refuses: %w"
	errAuthEntry       = "config setting %s holds %s for %s, which Composer cannot load as credentials: %w"
	errAuthDomains     = "config setting %s is not an array, which Composer needs to load %s: %w"
)
