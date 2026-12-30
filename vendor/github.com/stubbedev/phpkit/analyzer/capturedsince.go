package analyzer

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
)

// sinceWrite is a place where a function writes a variable, or lets something refer to it that
// may write it at any time.
type sinceWrite struct {
	name    string
	at      ast.Span
	anytime bool
}

// writtenSince finds where a function writes variables other than in the closures that capture
// them by value.
type writtenSince struct {
	a     *Analyzer
	body  ast.Node
	stmts ast.Nodes[ast.Stmt]
	read  bool
	// repeats tells that a label may have any code run again.
	repeats bool
	writes  []sinceWrite
	loops   []ast.Span
	runs    []callRun
}

// callRun is a closure that a call runs, and is done with when it returns.
type callRun struct{ closure, call ast.Span }

// mayDrop tells whether a closure captures anything that its function may not write behind it.
func (s *closureSite) mayDrop() bool { return s.escapes && !s.opened && len(s.captures) > 0 }

// dropUnwritten leaves out the captures of escaped closures that nothing writes once the closure
// is there: they hold what they held when it was made, or what it writes itself.
func (c *closureSites) dropUnwritten(w *writtenSince) {
	if !slices.ContainsFunc(c.sites, func(site closureSite) bool { return site.mayDrop() }) {
		return
	}
	if w.once(); w.repeats {
		return
	}
	for i := range c.sites {
		if site := &c.sites[i]; site.mayDrop() {
			site.captures = slices.DeleteFunc(site.captures, func(capture written) bool { return !w.writesSince(capture.variable, site.span) })
		}
	}
}

// once reads the function when something is asked of it first.
func (w *writtenSince) once() {
	if w.read {
		return
	}
	w.read = true
	if w.repeats = w.a.repeatsLabel(w.stmts); !w.repeats {
		ast.Walk(w.body, w.visit)
	}
}

// lasts gives where a closure is done with for good: behind the call that runs it and the loops
// around that, or never.
func (w *writtenSince) lasts(made ast.Span) uint32 {
	w.once()
	at := slices.IndexFunc(w.runs, func(r callRun) bool { return r.closure == made })
	if w.repeats || at < 0 {
		return math.MaxUint32
	}
	end := w.runs[at].call.End
	for _, loop := range w.loops {
		if loop.Covers(made) {
			end = max(end, loop.End)
		}
	}
	return end
}

func (w *writtenSince) writesSince(name string, made ast.Span) bool {
	if at := slices.IndexFunc(w.runs, func(r callRun) bool { return r.closure == made }); at >= 0 {
		return w.writesWithin(name, made, w.runs[at].call)
	}
	since := made.Start
	for _, loop := range w.loops {
		if loop.Covers(made) {
			since = min(since, loop.Start)
		}
	}
	return w.writesWithin(name, made, ast.Span{Start: since, End: math.MaxUint32})
}

func (w *writtenSince) writesWithin(name string, made, while ast.Span) bool {
	return slices.ContainsFunc(w.writes, func(v sinceWrite) bool {
		return v.name == name && v.at != made && (v.anytime || v.at.End > while.Start && v.at.Start < while.End)
	})
}

func (w *writtenSince) note(target ast.Expr, at ast.Span, anytime bool) {
	if v, ok := dimRoot(target); ok {
		w.writes = append(w.writes, sinceWrite{name: ast.VariableName(w.a.src.Text, v), at: at, anytime: anytime})
	}
}

func (w *writtenSince) visit(n ast.Node) bool {
	refers := false
	switch n.Kind() {
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			if use.ByRef() {
				w.note(use.Var().Expr(), n.Span(), true)
			}
		}
		return false
	case ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	case ast.KindFor, ast.KindWhile, ast.KindDoWhile:
		w.loops = append(w.loops, n.Span())
	case ast.KindForeach:
		w.loops = append(w.loops, n.Span())
		refers = ast.Narrow[ast.Foreach](n).ByRef()
	case ast.KindAssign:
		refers = ast.Narrow[ast.Assign](n).ByRef()
	case ast.KindArrayItem:
		refers = true
	case ast.KindStaticVar:
		w.note(ast.Narrow[ast.StaticVar](n).Var().Expr(), n.Span(), true)
	case ast.KindCatch:
		if v := ast.Narrow[ast.Catch](n).Var(); !v.IsNil() {
			w.note(v.Expr(), n.Span(), false)
		}
	case ast.KindCall:
		w.called(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall:
		w.given(ast.Narrow[ast.MethodCall](n).Args())
	case ast.KindStaticCall:
		w.given(ast.Narrow[ast.StaticCall](n).Args())
	case ast.KindNew:
		w.given(ast.Narrow[ast.New](n).Args())
	}
	codex.WriteTargets(n, func(target ast.Expr) { w.note(target, n.Span(), refers) })
	return !isDeclaration(n)
}

func (w *writtenSince) given(args ast.ArgList) {
	for _, arg := range args.Args().All() {
		w.note(arg.Value(), arg.Span(), true)
	}
}

// called notes what a call may write, and the closures that a builtin function is done with.
func (w *writtenSince) called(call ast.Call) {
	if closure, ok := ast.As[ast.Closure](call.Callee()); ok && generates(closure.Node()) != generatorYes {
		w.runs = append(w.runs, callRun{closure: closure.Span(), call: call.Span()})
	}
	callee, named := ast.As[ast.ConstFetch](call.Callee())
	if !named {
		w.given(call.Args())
		return
	}
	fn, name, found := w.a.functionIn(w.a.src, callee.Name())
	if !found || !w.a.cb.Builtin(fn.File()) {
		w.given(call.Args())
		return
	}
	d := declared{member: fn, kind: FunctionCall, name: name, ok: true}
	for i, arg := range call.Args().Args().All() {
		switch named := w.a.argumentName(arg); {
		case isLambda(arg.Value()) && w.a.neverKeeps(d, i, named):
			w.runs = append(w.runs, callRun{closure: arg.Value().Span(), call: call.Span()})
		case arg.Unpack() || d.byRef(i, named):
			w.note(arg.Value(), arg.Span(), false)
		}
	}
}
