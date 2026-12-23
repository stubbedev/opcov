package composer

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	keyName                = "name"
	keyVersion             = "version"
	keyVersionNormalized   = "version_normalized"
	keyExtra               = "extra"
	extraBranchAlias       = "branch-alias"
	keyInstallationSource  = "installation-source"
	keyNotificationURL     = "notification-url"
	numericAliasPattern    = `(?i)^((?:\d+\.)*\d+)(?:\.x)?-dev` + pcreEnd
	numericAliasEnd        = "."
	linkRequire            = "require"
	linkConflict           = "conflict"
	linkProvide            = "provide"
	linkReplace            = "replace"
	linkRequireDev         = "require-dev"
	unnamedRootPackage     = "__root__"
	packageJSONSuffix      = ".json"
	selfVersion            = "self.version"
	defaultBranchAlias     = "9999999-dev"
	globalRootVersion      = "1.0.0"
	rootVersionEnv         = "COMPOSER_ROOT_VERSION"
	rootVersionDevSuffix   = ".x-dev"
	aliasSeparator         = " as "
	platformPackagePattern = `^(?:php(?:-64bit|-ipv6|-zts|-debug)?|hhvm|(?:ext|lib)-[a-z0-9](?:[_.-]?[a-z0-9]+)*|composer(?:-(?:plugin|runtime)-api)?)\z`
	packageNamePattern     = `^[a-z0-9](?:[_.-]?[a-z0-9]+)*/[a-z0-9](?:(?:[_.]|-{1,2})?[a-z0-9]+)*\z`
	reservedPackageNames   = "nul con prn aux com1 com2 com3 com4 com5 com6 com7 com8 com9 lpt1 lpt2 lpt3 lpt4 lpt5 lpt6 lpt7 lpt8 lpt9"
	rootVersionEnvPattern  = `(?i)^(\d+(?:\.\d+)*)-dev` + pcreEnd
	linkAliasPattern       = `(?:^|\| *|, *)([^,` + pcreSpaces + `#|]+)(?:#[^ ]+)? +as +([^,` + pcreSpaces + `|]+)(?:` + pcreEnd + `| *\|| *,)`
	linkFlagPattern        = `(?i)^[^@]*?@(?:` + semverStabilities + `)` + pcreEnd
	linkAliasSourcePattern = `^([^,` + pcreSpaces + `@]+) as .+(\n?)\z`
	linkAliasSourceKeep    = `$1$2`
	linkExactPattern       = `^[^,` + pcreSpaces + `@]+` + pcreEnd
	linkReferencePattern   = `^[^,` + pcreSpaces + `@]+?#([a-f0-9]+)` + pcreEnd
	linkAliasTargetPattern = ` +as +[^,` + pcreSpaces + `|]+`
	linkBranchSplitPattern = `[` + pcreSpaces + `]*(?:\|\|?|,)[` + pcreSpaces + `]*|[` + pcreSpaces + `]+`
	linkBranchSuffix       = `[#@].*(\n?)\z`
	linkBranchStartPattern = `^[a-zA-Z0-9]`
)

var (
	platformPackage  = lazyRegexp(platformPackagePattern)
	packageName      = lazyRegexp(packageNamePattern)
	reservedNames    = strings.Fields(reservedPackageNames)
	rootVersionDev   = lazyRegexp(rootVersionEnvPattern)
	linkAlias        = lazyRegexp(linkAliasPattern)
	linkFlag         = lazyRegexp(linkFlagPattern)
	linkAliasSource  = lazyRegexp(linkAliasSourcePattern)
	linkExact        = lazyRegexp(linkExactPattern)
	linkReference    = lazyRegexp(linkReferencePattern)
	linkAliasTarget  = lazyRegexp(linkAliasTargetPattern)
	linkBranchSplit  = lazyRegexp(linkBranchSplitPattern)
	linkBranchStrip  = lazyRegexp(linkBranchSuffix)
	linkBranchStart  = lazyRegexp(linkBranchStartPattern)
	numericAlias     = lazyRegexp(numericAliasPattern)
	linkTypes        = []string{linkRequire, linkConflict, linkProvide, linkReplace, linkRequireDev}
	requireTypes     = []string{linkRequire, linkRequireDev}
	errRootTypeError = errors.New(msgRootTypeError)
	stringSetters    = []stringSetter{
		{keyInstallationSource, jsonValue.isset},
		{keyNotificationURL, jsonValue.truthy},
	}
)

type stringSetter struct {
	key     string
	reached func(jsonValue) bool
}

type rootVersion struct {
	text  string
	known bool
}

func projectRootVersion(env *envReads) rootVersion {
	v, ok := env.truthy(rootVersionEnv)
	if !ok {
		return rootVersion{}
	}
	if m := rootVersionDev().FindStringSubmatch(v); m != nil {
		v = m[1] + rootVersionDevSuffix
	}
	return rootVersion{v, true}
}

type rootLink struct {
	target     string
	constraint string
	known      bool
}

type rootPackageLoader struct {
	doc     *jsonDoc
	name    string
	version rootVersion
}

func checkRootPackage(data []byte, fallback rootVersion) error {
	doc, err := decodePHPJSON(string(data))
	if err != nil {
		return err
	}
	l := rootPackageLoader{doc: doc, name: unnamedRootPackage, version: fallback}
	if v, ok := l.set(keyName); ok {
		l.name = doc.values[v].s
		if err := packageNamingError(l.name); err != nil {
			return fmt.Errorf(errRootName, err, ErrRootPackage)
		}
	}
	if v, ok := l.set(keyVersion); ok {
		l.version = rootVersion{doc.values[v].s, true}
	}
	if err := l.checkVersion(); err != nil {
		return err
	}
	if err := l.checkConstraints(); err != nil {
		return err
	}
	if err := l.checkStringSetters(); err != nil {
		return err
	}
	if err := l.checkBranchAlias(); err != nil {
		return err
	}
	for _, linkType := range requireTypes {
		if err := l.checkRequires(linkType); err != nil {
			return err
		}
	}
	return l.checkLinkNames()
}

func (l *rootPackageLoader) set(key string) (int32, bool) {
	v, ok := l.doc.member(jsonRoot, key)
	return v, ok && l.doc.values[v].isset()
}

func (l *rootPackageLoader) entries(linkType string) []jsonMember {
	v, ok := l.set(linkType)
	if !ok || l.doc.values[v].kind != kindObject {
		return nil
	}
	return l.doc.membersOf(v)
}

func (l *rootPackageLoader) checkVersion() error {
	if !l.version.known {
		return nil
	}
	if v, ok := l.set(keyVersionNormalized); ok && l.doc.values[v].kind == kindString && l.doc.values[v].s != defaultBranchAlias {
		return nil
	}
	if err := normalizeVersion(l.version.text); err != nil {
		return fmt.Errorf(errRootVersion, err, ErrRootPackage)
	}
	return nil
}

func (l *rootPackageLoader) checkStringSetters() error {
	for _, s := range stringSetters {
		v, ok := l.doc.member(jsonRoot, s.key)
		if ok && s.reached(l.doc.values[v]) && l.doc.values[v].kind != kindString {
			return fmt.Errorf(errSetterType, s.key, errRootTypeError, ErrRootPackage)
		}
	}
	return nil
}

func (l *rootPackageLoader) checkBranchAlias() error {
	version := l.version.text
	if !l.version.known || !strings.HasPrefix(version, semverDevPrefix) && !strings.HasSuffix(version, semverDevSuffix) {
		return nil
	}
	extra, ok := l.set(keyExtra)
	if !ok || l.doc.values[extra].kind != kindObject && l.doc.values[extra].kind != kindArray {
		return nil
	}
	aliases, ok := l.doc.member(extra, extraBranchAlias)
	if !ok || l.doc.values[aliases].kind != kindObject && l.doc.values[aliases].kind != kindArray {
		return nil
	}
	for _, m := range l.doc.membersOf(aliases) {
		target := l.doc.values[m.value]
		switch {
		case target.kind != kindString:
			return fmt.Errorf(errBranchAliasType, m.key, errRootTypeError, ErrRootPackage)
		case aliasesBranch(version, m.key, target.s):
			return nil
		}
	}
	return nil
}

func aliasesBranch(version, source, target string) bool {
	if !strings.HasSuffix(target, semverDevSuffix) {
		return false
	}
	if target != defaultBranchAlias && !branchNormalizesToDev(strings.TrimSuffix(target, semverDevSuffix)) || token.ToLowerASCII(version) != token.ToLowerASCII(source) {
		return false
	}
	sourcePrefix, sourceNumeric := numericAliasPrefix(source)
	targetPrefix, targetNumeric := numericAliasPrefix(target)
	return !sourceNumeric || !targetNumeric || strings.HasPrefix(targetPrefix, sourcePrefix)
}

func branchNormalizesToDev(name string) bool {
	name = phpTrim(name)
	return semverBranch().MatchString(name) || strings.HasSuffix(semverDevPrefix+name, semverDevSuffix)
}

func numericAliasPrefix(branch string) (string, bool) {
	m := numericAlias().FindStringSubmatch(branch)
	if m == nil {
		return token.TextNone, false
	}
	return m[1] + numericAliasEnd, true
}

func (l *rootPackageLoader) constraint(raw string) (string, bool) {
	if raw != selfVersion {
		return raw, true
	}
	return l.version.text, l.version.known
}

func (l *rootPackageLoader) checkConstraints() error {
	for _, linkType := range linkTypes {
		for _, m := range l.entries(linkType) {
			value := l.doc.values[m.value]
			if value.kind != kindString {
				continue
			}
			c, ok := l.constraint(value.s)
			if !ok {
				continue
			}
			if err := parseConstraints(c); err != nil {
				return fmt.Errorf(errLinkConstraint, linkType, m.key, err, ErrRootPackage)
			}
		}
		if slices.ContainsFunc(l.links(linkType), func(link rootLink) bool { return link.target == phpZero }) {
			return fmt.Errorf(errLinkList, linkType, ErrRootPackage)
		}
	}
	return nil
}

func (l *rootPackageLoader) links(linkType string) []rootLink {
	var links []rootLink
	for _, m := range l.entries(linkType) {
		value := l.doc.values[m.value]
		if value.kind != kindString {
			continue
		}
		c, known := l.constraint(value.s)
		link := rootLink{token.ToLowerASCII(m.key), c, known}
		if i := slices.IndexFunc(links, func(other rootLink) bool { return other.target == link.target }); i >= 0 {
			links[i] = link
			continue
		}
		links = append(links, link)
	}
	return links
}

func (l *rootPackageLoader) checkRequires(linkType string) error {
	if _, ok := l.set(linkType); !ok {
		return nil
	}
	links := l.links(linkType)
	for _, link := range links {
		if err := checkAlias(linkType, link); err != nil {
			return err
		}
	}
	for _, link := range links {
		if link.known && phpIntKey(link.target) && lowercasesName(link.constraint) {
			return fmt.Errorf(errLinkKeyType, linkType, link.target, errRootTypeError, ErrRootPackage)
		}
	}
	for _, link := range links {
		if link.target == l.name {
			return fmt.Errorf(errSelfRequire, l.name, linkType, ErrRootPackage)
		}
	}
	return nil
}

func checkAlias(linkType string, link rootLink) error {
	if !link.known {
		return nil
	}
	m := linkAlias().FindStringSubmatch(link.constraint)
	if m == nil {
		if strings.Contains(link.constraint, aliasSeparator) {
			return fmt.Errorf(errAliasForm, linkType, link.target, link.constraint, ErrRootPackage)
		}
		return nil
	}
	if phpIntKey(link.target) {
		return fmt.Errorf(errLinkKeyType, linkType, link.target, errRootTypeError, ErrRootPackage)
	}
	for _, version := range m[1:] {
		if err := normalizeVersion(version); err != nil {
			return fmt.Errorf(errAlias, linkType, link.target, err, ErrRootPackage)
		}
	}
	return nil
}

func lowercasesName(constraint string) bool {
	return flagsStability(constraint) || pinsReference(constraint) || requiresBranch(constraint)
}

func flagsStability(constraint string) bool {
	var constraints []string
	for _, or := range constraintOr().Split(phpTrim(constraint), -1) {
		constraints = append(constraints, splitConstraintAnd(or)...)
	}
	if slices.ContainsFunc(constraints, linkFlag().MatchString) {
		return true
	}
	return slices.ContainsFunc(constraints, func(c string) bool {
		c = linkAliasSource().ReplaceAllString(c, linkAliasSourceKeep)
		return linkExact().MatchString(c) && parseStability(c) != stabilityStable
	})
}

func pinsReference(constraint string) bool {
	constraint = linkAliasSource().ReplaceAllString(constraint, linkAliasSourceKeep)
	return linkReference().MatchString(constraint) && parseStability(constraint) == stabilityDev
}

func requiresBranch(constraint string) bool {
	constraint = linkAliasTarget().ReplaceAllString(constraint, token.TextNone)
	return slices.ContainsFunc(linkBranchSplit().Split(phpTrim(constraint), -1), func(c string) bool {
		c = linkBranchStrip().ReplaceAllString(c, semverRefReplacement)
		return linkBranchStart().MatchString(c) && parseStability(c) == stabilityDev
	})
}

func (l *rootPackageLoader) checkLinkNames() error {
	for _, linkType := range linkTypes {
		for _, m := range l.entries(linkType) {
			if phpIntKey(m.key) {
				return fmt.Errorf(errLinkKeyType, linkType, m.key, errRootTypeError, ErrRootPackage)
			}
			if err := packageNamingError(m.key); err != nil {
				return fmt.Errorf(errLinkName, linkType, err, ErrRootPackage)
			}
		}
	}
	return nil
}

func packageNamingError(name string) error {
	lower := token.ToLowerASCII(name)
	switch {
	case platformPackage().MatchString(lower):
		return nil
	case !packageName().MatchString(lower):
		return fmt.Errorf(errPackageName, name, msgPackageNameForm)
	}
	vendor, pkg, _ := strings.Cut(lower, slash)
	switch {
	case slices.Contains(reservedNames, vendor) || slices.Contains(reservedNames, pkg):
		return fmt.Errorf(errPackageName, name, msgPackageNameReserved)
	case strings.HasSuffix(name, packageJSONSuffix):
		return fmt.Errorf(errPackageName, name, msgPackageNameJSON)
	case lower != name:
		return fmt.Errorf(errPackageName, name, msgPackageNameUpper)
	}
	return nil
}
