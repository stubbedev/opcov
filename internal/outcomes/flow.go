package outcomes

import (
	"maps"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type held struct {
	vars   map[string]promise
	tested map[string]check
	dead   bool
}

func nothingHeld(dead bool) held {
	return held{vars: map[string]promise{}, tested: map[string]check{}, dead: dead}
}

func (h held) clone() held {
	return held{vars: maps.Clone(h.vars), tested: maps.Clone(h.tested), dead: h.dead}
}

func (h held) meet(other held) held {
	if h.dead {
		return other.clone()
	}
	if other.dead {
		return h.clone()
	}
	met := nothingHeld(false)
	for name, p := range h.vars {
		if both := p.meet(other.vars[name]); !both.empty() {
			met.vars[name] = both
		}
	}
	for name, passed := range h.tested {
		if both := min(passed, other.tested[name]); both != unchecked {
			met.tested[name] = both
		}
	}
	return met
}

func (h held) equal(other held) bool {
	return h.dead == other.dead && maps.Equal(h.vars, other.vars) && maps.Equal(h.tested, other.tested)
}

type jump struct {
	broke     held
	continued held
	finallies int
}

type flow struct {
	f         *file
	s         *scope
	now       held
	jumps     []*jump
	caught    []*held
	finallies int
	disturbed int
}

func (f *file) follow(s *scope, body ast.Block) {
	if s.poisoned || body.IsNil() {
		return
	}
	w := &flow{f: f, s: s, now: nothingHeld(false)}
	if name, rows := f.chunkRows(s); rows.rows {
		w.set(name, rows)
	}
	for name, passed := range f.capturing[s.function] {
		if s.captured[name] {
			w.now.tested[name] = passed
		}
	}
	w.block(body.Stmts())
}

func (w *flow) observe() {
	for _, caught := range w.caught {
		*caught = caught.meet(w.now)
	}
}

func (w *flow) set(name string, p promise) {
	delete(w.now.tested, name)
	w.promise(name, p)
}

func (w *flow) promise(name string, p promise) {
	if p.empty() || name == token.TextThis || w.s.referenced[name] || w.now.dead {
		delete(w.now.vars, name)
	} else {
		w.now.vars[name] = p
	}
	w.observe()
}

func (w *flow) disturb() {
	w.disturbed++
	maps.DeleteFunc(w.now.vars, func(_ string, p promise) bool { return !p.fresh })
	w.observe()
}

func (w *flow) forget() {
	w.disturbed++
	clear(w.now.vars)
	clear(w.now.tested)
	w.observe()
}

func (w *flow) die() { w.now = nothingHeld(true) }

func (w *flow) share(name string) {
	if p, found := w.now.vars[name]; found && p.fresh {
		w.promise(name, p.shared())
	}
}

func (w *flow) root(e ast.Expr) (string, bool) {
	if assign, isAssign := ast.As[ast.Assign](e); isAssign {
		return w.root(assign.Target())
	}
	return w.f.variableName(e)
}

func (w *flow) value(e ast.Expr) promise {
	p := w.read(e)
	if name, isVariable := w.root(e); isVariable {
		w.share(name)
		return p.shared()
	}
	return p
}

func (w *flow) block(stmts ast.Nodes[ast.Stmt]) {
	for _, stmt := range stmts.All() {
		w.stmt(stmt)
	}
}

func (w *flow) stmt(stmt ast.Stmt) {
	if stmt.IsNil() {
		return
	}
	switch stmt.Kind() {
	case ast.KindBlock:
		w.block(ast.Narrow[ast.Block](stmt).Stmts())
	case ast.KindExprStmt:
		w.read(ast.Narrow[ast.ExprStmt](stmt).Expr())
	case ast.KindEcho:
		w.visit(stmt.Node())
		w.settle(stmt.Node())
	case ast.KindReturn:
		if returned := ast.Narrow[ast.Return](stmt).Value(); !returned.IsNil() {
			w.value(returned)
		}
		w.die()
	case ast.KindIf:
		w.branches(ast.Narrow[ast.If](stmt))
	case ast.KindWhile:
		w.while(ast.Narrow[ast.While](stmt))
	case ast.KindDoWhile:
		w.doWhile(ast.Narrow[ast.DoWhile](stmt))
	case ast.KindFor:
		w.counted(ast.Narrow[ast.For](stmt))
	case ast.KindForeach:
		w.foreach(ast.Narrow[ast.Foreach](stmt))
	case ast.KindSwitch:
		w.switched(ast.Narrow[ast.Switch](stmt))
	case ast.KindTry:
		w.try(ast.Narrow[ast.Try](stmt))
	case ast.KindBreak:
		w.leave(ast.Narrow[ast.Break](stmt).Levels(), func(j *jump) *held { return &j.broke })
	case ast.KindContinue:
		w.leave(ast.Narrow[ast.Continue](stmt).Levels(), func(j *jump) *held { return &j.continued })
	case ast.KindUnset:
		w.unset(ast.Narrow[ast.Unset](stmt))
	case ast.KindGoto:
		w.die()
	case ast.KindNop, ast.KindInlineHTML:
	default:
		w.forget()
		w.now.dead = false
		for _, j := range w.jumps {
			j.broke, j.continued = nothingHeld(false), nothingHeld(false)
		}
	}
}

func (w *flow) unset(unset ast.Unset) {
	w.settle(unset.Node())
	for _, target := range unset.Vars().All() {
		if name, isVariable := w.f.variableName(target); isVariable {
			w.set(name, promise{})
			continue
		}
		w.target(target)
		if v, found := base(target); found {
			w.untest(w.f.name(v))
		}
	}
}

func (w *flow) branches(branch ast.If) {
	after := nothingHeld(true)
	arm := func(cond ast.Expr, body ast.Stmt) {
		yes, no := w.condition(cond)
		w.now = yes
		w.stmt(body)
		after = after.meet(w.now)
		w.now = no
	}
	arm(branch.Cond(), branch.Then())
	for _, elseIf := range branch.ElseIfs().All() {
		arm(elseIf.Cond(), elseIf.Body())
	}
	w.stmt(branch.Else())
	w.now = after.meet(w.now)
}

func (w *flow) loop(pass func(j *jump) (again held)) {
	for {
		entry := w.now.clone()
		j := &jump{broke: nothingHeld(true), continued: nothingHeld(true), finallies: w.finallies}
		w.jumps = append(w.jumps, j)
		met := entry.meet(pass(j))
		w.jumps = w.jumps[:len(w.jumps)-1]
		if met.equal(entry) {
			w.now = w.now.meet(j.broke)
			return
		}
		w.now = met
	}
}

func (w *flow) while(loop ast.While) {
	w.loop(func(j *jump) held {
		yes, no := w.condition(loop.Cond())
		w.now = yes
		w.stmt(loop.Body())
		again := w.now.meet(j.continued)
		w.now = no
		return again
	})
}

func (w *flow) doWhile(loop ast.DoWhile) {
	w.loop(func(j *jump) held {
		w.stmt(loop.Body())
		w.now = w.now.meet(j.continued)
		yes, no := w.condition(loop.Cond())
		w.now = no
		return yes
	})
}

func (w *flow) counted(loop ast.For) {
	each := func(exprs ast.Nodes[ast.Expr]) {
		for _, e := range exprs.All() {
			w.read(e)
		}
	}
	each(loop.Init())
	w.loop(func(j *jump) held {
		entered, left := w.now, nothingHeld(true)
		for _, cond := range loop.Cond().All() {
			entered, left = w.condition(cond)
			w.now = entered.meet(left)
		}
		w.now = entered
		w.stmt(loop.Body())
		w.now = w.now.meet(j.continued)
		each(loop.Loop())
		again := w.now
		w.now = left
		return again
	})
}

func (w *flow) foreach(loop ast.Foreach) {
	subject := loop.Subject()
	rows := w.read(subject)
	quiet := w.f.quietIteration(loop)
	w.loop(func(j *jump) held {
		if !quiet {
			w.disturb()
		}
		left := w.now.clone()
		if key := loop.Key(); !key.IsNil() {
			w.define(key, promise{})
		}
		w.define(loop.Value(), rows.element())
		w.stmt(loop.Body())
		again := w.now.meet(j.continued)
		w.now = left
		return again
	})
}

func (w *flow) switched(choice ast.Switch) {
	w.value(choice.Subject())
	w.settle(choice.Node())
	entry, defaulted := w.now.clone(), false
	for _, branch := range choice.Cases().All() {
		if branch.Cond().IsNil() {
			defaulted = true
			continue
		}
		w.value(branch.Cond())
		entry = entry.meet(w.now)
	}
	j := &jump{broke: nothingHeld(true), continued: nothingHeld(true), finallies: w.finallies}
	w.jumps = append(w.jumps, j)
	fallen := nothingHeld(true)
	for _, branch := range choice.Cases().All() {
		w.now = entry.meet(fallen)
		w.block(branch.Stmts())
		fallen = w.now
	}
	w.jumps = w.jumps[:len(w.jumps)-1]
	w.now = fallen.meet(j.broke).meet(j.continued)
	if !defaulted {
		w.now = w.now.meet(entry)
	}
}

func (w *flow) try(try ast.Try) {
	caught := w.now.clone()
	w.caught = append(w.caught, &caught)
	guarded := !try.Finally().IsNil()
	if guarded {
		w.finallies++
	}
	w.block(try.Body().Stmts())
	after := w.now
	for _, handler := range try.Catches().All() {
		w.now = caught.clone()
		if v := handler.Var(); !v.IsNil() {
			w.set(w.f.name(v), promise{})
		}
		w.block(handler.Body().Stmts())
		after = after.meet(w.now)
	}
	w.caught = w.caught[:len(w.caught)-1]
	w.now = after
	if !guarded {
		return
	}
	w.finallies--
	w.now = caught
	w.block(try.Finally().Stmts())
	if after.dead {
		w.die()
	}
}

func (w *flow) leave(levels ast.Expr, side func(*jump) *held) {
	depth := int64(1)
	if !levels.IsNil() {
		depth = w.f.result.TypeOf(levels.ID()).IntValue()
	}
	if at := int64(len(w.jumps)) - depth; at >= 0 && at < int64(len(w.jumps)) {
		j := w.jumps[at]
		left := side(j)
		if w.finallies > j.finallies {
			*left = nothingHeld(false)
		} else {
			*left = left.meet(w.now)
		}
	}
	w.die()
}

func (w *flow) condition(e ast.Expr) (whenTrue, whenFalse held) {
	switch e.Kind() {
	case ast.KindUnary:
		if unary := ast.Narrow[ast.Unary](e); unary.Op() == token.Bang {
			yes, no := w.condition(unary.Operand())
			return no, yes
		}
	case ast.KindBinary:
		binary := ast.Narrow[ast.Binary](e)
		switch binary.Op() {
		case token.BooleanAnd, token.And:
			yes, no := w.condition(binary.Left())
			w.now = yes
			both, right := w.condition(binary.Right())
			return both, no.meet(right)
		case token.BooleanOr, token.Or:
			yes, no := w.condition(binary.Left())
			w.now = no
			right, neither := w.condition(binary.Right())
			return yes.meet(right), neither
		}
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		w.read(e)
		name, isVariable := w.root(call.Object())
		nonEmptyWhen, isGuard := w.f.guards(call)
		if !isVariable || !isGuard || call.Nullsafe() {
			break
		}
		plain := w.now.clone()
		p := w.now.vars[name]
		p.rows = true
		w.promise(name, p)
		if nonEmptyWhen {
			return w.now, plain
		}
		return plain, w.now
	default:
		w.read(e)
	}
	if e.Kind() == ast.KindUnary || e.Kind() == ast.KindBinary {
		w.read(e)
	}
	return w.tests(e)
}
