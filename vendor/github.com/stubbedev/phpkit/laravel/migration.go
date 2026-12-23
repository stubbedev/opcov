package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	upMethod               = "up"
	getConnectionMethod    = "getConnection"
	shouldRunMethod        = "shouldRun"
	getSchemaBuilderMethod = "getSchemaBuilder"
	getPDOMethod           = "getPdo"
	transactionMethod      = "transaction"
	withoutForeignKeys     = "withoutForeignKeyConstraints"
	hasTableMethod         = "hasTable"
	hasColumnMethod        = "hasColumn"
	dropAllTablesMethod    = "dropAllTables"
	dropColumnsMethod      = "dropColumns"
	whenHasColumn          = "whenTableHasColumn"
	whenDoesntHaveColumn   = "whenTableDoesntHaveColumn"
	schemaParamColumn      = "column"
	schemaParamColumns     = "columns"
	schemaParamStatement   = "statement"
	execMethod             = "exec"
)

const maxHelperDepth = 8

type runSlot uint32

const alwaysRuns runSlot = 0

type blueprint struct {
	param string
	table string
}

func (r *migrationReader) migration(c ast.ClassDecl) {
	r.methods = map[string]ast.Method{}
	for _, member := range c.Members().All() {
		if m, ok := ast.As[ast.Method](member); ok && !m.Body().IsNil() {
			r.methods[strings.ToLower(m.Name().Span().Text(r.f.Src))] = m
		}
	}
	if up, ok := r.methods[upMethod]; ok {
		r.when = alwaysRuns
		r.block(up.Body())
	}
}

func (r *migrationReader) branch(run func()) {
	outer := r.when
	r.check(op{})
	run()
	r.when = outer
}

func (r *migrationReader) check(subject op) {
	r.slots++
	subject.kind, subject.slot = opCheck, r.slots
	r.emit(subject)
	r.when = r.slots
}

func (r *migrationReader) block(b ast.Block) {
	outer := r.when
	for _, s := range b.Stmts().All() {
		r.stmt(s)
	}
	r.when = outer
}

func (r *migrationReader) stmt(s ast.Stmt) {
	switch s.Kind() {
	case ast.KindBlock:
		for _, inner := range ast.Narrow[ast.Block](s).Stmts().All() {
			r.stmt(inner)
		}
	case ast.KindExprStmt:
		r.discarded(ast.Narrow[ast.ExprStmt](s).Expr())
	case ast.KindReturn:
		if value := ast.Narrow[ast.Return](s).Value(); !value.IsNil() {
			r.discarded(value)
		}
	case ast.KindIf:
		r.ifStmt(ast.Narrow[ast.If](s))
	default:
		r.branch(func() { r.children(s.Node()) })
		if returns(s.Node()) {
			r.check(op{})
		}
	}
}

func (r *migrationReader) ifStmt(i ast.If) {
	r.expr(i.Cond())
	guard, readable := r.guard(i.Cond())
	otherwise := guard
	otherwise.negated = !guard.negated
	outer := r.when
	r.check(guard)
	then := r.when
	r.when = outer
	r.check(otherwise)
	rest := r.when
	r.when = then
	r.stmt(i.Then())
	r.when = rest
	for _, e := range i.ElseIfs().All() {
		r.branch(func() { r.children(e.Node()) })
	}
	if !i.Else().IsNil() {
		r.stmt(i.Else())
	}
	r.when = outer
	if !returns(i.Stmt().Node()) {
		return
	}
	if readable && i.ElseIfs().Len() == 0 && i.Else().IsNil() {
		r.when = rest
		return
	}
	r.check(op{})
}

func returns(within ast.Node) bool {
	found := false
	ast.Walk(within, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindReturn:
			found = true
		case ast.KindClosure:
			return false
		}
		return !found
	})
	return found
}

func (r *migrationReader) guard(cond ast.Expr) (op, bool) {
	if u, ok := ast.As[ast.Unary](cond); ok && u.Op() == token.Bang {
		inner, readable := r.guard(u.Operand())
		inner.negated = !inner.negated
		return inner, readable
	}
	args, name, ok := r.schemaCall(cond)
	if !ok || name != hasTableMethod && name != hasColumnMethod {
		return op{}, false
	}
	table, ok := r.literalArg(args, 0, schemaParamTable)
	if !ok {
		return op{}, false
	}
	if name == hasTableMethod {
		return op{table: table}, true
	}
	column, ok := r.literalArg(args, 1, schemaParamColumn)
	if !ok {
		return op{}, false
	}
	return op{table: table, name: column}, true
}

func (r *migrationReader) children(n ast.Node) {
	ast.Children(n, r.node)
}

func (r *migrationReader) node(n ast.Node) {
	if s, ok := ast.As[ast.Stmt](n); ok {
		r.stmt(s)
		return
	}
	if e, ok := ast.As[ast.Expr](n); ok {
		r.expr(e)
		return
	}
	r.children(n)
}

func (r *migrationReader) discarded(e ast.Expr) {
	if r.blueprint.param == token.TextNone || !r.columnCall(e) {
		r.expr(e)
	}
}

func (r *migrationReader) expr(e ast.Expr) {
	switch e.Kind() {
	case ast.KindVariable:
		if r.blueprint.param != token.TextNone && r.f.Variable(ast.Narrow[ast.Variable](e)) == r.blueprint.param {
			r.emit(op{kind: opUnknownTable, table: r.blueprint.table})
		}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](e)
		if own := call.Class().Span().Text(r.f.Src); strings.EqualFold(own, token.TextSelf) || strings.EqualFold(own, token.TextStatic) {
			r.helper(call.Name())
		}
		r.call(e, call.Name(), call.Args())
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if r.f.IsThis(call.Object()) {
			r.helper(call.Name())
		}
		if r.f.Identifier(call.Name()) == execMethod && r.calls(call.Object(), getPDOMethod) {
			if script, ok := call.Args().Find(0, schemaParamStatement, r.f.Src); ok {
				r.rawScript(script)
			}
		}
		r.expr(call.Object())
		r.call(e, call.Name(), call.Args())
	case ast.KindClosure, ast.KindArrowFunction, ast.KindTernary, ast.KindMatch:
		r.branch(func() { r.children(e.Node()) })
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		r.expr(b.Left())
		if b.Op().Connective() == token.Invalid && b.Op() != token.Coalesce {
			r.expr(b.Right())
			return
		}
		r.branch(func() { r.expr(b.Right()) })
	default:
		r.children(e.Node())
	}
}

func (r *migrationReader) calls(e ast.Expr, method string) bool {
	switch e.Kind() {
	case ast.KindMethodCall:
		return r.f.Identifier(ast.Narrow[ast.MethodCall](e).Name()) == method
	case ast.KindStaticCall:
		return r.f.Identifier(ast.Narrow[ast.StaticCall](e).Name()) == method
	}
	return false
}

func (r *migrationReader) call(e, name ast.Expr, args ast.ArgList) {
	r.rawStatement(name, args)
	schema, method, ok := r.schemaCall(e)
	if ok && r.statement(schema, method) {
		return
	}
	method = r.f.Identifier(name)
	for _, arg := range args.Args().All() {
		if closure, ok := ast.As[ast.Closure](arg.Value()); ok && (method == transactionMethod || method == withoutForeignKeys) {
			r.within(blueprint{}, func() { r.block(closure.Body()) })
			continue
		}
		r.expr(arg.Value())
	}
}

func (r *migrationReader) helper(name ast.Expr) {
	method := r.f.Identifier(name)
	if method == getConnectionMethod || method == shouldRunMethod {
		return
	}
	m, ok := r.methods[strings.ToLower(method)]
	if !ok || r.depth == maxHelperDepth {
		r.emit(op{kind: opUnknownSchema})
		return
	}
	r.depth++
	r.within(blueprint{}, func() { r.block(m.Body()) })
	r.depth--
}

func (r *migrationReader) within(b blueprint, read func()) {
	outer := r.blueprint
	r.blueprint = b
	read()
	r.blueprint = outer
}

func (r *migrationReader) blueprintBody(b blueprint, callback ast.Expr) string {
	table := b.table
	r.within(b, func() {
		if fn, ok := ast.As[ast.ArrowFunction](callback); ok {
			r.discarded(fn.Body())
		} else {
			r.block(ast.Narrow[ast.Closure](callback).Body())
		}
		table = r.blueprint.table
	})
	return table
}

func closureParam(callback ast.Expr) (ast.Param, bool) {
	var params ast.Nodes[ast.Param]
	switch callback.Kind() {
	case ast.KindArrowFunction:
		params = ast.Narrow[ast.ArrowFunction](callback).Params()
	case ast.KindClosure:
		params = ast.Narrow[ast.Closure](callback).Params()
	}
	if params.Len() == 0 {
		return ast.Param{}, false
	}
	return params.At(0), true
}

func (r *migrationReader) takesBlueprint(args ast.ArgList) bool {
	callback, ok := args.Find(1, schemaParamCallback, r.f.Src)
	if !ok {
		return false
	}
	param, ok := closureParam(callback)
	return ok && r.declaresBlueprint(param)
}

func (r *migrationReader) declaresBlueprint(param ast.Param) bool {
	class, typed := r.f.TypeName(param.Type())
	return typed && strings.EqualFold(class, blueprintClass)
}
