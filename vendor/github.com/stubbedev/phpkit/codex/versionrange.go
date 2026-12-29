package codex

import "github.com/stubbedev/phpkit/token"

const versionRangeSeparator = "-"

// VersionRange is the versions of PHP from From to To, both included.
type VersionRange struct {
	From, To token.Version
}

var EveryVersion = VersionRange{From: token.PHP74, To: token.Latest}

func (r VersionRange) Dir() string {
	switch {
	case r == EveryVersion:
		return token.TextNone
	case r.To == token.Latest:
		return r.From.Onwards()
	case r.From == r.To:
		return r.From.String()
	}
	return r.From.String() + versionRangeSeparator + r.To.String()
}

func rangesOver(v token.Version) []VersionRange {
	out := make([]VersionRange, 0, (v-token.PHP74+1)*(token.Latest-v+1))
	for from := token.PHP74; from <= v; from++ {
		for to := v; to <= token.Latest; to++ {
			out = append(out, VersionRange{From: from, To: to})
		}
	}
	return out
}
