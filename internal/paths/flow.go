package paths

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/syntax"
)

type move struct {
	to     int
	source mover
}

type mover interface {
	moved(s state, initial subjects) value
	reads(l live)
}

type copied struct {
	from int
}

func (c copied) moved(s state, initial subjects) value {
	return s.value(initial, c.from)
}

func (c copied) reads(l live) {
	l.subjects[c.from] = true
}

type assigned struct {
	value value
}

func (a assigned) moved(state, subjects) value {
	return a.value
}

func (assigned) reads(live) {}

type written struct {
	name string
	at   uint32
}

type branchEnd struct {
	body      uint32
	statement uint32
}

func plainAssign(e ast.Expr) (ast.Assign, bool) {
	assign, isAssign := ast.As[ast.Assign](e)
	return assign, isAssign && assign.Op() == token.Equals && !assign.ByRef()
}

func statements(body ast.Node) []ast.Stmt {
	if body.IsNil() {
		return nil
	}
	if block, isBlock := ast.As[ast.Block](body); isBlock {
		inside := make([]ast.Stmt, 0, block.Stmts().Len())
		for _, statement := range block.Stmts().All() {
			inside = append(inside, statement)
		}
		return inside
	}
	if statement, isStatement := ast.As[ast.Stmt](body); isStatement {
		return []ast.Stmt{statement}
	}
	return nil
}

func (s *scope) unconditional(body ast.Node) map[written]ast.Expr {
	found := map[written]ast.Expr{}
	for _, statement := range statements(body) {
		expression, isExpression := ast.As[ast.ExprStmt](statement)
		if !isExpression {
			continue
		}
		for assign, plain := plainAssign(expression.Expr()); plain; assign, plain = plainAssign(assign.Value()) {
			if target, isVariable := ast.As[ast.Variable](assign.Target()); isVariable {
				found[written{name: s.name(target), at: assign.Span().End}] = assign.Value()
			}
		}
	}
	return found
}

func (s *scope) movable(within ast.Span) []string {
	var names []string
	for name, writes := range s.writes {
		inside := func(at uint32) bool { return within.Start < at && at <= within.End }
		if _, stable := s.segment(name, within.End); stable && slices.ContainsFunc(writes, inside) && !slices.ContainsFunc(writes, s.interruptible) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (d *decisions) flow(n ast.Node, enclosing []branchEnd) {
	switch {
	case n.IsNil(), isFunction(n), isClass(n):
	case n.Kind() == ast.KindIf:
		branch := ast.Narrow[ast.If](n)
		for _, name := range d.conditions.scope.movable(n.Span()) {
			d.moves(branch, name, enclosing)
		}
		inside := func(body ast.Stmt) {
			d.flow(body.Node(), append([]branchEnd{{body: body.Span().End, statement: n.Span().End}}, enclosing...))
		}
		for _, body := range bodies(branch) {
			inside(body)
		}
	default:
		ast.Children(n, func(child ast.Node) { d.flow(child, enclosing) })
	}
}

func bodies(branch ast.If) []ast.Stmt {
	found := []ast.Stmt{branch.Then()}
	for _, clause := range branch.ElseIfs().All() {
		found = append(found, clause.Body())
	}
	if otherwise := branch.Else(); !otherwise.IsNil() {
		found = append(found, otherwise)
	}
	return found
}

type carrier struct {
	conditions *conditions
	name       string
	end        uint32
	enclosing  []branchEnd
}

func (c carrier) segment(at uint32) int {
	segment, _ := c.conditions.scope.segment(c.name, at)
	return segment
}

func (c carrier) subject(at uint32) int {
	return c.conditions.at(c.name, c.segment(at))
}

func (c carrier) leaving(source mover) []move {
	at := c.end
	moves := []move{{to: c.subject(at), source: source}}
	for _, outer := range c.enclosing {
		if c.segment(outer.body) != c.segment(at) {
			break
		}
		at = outer.statement
		moves = append(moves, move{to: c.subject(at), source: source})
	}
	return moves
}

func (c carrier) through(body ast.Stmt, from uint32) []move {
	if c.segment(body.Span().End) == c.segment(from) {
		return c.leaving(copied{from: c.subject(from)})
	}
	var moves []move
	known := c.conditions.scope.unconditional(body.Node())
	for _, at := range c.conditions.scope.writes[c.name][c.segment(from):c.segment(body.Span().End)] {
		given, settled := known[written{name: c.name, at: at}]
		if !settled {
			continue
		}
		source := assigned{value: c.conditions.result(given)}
		moves = append(moves, move{to: c.subject(at), source: source})
		if c.segment(at) == c.segment(body.Span().End) {
			moves = append(moves, c.leaving(source)...)
		}
	}
	return moves
}

func (d *decisions) moves(branch ast.If, name string, enclosing []branchEnd) {
	c := carrier{conditions: d.conditions, name: name, end: branch.Span().End, enclosing: enclosing}
	cond, construct, body := branch.Cond(), syntax.If, branch.Then()
	skip := func() []move {
		return []move{{to: c.subject(body.Span().End), source: copied{from: c.subject(cond.OuterSpan().End)}}}
	}
	for _, clause := range branch.ElseIfs().All() {
		d.carry(cond.OuterSpan(), construct, true, c.through(body, cond.OuterSpan().End))
		d.carry(cond.OuterSpan(), construct, false, skip())
		cond, construct, body = clause.Cond(), syntax.ElseIf, clause.Body()
	}
	d.carry(cond.OuterSpan(), construct, true, c.through(body, cond.OuterSpan().End))
	last := skip()
	if otherwise := branch.Else(); otherwise.IsNil() {
		last = append(last, c.leaving(copied{from: c.subject(cond.OuterSpan().End)})...)
	} else {
		last = append(last, c.through(otherwise, body.Span().End)...)
	}
	d.carry(cond.OuterSpan(), construct, false, last)
}

func (d *decisions) carry(span ast.Span, construct syntax.ConstructKind, holding bool, moves []move) {
	key := constructKey{start: span.Start, end: span.End, kind: construct}
	found := d.constructs[key]
	found.moves[side(holding)] = append(found.moves[side(holding)], moves...)
	d.constructs[key] = found
}
