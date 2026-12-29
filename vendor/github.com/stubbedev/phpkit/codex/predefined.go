package codex

import (
	"math"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	constantPHPVersion          = "PHP_VERSION"
	constantPHPMajorVersion     = "PHP_MAJOR_VERSION"
	constantPHPMinorVersion     = "PHP_MINOR_VERSION"
	constantPHPReleaseVersion   = "PHP_RELEASE_VERSION"
	ConstantPHPVersionID        = "PHP_VERSION_ID"
	constantPHPBuildDate        = "PHP_BUILD_DATE"
	constantPHPBuildProvider    = "PHP_BUILD_PROVIDER"
	constantPHPZTS              = "PHP_ZTS"
	constantPHPDebug            = "PHP_DEBUG"
	constantPHPMaxPathLen       = "PHP_MAXPATHLEN"
	constantPHPOS               = "PHP_OS"
	constantPHPOSFamily         = "PHP_OS_FAMILY"
	constantPHPSAPI             = "PHP_SAPI"
	constantPHPIntMax           = "PHP_INT_MAX"
	constantPHPIntMin           = "PHP_INT_MIN"
	constantPHPIntSize          = "PHP_INT_SIZE"
	constantPHPFloatDig         = "PHP_FLOAT_DIG"
	constantPHPExtensionDir     = "PHP_EXTENSION_DIR"
	constantPHPPrefix           = "PHP_PREFIX"
	constantPHPBinDir           = "PHP_BINDIR"
	constantPHPSBinDir          = "PHP_SBINDIR"
	constantPHPBinary           = "PHP_BINARY"
	constantPHPManDir           = "PHP_MANDIR"
	constantPHPLibDir           = "PHP_LIBDIR"
	constantPHPDataDir          = "PHP_DATADIR"
	constantPHPSysConfDir       = "PHP_SYSCONFDIR"
	constantPHPLocalStateDir    = "PHP_LOCALSTATEDIR"
	constantPHPConfigFilePath   = "PHP_CONFIG_FILE_PATH"
	constantPHPShlibSuffix      = "PHP_SHLIB_SUFFIX"
	constantPHPFDSetSize        = "PHP_FD_SETSIZE"
	constantCompilerHaltOffset  = "__COMPILER_HALT_OFFSET__"
	constantWindowsVersionMajor = "PHP_WINDOWS_VERSION_MAJOR"
	constantWindowsVersionMinor = "PHP_WINDOWS_VERSION_MINOR"
	constantWindowsVersionBuild = "PHP_WINDOWS_VERSION_BUILD"
	constantIconvImpl           = "ICONV_IMPL"
	constantLibXMLVersion       = "LIBXML_VERSION"
	constantLibXMLDottedVersion = "LIBXML_DOTTED_VERSION"
	constantOpenSSLVersion      = "OPENSSL_VERSION_NUMBER"
	constantPCREVersion         = "PCRE_VERSION"
	constantStdin               = "STDIN"
	constantStdout              = "STDOUT"
	constantStderr              = "STDERR"
	constantPHPExtraVersion     = "PHP_EXTRA_VERSION"
	constantPHPFloatEpsilon     = "PHP_FLOAT_EPSILON"
	constantPHPFloatMin         = "PHP_FLOAT_MIN"
	constantPHPFloatMax         = "PHP_FLOAT_MAX"
	constantDefaultIncludePath  = "DEFAULT_INCLUDE_PATH"
	constantPearInstallDir      = "PEAR_INSTALL_DIR"
	constantPearExtensionDir    = "PEAR_EXTENSION_DIR"
	constantPHPConfigScanDir    = "PHP_CONFIG_FILE_SCAN_DIR"
	constantZendDebugBuild      = "ZEND_DEBUG_BUILD"
	constantZendThreadSafe      = "ZEND_THREAD_SAFE"
	constantErrorAll            = "E_ALL"

	osFamilyWindows = "Windows"
	osFamilyBSD     = "BSD"
	osFamilyDarwin  = "Darwin"
	osFamilySolaris = "Solaris"
	osFamilyLinux   = "Linux"
	osFamilyUnknown = "Unknown"

	sapiApache         = "apache"
	sapiApache2        = "apache2handler"
	sapiCGI            = "cgi"
	sapiCLI            = "cli"
	sapiCLIServer      = "cli-server"
	sapiEmbed          = "embed"
	sapiFPM            = "fpm-fcgi"
	sapiLiteSpeed      = "litespeed"
	sapiPHPDBG         = "phpdbg"
	shlibSuffixUnix    = "so"
	shlibSuffixWindows = "dll"

	MinAnalyzableVersionID = 50207
	minMajorVersion        = 5
	minWindowsMajor        = 4
	int32Size              = 4
	int64Size              = 8
)

// PredefinedConstant gives the type of a constant of PHP whose value depends on where it runs.
func PredefinedConstant(a *types.Arena, name string) (types.Type, bool) {
	switch name {
	case constantPHPVersion, constantPHPBuildDate, constantPHPOS, constantPHPExtensionDir, constantPHPPrefix,
		constantPHPBinDir, constantPHPSBinDir, constantPHPBinary, constantPHPManDir, constantPHPLibDir,
		constantPHPDataDir, constantPHPSysConfDir, constantPHPLocalStateDir, constantPHPConfigFilePath,
		constantIconvImpl, constantLibXMLDottedVersion, constantPCREVersion:
		return a.String(types.NonFalsy), true
	case constantPHPBuildProvider, constantPHPExtraVersion, constantDefaultIncludePath, constantPearInstallDir,
		constantPearExtensionDir, constantPHPConfigScanDir:
		return a.String(0), true
	case constantPHPFloatEpsilon, constantPHPFloatMin, constantPHPFloatMax:
		return a.Float(), true
	case constantZendDebugBuild, constantZendThreadSafe:
		return a.Bool(), true
	case constantErrorAll:
		return a.Int(), true
	case constantPHPMajorVersion:
		return atLeast(a, minMajorVersion), true
	case constantPHPMinorVersion, constantPHPReleaseVersion, constantWindowsVersionMinor:
		return atLeast(a, 0), true
	case ConstantPHPVersionID:
		return atLeast(a, MinAnalyzableVersionID), true
	case constantWindowsVersionMajor:
		return atLeast(a, minWindowsMajor), true
	case constantPHPMaxPathLen, constantPHPFloatDig, constantPHPFDSetSize, constantCompilerHaltOffset,
		constantWindowsVersionBuild, constantLibXMLVersion, constantOpenSSLVersion:
		return atLeast(a, 1), true
	case constantPHPZTS, constantPHPDebug:
		return a.Union(a.IntLit(0), a.IntLit(1)), true
	case constantPHPIntMax:
		return a.Union(a.IntLit(math.MaxInt32), a.IntLit(math.MaxInt64)), true
	case constantPHPIntMin:
		return a.Union(a.IntLit(math.MinInt64), a.IntLit(math.MinInt32)), true
	case constantPHPIntSize:
		return a.Union(a.IntLit(int32Size), a.IntLit(int64Size)), true
	case constantPHPOSFamily:
		return a.Union(a.StringLit(osFamilyWindows), a.StringLit(osFamilyBSD), a.StringLit(osFamilyDarwin),
			a.StringLit(osFamilySolaris), a.StringLit(osFamilyLinux), a.StringLit(osFamilyUnknown)), true
	case constantPHPSAPI:
		return a.Union(a.StringLit(sapiApache), a.StringLit(sapiApache2), a.StringLit(sapiCGI), a.StringLit(sapiCLI),
			a.StringLit(sapiCLIServer), a.StringLit(sapiEmbed), a.StringLit(sapiFPM), a.StringLit(sapiLiteSpeed),
			a.StringLit(sapiPHPDBG), a.String(types.NonFalsy)), true
	case constantPHPShlibSuffix:
		return a.Union(a.StringLit(shlibSuffixUnix), a.StringLit(shlibSuffixWindows)), true
	case token.TextEOLConstant, token.TextDirectorySeparator, token.TextPathSeparatorConstant:
		return a.Union(platformText(a, consteval.Unix, name), platformText(a, consteval.Windows, name)), true
	case constantStdin, constantStdout, constantStderr:
		return a.Resource(types.AnyResource), true
	}
	return types.Type{}, false
}

func atLeast(a *types.Arena, min int64) types.Type {
	return a.IntRange(types.Range{Min: min, HasMin: true})
}

func platformText(a *types.Arena, p consteval.Platform, name string) types.Type {
	v, _ := p.Constant(name)
	text, _ := v.Text()
	return a.StringLit(text)
}
