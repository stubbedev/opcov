package paths

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/ast"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

type comparison uint8

const (
	loose comparison = iota
	strict
)

type arm struct {
	number    uint32
	condition *condition
}

func (c *conditions) matchArms(match ast.Match) []arm {
	var arms []arm
	for number, each := range match.Arms().All() {
		for _, cond := range each.Conds().All() {
			arms = append(arms, arm{number: uint32(number), condition: c.selects(match.Subject(), cond, strict)})
		}
	}
	return arms
}

func (c *conditions) switchArms(statement ast.Switch) []arm {
	var arms []arm
	for _, each := range statement.Cases().All() {
		if cond := each.Cond(); !cond.IsNil() {
			arms = append(arms, arm{condition: c.selects(statement.Subject(), cond, loose)})
		}
	}
	return arms
}

func (c *conditions) selects(subject, cond ast.Expr, how comparison) *condition {
	if wanted, isLiteral := c.literal(subject); isLiteral && wanted.class&anyBool != 0 {
		return c.agrees(cond, wanted, how)
	}
	known, stable := c.subject(subject)
	if !stable {
		return nil
	}
	return c.compares(known, cond, how)
}

func (c *conditions) agrees(cond ast.Expr, wanted literal, how comparison) *condition {
	if how == strict && !c.boolean(cond) {
		if known, stable := c.subject(cond); stable {
			return c.check(known, literalTest{literals: []literal{wanted}})
		}
		return nil
	}
	if wanted.class == classFalse {
		return c.node(not, c.truthy(cond), nil)
	}
	return c.truthy(cond)
}

type positions map[report.OutcomeID]int

func jumpTable(outcomes []judged) bool {
	return !slices.ContainsFunc(outcomes, func(j judged) bool { return j.site != outcomes[0].site })
}

func (d decided) positions(outcomes []judged) positions {
	if len(outcomes) != len(d.arms)+1 {
		return nil
	}
	ordered := slices.SortedFunc(slices.Values(outcomes), func(a, b judged) int { return cmp.Compare(a.site, b.site) })
	placed := positions{}
	for index, each := range ordered {
		if index > 0 && ordered[index-1].site == each.site || !d.selects(index, each.edge) {
			return nil
		}
		placed[each.outcome] = index
	}
	return placed
}

func (d decided) selects(position int, edge kind.EdgeKind) bool {
	number, numbered := edge.Arm()
	last := position == len(d.arms)
	switch {
	case d.match.IsNil() && edge == kind.MatchArm(uint32(position)):
		return true
	case d.match.IsNil():
		return edge == kind.SwitchDefault && last || edge == kind.SwitchCase(number) && numbered && !last
	case last:
		return edge == kind.MatchNoArm || numbered && int(number) < d.match.Arms().Len() && d.match.Arms().At(int(number)).Conds().Len() == 0
	}
	return edge == kind.MatchArm(d.arms[position].number)
}

func (d *decisions) selected(construct *syntax.Construct, outcomes []judged) map[report.OutcomeID][]assertion {
	found, known := d.find(construct)
	if !known {
		return nil
	}
	asserts := map[report.OutcomeID][]assertion{}
	placed := found.positions(outcomes)
	for _, each := range outcomes {
		switch {
		case placed != nil:
			asserts[each.outcome] = found.passes(placed[each.outcome])
		case !found.match.IsNil() && jumpTable(outcomes):
			asserts[each.outcome] = d.numbered(found.match, each.edge)
		}
	}
	return asserts
}

func (d decided) passes(position int) []assertion {
	var asserts []assertion
	for _, passed := range d.arms[:position] {
		asserts = appendAssertion(asserts, passed.condition, false)
	}
	if position < len(d.arms) {
		asserts = appendAssertion(asserts, d.arms[position].condition, true)
	}
	return asserts
}

func appendAssertion(asserts []assertion, c *condition, value bool) []assertion {
	if c == nil {
		return asserts
	}
	return append(asserts, assertion{condition: c, value: value})
}

func (d *decisions) numbered(match ast.Match, edge kind.EdgeKind) []assertion {
	if number, numbered := edge.Arm(); numbered {
		return d.conditions.arm(match, int(number))
	}
	return d.conditions.arm(match, noArm)
}
