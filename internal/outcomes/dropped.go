package outcomes

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var narrowingOperators = map[token.Kind]bool{
	token.IsEqual: true, token.IsIdentical: true, token.IsNotEqual: true, token.IsNotIdentical: true,
	token.LessThan: true, token.GreaterThan: true, token.IsSmallerOrEqual: true, token.IsGreaterOrEqual: true,
}

type outcome struct {
	whenTrue  bool
	whenFalse bool
}

type arm struct {
	span ast.Span
	lost bool
}

type fork struct {
	arms  []arm
	after bool
}

type junction struct {
	stmt      ast.Stmt
	fork      *fork
	written   map[string][]uint32
	mentioned map[string]bool
	exits     bool
	narrowed  map[string]uint32
}

func (f *file) join(n ast.Node, s *scope) {
	for s.arrow {
		s = s.parent
	}
	if len(s.junctions) == 0 {
		f.joined = append(f.joined, s)
	}
	s.junctions = append(s.junctions, &junction{stmt: ast.Narrow[ast.Stmt](n)})
}

func (f *file) hidden(s *scope, name string, at uint32) bool {
	for s != nil && s.arrow {
		s = s.parent
	}
	if s == nil {
		return false
	}
	return slices.ContainsFunc(s.junctions, func(j *junction) bool { return f.hides(j, name, at) })
}

func (f *file) hides(j *junction, name string, at uint32) bool {
	span := j.stmt.Span()
	looped := slices.ContainsFunc(f.loops, func(loop ast.Span) bool {
		return within(loop, at) && within(loop, span.Start) && loop != span
	})
	if at < span.Start && !looped {
		return false
	}
	f.survey(j)
	if !j.mentioned[name] {
		return false
	}
	drops := f.drops(j)
	if looped && slices.ContainsFunc(drops.arms, func(a arm) bool { return a.lost && j.writes(name, a.span) }) {
		return true
	}
	switch {
	case at < span.Start:
		return false
	case at < span.End:
		return f.narrowedBefore(j, name, at) || slices.ContainsFunc(drops.arms, func(a arm) bool { return a.lost && within(a.span, at) })
	}
	return drops.after && (j.exits || len(j.written[name]) > 0) || j.exits && f.narrowedBefore(j, name, at)
}

func within(span ast.Span, at uint32) bool { return span.Start <= at && at < span.End }

func (j *junction) writes(name string, span ast.Span) bool {
	return slices.ContainsFunc(j.written[name], func(at uint32) bool { return within(span, at) })
}

func (f *file) narrowedBefore(j *junction, name string, at uint32) bool {
	from, narrowed := j.narrowed[name]
	return narrowed && from <= at
}

func (f *file) survey(j *junction) {
	if j.mentioned != nil {
		return
	}
	j.mentioned, j.written, j.narrowed = map[string]bool{}, map[string][]uint32{}, map[string]uint32{}
	writes := func(target ast.Expr) {
		f.variablesIn(target, func(name string) { j.written[name] = append(j.written[name], target.Span().Start) })
	}
	ast.Walk(j.stmt.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariable:
			j.mentioned[f.name(ast.Narrow[ast.Variable](n))] = true
		case ast.KindAssign:
			writes(ast.Narrow[ast.Assign](n).Target())
		case ast.KindUnary:
			if unary := ast.Narrow[ast.Unary](n); steps[unary.Op()] {
				writes(unary.Operand())
			}
		case ast.KindPostfix:
			writes(ast.Narrow[ast.Postfix](n).Operand())
		case ast.KindForeach:
			loop := ast.Narrow[ast.Foreach](n)
			writes(loop.Value())
			if key := loop.Key(); !key.IsNil() {
				writes(key)
			}
		case ast.KindUnset:
			for _, target := range ast.Narrow[ast.Unset](n).Vars().All() {
				writes(target)
			}
		case ast.KindReturn, ast.KindThrow, ast.KindExit, ast.KindBreak, ast.KindContinue:
			j.exits = true
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			target := f.callees(n)
			for position, arg := range ast.ArgsOf(n).Args().All() {
				if target.byRef(position, arg, f.source.Src) {
					writes(arg.Value())
				}
			}
			j.exits = j.exits || f.neverReturns(ast.Narrow[ast.Expr](n)) || f.asserts(n)
		}
		return true
	})
}

func (f *file) variablesIn(e ast.Expr, use func(name string)) {
	ast.Walk(e.Node(), func(n ast.Node) bool {
		if v, isVariable := ast.As[ast.Variable](n); isVariable {
			use(f.name(v))
		}
		return true
	})
}

func (f *file) asserts(n ast.Node) bool {
	called := f.callees(n)
	return called.resolved && slices.ContainsFunc(called.members, func(member codex.Member) bool {
		if !f.project(member) {
			return false
		}
		for range member.Assertions() {
			return true
		}
		return false
	})
}

func (f *file) neverDeclared(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return f.callees(e.Node()).all(func(member codex.Member) bool {
			native := member.Native()
			return !f.project(member) || !native.IsNil() && native.Kind() == types.KindNever
		})
	}
	return true
}

func (f *file) neverReturns(e ast.Expr) bool {
	typed := f.result.TypeOf(e.ID())
	return !typed.IsNil() && typed.Kind() == types.KindNever
}

func (f *file) drops(j *junction) fork {
	if j.fork == nil {
		j.fork = &fork{}
		found := f.forked(j.stmt)
		found.after = found.after || f.returnsUndeclared(j.stmt)
		f.narrowings(j)
		j.fork = &found
	}
	return *j.fork
}

func (f *file) returnsUndeclared(stmt ast.Stmt) bool {
	found := false
	ast.Walk(stmt.Node(), func(n ast.Node) bool {
		if e, isExpression := ast.As[ast.ExprStmt](n); isExpression {
			found = found || f.neverReturns(e.Expr()) && !f.neverDeclared(e.Expr())
		}
		return !found
	})
	return found
}

func (f *file) forked(stmt ast.Stmt) fork {
	switch stmt.Kind() {
	case ast.KindIf:
		return f.ifFork(ast.Narrow[ast.If](stmt))
	case ast.KindWhile:
		return f.loopFork(f.outcomeOf(ast.Narrow[ast.While](stmt).Cond()), ast.Narrow[ast.While](stmt).Body())
	case ast.KindDoWhile:
		return f.loopFork(f.outcomeOf(ast.Narrow[ast.DoWhile](stmt).Cond()), ast.Stmt{})
	case ast.KindFor:
		loop := ast.Narrow[ast.For](stmt)
		found := outcome{}
		for _, condition := range loop.Cond().All() {
			found = f.outcomeOf(condition)
		}
		return f.loopFork(found, loop.Body())
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](stmt)
		return f.loopFork(f.outcomeOf(loop.Subject()), loop.Body())
	case ast.KindSwitch:
		lost := !f.trusted(ast.Narrow[ast.Switch](stmt).Subject(), everyDoubt)
		return fork{arms: []arm{{span: stmt.Span(), lost: lost}}, after: lost}
	}
	return fork{}
}

func (f *file) loopFork(condition outcome, body ast.Stmt) fork {
	found := fork{after: condition.whenTrue || condition.whenFalse}
	if !body.IsNil() {
		found.arms = []arm{{span: body.Span(), lost: condition.whenTrue}}
	}
	return found
}

func (f *file) ifFork(statement ast.If) fork {
	var found fork
	missed := false
	join := func(body ast.Stmt, lost bool) {
		found.arms = append(found.arms, arm{span: body.Span(), lost: lost})
		found.after = found.after || lost && !f.leaves(body)
	}
	enter := func(condition ast.Expr, body ast.Stmt) {
		lost := f.outcomeOf(condition)
		join(body, missed || lost.whenTrue)
		missed = missed || lost.whenFalse
	}
	enter(statement.Cond(), statement.Then())
	for _, elseIf := range statement.ElseIfs().All() {
		enter(elseIf.Cond(), elseIf.Body())
	}
	if otherwise := statement.Else(); !otherwise.IsNil() {
		join(otherwise, missed)
		return found
	}
	found.after = found.after || missed
	return found
}

func (f *file) leaves(stmt ast.Stmt) bool {
	switch stmt.Kind() {
	case ast.KindReturn, ast.KindBreak, ast.KindContinue:
		return true
	case ast.KindBlock:
		stmts := ast.Narrow[ast.Block](stmt).Stmts()
		return stmts.Len() > 0 && f.leaves(stmts.At(stmts.Len()-1))
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](stmt).Expr()
		return e.Kind() == ast.KindThrow || e.Kind() == ast.KindExit || f.neverReturns(e) && f.neverDeclared(e)
	}
	return false
}

func (f *file) outcomeOf(condition ast.Expr) outcome {
	always, decided := truthiness(f.result.TypeOf(condition.ID()))
	if !decided || f.trusted(condition, everyDoubt&^converted) {
		return outcome{}
	}
	return outcome{whenTrue: always == Falsy, whenFalse: always == Truthy}
}

func readsMember(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindPropertyFetch:
		return !ast.Narrow[ast.PropertyFetch](n).Nullsafe()
	case ast.KindMethodCall:
		return !ast.Narrow[ast.MethodCall](n).Nullsafe()
	}
	return false
}

func (f *file) asDeclared(v ast.Variable) bool {
	s, name := f.scopes[v.ID()], f.name(v)
	if s == nil {
		return false
	}
	param, isParam := s.params[name]
	if !isParam || !f.result.Enforced(param.ID()) || len(s.defs[name])+len(s.writes[name]) > 0 {
		return false
	}
	native, declared := codex.NativeType(f.arena, param.Type(), codex.Source{Text: f.source.Src, Names: f.source.Names()})
	return declared && native.String() == f.result.TypeOf(v.ID()).String()
}

func (f *file) narrowings(j *junction) {
	narrow := func(e ast.Expr, at uint32) {
		ast.Walk(e.Node(), func(n ast.Node) bool {
			if v, isVariable := ast.As[ast.Variable](n); isVariable {
				name := f.name(v)
				if from, narrowed := j.narrowed[name]; !narrowed || at < from {
					j.narrowed[name] = at
				}
			}
			return !readsMember(n)
		})
	}
	ast.Walk(j.stmt.Node(), func(n ast.Node) bool {
		end := n.Span().End
		switch n.Kind() {
		case ast.KindBinary:
			binary := ast.Narrow[ast.Binary](n)
			if !narrowingOperators[binary.Op()] {
				return true
			}
			if f.compared(binary.Right()) != 0 {
				narrow(binary.Left(), end)
			}
			if f.compared(binary.Left()) != 0 {
				narrow(binary.Right(), end)
			}
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
			predicate := kindsOnly(f.result.TypeOf(n.ID()), boolKinds)
			asserted := f.asserts(n)
			args := ast.ArgsOf(n).Args().All()
			for at, arg := range args {
				for other, by := range args {
					if asserted || predicate && at != other && f.taint(by.Value()).whole() != 0 {
						narrow(arg.Value(), end)
					}
				}
			}
		}
		return true
	})
}
