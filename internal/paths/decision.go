package paths

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/syntax"
)

const noArm = -1

type constructKey struct {
	start uint32
	end   uint32
	kind  syntax.ConstructKind
}

type decided struct {
	condition *condition
	match     ast.Match
	enters    [2]region
}

type region struct {
	ends  uint32
	exits bool
}

type decisions struct {
	conditions *conditions
	constructs map[constructKey]decided
}

var positive = map[kind.EdgeKind]bool{
	kind.IfTrue: true, kind.TernaryValue: true, kind.CoalesceValue: true, kind.NullsafeValue: true, kind.LoopBack: true,
	kind.IfFalse: false, kind.TernaryFallback: false, kind.CoalesceFallback: false, kind.NullsafeNull: false, kind.LoopExit: false,
}

func evaluatesRight(construct syntax.ConstructKind) bool {
	return construct == syntax.And || construct == syntax.LogicalAnd
}

func outcomeValue(construct syntax.ConstructKind, edge kind.EdgeKind) (bool, bool) {
	switch edge {
	case kind.ShortCircuit:
		return !evaluatesRight(construct), construct != syntax.Isset
	case kind.Evaluate:
		return evaluatesRight(construct), construct != syntax.Isset
	}
	value, decides := positive[edge]
	return value, decides
}

func newDecisions(s *scope, body ast.Node) *decisions {
	d := &decisions{conditions: newConditions(s), constructs: map[constructKey]decided{}}
	walkBody(body, d.collect)
	ast.Children(body, func(child ast.Node) { d.descend(child, region{exits: true}) })
	return d
}

func (d *decisions) put(span ast.Span, construct syntax.ConstructKind, found decided) {
	d.constructs[constructKey{start: span.Start, end: span.End, kind: construct}] = found
}

func (d *decisions) enter(span ast.Span, construct syntax.ConstructKind, holding bool, into region) {
	key := constructKey{start: span.Start, end: span.End, kind: construct}
	found := d.constructs[key]
	found.enters[side(holding)] = into
	d.constructs[key] = found
}

func side(holding bool) int {
	if holding {
		return 1
	}
	return 0
}

//nolint:gocyclo
func (d *decisions) collect(n ast.Node) {
	c := d.conditions
	switch n.Kind() {
	case ast.KindIf:
		statement := ast.Narrow[ast.If](n)
		d.put(statement.Cond().Span(), syntax.If, decided{condition: c.truthy(statement.Cond())})
		for _, clause := range statement.ElseIfs().All() {
			d.put(clause.Cond().Span(), syntax.ElseIf, decided{condition: c.truthy(clause.Cond())})
		}
	case ast.KindTernary:
		ternary := ast.Narrow[ast.Ternary](n)
		construct := syntax.Ternary
		if ternary.Then().IsNil() {
			construct = syntax.ShortTernary
		}
		d.put(n.Span(), construct, decided{condition: c.truthy(ternary.Cond())})
	case ast.KindBinary:
		d.binary(ast.Narrow[ast.Binary](n))
	case ast.KindAssign:
		if assign := ast.Narrow[ast.Assign](n); assign.Op() == token.CoalesceEqual {
			d.put(n.Span(), syntax.CoalesceAssign, decided{condition: c.present(assign.Target())})
		}
	case ast.KindPropertyFetch:
		if fetch := ast.Narrow[ast.PropertyFetch](n); fetch.Nullsafe() {
			d.put(n.Span(), syntax.NullsafeProperty, decided{condition: c.present(fetch.Object())})
		}
	case ast.KindMethodCall:
		if call := ast.Narrow[ast.MethodCall](n); call.Nullsafe() {
			d.put(n.Span(), syntax.NullsafeMethodCall, decided{condition: c.present(call.Object())})
		}
	case ast.KindMatch:
		d.put(n.Span(), syntax.Match, decided{match: ast.Narrow[ast.Match](n)})
	case ast.KindWhile:
		d.put(n.Span(), syntax.While, decided{condition: c.truthy(ast.Narrow[ast.While](n).Cond())})
	case ast.KindDoWhile:
		d.put(n.Span(), syntax.DoWhile, decided{condition: c.truthy(ast.Narrow[ast.DoWhile](n).Cond())})
	case ast.KindFor:
		var last *condition
		if conds := ast.Narrow[ast.For](n).Cond(); conds.Len() > 0 {
			last = c.truthy(conds.At(conds.Len() - 1))
		}
		d.put(n.Span(), syntax.For, decided{condition: last})
	}
}

func (d *decisions) binary(binary ast.Binary) {
	constructs := map[token.Kind]syntax.ConstructKind{
		token.BooleanAnd: syntax.And, token.And: syntax.LogicalAnd, token.BooleanOr: syntax.Or, token.Or: syntax.LogicalOr,
	}
	if construct, shortCircuits := constructs[binary.Op()]; shortCircuits {
		d.put(binary.Span(), construct, decided{condition: d.conditions.truthy(binary.Left())})
	}
	if binary.Op() == token.Coalesce {
		d.put(binary.Span(), syntax.Coalesce, decided{condition: d.conditions.present(binary.Left())})
	}
}

func exits(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindReturn, ast.KindBreak, ast.KindContinue, ast.KindGoto, ast.KindThrow:
		return true
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](n).Arms().All() {
			if arm.Conds().Len() == 0 {
				return false
			}
		}
		return true
	}
	return false
}

func mayExit(n ast.Node) bool {
	found := exits(n)
	walkBody(n, func(inner ast.Node) { found = found || exits(inner) })
	return found
}

func (d *decisions) descend(n ast.Node, after region) {
	switch {
	case n.IsNil(), isFunction(n), isClass(n):
	case n.Kind() == ast.KindBlock:
		d.block(ast.Narrow[ast.Block](n), after)
	case n.Kind() == ast.KindIf:
		d.branches(ast.Narrow[ast.If](n), after)
	default:
		ast.Children(n, func(child ast.Node) { d.descend(child, region{exits: true}) })
	}
}

func (d *decisions) block(block ast.Block, after region) {
	body := block.Stmts()
	rest := after
	if last := body.Len() - 1; last >= 0 && body.At(last).Kind() == ast.KindExprStmt {
		rest = region{ends: block.Span().End}
	}
	for index := body.Len() - 1; index >= 0; index-- {
		statement := body.At(index).Node()
		d.descend(statement, rest)
		rest.exits = rest.exits || mayExit(statement)
	}
}

func (d *decisions) through(statement ast.Stmt, rest region) region {
	if statement.IsNil() {
		return rest
	}
	block, isBlock := ast.As[ast.Block](statement)
	if !isBlock {
		rest.exits = rest.exits || mayExit(statement.Node())
		return rest
	}
	stmts := block.Stmts()
	if last := stmts.Len() - 1; last >= 0 && stmts.At(last).Kind() == ast.KindExprStmt && !mayExit(block.Node()) {
		return region{ends: block.Span().End}
	}
	rest.exits = rest.exits || mayExit(block.Node())
	return rest
}

func (d *decisions) branches(branch ast.If, rest region) {
	cond, construct := branch.Cond(), syntax.If
	d.enter(cond.Span(), construct, true, d.through(branch.Then(), rest))
	d.descend(branch.Then().Node(), rest)
	for _, clause := range branch.ElseIfs().All() {
		cond, construct = clause.Cond(), syntax.ElseIf
		d.enter(cond.Span(), construct, true, d.through(clause.Body(), rest))
		d.descend(clause.Body().Node(), rest)
	}
	d.enter(cond.Span(), construct, false, d.through(branch.Else(), rest))
	if otherwise := branch.Else(); !otherwise.IsNil() {
		d.descend(otherwise.Node(), rest)
	}
}

func (d *decisions) find(construct *syntax.Construct) (decided, bool) {
	if found, exact := d.constructs[constructKey{start: construct.Offset(), end: construct.EndOffset(), kind: construct.Kind()}]; exact {
		return found, true
	}
	var widest decided
	width, found := uint32(0), false
	for key, candidate := range d.constructs {
		within := construct.Offset() <= key.start && key.end <= construct.EndOffset()
		if within && key.kind == construct.Kind() && (!found || key.end-key.start > width) {
			widest, width, found = candidate, key.end-key.start, true
		}
	}
	return widest, found
}

type judged struct {
	outcome   report.OutcomeID
	edge      kind.EdgeKind
	construct *syntax.Construct
}

func (d *decisions) asserts(j judged) []assertion {
	found, known := d.find(j.construct)
	if !known {
		return nil
	}
	if j.construct.Kind() == syntax.Match {
		arm, numbered := j.edge.Arm()
		if !numbered {
			return d.conditions.arm(found.match, noArm)
		}
		return d.conditions.arm(found.match, int(arm))
	}
	value, decides := outcomeValue(j.construct.Kind(), j.edge)
	if !decides || found.condition == nil {
		return nil
	}
	return []assertion{{condition: found.condition, value: value}}
}

func (d *decisions) region(j judged) region {
	value, decides := outcomeValue(j.construct.Kind(), j.edge)
	found, known := d.find(j.construct)
	if !decides || !known {
		return region{}
	}
	return found.enters[side(value)]
}
