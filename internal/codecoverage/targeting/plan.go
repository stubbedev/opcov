package targeting

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	messageSeparator  = "\n"
	unlistedCode      = "This test executed code that is not listed as code to be covered or used:"
	unlistedPrefix    = "\n- "
	lineSeparator     = ":"
	noticeSeparator   = ": "
	errResolveTarget  = "cannot resolve %s declared by %s: %w"
	errDeclaredByTest = "cannot determine what test %s covers: %w"
)

type Canonical func(path string) (resolved string, exists bool, err error)

type Notice struct {
	Test    string
	Message string
}

func (n Notice) String() string {
	return n.Test + noticeSeparator + n.Message
}

type scope struct {
	dropped   bool
	covered   Lines
	used      Lines
	exempt    bool
	perMethod bool
}

func (s scope) targeted() bool {
	return s.covered != nil
}

func (s scope) allows(path string, line int) bool {
	return s.covered[path].Has(line) || s.used[path].Has(line)
}

type resolvedClass struct {
	scope   scope
	notices []string
}

type Plan struct {
	tests   report.TestTable
	scopes  map[report.TestIndex]scope
	notices map[report.TestIndex][]string
}

func NewPlan(suite Suite, sources *Sources, tests report.TestTable, canonical Canonical) (*Plan, error) {
	plan := &Plan{tests: tests, scopes: make(map[report.TestIndex]scope), notices: make(map[report.TestIndex][]string)}
	resolver := resolver{sources: sources, canonical: canonical, resolved: make(map[*testClass]resolvedClass)}
	for position, test := range tests.Tests() {
		className, method, isMethod := splitTest(test)
		if !isMethod {
			continue
		}
		declared, err := suite.declarations(test, className, method)
		if err != nil {
			return nil, fmt.Errorf(errDeclaredByTest, test, err)
		}
		at := report.TestIndex(position)
		if declared.nothing {
			plan.scopes[at] = scope{dropped: true}
			continue
		}
		class, err := resolver.class(declared.class)
		if err != nil {
			return nil, err
		}
		plan.scopes[at] = class.scope
		if len(class.notices) > 0 {
			plan.notices[at] = class.notices
		}
	}
	return plan, nil
}

type resolver struct {
	sources   *Sources
	canonical Canonical
	resolved  map[*testClass]resolvedClass
}

func (r resolver) class(class *testClass) (resolvedClass, error) {
	if known, done := r.resolved[class]; done {
		return known, nil
	}
	covers, err := r.targets(class, class.covers)
	if err != nil {
		return resolvedClass{}, err
	}
	uses, err := r.targets(class, class.uses)
	if err != nil {
		return resolvedClass{}, err
	}
	notices := slices.Concat(covers.foreign, uses.foreign)
	slices.Sort(notices)
	found := resolvedClass{notices: slices.Compact(notices)}
	for _, each := range []targetLines{covers, uses} {
		if len(each.invalid) > 0 {
			found.notices = append(found.notices, strings.Join(each.invalid, messageSeparator))
			found.scope.dropped = true
		}
	}
	found.scope.covered, found.scope.used = covers.lines, uses.lines
	found.scope.perMethod = covers.methods || uses.methods
	found.scope.exempt = class.size == mediumSize || class.size == largeSize
	r.resolved[class] = found
	return found, nil
}

type targetLines struct {
	lines   Lines
	methods bool
	invalid []string
	foreign []string
}

func (r resolver) targets(class *testClass, targets []Target) (targetLines, error) {
	var found targetLines
	for _, target := range targets {
		located := target
		if target.onDisk() {
			path, exists, err := r.canonical(target.name)
			if err != nil {
				return targetLines{}, fmt.Errorf(errResolveTarget, target, class.name, err)
			}
			if exists {
				located.name = path
				if !r.sources.firstParty(located) {
					found.foreign = append(found.foreign, target.String()+foreignTargetSuffix)
					continue
				}
			}
		}
		lines, valid := r.sources.lines(located)
		if !valid {
			found.invalid = append(found.invalid, target.String()+invalidTargetSuffix)
			continue
		}
		if found.lines == nil {
			found.lines = make(Lines)
		}
		found.lines.absorb(lines)
		found.methods = found.methods || target.kind == methodKind
	}
	return found, nil
}

func (p *Plan) RefuseUnlisted(executed []codecoverage.Data, sources *Sources, release analysis.Release) *Plan {
	unlisted := make(map[report.TestIndex]map[string]bool)
	for _, data := range executed {
		for _, line := range data.Lines {
			for _, test := range line.Hits {
				of := p.scopes[test]
				if of.dropped || of.exempt || !of.targeted() || of.allows(data.Path, line.Number) {
					continue
				}
				if unlisted[test] == nil {
					unlisted[test] = make(map[string]bool)
				}
				if name, reported := sources.describe(data.Path, line.Number, of.perMethod && release == analysis.Release14); reported {
					unlisted[test][name] = true
				}
			}
		}
	}
	checked := &Plan{tests: p.tests, scopes: maps.Clone(p.scopes), notices: maps.Clone(p.notices)}
	for test, names := range unlisted {
		if len(names) == 0 {
			continue
		}
		message := unlistedCode + unlistedPrefix + strings.Join(slices.Sorted(maps.Keys(names)), unlistedPrefix)
		checked.notices[test] = append(slices.Clone(checked.notices[test]), message)
		checked.scopes[test] = scope{dropped: true}
	}
	return checked
}

func (s *Sources) describe(path string, line int, perMethod bool) (string, bool) {
	name, found := s.unit(path, line)
	if !found {
		return fmt.Sprint(path, lineSeparator, line), true
	}
	class, _, isMethod := strings.Cut(name, token.TextDoubleColon)
	if !isMethod || perMethod {
		return name, !isMethod || !s.comparator(class)
	}
	return class, !s.comparator(class)
}

func everyLine(int) bool { return true }

func (p *Plan) Scope(test report.TestIndex, path string) (codecoverage.Admits, bool) {
	of := p.scopes[test]
	if of.dropped {
		return nil, false
	}
	if !of.targeted() {
		return everyLine, true
	}
	covered, recorded := of.covered[path]
	return covered.Has, recorded
}

func (p *Plan) Notices() []Notice {
	var notices []Notice
	for _, test := range slices.Sorted(maps.Keys(p.notices)) {
		name, _ := p.tests.Test(test)
		for _, message := range p.notices[test] {
			notices = append(notices, Notice{Test: name, Message: message})
		}
	}
	return notices
}
