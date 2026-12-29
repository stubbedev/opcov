package codex

import (
	"iter"
	"strconv"
	"sync"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	NoRelease Release = iota
	OlderRelease
	firstRelease

	latestRelease = firstRelease + Release(token.Latest)

	olderMinorVersions = 6
	oldestReleaseText  = "5.2.7"
	newestOlderText    = "7.3.49"
	patchReleases      = 50
)

// Release is a minor version of PHP, or OlderRelease for any before those that are known.
type Release uint8

func ReleaseOf(v token.Version) Release { return firstRelease + Release(v) }

func Releases() iter.Seq[Release] {
	return func(yield func(Release) bool) {
		for r := OlderRelease; r <= latestRelease && yield(r); r++ {
		}
	}
}

func (r Release) Version() token.Version {
	if r < firstRelease {
		return token.PHP74
	}
	return token.Version(r - firstRelease)
}

func NamesVersion(constant string) bool {
	switch constant {
	case constantPHPVersion, constantPHPMajorVersion, constantPHPMinorVersion, ConstantPHPVersionID:
		return true
	}
	return false
}

func (r Release) Constant(a *types.Arena, name string) (types.Type, bool) {
	id := r.Version().ID()
	major, minor := id/token.MajorIDStep, id%token.MajorIDStep/token.MinorIDStep
	older := r == OlderRelease
	switch {
	case name == constantPHPVersion:
		return r.Text(a), true
	case name == constantPHPMajorVersion && older:
		return within(a, minMajorVersion, major), true
	case name == constantPHPMajorVersion:
		return a.IntLit(major), true
	case name == constantPHPMinorVersion && older:
		return within(a, 0, olderMinorVersions), true
	case name == constantPHPMinorVersion:
		return a.IntLit(minor), true
	case name == ConstantPHPVersionID && older:
		return within(a, MinAnalyzableVersionID, id-1), true
	case name == ConstantPHPVersionID:
		return within(a, id, id+token.MinorIDStep-1), true
	}
	return types.Type{}, false
}

func within(a *types.Arena, low, high int64) types.Type {
	return a.IntRange(types.Range{Min: low, Max: high, HasMin: true, HasMax: true})
}

var releaseTexts = sync.OnceValue(func() (texts [latestRelease + 1][]string) {
	texts[OlderRelease] = []string{oldestReleaseText, newestOlderText}
	for r := firstRelease; r <= latestRelease; r++ {
		texts[r] = make([]string, patchReleases)
		for patch := range texts[r] {
			texts[r][patch] = r.Version().String() + token.VersionSeparator + strconv.Itoa(patch)
		}
	}
	return texts
})

func (r Release) Text(a *types.Arena) types.Type {
	texts := releaseTexts()[r]
	held := make([]types.Type, len(texts))
	for i, text := range texts {
		held[i] = a.StringLit(text)
	}
	return a.Union(held...)
}
