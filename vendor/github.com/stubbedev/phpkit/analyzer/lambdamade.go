package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

// forLambda is what the next lambda is typed with. It belongs to that lambda alone, not to
// one in a body that is walked before.
type forLambda struct {
	closureThis   types.Type
	closureScope  codex.Class
	closureParams []types.Type
	// closureBeside is what the arguments for the parameters may be beside their types.
	closureBeside lambdaBeside
	closurePlace  lambdaPlace
	itemPlace     lambdaPlace
	closureReturn types.Type
	closureSite   *closureSite
	made          []madeCapture
	runsAtOnce    bool
}

// madeCapture is what a variable held where a lambda was made. The lambda captures that,
// although it is typed after the arguments behind it, which may have written the variable.
type madeCapture struct {
	variable
	held, written bool
}

type captureRange struct{ from, to int }

func (r captureRange) empty() bool { return r.from == r.to }

// laterWrites names the variables that later arguments write, and those they pass to a call,
// which writes them if it takes them by reference. Where they are open, they may write any.
type laterWrites struct {
	written, passed []string
	open            bool
}

func (a *Analyzer) writesBehind(d declared, args ast.Nodes[ast.Arg], lambda int) laterWrites {
	var b laterWrites
	for i, arg := range args.All() {
		if i <= lambda || isLambda(arg.Value()) {
			continue
		}
		v, ok := ast.As[ast.Variable](arg.Value())
		switch {
		case !ok:
			a.gatherWrites(arg.Value().Node(), &b)
		case d.byRef(i, argumentName(arg, a.src.Text)):
			b.passed = append(b.passed, ast.VariableName(a.src.Text, v))
		}
	}
	return b
}

func (b *laterWrites) capture(v variable, held bool) (madeCapture, bool) {
	written := b.open || slices.Contains(b.written, v.name)
	return madeCapture{variable: v, held: held, written: written}, written || slices.Contains(b.passed, v.name)
}

// capturesMade notes what the variables hold that the arguments behind a lambda may write.
func (a *Analyzer) capturesMade(d declared, args ast.Nodes[ast.Arg], lambda int, s *scope) captureRange {
	from, b := len(a.madeCaptures), a.writesBehind(d, args, lambda)
	if !b.open && len(b.written)+len(b.passed) == 0 {
		return captureRange{from, from}
	}
	b.written, b.passed = s.withAliases(b.written), s.withAliases(b.passed)
	for _, name := range slices.Concat(b.written, b.passed) {
		if s.find(name) < 0 {
			made, _ := b.capture(variable{name: name}, false)
			a.madeCaptures = append(a.madeCaptures, made)
		}
	}
	for _, v := range s.vars.all() {
		if made, captured := b.capture(*v, true); captured && !v.is(pathVariable) && !v.is(markedVariable) {
			a.madeCaptures = append(a.madeCaptures, made)
		}
	}
	return captureRange{from, len(a.madeCaptures)}
}

func (s *scope) withAliases(names []string) []string {
	for _, name := range names {
		if v, ok := s.get(name); ok && v.alias != 0 {
			for _, other := range s.vars.all() {
				if other.alias == v.alias {
					names = append(names, other.name)
				}
			}
		}
	}
	return names
}

// captureWritten marks what a call is given by reference as written. The scope does not
// tell, as the new value may be of the same type.
func (a *Analyzer) captureWritten(name string, s *scope) {
	if len(a.madeCaptures) == 0 {
		return
	}
	v, _ := s.get(name)
	for i := range a.madeCaptures {
		if m := &a.madeCaptures[i]; m.name == name || m.alias != 0 && m.alias == v.alias {
			m.written = true
		}
	}
}

func (a *Analyzer) takeMade() []madeCapture {
	made := a.made
	a.made = nil
	return made
}

func capturedAt(made []madeCapture, name string, s *scope) (variable, bool) {
	if i := slices.IndexFunc(made, func(m madeCapture) bool { return m.name == name }); i >= 0 {
		return made[i].variable, made[i].held
	}
	return s.get(name)
}

// restoreMade gives the variables that a lambda captured what they held where it was made.
func (a *Analyzer) restoreMade(made []madeCapture, s *scope) {
	for _, m := range made {
		switch {
		case s.find(m.name) < 0 || !m.written && m.held:
		case !m.held:
			a.unsetName(m.name, s)
		default:
			s.set(m.name, m.valued)
			s.vars.edit(s.find(m.name)).maybe = m.maybe
		}
	}
}

func (a *Analyzer) gatherWrites(within ast.Node, b *laterWrites) {
	ast.Walk(within, func(n ast.Node) bool {
		b.open = b.open || a.opensScope(n)
		switch n.Kind() {
		case ast.KindArg:
			if v, ok := dimRoot(ast.Narrow[ast.Arg](n).Value()); ok {
				b.passed = append(b.passed, ast.VariableName(a.src.Text, v))
			}
		case ast.KindClosure:
			for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
				if use.ByRef() {
					b.passed = append(b.passed, ast.VariableName(a.src.Text, use.Var()))
				}
			}
			return false
		case ast.KindArrowFunction:
			return false
		default:
			codex.WriteTargets(n, func(target ast.Expr) {
				if v, ok := dimRoot(target); ok {
					b.written = append(b.written, ast.VariableName(a.src.Text, v))
				}
			})
		}
		return true
	})
}

func (a *Analyzer) takeAtOnce() bool {
	atOnce := a.runsAtOnce
	a.runsAtOnce = false
	return atOnce
}
