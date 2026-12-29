package analyzer

import (
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// VariableRead is a variable that code reads at Node. Code is the function, method, hook,
// closure, arrow function or program that the variable is of, and By the nodes that may have
// set it there, as Origins finds them: each expression itself, without what it is made of.
//
// Shared tells that other names may write it as well, as it was bound by a reference, by global
// or static, or handed to code that takes it by reference. Unnamed tells that code may have
// written it without its name: $$name, extract(), eval() or an include, and in a program any
// function that ran.
type VariableRead struct {
	Node, Code      ast.NodeID
	Name            string
	By              []ast.NodeID
	Shared, Unnamed bool
}

// VariableReads gives every read of a variable in the file, in the order of the code. One in an
// arrow function comes once for each code around it that may have set it. $this and the
// superglobals are left out, and code that is not reached.
func (r Result) VariableReads() iter.Seq[VariableRead] {
	return func(yield func(VariableRead) bool) {
		if r = r.traced(); r.inspection == nil || r.inspection.outdated {
			return
		}
		v := variableReads{originSearch: newOriginSearch(r), yield: yield}
		program := r.inspection.tree.Program().Node()
		v.within(program, []ast.Node{program})
	}
}

type variableReads struct {
	*originSearch
	yield func(VariableRead) bool
	ended bool
}

func (v *variableReads) within(n ast.Node, owners []ast.Node) {
	ast.Children(n, func(c ast.Node) {
		if v.ended {
			return
		}
		switch c.Kind() {
		case ast.KindVariable:
			v.read(ast.Narrow[ast.Variable](c), owners)
		case ast.KindClosureUse:
			v.within(c, owners[:len(owners)-1])
		case ast.KindFunctionDecl, ast.KindMethod, ast.KindPropertyHook, ast.KindArrowFunction, ast.KindClosure:
			v.within(c, append(slices.Clip(owners), c))
		default:
			v.within(c, owners)
		}
	})
}

func (v *variableReads) read(n ast.Variable, owners []ast.Node) {
	name := ast.VariableName(v.r.inspection.src, n)
	if name == token.TextThis || superglobals[name] {
		return
	}
	if _, reads := v.flow(owners[len(owners)-1]).reads[n.ID()]; !reads {
		return
	}
	for owner, set := range v.setIn(n, name, owners) {
		read := VariableRead{Node: n.ID(), Code: owner.ID(), Name: name, Shared: v.flow(owner).open[name]}
		for _, by := range set {
			if by == unnamedWrite {
				read.Unnamed = true
			} else {
				read.By = append(read.By, by)
			}
		}
		if (len(set) > 0 || read.Shared) && !v.yield(read) {
			v.ended = true
			return
		}
	}
}
