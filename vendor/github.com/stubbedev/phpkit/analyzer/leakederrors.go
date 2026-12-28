package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// leaks checks the errors that a function throws in its own body without
// declaring them.
func (a *Analyzer) leaks(m codex.Member, at ast.Span) {
	if m.Body()&codex.Throws == 0 || !a.reports(codes(UncaughtError)) || !a.readable(m.File()) {
		return
	}
	leaked, known := a.leaked[m]
	if !known {
		leaked = a.leakedErrors(m)
		a.leaked[m] = leaked
	}
	if !leaked.IsNil() {
		a.provenCaught(leaked, at)
	}
}

func (a *Analyzer) leakedErrors(m codex.Member) types.Type {
	in := a.fileInput(m.File())
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	walk := leakWalk{a: a, src: codex.Source{Text: in.Src, Names: in.Names}, failure: a.arena.Named(token.TextError, types.Exact)}
	walk.block(declaredBody(in.Tree, m))
	return a.arena.Union(a.typeBuf[mark:]...)
}

func declaredBody(tree *ast.File, m codex.Member) ast.Block {
	if method := declarationAt[ast.Method](tree, m.Span()); !method.IsNil() {
		return method.Body()
	}
	return declarationAt[ast.FunctionDecl](tree, m.Span()).Body()
}

type leakWalk struct {
	a       *Analyzer
	src     codex.Source
	failure types.Type
	caught  []types.Type
}

func (w *leakWalk) block(b ast.Block) {
	if b.IsNil() {
		return
	}
	codex.WalkOwnCode(b.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		case ast.KindTry:
			w.try(ast.Narrow[ast.Try](n))
			return false
		case ast.KindThrow:
			w.thrown(ast.Narrow[ast.Throw](n).Operand())
		}
		return true
	})
}

func (w *leakWalk) try(t ast.Try) {
	if !overridesThrow(t.Finally()) {
		outer := len(w.caught)
		for _, c := range t.Catches().All() {
			for _, name := range c.Types().All() {
				if r, ok := codex.ClassNamed(name, w.src); ok {
					w.caught = append(w.caught, w.a.arena.Named(r.Name, types.Exact))
				}
			}
		}
		w.block(t.Body())
		w.caught = w.caught[:outer]
		for _, c := range t.Catches().All() {
			w.block(c.Body())
		}
	}
	w.block(t.Finally())
}

func overridesThrow(b ast.Block) bool {
	found := false
	if !b.IsNil() {
		codex.WalkOwnCode(b.Node(), func(n ast.Node) bool {
			found = found || n.Kind() == ast.KindReturn
			return !found && n.Kind() != ast.KindClosure && n.Kind() != ast.KindFunctionDecl
		})
	}
	return found
}

func (w *leakWalk) thrown(operand ast.Expr) {
	created, ok := ast.As[ast.New](operand)
	if !ok || !created.Anonymous().IsNil() {
		return
	}
	r, ok := codex.ClassOf(created.Class(), w.src)
	if !ok {
		return
	}
	if t := w.a.arena.Named(r.Name, types.Exact); w.a.check.Contains(w.failure, t) && !w.a.declares(w.caught, t) {
		w.a.typeBuf = append(w.a.typeBuf, t)
	}
}
