package evaluate

import (
	"maps"
	"strconv"

	"github.com/stubbedev/phpkit/ast"
)

type left struct {
	level int
	at    *state
}

type paths struct {
	fall      *state
	breaks    []left
	continues []left
	returns   *state
	returned  Possible
}

type activation struct {
	e       *Evaluator
	view    *view
	unit    *unit
	frame   frame
	dynamic bool
	nested  int
}

func (a *activation) entry() *state {
	s := &state{values: map[variable]Possible{}}
	for name, value := range a.frame.properties {
		s.values[variable{name: name, property: true}] = value
	}
	if a.frame.arguments == nil {
		return s
	}
	for position, param := range a.unit.params.All() {
		name := ast.VariableName(a.view.source.Src, param.Var())
		if value, ok := a.argument(param, position, name, s); ok {
			s.values[variable{name: name}] = value
		}
	}
	return s
}

func (a *activation) argument(param ast.Param, position int, name string, s *state) (Possible, bool) {
	given := a.frame.arguments
	if named, ok := given.named[name]; ok {
		return named, true
	}
	if param.Variadic() {
		var entries []Entry
		for i := position; i < len(given.positional); i++ {
			entries = pushed(entries, given.positional[i])
		}
		return arrayOf(entries), true
	}
	if position < len(given.positional) {
		return given.positional[position], true
	}
	if param.Default().IsNil() {
		return Possible{}, false
	}
	return a.eval(param.Default(), s), true
}

func (a *activation) property(name string) Possible {
	if declared, ok := a.e.Property(a.frame.this, name); ok {
		return declared
	}
	return unknown
}

func (a *activation) join(x, y *state) *state {
	switch {
	case x == nil || x.ended:
		if y == nil || y.ended {
			return nil
		}
		return y
	case y == nil || y.ended:
		return x
	}
	joined := x.fork()
	for at, value := range y.values {
		known, ok := x.values[at]
		if !ok && at.property {
			known = a.property(at.name)
		}
		joined.values[at] = known.Or(value)
	}
	for at, value := range x.values {
		if _, ok := y.values[at]; !ok && at.property {
			joined.values[at] = value.Or(a.property(at.name))
		}
	}
	return joined
}

func (a *activation) absorb(p *paths, other paths) {
	p.breaks = append(p.breaks, other.breaks...)
	p.continues = append(p.continues, other.continues...)
	p.returns = a.join(p.returns, other.returns)
	p.returned = p.returned.Or(other.returned)
}

func (a *activation) leave(p *paths, body paths) (broken, continued *state) {
	outward := func(jumps []left, into *[]left) *state {
		var here *state
		for _, jump := range jumps {
			if jump.level > 1 {
				*into = append(*into, left{level: jump.level - 1, at: jump.at})
			} else {
				here = a.join(here, jump.at)
			}
		}
		return here
	}
	broken, continued = outward(body.breaks, &p.breaks), outward(body.continues, &p.continues)
	p.returns = a.join(p.returns, body.returns)
	p.returned = p.returned.Or(body.returned)
	return broken, continued
}

func (a *activation) all(stmts ast.Nodes[ast.Stmt], s *state) paths {
	p := paths{fall: s}
	for _, stmt := range stmts.All() {
		if p.fall == nil {
			return p
		}
		ran := a.exec(stmt, p.fall)
		p.fall = ran.fall
		a.absorb(&p, ran)
	}
	return p
}

func (a *activation) falls(s *state) paths {
	if s.ended {
		return paths{}
	}
	return paths{fall: s}
}

func (a *activation) exec(stmt ast.Stmt, s *state) paths {
	if stmt.IsNil() {
		return paths{fall: s}
	}
	switch stmt.Kind() {
	case ast.KindBlock:
		return a.all(ast.Narrow[ast.Block](stmt).Stmts(), s)
	case ast.KindNamespace:
		return a.all(ast.Narrow[ast.Namespace](stmt).Stmts(), s)
	case ast.KindDeclare:
		return a.exec(ast.Narrow[ast.Declare](stmt).Body(), s)
	case ast.KindExprStmt:
		a.eval(ast.Narrow[ast.ExprStmt](stmt).Expr(), s)
		return a.falls(s)
	case ast.KindReturn:
		return a.returns(ast.Narrow[ast.Return](stmt).Value(), s)
	case ast.KindIf:
		return a.branches(ast.Narrow[ast.If](stmt), s)
	case ast.KindSwitch:
		return a.selects(ast.Narrow[ast.Switch](stmt), s)
	case ast.KindTry:
		return a.tries(ast.Narrow[ast.Try](stmt), s)
	case ast.KindBreak:
		return paths{breaks: []left{{a.level(ast.Narrow[ast.Break](stmt).Levels()), s}}}
	case ast.KindContinue:
		return paths{continues: []left{{a.level(ast.Narrow[ast.Continue](stmt).Levels()), s}}}
	case ast.KindForeach:
		return a.iterates(ast.Narrow[ast.Foreach](stmt), s)
	case ast.KindWhile:
		loop := ast.Narrow[ast.While](stmt)
		return a.repeats(s, func(s *state) paths {
			a.eval(loop.Cond(), s)
			return a.exec(loop.Body(), s)
		})
	case ast.KindDoWhile:
		loop := ast.Narrow[ast.DoWhile](stmt)
		return a.repeats(s, func(s *state) paths { return a.exec(loop.Body(), s) })
	case ast.KindFor:
		return a.counts(ast.Narrow[ast.For](stmt), s)
	case ast.KindGlobal:
		for _, global := range ast.Narrow[ast.Global](stmt).Vars().All() {
			a.overwrite(global, s)
		}
	case ast.KindStatic:
		for _, static := range ast.Narrow[ast.Static](stmt).Vars().All() {
			s.values[variable{name: ast.VariableName(a.view.source.Src, static.Var())}] = unknown
		}
	case ast.KindEcho:
		a.effects(stmt.Node(), s)
		return a.falls(s)
	}
	return paths{fall: s}
}

func (a *activation) returns(value ast.Expr, s *state) paths {
	returned := null
	if !value.IsNil() {
		returned = a.eval(value, s)
	}
	if s.ended {
		return paths{}
	}
	return paths{returns: s, returned: returned}
}

func (a *activation) level(levels ast.Expr) int {
	if levels.IsNil() {
		return 1
	}
	level, err := strconv.Atoi(a.view.text(levels.Node()))
	if err != nil || level < 1 {
		return 1
	}
	return level
}

func (a *activation) branches(branch ast.If, s *state) paths {
	var p paths
	arm := func(cond ast.Expr, body ast.Stmt) {
		decided := a.condition(cond, s)
		if s.ended || decided == never {
			return
		}
		ran := a.exec(body, s.fork())
		p.fall = a.join(p.fall, ran.fall)
		a.absorb(&p, ran)
	}
	arm(branch.Cond(), branch.Then())
	for _, elseIf := range branch.ElseIfs().All() {
		if !s.ended {
			arm(elseIf.Cond(), elseIf.Body())
		}
	}
	if s.ended {
		return p
	}
	ran := a.exec(branch.Else(), s)
	p.fall = a.join(p.fall, ran.fall)
	a.absorb(&p, ran)
	return p
}

func (a *activation) selects(selection ast.Switch, s *state) paths {
	a.eval(selection.Subject(), s)
	if s.ended {
		return paths{}
	}
	var p paths
	var carried, out *state
	exhaustive := false
	for _, option := range selection.Cases().All() {
		if option.Cond().IsNil() {
			exhaustive = true
		} else {
			a.eval(option.Cond(), s)
		}
		ran := a.all(option.Stmts(), a.join(s.fork(), carried))
		carried = ran.fall
		broken, continued := a.leave(&p, ran)
		out = a.join(a.join(out, broken), continued)
	}
	if !exhaustive {
		out = a.join(out, s)
	}
	p.fall = a.join(out, carried)
	return p
}

func (a *activation) tries(try ast.Try, s *state) paths {
	before := s.fork()
	p := a.all(try.Body().Stmts(), s)
	thrown := a.join(before, p.fall)
	for _, catch := range try.Catches().All() {
		entered := thrown.fork()
		if !catch.Var().IsNil() {
			entered.values[variable{name: ast.VariableName(a.view.source.Src, catch.Var())}] = unknown
		}
		ran := a.all(catch.Body().Stmts(), entered)
		p.fall = a.join(p.fall, ran.fall)
		a.absorb(&p, ran)
	}
	if try.Finally().IsNil() {
		return p
	}
	if p.fall == nil {
		a.absorb(&p, a.all(try.Finally().Stmts(), thrown.fork()))
		return p
	}
	ran := a.all(try.Finally().Stmts(), p.fall)
	p.fall = ran.fall
	a.absorb(&p, ran)
	return p
}

func (a *activation) repeats(s *state, body func(*state) paths) paths {
	return a.loops(s, false, body)
}

func (a *activation) counts(loop ast.For, s *state) paths {
	each := func(exprs ast.Nodes[ast.Expr], s *state) {
		for _, e := range exprs.All() {
			a.eval(e, s)
		}
	}
	each(loop.Init(), s)
	return a.repeats(s, func(s *state) paths {
		each(loop.Cond(), s)
		ran := a.exec(loop.Body(), s)
		var p paths
		broken, continued := a.leave(&p, ran)
		p.fall = a.join(ran.fall, continued)
		if p.fall != nil {
			each(loop.Loop(), p.fall)
		}
		if broken != nil {
			p.breaks = append(p.breaks, left{level: 1, at: broken})
		}
		return p
	})
}

func (a *activation) iterates(loop ast.Foreach, s *state) paths {
	subject := a.eval(loop.Subject(), s)
	if s.ended {
		return paths{}
	}
	var elements []Entry
	always := !subject.IsEmpty()
	for _, v := range subject.values {
		always = always && v.Kind == Array && len(v.Entries) > 0
		switch v.Kind {
		case Array:
			elements = append(elements, v.Entries...)
		case Null:
		default:
			elements = append(elements, Entry{Key: Key{Kind: UnknownKey}, Value: unknown})
		}
	}
	return a.loops(s, always, func(head *state) paths {
		if len(elements) == 0 {
			return paths{fall: head}
		}
		var p paths
		for _, element := range elements {
			bound := head.fork()
			a.assigned(loop.Value(), element.Value, bound)
			if !loop.Key().IsNil() {
				a.assigned(loop.Key(), element.Key.Value(), bound)
			}
			ran := a.exec(loop.Body(), bound)
			p.fall = a.join(p.fall, ran.fall)
			a.absorb(&p, ran)
		}
		return p
	})
}

func (a *activation) loops(before *state, always bool, body func(*state) paths) paths {
	head, found := before.fork(), len(a.e.found)
	rounds := mostRounds >> (nestedShift * a.nested)
	a.nested++
	defer func() { a.nested-- }()
	for round := range rounds + 1 {
		ran := body(head.fork())
		a.e.found = a.e.found[:found]
		_, continued := a.leave(&paths{}, ran)
		next := before.fork()
		if after := a.join(ran.fall, continued); after != nil {
			next = a.join(next, after)
		}
		if next.equals(head) {
			break
		}
		if round == rounds {
			next = widened(head, next)
		}
		head = next
	}
	ran := body(head.fork())
	var p paths
	broken, continued := a.leave(&p, ran)
	p.fall = a.join(ran.fall, continued)
	if !always {
		p.fall = a.join(p.fall, head)
	}
	p.fall = a.join(p.fall, broken)
	return p
}

func widened(settled, next *state) *state {
	wide := &state{values: maps.Clone(next.values)}
	for at, value := range next.values {
		if known, ok := settled.values[at]; !ok || !known.equals(value) {
			wide.values[at] = value.Or(unknown)
		}
	}
	return wide
}
