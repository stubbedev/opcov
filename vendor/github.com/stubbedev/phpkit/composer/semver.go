package composer

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	pcreSpaces        = `\t\n\v\f\r `
	pcreEnd           = `\n?\z`
	semverStable      = `(?-i:[sS])table`
	semverStabilities = semverStable + `|RC|beta|alpha|dev`
	semverModifier    = `[._-]?(?:(` + semverStable + `|beta|b|RC|alpha|a|patch|pl|p)((?:[.-]?\d+)*)?)?([.-]?dev)?`
	semverVersion     = `v?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:\.(\d+))?(?:` + semverModifier + `|\.([xX*][.-]?dev))(?:\+[^` + pcreSpaces + `]+)?`
	semverWord        = `[^,` + pcreSpaces + `]+`

	semverAliasPattern          = `^(` + semverWord + `) +as +(` + semverWord + `)` + pcreEnd
	semverFlagPattern           = `(?i)@(?:` + semverStabilities + `)` + pcreEnd
	semverBuildPattern          = `^([^,` + pcreSpaces + `+]+)\+[^` + pcreSpaces + `]+` + pcreEnd
	semverClassicalPattern      = `(?i)^v?(\d{1,5})(\.\d+)?(\.\d+)?(\.\d+)?` + semverModifier + pcreEnd
	semverDatePattern           = `(?i)^v?(\d{4}(?:[.:-]?\d{2}){1,6}(?:[.:-]?\d{1,3}){0,2})` + semverModifier + pcreEnd
	semverDevPattern            = `(?i)(.*?)[.-]?dev` + pcreEnd
	semverBranchPattern         = `(?i)^v?(\d+)(\.(?:\d+|[xX*]))?(\.(?:\d+|[xX*]))?(\.(?:\d+|[xX*]))?` + pcreEnd
	semverStabilityPattern      = `(?i)` + semverModifier + `(?:\+.*)?` + pcreEnd
	semverRefPattern            = `#.+(\n?)\z`
	constraintOrPattern         = `[` + pcreSpaces + `]*\|\|?[` + pcreSpaces + `]*`
	constraintFlagPattern       = `(?i)^([^,` + pcreSpaces + `]*?)@(` + semverStabilities + `)` + pcreEnd
	constraintRefPattern        = `(?i)^(dev-[^,` + pcreSpaces + `@]+?|[^,` + pcreSpaces + `@]+?\.x-dev)#.+` + pcreEnd
	constraintAnyPattern        = `(?i)^(v)?[xX*](\.[xX*])*` + pcreEnd
	constraintTildePattern      = `(?i)^~>?` + semverVersion + pcreEnd
	constraintCaretPattern      = `(?i)^\^` + semverVersion + pcreEnd
	constraintWildcardPattern   = `^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:\.[xX*])+` + pcreEnd
	constraintRangePattern      = `(?i)^(` + semverVersion + `) +- +(` + semverVersion + `)` + pcreEnd
	constraintComparatorPattern = `^(<>|!=|>=?|<=?|==?)?[` + pcreSpaces + `]*(.*)`
	constraintBranchPattern     = `^[0-9a-zA-Z\-./]+` + pcreEnd

	semverWordGroup         = 5
	semverDevGroup          = 7
	semverWildcardDevGroup  = 8
	constraintRangeTo       = 10
	stabilityWordGroup      = 1
	stabilityDevGroup       = 3
	semverDevPrefix         = "dev-"
	semverDevSuffix         = "-dev"
	semverTildeOperator     = "~>"
	semverAnyVersion        = "*"
	semverAliasKeyword      = "as"
	semverAndSeparators     = ", "
	semverAndAfterOperators = "=>< ,"
	semverRefReplacement    = `$1`
	constraintVersionGroup  = 2
)

type stability uint8

const (
	stabilityStable stability = iota
	stabilityPreRelease
	stabilityDev
)

const (
	semverPreReleaseWords = "beta b alpha a rc"
	semverDefaultBranches = "master trunk default"
)

var (
	semverAlias          = lazyRegexp(semverAliasPattern)
	semverFlag           = lazyRegexp(semverFlagPattern)
	semverBuild          = lazyRegexp(semverBuildPattern)
	semverClassical      = lazyRegexp(semverClassicalPattern)
	semverDate           = lazyRegexp(semverDatePattern)
	semverDev            = lazyRegexp(semverDevPattern)
	semverBranch         = lazyRegexp(semverBranchPattern)
	semverStability      = lazyRegexp(semverStabilityPattern)
	semverRef            = lazyRegexp(semverRefPattern)
	constraintOr         = lazyRegexp(constraintOrPattern)
	constraintFlag       = lazyRegexp(constraintFlagPattern)
	constraintRef        = lazyRegexp(constraintRefPattern)
	constraintAny        = lazyRegexp(constraintAnyPattern)
	constraintTilde      = lazyRegexp(constraintTildePattern)
	constraintCaret      = lazyRegexp(constraintCaretPattern)
	constraintWildcard   = lazyRegexp(constraintWildcardPattern)
	constraintRange      = lazyRegexp(constraintRangePattern)
	constraintComparator = lazyRegexp(constraintComparatorPattern)
	constraintBranch     = lazyRegexp(constraintBranchPattern)
	defaultBranches      = strings.Fields(semverDefaultBranches)
	preReleaseWords      = strings.Fields(semverPreReleaseWords)
)

func normalizeVersion(version string) error {
	if !versionNormalizes(version) {
		return fmt.Errorf(errVersionString, version)
	}
	return nil
}

func versionNormalizes(version string) bool {
	version = phpTrim(version)
	if m := semverAlias().FindStringSubmatch(version); m != nil {
		version = m[1]
	}
	if m := semverFlag().FindStringIndex(version); m != nil {
		version = version[:m[0]]
	}
	if slices.Contains(defaultBranches, version) || hasPrefixFold(version, semverDevPrefix) {
		return true
	}
	if m := semverBuild().FindStringSubmatch(version); m != nil {
		version = m[1]
	}
	if semverClassical().MatchString(version) || semverDate().MatchString(version) {
		return true
	}
	m := semverDev().FindStringSubmatch(version)
	return m != nil && semverBranch().MatchString(phpTrim(m[1]))
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && token.EqualFoldASCII(s[:len(prefix)], prefix)
}

func parseConstraints(constraints string) error {
	for _, or := range constraintOr().Split(phpTrim(constraints), -1) {
		for _, and := range splitConstraintAnd(or) {
			if !constraintParses(and) {
				return fmt.Errorf(errConstraint, constraints, and)
			}
		}
	}
	return nil
}

func splitConstraintAnd(s string) []string {
	var parts []string
	start := 0
	for at := 0; at < len(s); {
		end, ok := constraintAndSeparator(s, at)
		if !ok {
			at++
			continue
		}
		parts = append(parts, s[start:at])
		start, at = end, end
	}
	return append(parts, s[start:])
}

func constraintAndSeparator(s string, at int) (int, bool) {
	if at == 0 || strings.HasSuffix(s[:at], semverAliasKeyword) || strings.IndexByte(semverAndAfterOperators, s[at-1]) >= 0 {
		return 0, false
	}
	spaces := at + spacesAt(s, at)
	for sep := spaces; sep >= at; sep-- {
		if sep >= len(s) || strings.IndexByte(semverAndSeparators, s[sep]) < 0 || s[sep-1] == token.CharMinus || sep+1 < len(s) && s[sep+1] == token.CharMinus {
			continue
		}
		for end := sep + 1 + spacesAt(s, sep+1); end > sep; end-- {
			if !constraintAndContinues(s, end) {
				return end, true
			}
		}
	}
	return 0, false
}

func spacesAt(s string, at int) int {
	n := 0
	for at+n < len(s) && s[at+n] == token.CharSpace {
		n++
	}
	return n
}

func constraintAndContinues(s string, at int) bool {
	rest := s[at:]
	return strings.HasPrefix(rest, string(rune(token.CharComma))) || strings.HasPrefix(rest, semverAliasKeyword) ||
		rest == token.TextNone || rest == string(rune(token.CharNewline))
}

func constraintParses(c string) bool {
	if m := semverAlias().FindStringSubmatch(c); m != nil {
		c = m[1]
	}
	if m := constraintFlag().FindStringSubmatch(c); m != nil {
		c = cmp.Or(m[1], semverAnyVersion)
	}
	if m := constraintRef().FindStringSubmatch(c); m != nil {
		c = m[1]
	}
	if constraintAny().MatchString(c) || constraintWildcard().MatchString(c) {
		return true
	}
	if m := constraintTilde().FindStringSubmatch(c); m != nil {
		return !strings.HasPrefix(c, semverTildeOperator) && versionNormalizes(c[1:]+lowerBoundSuffix(m))
	}
	if m := constraintCaret().FindStringSubmatch(c); m != nil {
		return versionNormalizes(c[1:] + lowerBoundSuffix(m))
	}
	if m := constraintRange().FindStringSubmatch(c); m != nil {
		return versionNormalizes(m[1]) && versionNormalizes(m[constraintRangeTo])
	}
	version := constraintComparator().FindStringSubmatch(c)[constraintVersionGroup]
	return versionNormalizes(version) || strings.HasSuffix(version, semverDevSuffix) && constraintBranch().MatchString(version)
}

func lowerBoundSuffix(m []string) string {
	if m[semverWordGroup] == token.TextNone && m[semverDevGroup] == token.TextNone && m[semverWildcardDevGroup] == token.TextNone {
		return semverDevSuffix
	}
	return token.TextNone
}

func parseStability(version string) stability {
	version = semverRef().ReplaceAllString(version, semverRefReplacement)
	if strings.HasPrefix(version, semverDevPrefix) || strings.HasSuffix(version, semverDevSuffix) {
		return stabilityDev
	}
	m := semverStability().FindStringSubmatch(token.ToLowerASCII(version))
	switch {
	case m == nil:
		return stabilityStable
	case m[stabilityDevGroup] != token.TextNone:
		return stabilityDev
	case slices.Contains(preReleaseWords, m[stabilityWordGroup]):
		return stabilityPreRelease
	}
	return stabilityStable
}
