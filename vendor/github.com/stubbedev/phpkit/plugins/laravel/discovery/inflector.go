package discovery

import (
	_ "embed"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/internal/inflect"
	"github.com/stubbedev/phpkit/token"
)

const (
	uncountableRecommended = "recommended"
	uncountableRelated     = "related"
)

//go:embed inflector.tsv
var inflectorRules string

var english = sync.OnceValue(func() inflect.Rules { return inflect.Parse(inflectorRules) })

func pluralize(word string) string {
	in := english()
	if word == token.TextNone || in.Uninflected(word) {
		return word
	}
	lower := token.ToLowerASCII(word)
	if to, ok := in.Irregular(lower); ok {
		if lower[0] != word[0] {
			return string(token.UpperASCII(to[0])) + to[1:]
		}
		return to
	}
	return in.Apply(word)
}

func plural(word string) string {
	switch token.ToLowerASCII(word) {
	case uncountableRecommended, uncountableRelated:
		return word
	}
	if !alphanumericEnd(word) {
		return word
	}
	return matchCase(pluralize(word), word)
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

// DefaultTable gives the table that Eloquent takes for a model without one, and false if it
// cannot tell the plural.
func DefaultTable(class string) (string, bool) {
	base := classBasename(class)
	if !isASCII(base) {
		return token.TextNone, false
	}
	return snake([]consteval.Value{consteval.StringValue(pluralStudly(base))}).Text()
}
