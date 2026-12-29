package consteval

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
)

const taintStep = noOp

// Program is an expression compiled to be run any number of times.
type Program struct {
	code    code
	steps   []int32
	result  int32
	returns bool
	limit   int
}

// Prepare compiles the top level of a file so that it can run many times.
func Prepare(tree *ast.File, src string, table *names.Table) *Program {
	scratch := scratchCode.Get().(*code)
	p := compiler{src: src, names: table, code: scratch}.program(tree)
	scratch.reset()
	scratchCode.Put(scratch)
	return p
}

func (c compiler) program(tree *ast.File) *Program {
	mayReturn := false
	for s := range tree.Program().TopLevel() {
		switch s.Kind() {
		case ast.KindReturn:
			ret := ast.Narrow[ast.Return](s)
			switch {
			case mayReturn:
				return c.returning(c.unknown())
			case ret.Value().IsNil():
				return c.returning(c.constant(Value{}))
			}
			return c.returning(c.compile(ret.Value()))
		case ast.KindExprStmt:
			if x := ast.Narrow[ast.ExprStmt](s).Expr(); x.Kind() == ast.KindAssign {
				c.push(c.compile(x))
				continue
			}
			c.push(taintStep)
		case ast.KindUse, ast.KindDeclare, ast.KindNop, ast.KindNamespace, ast.KindInlineHTML,
			ast.KindFunctionDecl, ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		default:
			c.push(taintStep)
			mayReturn = mayReturn || ast.HasReturn(s)
		}
	}
	if mayReturn {
		return c.returning(c.unknown())
	}
	return &Program{}
}

func (c compiler) returning(result int32) *Program {
	p := &Program{result: result, returns: true, limit: arrayLimit(c.src)}
	if c.code.ops[result].kind != opConst {
		p.steps = slices.Clone(c.code.stack)
	}
	p.code = c.code.clone()
	return p
}

// Run gives what the file returns, and false when it returns nothing.
func (p *Program) Run(opts Options) (Value, bool) {
	if !p.returns {
		return Value{}, false
	}
	m := machine{opts: opts, limit: p.limit}
	for _, step := range p.steps {
		if step == taintStep {
			m.taint()
			continue
		}
		m.eval(&p.code, step)
	}
	return m.eval(&p.code, p.result), true
}
