package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
)

// aliasedNames are the variables of a function that may change where the function does not
// name them, since a reference holds them too.
type aliasedNames struct {
	names []string
	// every tells that a reference may hold a variable the function does not name.
	every bool
	known bool
}

func (r *aliasedNames) add(name string) {
	if !slices.Contains(r.names, name) {
		r.names = append(r.names, name)
	}
}

func (r *aliasedNames) has(name string) bool { return r.every || slices.Contains(r.names, name) }

func (a *Analyzer) aliased(name string) bool {
	if a.atFileLevel() {
		return true
	}
	if !a.fn.aliased.known {
		a.aliasedParams(&a.fn.aliased, a.fn.head.params)
		a.aliasedUses(&a.fn.aliased, a.fn.head.uses)
		a.collectAliased(&a.fn.aliased, a.functionRoot())
	}
	return a.fn.aliased.has(name)
}

// aliasedByCallee notes the variables a callee keeps a reference to.
func (a *Analyzer) aliasedByCallee(d declared, args []argument) {
	if !d.ok || !a.infersUndeclared() {
		return
	}
	for i, arg := range args {
		if p, ok := memberParam(d.member, i, arg.name); ok && p.Flags()&symbols.ByRef != 0 && a.keptBy(d, p) != 0 {
			a.noteAliased(&a.fn.aliased, arg.value)
		}
	}
}

// noteAliased notes the variable a reference is taken of, or of an offset of which one is
// taken, since that makes an array of null.
func (a *Analyzer) noteAliased(into *aliasedNames, e ast.Expr) {
	switch e.Kind() {
	case ast.KindVariable:
		into.add(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e)))
	case ast.KindVariableVariable:
		into.every = true
	case ast.KindArrayDimFetch:
		a.noteAliased(into, ast.Narrow[ast.ArrayDimFetch](e).Array())
	}
}

func (a *Analyzer) aliasedParams(into *aliasedNames, params ast.Nodes[ast.Param]) {
	for _, p := range params.All() {
		if p.ByRef() {
			a.noteAliased(into, p.Var().Expr())
		}
	}
}

func (a *Analyzer) aliasedUses(into *aliasedNames, uses ast.Nodes[ast.ClosureUse]) {
	for _, use := range uses.All() {
		if use.ByRef() {
			a.noteAliased(into, use.Var().Expr())
		}
	}
}

// aliasedByInclude notes the variables that an included file may have references to: those it
// names, but for what it is known to leave in variables that nothing refers to.
func (a *Analyzer) aliasedByInclude(into *aliasedNames, include ast.Node) {
	does, known := a.cb.Included(a, a.file.Path(), include.Span())
	if !known {
		into.every = true
		return
	}
	read := a.readIncluded(does.File)
	for _, names := range does.Names {
		for _, name := range names {
			if read.at(a.arena.StringLit(name)).typ.IsNil() {
				into.add(name)
			}
		}
	}
}

// collectAliased notes the variables that code has references to.
func (a *Analyzer) collectAliased(into *aliasedNames, code ast.Node) {
	into.known = true
	ast.WalkOwnCode(code, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl:
			return false
		case ast.KindClosure:
			a.aliasedUses(into, ast.Narrow[ast.Closure](n).Uses())
			return false
		case ast.KindArrowFunction:
			a.aliasedParams(into, ast.Narrow[ast.ArrowFunction](n).Params())
		case ast.KindCall:
			if a.writesByName(ast.Narrow[ast.Call](n)) {
				into.every = true
			}
		case ast.KindInclude:
			a.aliasedByInclude(into, n)
		case ast.KindEval:
			into.every = true
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); as.ByRef() {
				a.noteAliased(into, as.Target())
				a.noteAliased(into, as.Value())
			}
		case ast.KindArrayItem:
			if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
				a.noteAliased(into, item.Value())
			}
		case ast.KindForeach:
			if loop := ast.Narrow[ast.Foreach](n); loop.ByRef() {
				a.noteAliased(into, loop.Value())
			}
		case ast.KindGlobal:
			for _, v := range ast.Narrow[ast.Global](n).Vars().All() {
				a.noteAliased(into, v)
			}
		case ast.KindStatic:
			for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
				a.noteAliased(into, v.Var().Expr())
			}
		}
		return true
	})
}
