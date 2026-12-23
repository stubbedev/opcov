package laravel

import (
	_ "embed"
	"regexp"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

const (
	ruleUninflected        = "uninflected"
	ruleIrregular          = "irregular"
	rulePlural             = "plural"
	ruleSeparator          = "\t"
	caseInsensitive        = "(?i)"
	anyOfOpen              = "(?i)^(?:"
	anyOfClose             = ")$"
	anyOfSeparator         = "|"
	groupRefOpen           = "${"
	groupRefClose          = "}"
	uncountableRecommended = "recommended"
	uncountableRelated     = "related"
)

//go:embed inflector.tsv
var inflectorRules string

type pluralRule struct {
	pattern     *regexp.Regexp
	replacement string
}

type inflector struct {
	uninflected *regexp.Regexp
	irregular   map[string]string
	rules       []pluralRule
}

var english = sync.OnceValue(func() inflector {
	in := inflector{irregular: map[string]string{}}
	var uninflected []string
	for line := range strings.SplitSeq(strings.TrimSpace(inflectorRules), token.TextNewline) {
		kind, rest, _ := strings.Cut(line, ruleSeparator)
		switch kind {
		case ruleUninflected:
			uninflected = append(uninflected, rest)
		case ruleIrregular:
			from, to, _ := strings.Cut(rest, ruleSeparator)
			in.irregular[from] = to
		case rulePlural:
			pattern, replacement, _ := strings.Cut(rest, ruleSeparator)
			in.rules = append(in.rules, pluralRule{regexp.MustCompile(caseInsensitive + pattern), groupRefs(replacement)})
		}
	}
	in.uninflected = regexp.MustCompile(anyOfOpen + strings.Join(uninflected, anyOfSeparator) + anyOfClose)
	return in
})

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

func (in inflector) pluralize(word string) string {
	if word == token.TextNone || in.uninflected.MatchString(word) {
		return word
	}
	lower := token.ToLowerASCII(word)
	if to, ok := in.irregular[lower]; ok {
		if lower[0] != word[0] {
			return string(token.UpperASCII(to[0])) + to[1:]
		}
		return to
	}
	for _, rule := range in.rules {
		if rule.pattern.MatchString(word) {
			return rule.pattern.ReplaceAllString(word, rule.replacement)
		}
	}
	return word
}

func plural(word string) string {
	switch token.ToLowerASCII(word) {
	case uncountableRecommended, uncountableRelated:
		return word
	}
	if !alphanumericEnd(word) {
		return word
	}
	return matchCase(english().pluralize(word), word)
}

func alphanumericEnd(word string) bool {
	if word == token.TextNone {
		return false
	}
	last := word[len(word)-1]
	return token.IsLetterASCII(last) || token.IsDigit(last)
}

func matchCase(value, comparison string) string {
	switch comparison {
	case token.ToLowerASCII(comparison):
		return token.ToLowerASCII(value)
	case strings.ToUpper(comparison):
		return strings.ToUpper(value)
	case ucfirst(comparison):
		return ucfirst(value)
	case ucwords(comparison):
		return ucwords(value)
	}
	return value
}

func ucfirst(value string) string {
	if value == token.TextNone {
		return value
	}
	return string(token.UpperASCII(value[0])) + value[1:]
}

func pluralStudly(value string) string {
	last := 0
	for i := 1; i < len(value); i++ {
		if token.IsUpperASCII(value[i]) {
			last = i
		}
	}
	return value[:last] + plural(value[last:])
}

func DefaultTable(class string) (string, bool) {
	base := classBasename(class)
	if !isASCII(base) {
		return token.TextNone, false
	}
	return snake([]consteval.Value{consteval.StringValue(pluralStudly(base))}).Text()
}
