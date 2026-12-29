package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
)

type constructorPath struct {
	reach     *constructorReach
	look      codex.Lookup
	in        codex.ClassLike
	left      map[codex.Member]initState
	abandoned map[codex.Member]bool
}

func (i *constructorRun) outside() bool {
	return i.path != nil && i.path.reach.outside(i.path.in, i.path.look)
}

func (i *constructorRun) called(look codex.Lookup) initState {
	m, p := look.Member(), i.path
	if state, ok := p.left[m]; ok {
		return state
	}
	p.left[m] = throwsOut
	state := i.through(look)
	if state != throwsOut && !p.reach.reaches(m) {
		state = uninitialized
	}
	p.left[m] = state
	return state
}

func (p *constructorPath) writtenBy(look codex.Lookup) bool {
	reach := constructorReach{a: p.reach.a, class: p.reach.class, sealed: p.reach.sealed, ownOnly: p.reach.ownOnly}
	reach.follow(look)
	return reach.writes(p.look)
}

func (i *constructorRun) through(look codex.Lookup) initState {
	state := uninitialized
	if !i.inside(look, func(body ast.Block) { state = i.run(body.Stmts()) }) && i.path.writtenBy(look) {
		return mayBeInitialized
	}
	return state
}

func (i *constructorRun) abandons(look codex.Lookup) bool {
	m, p := look.Member(), i.path
	if abandons, ok := p.abandoned[m]; ok {
		return abandons
	}
	p.abandoned[m] = true
	i.inside(look, func(body ast.Block) {
		p.abandoned[m] = body.IsNil() || i.called(look) == throwsOut || i.mayNotReturn(body.Stmt())
	})
	return p.abandoned[m]
}

func (i *constructorRun) inside(look codex.Lookup, visit func(body ast.Block)) bool {
	a, m, in := i.a, look.Member(), i.path.in
	if !a.followable(m.File()) {
		return false
	}
	defer a.enterFile(m.File())()
	enclosing := a.src.In
	defer func() { a.src.In, i.path.in = enclosing, in }()
	i.path.in = look.Declaring()
	a.src.In = i.path.reach.user(i.path.in).Enclosing()
	visit(declarationAt[ast.Method](a.tree, m.Span()).Body())
	return true
}

func (i *constructorRun) callee(call ast.Node) (codex.Lookup, bool) {
	if i.path == nil {
		return codex.Lookup{}, false
	}
	src := i.a.src
	if static, ok := ast.As[ast.StaticCall](call); ok {
		name, named := codex.MemberName(static.Name(), src.Text)
		if !named {
			return codex.Lookup{}, false
		}
		if codex.ParentNamed(static.Class(), src) {
			parent, known := i.a.cb.Class(src.In.Parent)
			if !known {
				return codex.Lookup{}, false
			}
			return parent.Method(name)
		}
		if _, self := codex.SelfNamed(static.Class(), src); !self && !codex.IsThis(static.Class(), src.Text) {
			return codex.Lookup{}, false
		}
		return i.path.reach.method(i.path.in, name)
	}
	method, ok := ast.As[ast.MethodCall](call)
	if !ok {
		return codex.Lookup{}, false
	}
	name, named := codex.MemberName(method.Name(), src.Text)
	if !named || !i.yieldsThis(method.Object()) {
		return codex.Lookup{}, false
	}
	return i.path.reach.method(i.path.in, name)
}

func (i *constructorRun) yieldsThis(e ast.Expr) bool {
	if e.Kind() != ast.KindMethodCall {
		return codex.IsThis(e, i.a.src.Text)
	}
	look, ok := i.callee(e.Node())
	return ok && look.Member().Body(i.a).Flags()&codex.ReturnsThis != 0
}

func (i *constructorRun) sets(call ast.Node) bool {
	look, ok := i.callee(call)
	if !ok {
		return false
	}
	state := i.called(look)
	return state != uninitialized && state != leaves
}

func (i *constructorRun) passes(e ast.Expr) initState {
	for i.path != nil {
		switch e.Kind() {
		case ast.KindAssign:
			e = ast.Narrow[ast.Assign](e).Value()
			continue
		case ast.KindMethodCall, ast.KindStaticCall:
			if look, ok := i.callee(e.Node()); ok {
				if state := i.called(look); state == initialized || state == throwsOut {
					return state
				}
			}
		default:
			return uninitialized
		}
		if e.Kind() == ast.KindStaticCall {
			return uninitialized
		}
		e = ast.Narrow[ast.MethodCall](e).Object()
	}
	return uninitialized
}
