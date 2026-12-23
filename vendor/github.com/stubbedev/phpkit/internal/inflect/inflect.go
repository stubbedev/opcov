// Package inflect turns words from singular to plural or back by a table of rules.
package inflect

import (
	"regexp"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	kindUninflected = "uninflected"
	kindIrregular   = "irregular"
	kindRule        = "rule"
	fieldSeparator  = "\t"
	caseInsensitive = "(?i)"
	anyOfOpen       = "(?i)^(?:"
	anyOfClose      = ")$"
	anyOfSeparator  = "|"
	groupRefOpen    = "${"
	groupRefClose   = "}"
)

type rule struct {
	pattern     *regexp.Regexp
	replacement string
}

// Rules is one direction of inflection.
type Rules struct {
	uninflected *regexp.Regexp
	irregular   map[string]string
	rules       []rule
}

// Parse reads a table of tab separated lines: a pattern of words that never
// change, an irregular word and what it becomes, or a pattern and its
// replacement. Patterns ignore case unless they turn that off themselves.
func Parse(table string) Rules {
	in := Rules{irregular: map[string]string{}}
	var uninflected []string
	for line := range strings.SplitSeq(strings.TrimSpace(table), token.TextNewline) {
		kind, rest, _ := strings.Cut(line, fieldSeparator)
		switch kind {
		case kindUninflected:
			uninflected = append(uninflected, rest)
		case kindIrregular:
			from, to, _ := strings.Cut(rest, fieldSeparator)
			in.irregular[from] = to
		case kindRule:
			pattern, replacement, _ := strings.Cut(rest, fieldSeparator)
			in.rules = append(in.rules, rule{regexp.MustCompile(caseInsensitive + pattern), groupRefs(replacement)})
		}
	}
	in.uninflected = regexp.MustCompile(anyOfOpen + strings.Join(uninflected, anyOfSeparator) + anyOfClose)
	return in
}

func groupRefs(replacement string) string {
	var b strings.Builder
	for i := 0; i < len(replacement); i++ {
		if replacement[i] == token.CharBackslash && i+1 < len(replacement) && token.IsDigit(replacement[i+1]) {
			b.WriteString(groupRefOpen)
			b.WriteByte(replacement[i+1])
			b.WriteString(groupRefClose)
			i++
			continue
		}
		b.WriteByte(replacement[i])
	}
	return b.String()
}

// Uninflected reports whether the word never changes.
func (in Rules) Uninflected(word string) bool { return in.uninflected.MatchString(word) }

// Irregular is what a lower case word becomes against the rules.
func (in Rules) Irregular(word string) (string, bool) {
	to, ok := in.irregular[word]
	return to, ok
}

// Apply changes the word by the first rule that matches it.
func (in Rules) Apply(word string) string {
	for _, r := range in.rules {
		if r.pattern.MatchString(word) {
			return r.pattern.ReplaceAllString(word, r.replacement)
		}
	}
	return word
}
