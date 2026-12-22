package syntax_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	locateCases    = "locate.cases"
	unmatchedField = "unmatched"
	renamedField   = "as"
	locateInputs   = 6
	errLocateCase  = "case %v: %v"
	errLocated     = "%s: %s %s %s at line %s\n got %q\nwant %q"
	errOutcomeKind = "unknown outcome kind %s"
	errLine        = "line %s is not a positive number"
	errSite        = "site %s: %v"
	fieldGroup     = 0
	fieldFile      = 1
	fieldFunction  = 2
	fieldSite      = 3
	fieldKind      = 4
	fieldLine      = 5
	decimal        = 10
	siteBits       = 32
	lineBits       = 32
)

type locateCase struct {
	file     string
	function string
	outcome  syntax.OutcomeRef
	expected []string
}

func outcomeRef(t *testing.T, site, edge, line string) syntax.OutcomeRef {
	t.Helper()
	index, err := strconv.ParseUint(site, decimal, siteBits)
	if err != nil {
		t.Fatalf(errSite, site, err)
	}
	parsedKind, known := kind.Named(edge)
	if !known {
		t.Fatalf(errOutcomeKind, edge)
	}
	return syntax.OutcomeRef{Site: cfg.OpIndex(index), Kind: parsedKind, Line: lineOf(t, line)}
}

func lineOf(t *testing.T, text string) cfg.Line {
	t.Helper()
	number, err := strconv.ParseUint(text, decimal, lineBits)
	line, positive := cfg.NewLine(uint32(number))
	if err != nil || !positive {
		t.Fatalf(errLine, text)
	}
	return line
}

func rendered(outcome syntax.OutcomeRef, matched syntax.MatchedOutcome) []string {
	location, unmatched := matched.Location()
	if unmatched != nil {
		return []string{unmatchedField, unmatched.String()}
	}
	fields := []string{location.Construct.String(), location.Span.String(), location.OutcomeSpan.String()}
	if matched.Outcome.Kind != outcome.Kind {
		return append(fields, renamedField, matched.Outcome.Kind.String())
	}
	return fields
}

func locateGroups(t *testing.T) ([]string, map[string][]locateCase) {
	t.Helper()
	var order []string
	groups := map[string][]locateCase{}
	for _, fields := range casefile.Read(t, locateCases) {
		if len(fields) <= locateInputs {
			t.Fatalf(errLocateCase, fields, len(fields))
		}
		group := fields[fieldGroup]
		if _, seen := groups[group]; !seen {
			order = append(order, group)
		}
		groups[group] = append(groups[group], locateCase{
			file:     fields[fieldFile],
			function: fields[fieldFunction],
			outcome:  outcomeRef(t, fields[fieldSite], fields[fieldKind], fields[fieldLine]),
			expected: fields[locateInputs:],
		})
	}
	return order, groups
}

func TestOutcomesMatchTheConstructsThatCompileThem(t *testing.T) {
	order, groups := locateGroups(t)
	for _, group := range order {
		cases := groups[group]
		file := parseNamed(t, cases[0].file)
		source := function(t, file, cases[0].function)
		outcomes := make([]syntax.OutcomeRef, len(cases))
		for index, current := range cases {
			outcomes[index] = current.outcome
		}
		matching := source.MatchOutcomes(outcomes)
		for index, matched := range matching.Outcomes() {
			outcome := cases[index].outcome
			if got := rendered(outcome, matched); !slices.Equal(got, cases[index].expected) {
				t.Errorf(errLocated, group, outcome.Site, outcome.Kind, cases[index].function, outcome.Line, got, cases[index].expected)
			}
		}
	}
}
