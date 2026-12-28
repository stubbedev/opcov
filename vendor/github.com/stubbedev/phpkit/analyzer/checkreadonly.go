package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgUninitializedAccess = "readonly property %s::$%s is read before it is initialized"
	msgUninitializedRead   = "property %s::$%s is read before it is initialized"
)

type initState uint8

const (
	uninitialized initState = iota
	initialized
	mayBeInitialized
	leaves
	throwsOut
)

type constructorRun struct {
	a        *Analyzer
	read     Code
	write    Code
	message  string
	class    string
	property string
	exposed  bool
	// callsSettled says that no method the constructor calls on $this sets the
	// property.
	callsSettled bool
}

func (u *memberUses) unsetByConstructor(p usedProperty) bool {
	if !u.constructed {
		return false
	}
	run := u.readonlyRun(p.name, p.write)
	state := run.run(u.constructor.Stmts())
	return (state == uninitialized || state == leaves) && !run.exposed
}

func (u *memberUses) readonlyRun(property string, write Code) constructorRun {
	return constructorRun{a: u.a, read: UninitializedReadonlyProperty, write: write, message: msgUninitializedAccess, class: u.class.Name(), property: property}
}

func (u *memberUses) promotedAssigned() {
	if !u.constructed || !u.a.reports(codes(ReadonlyPropertyWrite, ReadonlyDocWrite)) {
		return
	}
	for m := range u.class.Decl().Members() {
		if m.Kind() != symbols.Property || m.Origin() != codex.Declared || m.Flags()&symbols.Promoted == 0 {
			continue
		}
		look, ok := u.class.Property(m.Name())
		if !ok || !readonlyMember(look) {
			continue
		}
		run := u.readonlyRun(m.Name(), readonlyCode(look))
		for _, statement := range u.constructor.Stmts().All() {
			run.assignedAgain(statement)
		}
	}
}

func (a *Analyzer) ownConstructor(k codex.Class, members ast.Nodes[ast.Member]) (ast.Block, bool) {
	for _, m := range members.All() {
		if method, ok := ast.As[ast.Method](m); ok && strings.EqualFold(method.Name().Span().Text(a.src.Text), token.TextConstructor) {
			return method.Body(), !method.Body().IsNil()
		}
	}
	look, inherited := k.Method(token.TextConstructor)
	return ast.Block{}, !inherited || look.Declaring().Name() != k.Name()
}

func (i *constructorRun) run(statements ast.Nodes[ast.Stmt]) initState {
	if statements.Len() == 0 {
		return uninitialized
	}
	state := uninitialized
	for _, statement := range statements.All() {
		if state == initialized {
			i.assignedAgain(statement)
			continue
		}
		if state = i.statement(statement); state != uninitialized && state != initialized {
			return state
		}
	}
	return state
}

func (i *constructorRun) statement(statement ast.Stmt) initState {
	switch statement.Kind() {
	case ast.KindBlock:
		return i.run(ast.Narrow[ast.Block](statement).Stmts())
	case ast.KindIf:
		return i.branches(ast.Narrow[ast.If](statement))
	case ast.KindReturn:
		if i.untouched(statement.Node()) {
			return leaves
		}
		return mayBeInitialized
	case ast.KindExprStmt:
		e := ast.Narrow[ast.ExprStmt](statement).Expr()
		if e.Kind() == ast.KindThrow || e.Kind() == ast.KindExit {
			return throwsOut
		}
		if value, ok := i.a.ownAssignment(statement, i.property); ok {
			if i.untouched(value.Node()) {
				return initialized
			}
			return mayBeInitialized
		}
	}
	if i.untouched(statement.Node()) {
		return uninitialized
	}
	return mayBeInitialized
}

func (i *constructorRun) branches(branch ast.If) initState {
	if !i.untouched(branch.Cond().Node()) {
		return mayBeInitialized
	}
	merged := i.branch(branch.Then())
	for _, other := range branch.ElseIfs().All() {
		if !i.untouched(other.Cond().Node()) {
			return mayBeInitialized
		}
		merged = joinInitStates(merged, i.branch(other.Body()))
	}
	if branch.Else().IsNil() {
		return joinInitStates(merged, uninitialized)
	}
	return joinInitStates(merged, i.branch(branch.Else()))
}

func (i *constructorRun) branch(body ast.Stmt) initState {
	state := i.statement(body)
	if state == uninitialized && mayNotReturn(body) {
		return mayBeInitialized
	}
	return state
}

func mayNotReturn(body ast.Stmt) bool {
	if block, ok := ast.As[ast.Block](body); ok {
		statements := block.Stmts()
		return statements.Len() > 0 && mayNotReturn(statements.At(statements.Len()-1))
	}
	e, ok := ast.As[ast.ExprStmt](body)
	return ok && canThrow(e.Expr())
}

func joinInitStates(x, y initState) initState {
	switch {
	case x == y || y == throwsOut:
		return x
	case x == throwsOut:
		return y
	case x == mayBeInitialized || y == mayBeInitialized:
		return mayBeInitialized
	case x == leaves || y == leaves:
		return leaves
	}
	return uninitialized
}

func (i *constructorRun) fetches(n ast.Node) bool {
	fetch, ok := ast.As[ast.PropertyFetch](n)
	if !ok || !codex.IsThis(fetch.Object(), i.a.src.Text) {
		return false
	}
	name, named := codex.MemberName(fetch.Name(), i.a.src.Text)
	return named && name == i.property
}

func (i *constructorRun) mentioned(root ast.Node) bool {
	found := false
	ast.Walk(root, func(n ast.Node) bool {
		found = found || i.fetches(n)
		return !found
	})
	return found
}

func (i *constructorRun) untouched(root ast.Node) bool {
	if i.touched(root) {
		return false
	}
	codex.WalkOwnCode(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindIsset, ast.KindEmpty, ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindBinary:
			return ast.Narrow[ast.Binary](n).Op() != token.Coalesce
		}
		if i.fetches(n) {
			i.exposed = true
			i.a.breach(i.read, n.Span(), i.message, i.class, i.property)
		}
		return true
	})
	return true
}

func (i *constructorRun) touched(root ast.Node) bool {
	src, found := i.a.src.Text, false
	var settled ast.NodeID
	codex.WalkOwnCode(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](n)
			if _, named := codex.MemberName(fetch.Name(), src); named && codex.IsThis(fetch.Object(), src) {
				return false
			}
		case ast.KindMethodCall:
			if i.callsSettled {
				settled = ast.Narrow[ast.MethodCall](n).Object().ID()
			}
		case ast.KindVariable:
			found = found || n.ID() != settled && ast.VariableName(src, ast.Narrow[ast.Variable](n)) == token.TextThis
		case ast.KindStaticCall:
			found = found || !codex.ParentNamed(ast.Narrow[ast.StaticCall](n).Class(), i.a.src)
		case ast.KindAssign:
			found = found || i.mentioned(ast.Narrow[ast.Assign](n).Target().Node())
		case ast.KindUnset:
			found = found || i.mentioned(n)
		case ast.KindForeach:
			loop := ast.Narrow[ast.Foreach](n)
			found = found || i.mentioned(loop.Value().Node()) || !loop.Key().IsNil() && i.mentioned(loop.Key().Node())
		}
		return !found
	})
	return found
}

func (i *constructorRun) assignedAgain(statement ast.Stmt) {
	if i.read != UninitializedReadonlyProperty {
		return
	}
	codex.WalkOwnCode(statement.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindAssign:
			if target := ast.Narrow[ast.Assign](n).Target(); i.fetches(target.Node()) {
				i.a.report(member(i.write, target.Span(), i.class, i.property))
			}
		}
		return true
	})
}
